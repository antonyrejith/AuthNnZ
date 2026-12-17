//go:build integration

// Package audittest is the integration-test kit other modules use to check
// the audit guarantees: it exposes the change-capture reconciler
// (GOV-12) and builds an Auditor on a test database.
package audittest

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"sync"
	"testing"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/audit/internal/checkpoint/tsatest"
	"github.com/antonyrejith/portun/internal/modules/audit/internal/reconcile"
	"github.com/antonyrejith/portun/internal/modules/audit/internal/store"
	"github.com/antonyrejith/portun/internal/modules/audit/internal/store/storetest"
	"github.com/antonyrejith/portun/internal/platform/bus"
	"github.com/antonyrejith/portun/internal/platform/db/dbtest"
	"github.com/antonyrejith/portun/internal/platform/ids"
	"github.com/antonyrejith/portun/internal/platform/keystore"
	"github.com/antonyrejith/portun/internal/platform/kms/envelope"
	"github.com/antonyrejith/portun/internal/platform/kms/local"
	"github.com/antonyrejith/portun/internal/platform/scope"
	"github.com/antonyrejith/portun/internal/platform/secret"
	"github.com/jackc/pgx/v5"
)

// AssertAllAudited starts tracking env's database and, when the test ends,
// fails it for every row change that no audit record declared (GOV-12).
// Call it before the test writes anything. exclude lists "schema.table" or
// "schema.*" entries that are not reconciled.
func AssertAllAudited(tb testing.TB, env *dbtest.Env, exclude ...string) {
	tb.Helper()
	reconcile.AssertAllAudited(tb, env, exclude...)
}

// StartTSA starts a local RFC 3161 timestamp authority that is stopped when
// the test ends. It returns the URL to configure and the PEM of its root
// certificate, which verifies the tokens it issues.
func StartTSA(tb testing.TB) (url string, rootPEM []byte) {
	tb.Helper()
	t := tsatest.Start(tb)
	return t.URL, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: t.Root.Raw})
}

// capture is a spool publisher that keeps what it receives.
type capture struct {
	mu   sync.Mutex
	msgs []bus.Message
}

func (c *capture) Publish(_ context.Context, m bus.Message) (bus.PubAck, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.msgs = append(c.msgs, m)
	return bus.PubAck{Stream: bus.StreamAudit, Sequence: uint64(len(c.msgs))}, nil
}

// Stack is an Auditor with its dependencies on a test database.
type Stack struct {
	Auditor  *audit.Auditor
	Registry *audit.Registry
	Keys     *keystore.Store
	// Spool holds the events recorded outside transactions; Spooled ships it.
	Spool *audit.Spool
	pub   *capture
}

// Spooled ships the spool and returns every event it has shipped so far (the
// events recorded outside transactions: audit-log reads, failures), oldest
// first.
func (s *Stack) Spooled(tb testing.TB) []audit.Event {
	tb.Helper()
	if _, err := s.Spool.ShipOnce(tb.Context()); err != nil {
		tb.Fatalf("ship the spool: %v", err)
	}
	s.pub.mu.Lock()
	defer s.pub.mu.Unlock()
	out := make([]audit.Event, 0, len(s.pub.msgs))
	for _, m := range s.pub.msgs {
		var ev audit.Event
		if err := json.Unmarshal(m.Data, &ev); err != nil {
			tb.Fatalf("decode a spooled event: %v", err)
		}
		out = append(out, ev)
	}
	return out
}

// AppendEvents stores one record of each type on the chain of tenant, as the
// audit writer would (hash-chained, without checkpoints), and returns them.
func AppendEvents(tb testing.TB, env *dbtest.Env, tenant ids.TenantID, types ...string) []audit.Event {
	tb.Helper()
	events := make([]audit.Event, 0, len(types))
	for _, typ := range types {
		events = append(events, storetest.Event(tb, tenant, typ))
	}
	storetest.Append(tb, env.DB, store.NewAppender(nil), events...)
	return events
}

// New returns an Auditor on env's database with a local in-memory KMS and a
// spool in a temporary directory, after creating the platform's
// key-encryption key (the chain of platform records needs it). register
// receives the registry to add event types before the Auditor is created.
func New(tb testing.TB, env *dbtest.Env, register func(*audit.Registry) error) *Stack {
	tb.Helper()
	k, err := local.NewMemory()
	if err != nil {
		tb.Fatal(err)
	}
	keys := keystore.New(k, keystore.Config{})
	err = env.DB.InPlatformTx(tb.Context(), func(ctx context.Context, tx pgx.Tx) error {
		_, _, err := keys.CreateTenantKEK(ctx, tx, ids.TenantID{})
		return err //nolint:wrapcheck // audit and keystore errors are *errs.Error
	})
	if err != nil {
		tb.Fatal(err)
	}
	pub := &capture{}
	sp, err := audit.OpenSpool(audit.SpoolConfig{Dir: tb.TempDir()}, pub, nil)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = sp.Close() })
	reg := audit.NewRegistry()
	if register != nil {
		if err := register(reg); err != nil {
			tb.Fatal(err)
		}
	}
	root := make([]byte, 32)
	copy(root, "fingerprint-root-for-tests-only!")
	a, err := audit.New(audit.Deps{
		DB: env.DB, Registry: reg, Keystore: keys, Spool: sp,
		FingerprintRoot: secret.NewBytes(root), Origin: audit.Origin{Service: "portun-test", Region: "eu"},
	})
	if err != nil {
		tb.Fatal(err)
	}
	return &Stack{Auditor: a, Registry: reg, Keys: keys, Spool: sp, pub: pub}
}

// DataKey reads the data key with the given ID in the tenant's scope, as a
// decrypting reader would. A destroyed key (or tenant key-encryption key)
// fails.
func (s *Stack) DataKey(tb testing.TB, env *dbtest.Env, tenant ids.TenantID, id ids.KeyID) (envelope.DEK, error) {
	tb.Helper()
	ctx := scope.WithTenant(tb.Context(), scope.Tenant{TenantID: tenant})
	var dek envelope.DEK
	err := env.DB.InTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		dek, err = s.Keys.DataKey(ctx, tx, tenant, id)
		return err //nolint:wrapcheck // test kit
	})
	return dek, err //nolint:wrapcheck // test kit
}
