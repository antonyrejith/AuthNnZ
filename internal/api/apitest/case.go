//go:build integration

package apitest

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/audit/audittest"
	"github.com/antonyrejith/portun/internal/modules/config/configtest"
	"github.com/antonyrejith/portun/internal/modules/tenancy"
	"github.com/antonyrejith/portun/internal/modules/tenancy/tenancytest"
	"github.com/antonyrejith/portun/internal/platform/ids"
)

// Reason and ticket every fixture request carries, so that the audit matrix
// can check that they reach the record.
const (
	ReasonText = "apitest matrix"
	TicketText = "CHG-0013"
)

// Site is a tenant with its environments and the host of its production
// environment.
type Site struct {
	Tenant tenancy.Tenant
	Host   string
	// Envs maps an environment kind to its ID.
	Envs map[string]string
}

// Prod is the ID of the production environment.
func (s *Site) Prod() string { return s.Envs["production"] }

// Dev is the ID of the development environment.
func (s *Site) Dev() string { return s.Envs["development"] }

// Object is a configuration object of a Case.
type Object struct {
	ID   string
	Name string
	// Env is the environment the object belongs to.
	Env string
}

// Case is the state one subtest works on: a tenant of its own and whatever
// the fixture of the operation under test creates in it. Everything is
// created on demand and kept, so a fixture asks for what it needs.
type Case struct {
	T testing.TB
	H *Harness

	site     *Site
	object   *Object
	versions int  // versions of the object
	dirty    bool // the latest version is a draft that was not published
	events   []audit.Event
	seeded   bool
	settings string
}

// NewCase returns an empty Case on h.
func (h *Harness) NewCase(tb testing.TB) *Case {
	tb.Helper()
	return &Case{T: tb, H: h}
}

// Site returns the Case's tenant, creating it with its three environments
// and their default hosts.
func (c *Case) Site() *Site {
	c.T.Helper()
	if c.site == nil {
		tn, envs := c.H.Provision(c.T)
		s := &Site{Tenant: tn, Host: tn.Slug + "-production." + tenancytest.BaseDomain, Envs: map[string]string{}}
		for _, e := range envs {
			s.Envs[e.Kind] = e.ID.String()
		}
		c.site = s
	}
	return c.site
}

// admin sends a request with the operator's full permissions on the Case's
// host and requires the status.
func (c *Case) admin(r Request, status int) Result {
	c.T.Helper()
	r.Host = c.Site().Host
	return c.H.Must(c.T, r, status)
}

// FlowSpec is a valid spec of the example kind.
func FlowSpec(title, condition string) string {
	return `{"title":"` + title + `","steps":[{"id":"s1","condition":"` + condition + `"}]}`
}

// draftRequest creates (or adds a version to) the object name in env.
func draftRequest(env, name, spec string) Request {
	return Request{
		Method: "POST", Path: "/v1/environments/" + env + "/config/objects",
		Body: `{"kind":"` + configtest.KindFlow + `","name":"` + name + `","spec":` + spec + `,"note":"apitest"}`,
	}
}

// Object returns a configuration object in the production environment, with
// one draft version, creating it on first use.
func (c *Case) Object() Object {
	c.T.Helper()
	if c.object == nil {
		s := c.Site()
		name := "obj-" + tenancytest.Slug(c.T)
		res := c.admin(draftRequest(s.Prod(), name, FlowSpec("one", "risk > 1")), 201)
		created := Decode[struct {
			Object struct{ ID string } `json:"object"`
		}](c.T, res)
		c.object = &Object{ID: created.Object.ID, Name: name, Env: s.Prod()}
		c.versions, c.dirty = 1, true
	}
	return *c.object
}

// AddDraft adds a draft version to the Case's object, publishing the open
// draft first (an object has at most one).
func (c *Case) AddDraft() {
	c.T.Helper()
	o := c.Object()
	if c.dirty {
		c.Publish()
	}
	c.admin(draftRequest(o.Env, o.Name, FlowSpec("version "+strconv.Itoa(c.versions+1), "risk > 2")), 201)
	c.versions++
	c.dirty = true
}

// Versions is the number of versions the Case's object has.
func (c *Case) Versions() int {
	c.Object()
	return c.versions
}

// EnsureDraft adds a draft version unless the latest one is still an
// unpublished draft.
func (c *Case) EnsureDraft() {
	c.T.Helper()
	c.Object()
	if !c.dirty {
		c.AddDraft()
	}
}

// Publish publishes the Case's object: its latest draft, which it first
// adds when there is none.
func (c *Case) Publish() {
	c.T.Helper()
	c.EnsureDraft()
	o := c.Object()
	c.admin(Request{
		Method: "POST", Path: "/v1/environments/" + o.Env + "/config:publish",
		Body:   `{"object_ids":["` + o.ID + `"]}`,
		Header: map[string]string{"Change-Reason": "setup"},
	}, 200)
	c.dirty = false
}

// SetTenantSetting sets the product name of the tenant.
func (c *Case) SetTenantSetting(value string) {
	c.T.Helper()
	body, err := json.Marshal(map[string]any{configtest.ProductName: map[string]any{"mode": "own", "value": value}})
	if err != nil {
		c.T.Fatal(err)
	}
	c.admin(Request{
		Method: "PATCH", Path: "/v1/settings", Body: string(body),
		Header: map[string]string{"Content-Type": "application/merge-patch+json"},
	}, 200)
	c.settings = value
}

// AuditEvents returns records on the tenant's audit chain, appending three
// on first use.
func (c *Case) AuditEvents() []audit.Event {
	c.T.Helper()
	if c.events == nil {
		c.events = audittest.AppendEvents(c.T, c.H.Env, c.Site().Tenant.ID, "widget.created", "widget.deleted", "widget.created")
	}
	return c.events
}

// Seed fills the tenant with data of every kind the isolation matrix has to
// protect: a published configuration object, a tenant setting and audit
// records (its environments and hosts exist from the start).
func (c *Case) Seed() {
	c.T.Helper()
	if c.seeded {
		return
	}
	c.seeded = true
	c.Publish()
	c.SetTenantSetting(c.Site().Tenant.Slug + " Corp")
	c.AuditEvents()
}

// SettingValue is the product name Seed set.
func (c *Case) SettingValue() string { return c.settings }

// Markers returns strings that identify the Case's data: its tenant, hosts,
// environments, object and audit records. A response to another tenant must
// contain none of them.
func (c *Case) Markers() []string {
	c.T.Helper()
	s := c.Site()
	out := []string{s.Tenant.ID.String(), s.Tenant.Slug, s.Host}
	for _, e := range s.Envs {
		out = append(out, e)
	}
	if c.object != nil {
		out = append(out, c.object.ID, c.object.Name)
	}
	for _, ev := range c.events {
		out = append(out, ev.ID.String())
	}
	if c.settings != "" {
		out = append(out, c.settings)
	}
	return out
}

// Operation starts a tenant export and waits for it to finish.
func (c *Case) Operation() tenancy.Operation {
	c.T.Helper()
	op, err := c.H.Module.StartExport(c.T.Context(), c.Site().Tenant.ID)
	if err != nil {
		c.T.Fatal(err)
	}
	return c.settle(op.ID)
}

// settle waits until the operation is not running any more.
func (c *Case) settle(id ids.OperationID) tenancy.Operation {
	c.T.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		op, err := c.H.Module.GetOperation(c.T.Context(), id)
		if err != nil {
			c.T.Fatal(err)
		}
		if op.Status != tenancy.OperationRunning {
			return op
		}
		if time.Now().After(deadline) {
			c.T.Fatalf("operation %s is still running", id)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
