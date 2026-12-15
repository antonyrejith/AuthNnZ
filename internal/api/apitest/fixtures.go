//go:build integration

package apitest

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/config"
	"github.com/antonyrejith/portun/internal/modules/config/configtest"
	"github.com/antonyrejith/portun/internal/modules/tenancy"
	"github.com/antonyrejith/portun/internal/modules/tenancy/tenancytest"
	"github.com/antonyrejith/portun/internal/platform/ids"
)

// Fixture describes how to exercise one operation: how to build a valid
// request for the current state and what a successful call must leave
// behind. Each operation of the specifications needs exactly one.
type Fixture struct {
	// Build creates in c whatever the request needs and returns a request
	// that succeeds with Status.
	Build func(c *Case) Request
	// Status is the status of the successful response.
	Status int
	// Sink is where the declared audit event is recorded (default SinkOutbox;
	// ignored for operations that declare x-audit-event: none).
	Sink Sink
	// Records is how many records of the declared event type one request
	// writes (default 1).
	Records int
	// Companions are the other event types the same request may write (for
	// example the environments a tenant is created with).
	Companions []string
	// Target is the target the declared event must have; nil when the event
	// has none. Only Type and, when not empty, ID are compared.
	Target func(c *Case, res Result) *audit.Target
	// Details lists details the declared event must carry, by key.
	Details func(c *Case, res Result) map[string]any
	// Defects names checks of this operation that fail because of a known
	// defect, with its description. The check is not enforced, the test is
	// reported as skipped once everything else passed, and it fails when the
	// defect is fixed (so that the entry is removed). Keys: "ticket".
	Defects map[string]string
	// Settle waits for background work the request started.
	Settle func(c *Case, res Result)
	// Scoped checks the response of a Management operation without a path
	// parameter that names a tenant resource, called through another
	// tenant's host (own is the tenant that sent it, other is the one whose
	// data must not appear).
	Scoped func(t testing.TB, own, other *Case, res Result)
}

// Fixtures returns the fixtures by operationId.
func Fixtures() map[string]Fixture {
	all := map[string]Fixture{}
	for _, m := range []map[string]Fixture{platformFixtures(), managementFixtures()} {
		for id, f := range m {
			all[id] = f
		}
	}
	return all
}

// req builds a request that carries the reason and ticket of the matrices.
func req(method, path, body string, headers ...string) Request {
	r := Request{Method: method, Path: path, Body: body, Header: map[string]string{
		"Change-Reason": ReasonText, "Change-Ticket": TicketText,
	}}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header[headers[i]] = headers[i+1]
	}
	return r
}

const mergePatch = "application/merge-patch+json"

// field decodes one top-level string field of a JSON response.
func field(tb testing.TB, res Result, name string) string {
	tb.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(res.Body), &m); err != nil {
		tb.Fatalf("decode %s: %v", res.Body, err)
	}
	var s string
	if err := json.Unmarshal(m[name], &s); err != nil {
		tb.Fatalf("field %q of %s: %v", name, res.Body, err)
	}
	return s
}

func tenantTarget(c *Case, _ Result) *audit.Target {
	return &audit.Target{Type: "tenant", ID: c.Site().Tenant.ID.String()}
}

