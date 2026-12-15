//go:build integration

package apitest

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/antonyrejith/portun/internal/api/apimw"
	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/ids"
	"github.com/antonyrejith/portun/internal/platform/scope"
)

func TestMain(m *testing.M) { os.Exit(Main(m)) }

// matrix returns the operations to run, each with its fixture. It fails the
// test for an operation without a fixture and for a fixture of no operation:
// a new operation cannot be added to a specification without saying how to
// call it, and the matrices then cover it.
func matrix(t *testing.T) ([]Operation, map[string]Fixture) {
	t.Helper()
	ops, err := Operations()
	if err != nil {
		t.Fatal(err)
	}
	fixtures := Fixtures()
	known := map[string]bool{}
	for _, op := range ops {
		known[op.OperationID] = true
		fx, ok := fixtures[op.OperationID]
		switch {
		case !ok:
			t.Errorf("%s has no fixture: add one to apitest.Fixtures", Describe(op))
		case fx.Build == nil || fx.Status == 0:
			t.Errorf("the fixture of %s has no Build or Status", op.OperationID)
		case op.API == Management && len(PathParams(op.PathTemplate)) == 0 && fx.Scoped == nil:
			t.Errorf("%s has no path parameter naming a tenant resource: its fixture needs a Scoped check", Describe(op))
		}
	}
	for id := range fixtures {
		if !known[id] {
			t.Errorf("fixture %q belongs to no operation of the specifications", id)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	perAPI := map[string]int{}
	for _, op := range ops {
		perAPI[op.API]++
	}
	t.Logf("matrix: %d operations (%d platform, %d management)", len(ops), perAPI[Platform], perAPI[Management])
	return ops, fixtures
}

// build creates the state of the fixture and returns its request, after
// checking that it is a request for the operation.
func build(t *testing.T, c *Case, op Operation, fx Fixture) Request {
	t.Helper()
	r := fx.Build(c)
	if r.Method != op.Method || !MatchPath(op.PathTemplate, r.Path) {
		t.Fatalf("the fixture's request %s %s is not %s", r.Method, r.Path, Describe(op))
	}
	if (op.API == Management) != (r.Host != "") {
		t.Fatalf("the fixture's host %q does not fit the %s API", r.Host, op.API)
	}
	return r
}

// TestFixturesCoverTheSpecifications fails for an operation without a
// fixture (and for a fixture without an operation).
//
// Covers: SEC-09, TEN-03, GOV-11
func TestFixturesCoverTheSpecifications(t *testing.T) {
	t.Parallel()
	ops, fixtures := matrix(t)
	if len(ops) != len(fixtures) || len(ops) == 0 {
		t.Fatalf("%d operations, %d fixtures", len(ops), len(fixtures))
	}
}

// TestPermissionMatrix calls every operation of both APIs as an actor that
// holds every permission except the operation's x-required-permission: the
// answer is 403 permission_denied, and nothing happened: no audit event, no
// row changed. Without credentials the answer is 401 for every operation.
// Finally the same request with every permission succeeds, which shows that
// the permission was the only thing missing.
//
// Covers: SEC-09
func TestPermissionMatrix(t *testing.T) { //nolint:tparallel // the subtests compare whole-database digests, so they run one after another
	t.Parallel()
	h := NewHarness(t)
	ops, fixtures := matrix(t)
	for _, op := range ops { //nolint:paralleltest // see the function
		fx := fixtures[op.OperationID]
		t.Run(op.OperationID, func(t *testing.T) {
			c := h.NewCase(t)
			r := build(t, c, op, fx)
			before, spooledBefore := h.Digest(t, nil), len(h.spooled(t))
			unchanged := func(what string, res Result) {
				t.Helper()
				if d := DigestDiff(before, h.Digest(t, nil)); d != "" {
					t.Errorf("%s changed the database:\n%s", what, d)
				}
				if n := len(h.spooled(t)); n != spooledBefore {
					t.Errorf("%s spooled %d audit events", what, n-spooledBefore)
				}
				if id := res.RequestID(); id != "" {
					if evs := h.EventsOf(t, id); len(evs) != 0 {
						t.Errorf("%s recorded audit events: %+v", what, evs)
					}
				}
			}

			res := h.Do(t, r, Deny(op.Permission))
			if !res.IsProblem(403, errs.CodePermissionDenied) || res.RequestID() == "" || res.Problem.RequestID != res.RequestID() {
				t.Fatalf("without %s: status %d, body %s", op.Permission, res.Code, res.Body)
			}
			unchanged("the denied request", res)

			for name, opt := range map[string]Option{"no credentials": Anonymous(), "a wrong token": Token("not-the-operator-token")} {
				res := h.Do(t, r, opt)
				if !res.IsProblem(401, errs.CodeUnauthenticated) || res.Header.Get("WWW-Authenticate") != "Bearer" {
					t.Errorf("%s: status %d, headers %v, body %s", name, res.Code, res.Header, res.Body)
				}
				unchanged(name, res)
			}

			if res := h.Do(t, r); res.Code != fx.Status {
				t.Errorf("with every permission: status %d, want %d: %s", res.Code, fx.Status, res.Body)
			}
		})
	}
}

// idPattern matches the TypeIDs of the resources a tenant owns.
var idPattern = regexp.MustCompile(`\b(env|cfg|aud)_[0-9a-z]{26}\b`)

// freshID returns an unused ID with the prefix of an existing one.
func freshID(tb testing.TB, prefix string) string {
	tb.Helper()
	var s string
	var err error
	switch prefix {
	case "env":
		var id ids.EnvironmentID
		id, err = ids.New[ids.EnvironmentKind]()
		s = id.String()
	case "cfg":
		var id ids.ConfigObjectID
		id, err = ids.New[ids.ConfigObjectKind]()
		s = id.String()
	case "aud":
		var id ids.AuditEventID
		id, err = ids.New[ids.AuditEventKind]()
		s = id.String()
	default:
		tb.Fatalf("unknown ID prefix %q", prefix)
	}
	if err != nil {
		tb.Fatal(err)
	}
	return s
}

// unknownResource returns r with every resource ID replaced by one that
// exists nowhere.
func unknownResource(tb testing.TB, r Request) Request {
	tb.Helper()
	fresh := map[string]string{}
	swap := func(s string) string {
		return idPattern.ReplaceAllStringFunc(s, func(id string) string {
			if _, ok := fresh[id]; !ok {
				fresh[id] = freshID(tb, id[:3])
			}
			return fresh[id]
		})
	}
	r.Path, r.Body = swap(r.Path), swap(r.Body)
	return r
}

// shape reduces a problem response to what must not depend on which
// resource was asked for: the body without the per-request members and with
// resource IDs masked, and the headers that describe the content.
func shape(tb testing.TB, res Result) string {
	tb.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(res.Body), &m); err != nil {
		tb.Fatalf("problem body: %v: %s", err, res.Body)
	}
	for _, k := range []string{"request_id", "instance", "trace_id"} {
		delete(m, k)
	}
	b, err := json.Marshal(m)
	if err != nil {
		tb.Fatal(err)
	}
	return res.Header.Get("Content-Type") + "|" + res.Header.Get("ETag") + "|" + res.Header.Get("Location") + "|" +
		idPattern.ReplaceAllString(string(b), "<id>")
}

// TestIsolationMatrix calls every Management operation through tenant B's
// host. Operations on a resource that tenant A owns (an environment, an
// object, an audit record) answer 404 not_found, in exactly the form of the
// answer for a resource that does not exist, and A's data does not change;
// the same request still works through A's own host. Operations without such
// an ID work on B's own data only: nothing of A appears and A's data does not
// change.
//
// Covers: TEN-03
func TestIsolationMatrix(t *testing.T) { //nolint:tparallel // the subtests share tenant B and compare digests, so they run one after another
	t.Parallel()
	h := NewHarness(t)
	ops, fixtures := matrix(t)
	b := h.NewCase(t)
	b.Seed()
	bHost := b.Site().Host
	for _, op := range ops { //nolint:paralleltest // see the function
		if op.API != Management {
			continue
		}
		fx := fixtures[op.OperationID]
		t.Run(op.OperationID, func(t *testing.T) {
			a := h.NewCase(t)
			a.Seed()
			tenantA := a.Site().Tenant.ID
			noLeak := func(res Result, asked Request) {
				t.Helper()
				for _, m := range a.Markers() {
					// What the caller put into the request may be echoed (the
					// problem's instance is the request path).
					if strings.Contains(asked.Path, m) || strings.Contains(asked.Body, m) {
						continue
					}
					if strings.Contains(res.Body, m) || strings.Contains(res.Header.Get("Location"), m) {
						t.Errorf("the response reveals %q of tenant A: %s", m, res.Body)
					}
				}
			}

			if len(PathParams(op.PathTemplate)) == 0 {
				// No ID of A's to ask for: the call is B's own.
				own := h.NewCase(t)
				own.Seed()
				r := build(t, own, op, fx)
				before := h.Digest(t, &tenantA)
				res := h.Do(t, r)
				if res.Code != fx.Status {
					t.Fatalf("through the tenant's own host: status %d, want %d: %s", res.Code, fx.Status, res.Body)
				}
				noLeak(res, r)
				fx.Scoped(t, own, a, res)
				if d := DigestDiff(before, h.Digest(t, &tenantA)); d != "" {
					t.Errorf("tenant A's data changed:\n%s", d)
				}
				return
			}

			r := build(t, a, op, fx) // valid for A, with A's IDs
			before := h.Digest(t, &tenantA)
			res := h.Do(t, r, OnHost(bHost))
			if !res.IsProblem(404, errs.CodeNotFound) {
				t.Fatalf("through tenant B's host: status %d, body %s", res.Code, res.Body)
			}
			noLeak(res, r)
			unknown := h.Do(t, unknownResource(t, r), OnHost(bHost))
			if !unknown.IsProblem(404, errs.CodeNotFound) {
				t.Fatalf("for a resource that does not exist: status %d, body %s", unknown.Code, unknown.Body)
			}
			if got, want := shape(t, res), shape(t, unknown); got != want {
				t.Errorf("A's resource is told apart from an unknown one:\n a: %s\n unknown: %s", got, want)
			}
			if d := DigestDiff(before, h.Digest(t, &tenantA)); d != "" {
				t.Errorf("tenant A's data changed:\n%s", d)
			}
			// The request was valid: A's own host serves it.
			if own := h.Do(t, r); own.Code != fx.Status {
				t.Errorf("through tenant A's own host: status %d, want %d: %s", own.Code, fx.Status, own.Body)
			}
		})
	}
}

// TestAuditCoverageMatrix performs a valid call of every operation and
// checks the audit record: an operation that declares an x-audit-event
// records exactly that event type (in the outbox of its transaction, or for
// audit-access events in the spool or the audit store), written by the
// platform operator through the API, naming the operation, the request ID of
// the response, the Change-Reason and Change-Ticket that were sent, and the
// target; an operation that declares none records nothing. When the test
// ends the change-capture reconciler fails it for any row written without an
// audit record declaring it (tenancytest.Fixture).
//
// Covers: GOV-11, GOV-01, GOV-16
func TestAuditCoverageMatrix(t *testing.T) {
	t.Parallel()
	h := NewHarness(t)
	ops, fixtures := matrix(t)
	for _, op := range ops {
		fx := fixtures[op.OperationID]
		t.Run(op.OperationID, func(t *testing.T) {
			t.Parallel()
			c := h.NewCase(t)
			r := build(t, c, op, fx)
			res := h.Do(t, r)
			if res.Code != fx.Status {
				t.Fatalf("status %d, want %d: %s", res.Code, fx.Status, res.Body)
			}
			if fx.Settle != nil {
				fx.Settle(c, res)
			}
			requestID := res.RequestID()
			if requestID == "" {
				t.Fatal("no X-Request-Id")
			}
			recorded := h.EventsOf(t, requestID)
			if op.AuditEvent == apimw.AuditEventNone {
				if len(recorded) != 0 {
					t.Fatalf("declares no audit event but recorded %+v", recorded)
				}
				return
			}
			assertAudit(t, op, fx, c, res, recorded)
		})
	}
}

func assertAudit(t *testing.T, op Operation, fx Fixture, c *Case, res Result, recorded []Recorded) {
	t.Helper()
	sink, records := fx.Sink, fx.Records
	if sink == "" {
		sink = SinkOutbox
	}
	if records == 0 {
		records = 1
	}
	var declared []Recorded
	for _, rec := range recorded {
		switch {
		case rec.Event.Type == op.AuditEvent:
			declared = append(declared, rec)
		case !slices.Contains(fx.Companions, rec.Event.Type):
			t.Errorf("recorded %s, which is neither the declared %s nor a companion event", rec.Event.Type, op.AuditEvent)
		}
	}
	if len(declared) != records {
		t.Fatalf("recorded %d %s events, want %d: %+v", len(declared), op.AuditEvent, records, recorded)
	}
	var tenants []ids.TenantID
	var defects []string
	for _, rec := range declared {
		ev := rec.Event
		if rec.Sink != sink {
			t.Errorf("%s was recorded in the %s, want the %s", ev.Type, rec.Sink, sink)
		}
		if ev.Actor.Type != string(scope.ActorPlatformOperator) || ev.Actor.ID != apimw.OperatorActorID {
			t.Errorf("%s actor = %+v", ev.Type, ev.Actor)
		}
		if ev.Channel.Type != "api" {
			t.Errorf("%s channel = %q, want api", ev.Type, ev.Channel.Type)
		}
		if ev.Outcome != audit.OutcomeSuccess {
			t.Errorf("%s outcome = %q", ev.Type, ev.Outcome)
		}
		if ev.Request.Operation != op.OperationID && rec.Sink != SinkStore {
			t.Errorf("%s names operation %q, want %q", ev.Type, ev.Request.Operation, op.OperationID)
		}
		if ev.Request.RequestID != res.RequestID() {
			t.Errorf("%s request_id = %q, want the response's %q", ev.Type, ev.Request.RequestID, res.RequestID())
		}
		switch {
		case ev.Reason == nil || ev.Reason.Text != ReasonText:
			t.Errorf("%s reason = %+v, want %q", ev.Type, ev.Reason, ReasonText)
		case ev.Reason.Ticket != TicketText:
			if why, known := fx.Defects["ticket"]; known {
				defects = append(defects, why)
			} else {
				t.Errorf("%s ticket = %q, want %q", ev.Type, ev.Reason.Ticket, TicketText)
			}
		case fx.Defects["ticket"] != "":
			t.Errorf("%s records the ticket: the known defect is fixed, remove it from the fixture", ev.Type)
		}
		if fx.Target != nil {
			want := fx.Target(c, res)
			switch {
			case ev.Target == nil:
				t.Errorf("%s has no target, want %+v", ev.Type, want)
			case ev.Target.Type != want.Type || (want.ID != "" && ev.Target.ID != want.ID):
				t.Errorf("%s target = %+v, want %+v", ev.Type, ev.Target, want)
			}
		}
		if fx.Details != nil {
			for k, want := range fx.Details(c, res) {
				if got := ev.Details[k]; got != want {
					t.Errorf("%s detail %s = %v, want %v", ev.Type, k, got, want)
				}
			}
		}
		if op.API == Management {
			tenants = append(tenants, ev.TenantID)
		}
	}
	if op.API == Management {
		own := c.Site().Tenant.ID
		for _, tn := range tenants {
			// The access to a chain is recorded on the platform chain too.
			if tn != own && (sink != SinkStore || !tn.IsZero()) {
				t.Errorf("%s was recorded for tenant %s, want %s", op.AuditEvent, tn, own)
			}
		}
	}
	if len(defects) > 0 && !t.Failed() {
		t.Skip("defect: " + defects[0])
	}
}
