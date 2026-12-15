package store_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/audit/internal/store"
	"github.com/antonyrejith/portun/internal/platform/ids"
)

// BenchmarkAuditHash measures the hash of one audit event as the chain
// computes it: canonicalization (RFC 8785 JCS) of the record and
// SHA-256(prev_hash || canonical).
func BenchmarkAuditHash(b *testing.B) {
	id, err := ids.New[ids.AuditEventKind]()
	if err != nil {
		b.Fatal(err)
	}
	tenant, err := ids.New[ids.TenantKind]()
	if err != nil {
		b.Fatal(err)
	}
	raw, err := json.Marshal(audit.Event{
		ID: id, Time: time.Date(2026, 11, 21, 10, 15, 2, 418e6, time.UTC), TenantID: tenant,
		Category: audit.CategoryConfiguration, Type: "config.draft_saved", Outcome: audit.OutcomeSuccess,
		Actor:   audit.Actor{Type: "platform_operator", ID: "bootstrap-operator"},
		Channel: audit.Channel{Type: "api"},
		Target:  &audit.Target{Type: "config_object", ID: "cfg_1", Name: "flow/login"},
		Change: &audit.ChangeSet{
			BeforeVersion: 41, AfterVersion: 42,
			Diff: []audit.DiffEntry{{Op: "replace", Path: "/title", Before: "Login", After: "Sign in"}},
			Rows: []audit.RowRef{{Table: "config.objects", Key: []string{"a", "b"}}},
		},
		Request: audit.Request{RequestID: "req_1", TraceID: "4bf9", Operation: "updateConfigDraft"},
	})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	var seq uint64
	for b.Loop() {
		seq++
		canonical, err := store.Canonical(raw, seq)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := store.ChainHash(store.GenesisHash, canonical); err != nil {
			b.Fatal(err)
		}
	}
}