func platformFixtures() map[string]Fixture {
	tenantPath := func(c *Case) string { return "/platform/v1/tenants/" + c.Site().Tenant.ID.String() }
	return map[string]Fixture{
		"createPartner": {
			Build: func(c *Case) Request {
				return req("POST", "/platform/v1/partners", `{"name":"Partner `+tenancytest.Slug(c.T)+`"}`)
			},
			Status: 201,
			Target: func(c *Case, res Result) *audit.Target {
				return &audit.Target{Type: "partner", ID: field(c.T, res, "id")}
			},
		},
		"createTenant": {
			Build: func(c *Case) Request {
				slug := tenancytest.Slug(c.T)
				return req("POST", "/platform/v1/tenants", `{"slug":"`+slug+`","name":"Tenant `+slug+`","region":"eu","plan":"standard"}`)
			},
			Status:     201,
			Companions: []string{tenancy.TypeEnvironmentCreated, tenancy.TypeTenantHostAdded},
			Target: func(c *Case, res Result) *audit.Target {
				return &audit.Target{Type: "tenant", ID: field(c.T, res, "id")}
			},
		},
		"listTenants": {
			Build:  func(*Case) Request { return req("GET", "/platform/v1/tenants?page_size=5", "") },
			Status: 200,
		},
		"getTenant": {
			Build:  func(c *Case) Request { return req("GET", tenantPath(c), "") },
			Status: 200,
		},
		"updateTenant": {
			Build: func(c *Case) Request {
				return req("PATCH", tenantPath(c), `{"name":"Renamed"}`, "If-Match", `"1"`, "Content-Type", mergePatch)
			},
			Status: 200, Target: tenantTarget,
		},
		"suspendTenant": {
			Build:  func(c *Case) Request { return req("POST", tenantPath(c)+":suspend", "", "If-Match", `"1"`) },
			Status: 200, Target: tenantTarget,
		},
		"resumeTenant": {
			Build: func(c *Case) Request {
				tn := c.Site().Tenant
				if _, err := c.H.Module.SuspendTenant(c.T.Context(), tn.ID, tn.Version, "setup"); err != nil {
					c.T.Fatal(err)
				}
				return req("POST", tenantPath(c)+":resume", "", "If-Match", `"2"`)
			},
			Status: 200, Target: tenantTarget,
		},
		"deleteTenant": {
			Build:  func(c *Case) Request { return req("POST", tenantPath(c)+":delete", "", "If-Match", `"1"`) },
			Status: 200, Target: tenantTarget,
			// Deleting the tenant removes its hosts.
			Companions: []string{tenancy.TypeTenantHostRemoved},
		},
		"exportTenant": {
			Build:  func(c *Case) Request { return req("POST", tenantPath(c)+":export", "") },
			Status: 202, Target: tenantTarget,
			// The export runs in the background and records its completion.
			Companions: []string{tenancy.TypeTenantExportComplete},
			Settle: func(c *Case, res Result) {
				id, err := ids.Parse[ids.OperationKind](field(c.T, res, "id"))
				if err != nil {
					c.T.Fatal(err)
				}
				c.settle(id)
			},
		},
		"listEnvironments": {
			Build:  func(c *Case) Request { return req("GET", tenantPath(c)+"/environments", "") },
			Status: 200,
		},
		"addHost": {
			Build: func(c *Case) Request {
				return req("POST", tenantPath(c)+"/hosts", `{"environment_id":"`+c.Site().Prod()+`","host":"h-`+tenancytest.Slug(c.T)+`.example.com"}`)
			},
			Status: 201,
			Target: func(c *Case, res Result) *audit.Target {
				return &audit.Target{Type: "tenant_host", ID: field(c.T, res, "host")}
			},
		},
		"removeHost": {
			Build: func(c *Case) Request {
				s := c.Site()
				host := "h-" + tenancytest.Slug(c.T) + ".example.com"
				env, err := ids.Parse[ids.EnvironmentKind](s.Prod())
				if err != nil {
					c.T.Fatal(err)
				}
				if err := c.H.Module.AddHost(c.T.Context(), s.Tenant.ID, env, host); err != nil {
					c.T.Fatal(err)
				}
				return req("DELETE", "/platform/v1/hosts/"+host, "")
			},
			Status: 204,
			Target: func(*Case, Result) *audit.Target { return &audit.Target{Type: "tenant_host"} },
		},
		"setPlatformSetting": {
			Build: func(*Case) Request {
				return req("PUT", "/platform/v1/settings/"+configtest.AuditRetentionDays, `{"value":400,"policy":"locked"}`)
			},
			Status: 200,
			Target: func(*Case, Result) *audit.Target {
				return &audit.Target{Type: "config_setting", ID: configtest.AuditRetentionDays}
			},
		},
		"getOperation": {
			Build: func(c *Case) Request {
				op := c.Operation()
				return req("GET", "/platform/v1/operations/"+op.ID.String(), "")
			},
			Status: 200,
		},
	}
}

func managementFixtures() map[string]Fixture {
	all := map[string]Fixture{}
	for _, m := range []map[string]Fixture{configFixtures(), settingsFixtures(), auditFixtures()} {
		for id, f := range m {
			all[id] = f
		}
	}
	return all
}

