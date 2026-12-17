//go:build integration

package keystore_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/antonyrejith/portun/internal/platform/db"
	"github.com/antonyrejith/portun/internal/platform/db/dbtest"
	"github.com/antonyrejith/portun/internal/platform/ids"
	"github.com/antonyrejith/portun/internal/platform/keystore"
	"github.com/antonyrejith/portun/internal/platform/kms"
)

// countKMS counts DestroyKey calls and fails them while failing is set.
type countKMS struct {
	kms.KMS
	destroys atomic.Int64
	failing  atomic.Bool
}

func (c *countKMS) DestroyKey(ctx context.Context, ref kms.KeyRef) error {
	if c.failing.Load() {
		return errors.New("kms unavailable")
	}
	c.destroys.Add(1)
	return c.KMS.DestroyKey(ctx, ref)
}

type destroyFixture struct {
	db    *db.DB
	store *keystore.Store
	kms   *countKMS
	tn    ids.TenantID
}

func newDestroyFixture(t *testing.T) destroyFixture {
	t.Helper()
	env := dbtest.New(t)
	ck := &countKMS{KMS: memKMS(t)}
	f := destroyFixture{db: env.DB, store: keystore.New(ck, keystore.Config{}), kms: ck, tn: newTenant(t)}
	err := env.DB.InPlatformTx(t.Context(), func(ctx context.Context, tx pgx.Tx) error {
		_, _, err := f.store.CreateTenantKEK(ctx, tx, f.tn)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f destroyFixture) pending(t *testing.T) int {
	t.Helper()
	var n int
	err := f.db.ReadPlatform(t.Context(), func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT count(*) FROM keys.pending_destroys`).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (f destroyFixture) kekDestroyed(t *testing.T) bool {
	t.Helper()
	var d bool
	err := f.db.ReadPlatform(t.Context(), func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT destroyed_at IS NOT NULL FROM keys.tenant_keks WHERE tenant_id = $1`, f.tn.UUID()).Scan(&d)
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestDestroyRollbackKeepsKMSKey: a transaction that rolls back after
// DestroyTenantKEK leaves the KEK active, no pending row, and the KMS key
// usable.
//
// Covers: TEN-09, SEC-08
func TestDestroyRollbackKeepsKMSKey(t *testing.T) {
	t.Parallel()
	f := newDestroyFixture(t)
	boom := errors.New("later step failed")
	err := f.db.InPlatformTx(t.Context(), func(ctx context.Context, tx pgx.Tx) error {
		if _, _, err := f.store.DestroyTenantKEK(ctx, tx, f.tn); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if f.kekDestroyed(t) || f.pending(t) != 0 || f.kms.destroys.Load() != 0 {
		t.Fatalf("after rollback: destroyed=%v pending=%d kms destroys=%d", f.kekDestroyed(t), f.pending(t), f.kms.destroys.Load())
	}
	k := subjectKey(t, fixture{db: f.db, store: f.store}, f.tn, "usr_a")
	if _, err := k.DEK.Seal([]byte("still usable"), nil); err != nil {
		t.Fatal(err)
	}
}

// TestDestroyAfterCommitOnce: after a committed destroy, DestroyKMSKey
// destroys the KMS key exactly once and clears the pending row; a retry
// finds nothing to do.
//
// Covers: TEN-09, SEC-08
func TestDestroyAfterCommitOnce(t *testing.T) {
	t.Parallel()
	f := newDestroyFixture(t)
	var ref kms.KeyRef
	err := f.db.InPlatformTx(t.Context(), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		ref, _, err = f.store.DestroyTenantKEK(ctx, tx, f.tn)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !f.kekDestroyed(t) || f.pending(t) != 1 || f.kms.destroys.Load() != 0 {
		t.Fatalf("after commit: destroyed=%v pending=%d kms destroys=%d", f.kekDestroyed(t), f.pending(t), f.kms.destroys.Load())
	}
	if err := f.store.DestroyKMSKey(t.Context(), f.db, ref); err != nil {
		t.Fatal(err)
	}
	if err := f.store.RetryPendingDestroys(t.Context(), f.db); err != nil {
		t.Fatal(err)
	}
	if f.pending(t) != 0 || f.kms.destroys.Load() != 1 {
		t.Fatalf("pending=%d kms destroys=%d, want 0 and 1", f.pending(t), f.kms.destroys.Load())
	}
}

// TestPendingDestroyRetry: a KMS failure leaves the pending row; a retry
// clears it.
//
// Covers: TEN-09, SEC-08
func TestPendingDestroyRetry(t *testing.T) {
	t.Parallel()
	f := newDestroyFixture(t)
	var ref kms.KeyRef
	err := f.db.InPlatformTx(t.Context(), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		ref, _, err = f.store.DestroyTenantKEK(ctx, tx, f.tn)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	f.kms.failing.Store(true)
	if err := f.store.DestroyKMSKey(t.Context(), f.db, ref); err == nil {
		t.Fatal("DestroyKMSKey succeeded with the KMS down")
	}
	if err := f.store.RetryPendingDestroys(t.Context(), f.db); err == nil {
		t.Fatal("retry succeeded with the KMS down")
	}
	if f.pending(t) != 1 {
		t.Fatalf("pending = %d, want 1", f.pending(t))
	}
	f.kms.failing.Store(false)
	if err := f.store.RetryPendingDestroys(t.Context(), f.db); err != nil {
		t.Fatal(err)
	}
	if f.pending(t) != 0 || f.kms.destroys.Load() != 1 {
		t.Fatalf("pending=%d kms destroys=%d, want 0 and 1", f.pending(t), f.kms.destroys.Load())
	}
}
