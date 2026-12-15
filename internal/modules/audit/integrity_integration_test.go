//go:build integration

package audit_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/platform/db/dbtest"
	"github.com/antonyrejith/portun/internal/platform/ids"
	"github.com/antonyrejith/portun/internal/platform/scope"
	"github.com/antonyrejith/portun/internal/platform/secret"
)

// TestIntegrityOperations runs the operator verification and export entry
// points; each records the access in the platform trail (and the tenant's)
// before reading.
//
// Covers: GOV-16, GOV-18
func TestIntegrityOperations(t *testing.T) {
	t.Parallel()
	env := dbtest.New(t)
	op := audit.Operator{ID: "ops-alice", Reason: "quarterly review"}
	tn, err := ids.New[ids.TenantKind]()
	if err != nil {
		t.Fatal(err)
	}
	rep, err := audit.VerifyDatabase(t.Context(), env.PlatformURL, "platform", op, audit.VerifyOptions{})
	if err != nil || !rep.OK() || rep.Events != 1 {
		t.Fatalf("VerifyDatabase = %+v, %v", rep, err)
	}
	var buf bytes.Buffer
	if err := audit.ExportDatabase(t.Context(), env.PlatformURL, tn.String(), op, 0, 0, &buf); err != nil {
		t.Fatal(err)
	}
	rep, err = audit.VerifyExport(t.Context(), &buf, audit.VerifyOptions{})
	if err != nil || !rep.OK() || rep.Events != 1 {
		t.Fatalf("tenant export = %+v, %v", rep, err)
	}
	rep, err = audit.VerifyDatabase(t.Context(), env.PlatformURL, "platform", op, audit.VerifyOptions{})
	if err != nil || !rep.OK() || rep.Events != 3 {
		t.Fatalf("platform trail = %+v, %v", rep, err)
	}
	if pem, err := audit.SigningKeysPEM(t.Context(), env.PlatformURL); err != nil || len(pem) != 0 {
		t.Errorf("SigningKeysPEM = %q, %v", pem, err)
	}
	bad := []struct {
		name string
		err  func() error
	}{
		{"no operator", func() error {
			_, err := audit.VerifyDatabase(t.Context(), env.PlatformURL, "platform", audit.Operator{}, audit.VerifyOptions{})
			return err
		}},
		{"bad chain", func() error {
			_, err := audit.VerifyDatabase(t.Context(), env.PlatformURL, "nope", op, audit.VerifyOptions{})
			return err
		}},
		{"bad URL", func() error {
			_, err := audit.VerifyDatabase(t.Context(), secret.NewString("::"), "platform", op, audit.VerifyOptions{})
			return err
		}},
		{"application role cannot append", func() error {
			_, err := audit.VerifyDatabase(t.Context(), env.AppURL, "platform", op, audit.VerifyOptions{})
			return err
		}},
		{"keys with bad URL", func() error {
			_, err := audit.SigningKeysPEM(t.Context(), secret.NewString("::"))
			return err
		}},
		{"bad export", func() error {
			_, err := audit.VerifyExport(t.Context(), strings.NewReader("{"), audit.VerifyOptions{})
			return err
		}},
		{"bad trusted keys", func() error {
			_, err := audit.ParseTrustedKeys([]byte("x"))
			return err
		}},
		{"bad TSA roots", func() error {
			_, err := audit.ParseTSARoots([]byte("x"))
			return err
		}},
	}
	for _, b := range bad {
		if b.err() == nil {
			t.Errorf("%s: succeeded", b.name)
		}
	}
}

// TestIntegrityRecordsChannel: the access record of an integrity operation
// says "cli" without a request scope (portunctl) and the request's own
// channel, request ID and operation with one (the Management API).
//
// Covers: GOV-16, GOV-18
func TestIntegrityRecordsChannel(t *testing.T) {
	t.Parallel()
	env := dbtest.New(t)
	op := audit.Operator{ID: "ops-alice"}
	if _, err := audit.VerifyDatabase(t.Context(), env.PlatformURL, "platform", op, audit.VerifyOptions{}); err != nil {
		t.Fatal(err)
	}
	ctx := scope.WithRequest(t.Context(), scope.Request{RequestID: "req_abc", Channel: "api", Operation: "verifyAuditChain", IP: "203.0.113.9", ChangeReason: "quarterly", ChangeTicket: "CHG-5"})
	if _, err := audit.VerifyDatabase(ctx, env.PlatformURL, "platform", op, audit.VerifyOptions{}); err != nil {
		t.Fatal(err)
	}
	ctx = scope.WithRequest(t.Context(), scope.Request{RequestID: "req_def", Operation: "x"})
	if _, err := audit.VerifyDatabase(ctx, env.PlatformURL, "platform", op, audit.VerifyOptions{}); err != nil {
		t.Fatal(err)
	}
	var got [][3]string
	err := env.DB.InPlatformTx(t.Context(), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT channel, request_id, event::text FROM audit.events WHERE event_type = 'audit.verified' ORDER BY sequence`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r [3]string
			if err := rows.Scan(&r[0], &r[1], &r[2]); err != nil {
				return err
			}
			got = append(got, r)
		}
		return rows.Err()
	})
	if err != nil || len(got) != 3 {
		t.Fatalf("records = %v, %v", got, err)
	}
	if got[0][0] != "cli" || !strings.Contains(got[0][2], `"operation": "portunctl audit.verified"`) {
		t.Errorf("without a request scope: %v", got[0])
	}
	if got[1][0] != "api" || got[1][1] != "req_abc" || !strings.Contains(got[1][2], `"operation": "verifyAuditChain"`) || strings.Contains(got[1][2], "203.0.113.9") {
		t.Errorf("with a request scope: %v", got[1])
	}
	if !strings.Contains(got[1][2], `"text": "quarterly"`) || !strings.Contains(got[1][2], `"ticket": "CHG-5"`) {
		t.Errorf("reason and ticket from the request scope: %v", got[1])
	}
	if strings.Contains(got[0][2], `"ticket"`) {
		t.Errorf("a ticket without one: %v", got[0])
	}
	if got[2][0] != "api" {
		t.Errorf("a scope without a channel: %v", got[2])
	}
}