func configFixtures() map[string]Fixture {
	return map[string]Fixture{
		"createConfigDraft": {
			Build: func(c *Case) Request {
				r := draftRequest(c.Site().Prod(), "new-"+tenancytest.Slug(c.T), FlowSpec("new", "risk > 1"))
				return r.withDefaults(c)
			},
			Status: 201,
			Target: func(c *Case, res Result) *audit.Target {
				var o struct{ Object struct{ ID string } }
				if err := json.Unmarshal([]byte(res.Body), &o); err != nil {
					c.T.Fatal(err)
				}
				return &audit.Target{Type: "config_object", ID: o.Object.ID}
			},
		},
		"getConfigObject": {
			Build:  func(c *Case) Request { return objectRequest(c, "GET", "", "") },
			Status: 200,
		},
		"updateConfigDraft": {
			Build: func(c *Case) Request {
				// The object's version is its ETag; it changed if the Case published.
				c.EnsureDraft()
				etag := c.admin(objectRequest(c, "GET", "", ""), 200).Header.Get("ETag")
				return objectRequest(c, "PUT", "/draft", `{"spec":`+FlowSpec("changed", "risk > 3")+`,"note":"edit"}`, "If-Match", etag)
			},
			Status: 200, Target: objectTarget,
		},
		"validateConfigObject": {
			Build:  func(c *Case) Request { return objectRequest(c, "POST", ":validate?version=1", "") },
			Status: 200,
		},
		"listConfigVersions": {
			Build:  func(c *Case) Request { return objectRequest(c, "GET", "/versions", "") },
			Status: 200,
		},
		"diffConfigVersions": {
			Build: func(c *Case) Request {
				if c.Versions() < 2 {
					c.AddDraft()
				}
				return objectRequest(c, "GET", "/diff?from=1&to=2", "")
			},
			Status: 200,
		},
		"publishConfig": {
			Build: func(c *Case) Request {
				c.EnsureDraft()
				o := c.Object()
				return req("POST", "/v1/environments/"+o.Env+"/config:publish", `{"object_ids":["`+o.ID+`"],"note":"release"}`).withDefaults(c)
			},
			Status:     200,
			Companions: []string{config.EventVersionPublished},
			Target: func(c *Case, res Result) *audit.Target {
				var p struct {
					EnvironmentID string `json:"environment_id"`
					BundleVersion int64  `json:"bundle_version"`
				}
				if err := json.Unmarshal([]byte(res.Body), &p); err != nil {
					c.T.Fatal(err)
				}
				return &audit.Target{Type: "config_bundle", ID: p.EnvironmentID + "/" + strconv.FormatInt(p.BundleVersion, 10)}
			},
		},
		"rollbackConfigObject": {
			Build: func(c *Case) Request {
				c.Publish() // two published versions to go back between
				c.Publish()
				return objectRequest(c, "POST", ":rollback", `{"to_version":1,"note":"back"}`)
			},
			Status:     200,
			Companions: []string{config.EventBundlePublished, config.EventVersionPublished},
			Target:     objectTarget,
		},
	}
}

func settingsFixtures() map[string]Fixture {
	return map[string]Fixture{
		"getEffectiveSettings": {
			Build: func(c *Case) Request {
				return req("GET", "/v1/environments/"+c.Site().Prod()+"/settings?keys="+configtest.ProductName, "").withDefaults(c)
			},
			Status: 200,
		},
		"updateEnvironmentSettings": {
			Build: func(c *Case) Request {
				return req("PATCH", "/v1/environments/"+c.Site().Prod()+"/settings",
					`{"`+configtest.ProductName+`":{"mode":"own","value":"Env Corp"}}`, "Content-Type", mergePatch).withDefaults(c)
			},
			Status: 200,
			Target: func(*Case, Result) *audit.Target {
				return &audit.Target{Type: "config_setting", ID: configtest.ProductName}
			},
		},
		"resetSettings": {
			Build: func(c *Case) Request {
				c.admin(req("PATCH", "/v1/environments/"+c.Site().Prod()+"/settings",
					`{"`+configtest.ProductName+`":{"mode":"own","value":"Env Corp"}}`, "Content-Type", mergePatch), 200)
				return req("POST", "/v1/environments/"+c.Site().Prod()+"/settings:reset", `{"scope":["*"],"dry_run":false}`).withDefaults(c)
			},
			Status: 200,
			Target: func(*Case, Result) *audit.Target { return &audit.Target{Type: "config_settings"} },
		},
		"getTenantSettings": {
			Build: func(c *Case) Request {
				return req("GET", "/v1/settings?keys="+configtest.ProductName, "").withDefaults(c)
			},
			Status: 200,
			Scoped: func(tb testing.TB, own, _ *Case, res Result) {
				tb.Helper()
				want, _ := json.Marshal(own.SettingValue())
				got := Decode[struct {
					Items []struct{ Value json.RawMessage }
				}](tb, res)
				if len(got.Items) != 1 || string(got.Items[0].Value) != string(want) {
					tb.Errorf("settings seen through the tenant's own host = %s, want the value %s", res.Body, want)
				}
			},
		},
		"updateTenantSettings": {
			Build: func(c *Case) Request {
				return req("PATCH", "/v1/settings", `{"`+configtest.ProductName+`":{"mode":"own","value":"Changed Corp"}}`, "Content-Type", mergePatch).withDefaults(c)
			},
			Status: 200,
			Target: func(*Case, Result) *audit.Target {
				return &audit.Target{Type: "config_setting", ID: configtest.ProductName}
			},
			Scoped: func(tb testing.TB, _, _ *Case, res Result) {
				tb.Helper()
				got := Decode[struct {
					Items []struct{ Value json.RawMessage }
				}](tb, res)
				if len(got.Items) != 1 || string(got.Items[0].Value) != `"Changed Corp"` {
					tb.Errorf("the update through the tenant's own host answered %s", res.Body)
				}
			},
		},
	}
}

