//go:build integration

package apitest

import (
	"context"
	"crypto/md5" //nolint:gosec // G501: a fingerprint of test data, not a security function
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/platform/db"
	"github.com/antonyrejith/portun/internal/platform/ids"
)

// Sink is where an operation records its audit event.
type Sink string

// Sinks of audit events.
const (
	// SinkOutbox is the outbox of the transaction that made the change
	// (audit.Change): every transactional change.
	SinkOutbox Sink = "outbox"
	// SinkSpool is the spool for events outside a transaction: reads of the
	// audit trail (audit.searched, audit.viewed, audit.exported).
	SinkSpool Sink = "spool"
	// SinkStore is the audit store itself: the integrity verification
	// records its access directly on the chains before it reads them.
	SinkStore Sink = "store"
)

// Recorded is an audit event and the sink it was found in.
type Recorded struct {
	Sink  Sink
	Event audit.Event
}

// EventsOf returns every audit event the request with the ID produced, from
// the outbox, the spool and the audit store.
func (h *Harness) EventsOf(tb testing.TB, requestID string) []Recorded {
	tb.Helper()
	if requestID == "" {
		tb.Fatal("no request ID to look events up by")
	}
	var out []Recorded
	err := h.Env.DB.ReadPlatform(tb.Context(), func(ctx context.Context, q db.Querier) error {
		for _, query := range []struct {
			sink Sink
			sql  string
		}{
			{SinkOutbox, `SELECT payload::text FROM outbox.messages WHERE stream = 'AUDIT' AND payload->'request'->>'request_id' = $1 ORDER BY created_at, id`},
			{SinkStore, `SELECT event::text FROM audit.events WHERE request_id = $1 ORDER BY recorded_at, tenant_id, sequence`},
		} {
			rows, err := q.Query(ctx, query.sql, requestID)
			if err != nil {
				return fmt.Errorf("query %s: %w", query.sink, err)
			}
			texts, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return fmt.Errorf("read %s: %w", query.sink, err)
			}
			for _, text := range texts {
				var ev audit.Event
				if err := json.Unmarshal([]byte(text), &ev); err != nil {
					return fmt.Errorf("decode a %s event: %w", query.sink, err)
				}
				out = append(out, Recorded{Sink: query.sink, Event: ev})
			}
		}
		return nil
	})
	if err != nil {
		tb.Fatal(err)
	}
	for _, ev := range h.spooled(tb) {
		if ev.Request.RequestID == requestID {
			out = append(out, Recorded{Sink: SinkSpool, Event: ev})
		}
	}
	return out
}

// tableRef is a table of the database.
type tableRef struct{ schema, name string }

func (r tableRef) String() string { return pgx.Identifier{r.schema, r.name}.Sanitize() }

// Digest fingerprints the database: the row count and a hash of the rows of
// every table in the application schemas. With a tenant it covers only that
// tenant's rows (the tables with a tenant_id column, the tenant itself and
// its audit chain), so that it can show that other tenants' data did not
// change while the tenant's own does.
func (h *Harness) Digest(tb testing.TB, tenant *ids.TenantID) string {
	tb.Helper()
	conn, err := pgx.Connect(tb.Context(), h.Env.AdminURL.Reveal())
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(tb.Context())) }()
	rows, err := conn.Query(tb.Context(), `SELECT n.nspname, c.relname,
	       (SELECT a.attname FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
	         AND a.attname IN ('tenant_id', 'chain_id') ORDER BY a.attname LIMIT 1)
	  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	 WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
	 ORDER BY 1, 2`)
	if err != nil {
		tb.Fatal(err)
	}
	type tableCol struct {
		ref    tableRef
		column *string
	}
	var tables []tableCol
	for rows.Next() {
		var s, n string
		var col *string
		if err := rows.Scan(&s, &n, &col); err != nil {
			tb.Fatal(err)
		}
		tables = append(tables, tableCol{tableRef{s, n}, col})
	}
	if err := rows.Err(); err != nil {
		tb.Fatal(err)
	}
	var sb strings.Builder
	for _, tc := range tables {
		query := `SELECT count(*), coalesce(string_agg(x::text, E'\n' ORDER BY x::text), '') FROM ` + tc.ref.String() + ` x`
		var args []any
		if tenant != nil {
			switch {
			case tc.ref.schema == "tenancy" && tc.ref.name == "tenants":
				query += ` WHERE x.id = $1`
			case tc.column != nil:
				query += ` WHERE x.` + pgx.Identifier{*tc.column}.Sanitize() + ` = $1`
			default:
				continue
			}
			args = append(args, uuid.UUID(tenant.UUID()))
		}
		var n int
		var all string
		if err := conn.QueryRow(tb.Context(), query, args...).Scan(&n, &all); err != nil {
			tb.Fatalf("digest of %s: %v", tc.ref, err)
		}
		sum := md5.Sum([]byte(all)) //nolint:gosec // G401: see the import
		fmt.Fprintf(&sb, "%s %d %s\n", tc.ref, n, hex.EncodeToString(sum[:]))
	}
	return sb.String()
}

// DigestDiff returns the lines of two digests that differ, for a failure
// message; empty when they are equal.
func DigestDiff(before, after string) string {
	if before == after {
		return ""
	}
	var diff []string
	b, a := strings.Split(before, "\n"), strings.Split(after, "\n")
	for _, l := range a {
		if !slices.Contains(b, l) {
			diff = append(diff, "+ "+l)
		}
	}
	for _, l := range b {
		if !slices.Contains(a, l) {
			diff = append(diff, "- "+l)
		}
	}
	return strings.Join(diff, "\n")
}