func auditFixtures() map[string]Fixture {
	return map[string]Fixture{
		"searchAuditEvents": {
			Build: func(c *Case) Request {
				c.AuditEvents()
				return req("GET", "/v1/audit/events?page_size=50", "").withDefaults(c)
			},
			Status: 200, Sink: SinkSpool, Companions: []string{audit.TypeDataKeyCreated},
			Scoped: func(tb testing.TB, own, _ *Case, res Result) {
				tb.Helper()
				got := Decode[struct {
					Items []struct{ Event map[string]any }
				}](tb, res)
				mine := map[string]bool{}
				for _, ev := range own.AuditEvents() {
					mine[ev.ID.String()] = true
				}
				seen := 0
				for _, it := range got.Items {
					if it.Event["tenant_id"] != own.Site().Tenant.ID.String() {
						tb.Errorf("the search returned a record of another tenant: %v", it.Event)
					}
					if id, _ := it.Event["id"].(string); mine[id] {
						seen++
					}
				}
				if seen != len(mine) {
					tb.Errorf("the search returned %d of the tenant's %d seeded records: %s", seen, len(mine), res.Body)
				}
			},
		},
		"getAuditEvent": {
			Build: func(c *Case) Request {
				return req("GET", "/v1/audit/events/"+c.AuditEvents()[1].ID.String(), "").withDefaults(c)
			},
			Status: 200, Sink: SinkSpool, Companions: []string{audit.TypeDataKeyCreated},
			Details: func(c *Case, _ Result) map[string]any {
				return map[string]any{"event_id": c.AuditEvents()[1].ID.String()}
			},
		},
		"exportAuditEvents": {
			Build: func(c *Case) Request {
				c.AuditEvents()
				return req("POST", "/v1/audit:export", `{}`).withDefaults(c)
			},
			Status: 200, Sink: SinkSpool, Companions: []string{audit.TypeDataKeyCreated},
			Scoped: func(tb testing.TB, own, _ *Case, res Result) {
				tb.Helper()
				rep, err := audit.VerifyExport(tb.Context(), strings.NewReader(res.Body), audit.VerifyOptions{})
				if err != nil || !rep.OK() || rep.Chain != own.Site().Tenant.ID.String() || rep.Events != uint64(len(own.AuditEvents())) {
					tb.Errorf("the export through the tenant's own host = %+v, %v", rep, err)
				}
			},
		},
		"verifyAuditChain": {
			Build: func(c *Case) Request {
				c.AuditEvents()
				return req("POST", "/v1/audit:verify", `{}`).withDefaults(c)
			},
			Status: 200, Sink: SinkStore,
			// The access is recorded on the platform chain and on the tenant's.
			Records: 2,
			Defects: map[string]string{"ticket": "audit.verified records the Change-Reason but drops the Change-Ticket: integrityOperatorEvent (internal/modules/audit/integrity.go) builds the Reason from Operator.Reason only, and management.VerifyAuditChain passes only apimw.ChangeReason (plan 10 section 4 and ADR-0009: Change-Reason and Change-Ticket are recorded in the audit event)"},
			Target:  func(*Case, Result) *audit.Target { return &audit.Target{Type: "audit_chain"} },
			Scoped: func(tb testing.TB, own, _ *Case, res Result) {
				tb.Helper()
				got := Decode[struct {
					Ok    bool
					Chain string
				}](tb, res)
				if !got.Ok || got.Chain != own.Site().Tenant.ID.String() {
					tb.Errorf("the verification through the tenant's own host = %s", res.Body)
				}
			},
		},
	}
}

// withDefaults sends the request to the Case's host.
func (r Request) withDefaults(c *Case) Request {
	r.Host = c.Site().Host
	if r.Header == nil {
		r.Header = map[string]string{"Change-Reason": ReasonText, "Change-Ticket": TicketText}
	}
	return r
}

// objectRequest addresses the Case's object: suffix follows the object's
// path (for example "/draft" or ":validate?version=1").
func objectRequest(c *Case, method, suffix, body string, headers ...string) Request {
	o := c.Object()
	return req(method, "/v1/environments/"+o.Env+"/config/objects/"+o.ID+suffix, body, headers...).withDefaults(c)
}

func objectTarget(c *Case, _ Result) *audit.Target {
	return &audit.Target{Type: "config_object", ID: c.Object().ID}
}

// Describe names an operation for failure messages.
func Describe(op Operation) string {
	return fmt.Sprintf("%s %s (%s)", op.Method, op.PathTemplate, op.OperationID)
}
