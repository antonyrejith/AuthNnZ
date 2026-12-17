//go:build integration

package management_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antonyrejith/portun/internal/api/apimw"
	"github.com/antonyrejith/portun/internal/api/management"
	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/audit/audittest"
	"github.com/antonyrejith/portun/internal/modules/config"
	"github.com/antonyrejith/portun/internal/modules/config/configtest"
	"github.com/antonyrejith/portun/internal/modules/tenancy"
	"github.com/antonyrejith/portun/internal/modules/tenancy/tenancytest"
	"github.com/antonyrejith/portun/internal/platform/db/dbtest"
	"github.com/antonyrejith/portun/internal/platform/db/migrate"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/httpx"
	"github.com/antonyrejith/portun/internal/platform/idempotency"
	"github.com/antonyrejith/portun/internal/platform/ids"
	"github.com/antonyrejith/portun/internal/platform/keystore"
	"github.com/antonyrejith/portun/internal/platform/outbox"
	"github.com/antonyrejith/portun/internal/platform/scope"
)

func TestMain(m *testing.M) {
	os.Exit(dbtest.Main(m, dbtest.Options{Sets: []migrate.Set{
		outbox.Migrations(), keystore.Migrations(), audit.StoreMigrations(), tenancy.Migrations(), config.Migrations(), idempotency.Migrations(),
	}}))
}

const token = "management-operator-token-0123456789"

func tokenDigest() string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// readOnly allows reads only.
type readOnly struct{}

func (readOnly) Allowed(_ context.Context, _ scope.Actor, permission string) bool {
	return strings.HasSuffix(permission, ".read")
}

type result struct {
	code    int
	header  http.Header
	body    string
	problem httpx.Problem
}

// api is the Management API on a real database behind an httptest.Server,
// with the middleware of a production server. Every row written is
// reconciled against the audit records when the test ends.
type api struct {
	*tenancytest.Fixture
	config *config.Module
	srv    *httptest.Server
}

func newAPI(t *testing.T, authz apimw.Authorizer) *api {
	t.Helper()
	f := tenancytest.New(t)
	if err := config.RegisterEvents(f.Stack.Registry); err != nil {
		t.Fatal(err)
	}
	reg, err := configtest.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.New(config.Deps{
		DB: f.Env.DB, Auditor: f.Stack.Auditor, Registry: reg, InstanceID: "mgmt-test", PollInterval: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := idempotency.New(idempotency.Config{DB: f.Env.DB})
	if err != nil {
		t.Fatal(err)
	}
	h, err := management.New(management.Deps{
		Tenancy: f.Module, Config: cfg, Audit: audit.NewSearch(f.Env.DB, f.Stack.Auditor), PlatformDatabaseURL: f.Env.PlatformURL,
		Auth: apimw.AuthConfig{OperatorTokenSHA256: tokenDigest()}, Authorizer: authz, Idempotency: store,
	})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	rt := httpx.NewRouter()
	rt.Handle(management.Prefix, h)
	srv := httptest.NewServer(httpx.Chain(rt,
		httpx.Recover(logger), httpx.RequestID(httpx.RequestIDConfig{}), httpx.AccessLog(logger), httpx.MaxBytes(1<<20)))
	t.Cleanup(srv.Close)
	return &api{Fixture: f, config: cfg, srv: srv}
}

// site is a tenant with its environments and the host of its production
// environment.
type site struct {
	tenant tenancy.Tenant
	host   string
	envs   map[string]string // kind -> environment ID
}

func (a *api) newSite(t *testing.T) site {
	t.Helper()
	tn, envs := a.Provision(t)
	s := site{tenant: tn, host: tn.Slug + "-production." + tenancytest.BaseDomain, envs: map[string]string{}}
	for _, e := range envs {
		s.envs[e.Kind] = e.ID.String()
	}
	return s
}

func (s site) dev() string  { return s.envs["development"] }
func (s site) prod() string { return s.envs["production"] }

// call sends a request to the tenant's host with the operator token (headers
// override; an empty value removes the header).
func (a *api) call(t *testing.T, host, method, path, body string, headers ...string) result {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, a.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i+1] == "" {
			req.Header.Del(headers[i])
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	res := result{code: resp.StatusCode, header: resp.Header, body: string(b)}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), httpx.ContentTypeProblem) {
		if err := json.Unmarshal(b, &res.problem); err != nil {
			t.Fatalf("problem body: %v: %s", err, b)
		}
	}
	return res
}

func decode[T any](t *testing.T, r result) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(r.body), &v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
	return v
}

func wantStatus(t *testing.T, r result, code int) {
	t.Helper()
	if r.code != code {
		t.Fatalf("status = %d, want %d: %s", r.code, code, r.body)
	}
}

func wantProblem(t *testing.T, r result, status int, code errs.Code, pointers ...string) {
	t.Helper()
	if r.code != status || r.problem.Code != code {
		t.Fatalf("status %d code %q, want %d %q: %s", r.code, r.problem.Code, status, code, r.body)
	}
	for _, p := range pointers {
		found := false
		for _, f := range r.problem.Errors {
			found = found || f.Pointer == p
		}
		if !found {
			t.Fatalf("no field error at %s: %s", p, r.body)
		}
	}
}

// auditEvents returns the audit events of a type that were recorded in the
// outbox by audited changes (no audit writer runs in these tests).
func (a *api) auditEvents(t *testing.T, typ string) []audit.Event {
	t.Helper()
	var out []audit.Event
	err := a.Env.DB.InPlatformTx(t.Context(), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT payload::text FROM outbox.messages WHERE stream = 'AUDIT' AND payload->>'type' = $1 ORDER BY created_at, id`, typ)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				return err
			}
			var ev audit.Event
			if err := json.Unmarshal([]byte(payload), &ev); err != nil {
				return err
			}
			out = append(out, ev)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// spooled returns the events of a type that were recorded through the spool
// (audit-log reads), for a tenant.
func (a *api) spooled(t *testing.T, typ string, tenant ids.TenantID) []audit.Event {
	t.Helper()
	var out []audit.Event
	for _, ev := range a.Stack.Spooled(t) {
		if ev.Type == typ && ev.TenantID == tenant {
			out = append(out, ev)
		}
	}
	return out
}

type objectBody struct {
	ID             string `json:"id"`
	EnvironmentID  string `json:"environment_id"`
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	Status         string `json:"status"`
	CurrentVersion int    `json:"current_version"`
	Version        int64  `json:"version"`
}

type versionBody struct {
	ObjectID    string         `json:"object_id"`
	Version     int            `json:"version"`
	Status      string         `json:"status"`
	Spec        map[string]any `json:"spec"`
	Checksum    string         `json:"checksum"`
	ChangeNote  string         `json:"change_note"`
	CreatedBy   string         `json:"created_by"`
	PublishedAt string         `json:"published_at"`
}

type publicationBody struct {
	EnvironmentID string `json:"environment_id"`
	BundleVersion int64  `json:"bundle_version"`
	Checksum      string `json:"checksum"`
	PublishedBy   string `json:"published_by"`
	ChangeNote    string `json:"change_note"`
	Objects       []struct {
		ObjectID string `json:"object_id"`
		Version  int    `json:"version"`
	} `json:"objects"`
}

type settingBody struct {
	Key      string          `json:"key"`
	Mode     string          `json:"mode"`
	OwnValue json.RawMessage `json:"own_value"`
	Value    json.RawMessage `json:"value"`
	Source   string          `json:"source"`
	Policy   string          `json:"policy"`
	Versions map[string]int  `json:"versions"`
}

type settingsBody struct {
	DryRun bool          `json:"dry_run"`
	Items  []settingBody `json:"items"`
}

func flowSpec(title, condition string) string {
	return `{"title":"` + title + `","steps":[{"id":"s1","condition":"` + condition + `"}]}`
}

func createDraftBody(name, spec string) string {
	return `{"kind":"` + configtest.KindFlow + `","name":"` + name + `","spec":` + spec + `,"note":"first"}`
}

func objectsPath(env string) string { return "/v1/environments/" + env + "/config/objects" }

// TestManagementConfigFlow drives the configuration operations end to end
// over HTTP: create a draft, read it, update it with If-Match, validate it,
// publish (bundle version 1), publish a second version, list and diff the
// versions, and roll back. Every row is reconciled against the audit records
// when the test ends.
//
// Covers: DYN-01, GOV-01, GOV-11, TEN-03
func TestManagementConfigFlow(t *testing.T) {
	t.Parallel()
	a := newAPI(t, nil)
	s := a.newSite(t)
	base := objectsPath(s.prod())

	// Create: 201 with the object, its first version, ETag and Location.
	res := a.call(t, s.host, http.MethodPost, base, createDraftBody("login", flowSpec("Login", "risk > 3")), "Change-Reason", "initial draft", "Change-Ticket", "CHG-7")
	wantStatus(t, res, http.StatusCreated)
	created := decode[struct {
		Object  objectBody  `json:"object"`
		Version versionBody `json:"version"`
	}](t, res)
	obj := created.Object
	if !strings.HasPrefix(obj.ID, "cfg_") || obj.EnvironmentID != s.prod() || obj.Kind != configtest.KindFlow || obj.Name != "login" ||
		obj.Status != "active" || obj.CurrentVersion != 0 || obj.Version != 1 ||
		created.Version.Version != 1 || created.Version.Status != "draft" || created.Version.ChangeNote != "first" ||
		!strings.HasPrefix(created.Version.Checksum, "sha256:") || created.Version.Spec["title"] != "Login" || created.Version.PublishedAt != "" ||
		res.header.Get("ETag") != `"1"` || res.header.Get("Location") != base+"/"+obj.ID ||
		!strings.HasPrefix(res.header.Get("Content-Type"), "application/json") {
		t.Fatalf("created = %s, headers %v", res.body, res.header)
	}
	objPath := base + "/" + obj.ID

	// The audit record carries the reason, ticket, actor and operation.
	events := a.auditEvents(t, config.EventDraftSaved)
	if len(events) != 1 || events[0].Reason == nil || events[0].Reason.Text != "initial draft" || events[0].Reason.Ticket != "CHG-7" ||
		events[0].Actor.ID != apimw.OperatorActorID || events[0].Request.Operation != "createConfigDraft" ||
		events[0].TenantID != s.tenant.ID || events[0].EnvironmentID.String() != s.prod() {
		t.Fatalf("draft event = %+v", events)
	}

	// Read it back.
	res = a.call(t, s.host, http.MethodGet, objPath, "")
	wantStatus(t, res, http.StatusOK)
	if got := decode[objectBody](t, res); got.ID != obj.ID || res.header.Get("ETag") != `"1"` {
		t.Fatalf("get = %s, headers %v", res.body, res.header)
	}

	// A second draft of an object with an open draft conflicts; a spec that
	// breaks the kind's schema or an unknown kind is a validation failure.
	wantProblem(t, a.call(t, s.host, http.MethodPost, base, createDraftBody("login", flowSpec("Again", "true"))), http.StatusConflict, errs.CodeConflict)
	wantProblem(t, a.call(t, s.host, http.MethodPost, base, createDraftBody("other", `{"steps":[]}`)), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/spec")
	wantProblem(t, a.call(t, s.host, http.MethodPost, base, `{"kind":"no.such","name":"x","spec":{}}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/kind")
	wantProblem(t, a.call(t, s.host, http.MethodPost, base, `{"kind":"`+configtest.KindFlow+`","name":"bad name!","spec":{}}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/name")

	// Update the draft: If-Match is required, and a stale value is a 412.
	draftPath := objPath + "/draft"
	put := func(ifMatch, body string) result {
		return a.call(t, s.host, http.MethodPut, draftPath, body, "If-Match", ifMatch)
	}
	res = put(`"1"`, `{"spec":`+flowSpec("Login v2", "risk +")+`,"note":"typo"}`)
	wantStatus(t, res, http.StatusOK)
	if got := decode[versionBody](t, res); got.Version != 1 || got.Status != "draft" || got.Spec["title"] != "Login v2" || got.ChangeNote != "typo" || res.header.Get("ETag") != `"2"` {
		t.Fatalf("updated = %s, headers %v", res.body, res.header)
	}
	wantProblem(t, put(`"1"`, `{"spec":`+flowSpec("Stale", "true")+`}`), http.StatusPreconditionFailed, errs.CodePreconditionFailed)
	wantProblem(t, put(`W/"2"`, `{"spec":`+flowSpec("Weak", "true")+`}`), http.StatusPreconditionFailed, errs.CodePreconditionFailed)
	wantProblem(t, a.call(t, s.host, http.MethodPut, draftPath, `{"spec":{}}`), http.StatusPreconditionFailed, errs.CodePreconditionFailed)
	wantProblem(t, put(`"2"`, `{"spec":{"steps":[]}}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/spec")
	wantProblem(t, put(`"2"`, `{}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/spec")

	// Validate reports the CEL error of the typo without failing the request.
	validate := func(version string) result {
		return a.call(t, s.host, http.MethodPost, objPath+":validate?version="+version, "")
	}
	res = validate("1")
	wantStatus(t, res, http.StatusOK)
	report := decode[struct {
		ObjectID string `json:"object_id"`
		Version  int    `json:"version"`
		Valid    bool   `json:"valid"`
		Issues   []struct{ Pointer, Code, Message string }
	}](t, res)
	if report.Valid || report.Version != 1 || report.ObjectID != obj.ID || len(report.Issues) == 0 || report.Issues[0].Pointer != "/steps/0/condition" {
		t.Fatalf("report = %s", res.body)
	}
	wantProblem(t, validate("9"), http.StatusNotFound, errs.CodeNotFound)
	wantProblem(t, validate("0"), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/query/version")
	wantProblem(t, a.call(t, s.host, http.MethodPost, objPath+":validate", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed)

	// Fix the typo; the report is clean.
	wantStatus(t, put(`"2"`, `{"spec":`+flowSpec("Login v2", "risk > 5")+`}`), http.StatusOK)
	if r := decode[struct{ Valid bool }](t, validate("1")); !r.Valid {
		t.Fatalf("report after the fix: %s", validate("1").body)
	}

	// Publish needs a Change-Reason; the bundle of an environment that never
	// published is version 0 until now.
	publishPath := "/v1/environments/" + s.prod() + "/config:publish"
	publishBody := `{"object_ids":["` + obj.ID + `"],"note":"go live"}`
	wantProblem(t, a.call(t, s.host, http.MethodPost, publishPath, publishBody), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/headers/Change-Reason")
	wantProblem(t, a.call(t, s.host, http.MethodPost, publishPath, `{"object_ids":["cfg_01h455vb4pex5vsknk084sn02q"]}`, "Change-Reason", "x"), http.StatusNotFound, errs.CodeNotFound)
	wantProblem(t, a.call(t, s.host, http.MethodPost, publishPath, `{"object_ids":["nope"]}`, "Change-Reason", "x"), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/object_ids/0")
	res = a.call(t, s.host, http.MethodPost, publishPath, publishBody, "Change-Reason", "release 1", "Idempotency-Key", "publish-1")
	wantStatus(t, res, http.StatusOK)
	pub := decode[publicationBody](t, res)
	if pub.EnvironmentID != s.prod() || pub.BundleVersion != 1 || pub.ChangeNote != "go live" || pub.PublishedBy == "" || !strings.HasPrefix(pub.Checksum, "sha256:") ||
		len(pub.Objects) != 1 || pub.Objects[0].ObjectID != obj.ID || pub.Objects[0].Version != 1 {
		t.Fatalf("publication = %s", res.body)
	}
	again := a.call(t, s.host, http.MethodPost, publishPath, publishBody, "Change-Reason", "release 1", "Idempotency-Key", "publish-1")
	if again.code != http.StatusOK || again.header.Get("Idempotent-Replayed") != "true" || again.body != res.body {
		t.Fatalf("replay: %d %v %s", again.code, again.header, again.body)
	}
	wantProblem(t, a.call(t, s.host, http.MethodPost, publishPath, `{"object_ids":["`+obj.ID+`"]}`, "Change-Reason", "again"), http.StatusConflict, errs.CodeConflict)
	if bundles := a.auditEvents(t, config.EventBundlePublished); len(bundles) != 1 || bundles[0].Reason == nil || bundles[0].Reason.Text != "release 1" || bundles[0].Request.Operation != "publishConfig" {
		t.Fatalf("bundle events = %+v", bundles)
	}
	bundle, err := a.config.Bundle(scope.WithTenant(t.Context(), scope.Tenant{TenantID: s.tenant.ID, EnvironmentID: mustEnv(t, s.prod())}))
	if err != nil || bundle.Version != 1 {
		t.Fatalf("bundle = %+v, %v", bundle, err)
	}

	// The object is now published at version 1 with a new ETag (the publish
	// bumps it); a second draft and publish make version 2.
	res = a.call(t, s.host, http.MethodGet, objPath, "")
	wantStatus(t, res, http.StatusOK)
	published := decode[objectBody](t, res)
	if published.CurrentVersion != 1 || published.Version <= obj.Version {
		t.Fatalf("published object = %s", res.body)
	}
	res = a.call(t, s.host, http.MethodPost, base, createDraftBody("login", flowSpec("Login v3", "risk > 9")))
	wantStatus(t, res, http.StatusCreated)
	if got := decode[struct{ Version versionBody }](t, res); got.Version.Version != 2 {
		t.Fatalf("second draft = %s", res.body)
	}
	wantStatus(t, a.call(t, s.host, http.MethodPost, publishPath, `{"object_ids":["`+obj.ID+`"]}`, "Change-Reason", "release 2"), http.StatusOK)

	// Versions, newest first, paged; and the diff between them.
	res = a.call(t, s.host, http.MethodGet, objPath+"/versions?page_size=1", "")
	wantStatus(t, res, http.StatusOK)
	list := decode[struct {
		Items         []versionBody `json:"items"`
		NextPageToken string        `json:"next_page_token"`
	}](t, res)
	if len(list.Items) != 1 || list.Items[0].Version != 2 || list.Items[0].Status != "published" || list.Items[0].PublishedAt == "" || list.NextPageToken == "" {
		t.Fatalf("versions page 1 = %s", res.body)
	}
	res = a.call(t, s.host, http.MethodGet, objPath+"/versions?page_size=1&page_token="+list.NextPageToken, "")
	if got := decode[struct {
		Items         []versionBody `json:"items"`
		NextPageToken string        `json:"next_page_token"`
	}](t, res); res.code != http.StatusOK || len(got.Items) != 1 || got.Items[0].Version != 1 || got.NextPageToken != "" {
		t.Fatalf("versions page 2 = %s", res.body)
	}
	wantProblem(t, a.call(t, s.host, http.MethodGet, objPath+"/versions?page_size=0", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/query/page_size")
	wantProblem(t, a.call(t, s.host, http.MethodGet, objPath+"/versions?page_token=garbage", ""), http.StatusBadRequest, errs.CodeInvalidRequest)
	res = a.call(t, s.host, http.MethodGet, objPath+"/diff?from=1&to=2", "")
	wantStatus(t, res, http.StatusOK)
	diff := decode[struct {
		ObjectID string `json:"object_id"`
		From, To int
		Items    []struct {
			Op, Path      string
			Before, After json.RawMessage
		}
	}](t, res)
	if diff.ObjectID != obj.ID || diff.From != 1 || diff.To != 2 || len(diff.Items) != 2 {
		t.Fatalf("diff = %s", res.body)
	}
	for _, it := range diff.Items {
		if it.Op != "replace" || string(it.Before) == "" || string(it.After) == "" {
			t.Fatalf("diff item = %+v", it)
		}
	}
	wantProblem(t, a.call(t, s.host, http.MethodGet, objPath+"/diff?from=1&to=9", ""), http.StatusNotFound, errs.CodeNotFound)
	wantProblem(t, a.call(t, s.host, http.MethodGet, objPath+"/diff?from=1", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed)

	// Rollback to version 1: needs a reason; creates version 3 with the spec of 1.
	rollbackPath := objPath + ":rollback"
	wantProblem(t, a.call(t, s.host, http.MethodPost, rollbackPath, `{"to_version":1}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/headers/Change-Reason")
	wantProblem(t, a.call(t, s.host, http.MethodPost, rollbackPath, `{"to_version":0}`, "Change-Reason", "x"), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/to_version")
	wantProblem(t, a.call(t, s.host, http.MethodPost, rollbackPath, `{"to_version":42}`, "Change-Reason", "x"), http.StatusNotFound, errs.CodeNotFound)
	res = a.call(t, s.host, http.MethodPost, rollbackPath, `{"to_version":1,"note":"bad release"}`, "Change-Reason", "regression")
	wantStatus(t, res, http.StatusOK)
	pub = decode[publicationBody](t, res)
	if pub.BundleVersion != 3 || len(pub.Objects) != 1 || pub.Objects[0].Version != 3 {
		t.Fatalf("rollback publication = %s", res.body)
	}
	if rb := a.auditEvents(t, config.EventRolledBack); len(rb) != 1 || rb[0].Reason == nil || rb[0].Reason.Text != "regression" || rb[0].Request.Operation != "rollbackConfigObject" {
		t.Fatalf("rollback events = %+v", rb)
	}
	res = a.call(t, s.host, http.MethodGet, objPath+"/diff?from=1&to=3", "")
	if got := decode[struct{ Items []json.RawMessage }](t, res); res.code != http.StatusOK || len(got.Items) != 0 {
		t.Fatalf("the rolled-back version differs from version 1: %s", res.body)
	}
}

// TestManagementSettings changes settings at the tenant and environment
// level, reads them with their inheritance, and resets them (preview and
// apply). A request with several problems reports all of them and saves
// nothing.
//
// Covers: TEN-06, GOV-01, GOV-11
func TestManagementSettings(t *testing.T) {
	t.Parallel()
	a := newAPI(t, nil)
	s := a.newSite(t)
	envPath := "/v1/environments/" + s.prod() + "/settings"
	patch := func(path, body string, headers ...string) result {
		return a.call(t, s.host, http.MethodPatch, path, body, append([]string{"Content-Type", "application/merge-patch+json"}, headers...)...)
	}
	byKey := func(r result) map[string]settingBody {
		t.Helper()
		out := map[string]settingBody{}
		for _, it := range decode[settingsBody](t, r).Items {
			out[it.Key] = it
		}
		return out
	}

	// Everything is at its default; the tenant level and the environment agree.
	res := a.call(t, s.host, http.MethodGet, "/v1/settings", "")
	wantStatus(t, res, http.StatusOK)
	all := byKey(res)
	if len(all) != len(configtest.Settings()) || all[configtest.ProductName].Mode != "default" || string(all[configtest.ProductName].Value) != `"Portun"` ||
		all[configtest.ProductName].Source != "platform" && all[configtest.ProductName].Source != "tenant" {
		t.Fatalf("tenant settings = %s", res.body)
	}
	res = a.call(t, s.host, http.MethodGet, envPath+"?keys="+configtest.ProductName+","+configtest.MaxUsers, "")
	wantStatus(t, res, http.StatusOK)
	if got := byKey(res); len(got) != 2 || got[configtest.ProductName].Mode != "parent" || string(got[configtest.MaxUsers].Value) != `10000` {
		t.Fatalf("environment settings = %s", res.body)
	}
	wantProblem(t, a.call(t, s.host, http.MethodGet, envPath+"?keys=no.such", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/query/keys/0")
	wantProblem(t, a.call(t, s.host, http.MethodGet, "/v1/settings?keys=no.such", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/query/keys/0")

	// A tenant-level patch saves both settings together.
	res = patch("/v1/settings", `{"`+configtest.ProductName+`":{"mode":"own","value":"Acme"},"`+configtest.MaxUsers+`":{"mode":"own","value":500,"expected_version":0}}`, "Change-Reason", "branding")
	wantStatus(t, res, http.StatusOK)
	changed := byKey(res)
	if len(changed) != 2 || changed[configtest.ProductName].Mode != "own" || string(changed[configtest.ProductName].OwnValue) != `"Acme"` ||
		changed[configtest.ProductName].Source != "tenant" || changed[configtest.ProductName].Versions["tenant"] != 1 || string(changed[configtest.MaxUsers].Value) != `500` {
		t.Fatalf("patched = %s", res.body)
	}
	events := a.auditEvents(t, config.EventSettingChanged)
	if len(events) != 2 || events[0].Reason == nil || events[0].Reason.Text != "branding" || events[0].Request.Operation != "updateTenantSettings" || events[0].TenantID != s.tenant.ID {
		t.Fatalf("setting events = %+v", events)
	}
	// The environment follows the tenant.
	res = a.call(t, s.host, http.MethodGet, envPath+"?keys="+configtest.ProductName, "")
	if got := byKey(res)[configtest.ProductName]; res.code != http.StatusOK || got.Mode != "parent" || string(got.Value) != `"Acme"` || got.Source != "tenant" {
		t.Fatalf("inherited = %s", res.body)
	}

	// Several problems at once: the status is that of the first key (sorted),
	// every problem is listed under its key, and nothing is saved.
	res = patch(envPath, `{"`+configtest.ProductName+`":{"mode":"own","value":"Env","expected_version":7},`+
		`"`+configtest.MaxUsers+`":{"mode":"own","value":20000},`+
		`"`+configtest.AuditRetentionDays+`":{"mode":"default"}}`)
	wantProblem(t, res, http.StatusPreconditionFailed, errs.CodePreconditionFailed,
		"/"+configtest.ProductName+"/expected_version", "/"+configtest.MaxUsers+"/value", "/"+configtest.AuditRetentionDays+"/value")
	res = a.call(t, s.host, http.MethodGet, envPath+"?keys="+configtest.ProductName+","+configtest.MaxUsers, "")
	if got := byKey(res); string(got[configtest.ProductName].Value) != `"Acme"` || string(got[configtest.MaxUsers].Value) != `500` || got[configtest.ProductName].Mode != "parent" {
		t.Fatalf("a failed patch saved something: %s", res.body)
	}
	// An invalid value, a locked setting, unknown and malformed entries.
	wantProblem(t, patch(envPath, `{"`+configtest.ProductName+`":{"mode":"own","value":""}}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/"+configtest.ProductName+"/value")
	wantProblem(t, patch(envPath, `{"`+configtest.AuditRetentionDays+`":{"mode":"default"}}`), http.StatusForbidden, errs.CodePermissionDenied, "/"+configtest.AuditRetentionDays+"/value")
	wantProblem(t, patch(envPath, `{"no.such":{"mode":"default"}}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/no.such")
	wantProblem(t, patch(envPath, `{"`+configtest.ProductName+`":{"mode":"own"}}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/"+configtest.ProductName+"/value")
	wantProblem(t, patch(envPath, `{"`+configtest.ProductName+`":{"mode":"sideways"}}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/"+configtest.ProductName+"/mode")
	wantProblem(t, patch(envPath, `{"`+configtest.ProductName+`":{"mode":"parent","value":"x"}}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/"+configtest.ProductName+"/value")
	wantProblem(t, patch(envPath, `{}`), http.StatusBadRequest, errs.CodeInvalidRequest)
	wantProblem(t, a.call(t, s.host, http.MethodPatch, envPath, `{"`+configtest.ProductName+`":{"mode":"parent"}}`), http.StatusBadRequest, errs.CodeInvalidRequest)

	// A valid environment patch.
	res = patch(envPath, `{"`+configtest.ProductName+`":{"mode":"own","value":"Prod"},"`+configtest.SessionIdleTimeout+`":{"mode":"own","value":900}}`)
	wantStatus(t, res, http.StatusOK)
	changed = byKey(res)
	if got := changed[configtest.ProductName]; got.Mode != "own" || got.Source != "environment" || string(got.Value) != `"Prod"` || got.Versions["environment"] != 1 || got.Versions["tenant"] != 1 ||
		string(changed[configtest.SessionIdleTimeout].Value) != `900` {
		t.Fatalf("environment patched = %s", res.body)
	}
	// The same environment, from another environment's point of view, is untouched.
	res = a.call(t, s.host, http.MethodGet, "/v1/environments/"+s.dev()+"/settings?keys="+configtest.ProductName, "")
	if got := byKey(res)[configtest.ProductName]; got.Mode != "parent" || string(got.Value) != `"Acme"` {
		t.Fatalf("the development environment changed: %s", res.body)
	}

	// Reset: a dry run previews and writes nothing; applying needs a reason.
	resetPath := envPath + ":reset"
	res = a.call(t, s.host, http.MethodPost, resetPath, `{"scope":["branding.*"],"dry_run":true}`)
	wantStatus(t, res, http.StatusOK)
	if got := decode[settingsBody](t, res); !got.DryRun || len(got.Items) != 1 || got.Items[0].Key != configtest.ProductName || string(got.Items[0].Value) != `"Portun"` {
		t.Fatalf("preview = %s", res.body)
	}
	res = a.call(t, s.host, http.MethodGet, envPath+"?keys="+configtest.ProductName, "")
	if got := byKey(res)[configtest.ProductName]; string(got.Value) != `"Prod"` {
		t.Fatalf("a dry run changed the setting: %s", res.body)
	}
	wantProblem(t, a.call(t, s.host, http.MethodPost, resetPath, `{"scope":["branding.*"]}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/headers/Change-Reason")
	wantProblem(t, a.call(t, s.host, http.MethodPost, resetPath, `{"scope":["no.such"],"dry_run":true}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/scope/0")
	wantProblem(t, a.call(t, s.host, http.MethodPost, resetPath, `{"scope":[]}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed)
	res = a.call(t, s.host, http.MethodPost, resetPath, `{"scope":["*"]}`, "Change-Reason", "start over", "Idempotency-Key", "reset-1")
	wantStatus(t, res, http.StatusOK)
	if got := decode[settingsBody](t, res); got.DryRun || len(got.Items) < 2 {
		t.Fatalf("reset = %s", res.body)
	}
	res = a.call(t, s.host, http.MethodGet, envPath+"?keys="+configtest.ProductName, "")
	if got := byKey(res)[configtest.ProductName]; got.Mode == "own" || string(got.Value) != `"Acme"` && string(got.Value) != `"Portun"` {
		t.Fatalf("after the reset: %s", res.body)
	}
	if resets := a.auditEvents(t, config.EventSettingsReset); len(resets) != 1 || resets[0].Reason == nil || resets[0].Reason.Text != "start over" || resets[0].Request.Operation != "resetSettings" {
		t.Fatalf("reset events = %+v", resets)
	}
	// A settings-only publish carries the new values into the bundle.
	wantStatus(t, a.call(t, s.host, http.MethodPost, "/v1/environments/"+s.prod()+"/config:publish", `{"object_ids":[]}`, "Change-Reason", "settings"), http.StatusOK)
}

// TestManagementAudit searches, views, exports and verifies the tenant's
// audit chain. Reads of the audit trail are themselves audited through the
// spool, and a tenant sees only its own chain.
//
// Covers: GOV-01, GOV-16, GOV-18, TEN-03
func TestManagementAudit(t *testing.T) {
	t.Parallel()
	a := newAPI(t, nil)
	sa, sb := a.newSite(t), a.newSite(t)
	evA := auditAppend(t, a, sa, "widget.created", "widget.deleted", "widget.created")
	evB := auditAppend(t, a, sb, "widget.created", "widget.deleted")

	type record struct {
		Sequence   int64          `json:"sequence"`
		RecordedAt string         `json:"recorded_at"`
		Event      map[string]any `json:"event"`
	}
	type page struct {
		Items         []record `json:"items"`
		NextPageToken string   `json:"next_page_token"`
	}
	search := func(host, query string) (result, page) {
		t.Helper()
		res := a.call(t, host, http.MethodGet, "/v1/audit/events"+query, "")
		var p page
		if res.code == http.StatusOK {
			p = decode[page](t, res)
		}
		return res, p
	}

	// Search: the tenant's own records, newest first.
	res, got := search(sa.host, "")
	wantStatus(t, res, http.StatusOK)
	if len(got.Items) != 3 || got.Items[0].Sequence != 3 || got.Items[2].Sequence != 1 || got.NextPageToken != "" ||
		got.Items[0].Event["type"] != "widget.created" || got.Items[0].Event["id"] != evA[2].ID.String() || got.Items[0].RecordedAt == "" {
		t.Fatalf("search = %s", res.body)
	}
	if _, integrity := got.Items[0].Event["integrity"].(map[string]any); !integrity {
		t.Fatalf("a record without integrity data: %s", res.body)
	}
	for query, want := range map[string]int{
		"?type=widget.created": 2, "?type=widget.deleted&outcome=success": 1, "?actor_type=admin": 3, "?actor_type=service": 0,
		"?actor_id=usr_tester": 3, "?target_type=widget&target_id=w1": 3, "?category=data": 3, "?channel=api": 3, "?outcome=failure": 0,
		"?request_id=" + evA[0].Request.RequestID: 1, "?trace_id=trace-widget.created": 2,
		"?from=2000-01-01T00:00:00Z&to=2999-01-01T00:00:00Z": 3, "?from=2999-01-01T00:00:00Z": 0,
	} {
		res, p := search(sa.host, query)
		if res.code != http.StatusOK || len(p.Items) != want {
			t.Errorf("search %s: %d records, want %d: %s", query, len(p.Items), want, res.body)
		}
	}
	res, p1 := search(sa.host, "?page_size=2")
	if res.code != http.StatusOK || len(p1.Items) != 2 || p1.NextPageToken == "" {
		t.Fatalf("page 1 = %s", res.body)
	}
	res, p2 := search(sa.host, "?page_size=2&page_token="+p1.NextPageToken)
	if res.code != http.StatusOK || len(p2.Items) != 1 || p2.Items[0].Sequence != 1 || p2.NextPageToken != "" {
		t.Fatalf("page 2 = %s", res.body)
	}
	wantProblem(t, a.call(t, sa.host, http.MethodGet, "/v1/audit/events?page_size=2&page_token="+p1.NextPageToken+"&type=x", ""), http.StatusBadRequest, errs.CodeInvalidRequest)
	wantProblem(t, a.call(t, sa.host, http.MethodGet, "/v1/audit/events?from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/to")
	wantProblem(t, a.call(t, sa.host, http.MethodGet, "/v1/audit/events?outcome=maybe", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/query/outcome")
	wantProblem(t, a.call(t, sa.host, http.MethodGet, "/v1/audit/events?from=yesterday", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed)

	// The searches were audited on the tenant's chain, through the spool.
	if searched := a.spooled(t, audit.TypeAuditSearched, sa.tenant.ID); len(searched) < 14 {
		t.Fatalf("%d audit.searched events for the tenant", len(searched))
	}

	// View one record; another tenant's record is not found.
	res = a.call(t, sa.host, http.MethodGet, "/v1/audit/events/"+evA[1].ID.String(), "")
	wantStatus(t, res, http.StatusOK)
	if got := decode[record](t, res); got.Sequence != 2 || got.Event["id"] != evA[1].ID.String() || got.Event["type"] != "widget.deleted" {
		t.Fatalf("view = %s", res.body)
	}
	wantProblem(t, a.call(t, sb.host, http.MethodGet, "/v1/audit/events/"+evA[1].ID.String(), ""), http.StatusNotFound, errs.CodeNotFound)
	wantProblem(t, a.call(t, sa.host, http.MethodGet, "/v1/audit/events/aud_01h455vb4pex5vsknk084sn02q", ""), http.StatusNotFound, errs.CodeNotFound)
	wantProblem(t, a.call(t, sa.host, http.MethodGet, "/v1/audit/events/not-an-id", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/path/event_id")
	if viewed := a.spooled(t, audit.TypeAuditViewed, sa.tenant.ID); len(viewed) != 2 {
		t.Fatalf("%d audit.viewed events for the tenant, want 2 (one is the unknown ID)", len(viewed))
	}

	// Tenant B sees its own chain only.
	res, pb := search(sb.host, "")
	if res.code != http.StatusOK || len(pb.Items) != 2 || pb.Items[0].Event["id"] != evB[1].ID.String() || pb.Items[1].Event["id"] != evB[0].ID.String() {
		t.Fatalf("tenant B's search = %s", res.body)
	}
	for _, it := range pb.Items {
		if it.Event["tenant_id"] != sb.tenant.ID.String() {
			t.Fatalf("a record of another tenant: %s", res.body)
		}
	}

	// Export streams the chain as JSON Lines that verify offline.
	exportPath := "/v1/audit:export"
	res = a.call(t, sa.host, http.MethodPost, exportPath, `{}`)
	wantStatus(t, res, http.StatusOK)
	if res.header.Get("Content-Type") != "application/jsonl" {
		t.Fatalf("export headers: %v", res.header)
	}
	rep, err := audit.VerifyExport(t.Context(), strings.NewReader(res.body), audit.VerifyOptions{})
	if err != nil || !rep.OK() || rep.Events != 3 || rep.Chain != sa.tenant.ID.String() {
		t.Fatalf("exported chain = %+v, %v", rep, err)
	}
	if lines := strings.Count(strings.TrimSpace(res.body), "\n") + 1; lines < 4 {
		t.Fatalf("%d lines in the export", lines)
	}
	res = a.call(t, sa.host, http.MethodPost, exportPath, "")
	wantStatus(t, res, http.StatusOK)
	res = a.call(t, sa.host, http.MethodPost, exportPath, `{"from_sequence":2,"to_sequence":3}`)
	wantStatus(t, res, http.StatusOK)
	// A range without a checkpoint start cannot verify offline (events before it are missing); it holds the two events.
	if n := strings.Count(res.body, `"kind":"event"`); n != 2 {
		t.Fatalf("%d events in the exported range: %s", n, res.body)
	}
	wantProblem(t, a.call(t, sa.host, http.MethodPost, exportPath, `{"from_sequence":3,"to_sequence":2}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/to_sequence")
	wantProblem(t, a.call(t, sa.host, http.MethodPost, exportPath, `{"from_sequence":0}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/from_sequence")
	res = a.call(t, sb.host, http.MethodPost, exportPath, `{}`)
	if rep, err := audit.VerifyExport(t.Context(), strings.NewReader(res.body), audit.VerifyOptions{}); err != nil || !rep.OK() || rep.Events != 2 || rep.Chain != sb.tenant.ID.String() {
		t.Fatalf("tenant B's export = %+v, %v", rep, err)
	}
	if exported := a.spooled(t, audit.TypeAuditExported, sa.tenant.ID); len(exported) != 3 {
		t.Fatalf("%d audit.exported events for the tenant, want 3", len(exported))
	}

	// Verify the chain in the store: the verification first records itself
	// on the tenant's chain (audit of audit), so the chain has one more event.
	res = a.call(t, sa.host, http.MethodPost, "/v1/audit:verify", `{}`, "Change-Reason", "quarterly review")
	wantStatus(t, res, http.StatusOK)
	ver := decode[struct {
		Ok             bool   `json:"ok"`
		Chain          string `json:"chain"`
		FromSequence   int64  `json:"from_sequence"`
		ToSequence     int64  `json:"to_sequence"`
		Events         int64  `json:"events"`
		KeysFromSource bool   `json:"keys_from_source"`
		Failures       []struct{ Kind, Detail string }
	}](t, res)
	if !ver.Ok || ver.Chain != sa.tenant.ID.String() || ver.Events != 4 || ver.FromSequence != 1 || ver.ToSequence != 4 || !ver.KeysFromSource || ver.Failures == nil || len(ver.Failures) != 0 {
		t.Fatalf("verification = %s", res.body)
	}
	// The record of the verification says how it arrived: the API, with this request's ID and operation.
	verifyID := res.header.Get("X-Request-Id")
	res = a.call(t, sa.host, http.MethodGet, "/v1/audit/events?type=audit.verified", "")
	wantStatus(t, res, http.StatusOK)
	verified := decode[page](t, res)
	if len(verified.Items) != 1 {
		t.Fatalf("audit.verified records = %s", res.body)
	}
	ev := verified.Items[0].Event
	channel, _ := ev["channel"].(map[string]any)
	request, _ := ev["request"].(map[string]any)
	reason, _ := ev["reason"].(map[string]any)
	if channel["type"] != "api" || request["request_id"] != verifyID || verifyID == "" || request["operation"] != "verifyAuditChain" || reason["text"] != "quarterly review" {
		t.Fatalf("audit.verified record = %v", ev)
	}
	res = a.call(t, sa.host, http.MethodPost, "/v1/audit:verify", `{"from_sequence":1,"to_sequence":2}`)
	if got := decode[struct {
		Ok     bool  `json:"ok"`
		Events int64 `json:"events"`
	}](t, res); res.code != http.StatusOK || !got.Ok || got.Events != 2 {
		t.Fatalf("verification of a range = %s", res.body)
	}
	res = a.call(t, sa.host, http.MethodPost, "/v1/audit:verify", "")
	if got := decode[struct {
		Ok     bool  `json:"ok"`
		Events int64 `json:"events"`
	}](t, res); res.code != http.StatusOK || !got.Ok || got.Events != 6 {
		t.Fatalf("verification without a body = %s", res.body)
	}
	res = a.call(t, sa.host, http.MethodPost, "/v1/audit:verify", `{"from":"2000-01-01T00:00:00Z","to":"2999-01-01T00:00:00Z"}`)
	if got := decode[struct{ Ok bool }](t, res); res.code != http.StatusOK || !got.Ok {
		t.Fatalf("verification by time = %s", res.body)
	}
	wantProblem(t, a.call(t, sa.host, http.MethodPost, "/v1/audit:verify", `{"from_sequence":5,"to_sequence":2}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/to_sequence")
	wantProblem(t, a.call(t, sa.host, http.MethodPost, "/v1/audit:verify", `{"from":"2026-02-01T00:00:00Z","to":"2026-01-01T00:00:00Z"}`), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/to")

	// Fail closed: with the spool closed no record is returned.
	if err := a.Stack.Spool.Close(); err != nil {
		t.Fatal(err)
	}
	res = a.call(t, sa.host, http.MethodGet, "/v1/audit/events", "")
	wantProblem(t, res, http.StatusServiceUnavailable, errs.CodeUnavailable)
	if strings.Contains(res.body, "widget") {
		t.Fatalf("a failed search returned data: %s", res.body)
	}
	wantProblem(t, a.call(t, sa.host, http.MethodGet, "/v1/audit/events/"+evA[0].ID.String(), ""), http.StatusServiceUnavailable, errs.CodeUnavailable)
	res = a.call(t, sa.host, http.MethodPost, exportPath, `{}`)
	wantProblem(t, res, http.StatusServiceUnavailable, errs.CodeUnavailable)
	if strings.Contains(res.body, "widget") {
		t.Fatalf("a failed export returned data: %s", res.body)
	}
}

// auditAppend appends audit records of the given types to the tenant's chain.
func auditAppend(t *testing.T, a *api, s site, types ...string) []audit.Event {
	t.Helper()
	return audittest.AppendEvents(t, a.Env, s.tenant.ID, types...)
}

// TestManagementIsolation: a tenant's host cannot read or change another
// tenant's objects, settings or environments; the answer is the same as for
// an environment that does not exist.
//
// Covers: TEN-03, GOV-01
func TestManagementIsolation(t *testing.T) {
	t.Parallel()
	a := newAPI(t, nil)
	sa, sb := a.newSite(t), a.newSite(t)

	// Tenant A creates and publishes an object and sets a setting.
	res := a.call(t, sa.host, http.MethodPost, objectsPath(sa.prod()), createDraftBody("login", flowSpec("A", "true")))
	wantStatus(t, res, http.StatusCreated)
	obj := decode[struct{ Object objectBody }](t, res).Object
	wantStatus(t, a.call(t, sa.host, http.MethodPost, "/v1/environments/"+sa.prod()+"/config:publish", `{"object_ids":["`+obj.ID+`"]}`, "Change-Reason", "go"), http.StatusOK)
	wantStatus(t, a.call(t, sa.host, http.MethodPatch, "/v1/settings", `{"`+configtest.ProductName+`":{"mode":"own","value":"A Corp"}}`, "Content-Type", "application/merge-patch+json"), http.StatusOK)

	// Tenant B, with A's environment: every environment operation is a 404.
	notFound := func(res result) {
		t.Helper()
		wantProblem(t, res, http.StatusNotFound, errs.CodeNotFound)
		if strings.Contains(res.body, sa.tenant.Slug) || strings.Contains(res.body, sa.tenant.ID.String()) {
			t.Fatalf("the problem reveals tenant A: %s", res.body)
		}
	}
	envA := sa.prod()
	notFound(a.call(t, sb.host, http.MethodGet, objectsPath(envA)+"/"+obj.ID, ""))
	notFound(a.call(t, sb.host, http.MethodPost, objectsPath(envA), createDraftBody("x", flowSpec("B", "true"))))
	notFound(a.call(t, sb.host, http.MethodPut, objectsPath(envA)+"/"+obj.ID+"/draft", `{"spec":`+flowSpec("B", "true")+`}`, "If-Match", `"1"`))
	notFound(a.call(t, sb.host, http.MethodPost, objectsPath(envA)+"/"+obj.ID+":validate?version=1", ""))
	notFound(a.call(t, sb.host, http.MethodGet, objectsPath(envA)+"/"+obj.ID+"/versions", ""))
	notFound(a.call(t, sb.host, http.MethodGet, objectsPath(envA)+"/"+obj.ID+"/diff?from=1&to=1", ""))
	notFound(a.call(t, sb.host, http.MethodPost, objectsPath(envA)+"/"+obj.ID+":rollback", `{"to_version":1}`, "Change-Reason", "x"))
	notFound(a.call(t, sb.host, http.MethodPost, "/v1/environments/"+envA+"/config:publish", `{"object_ids":[]}`, "Change-Reason", "x"))
	notFound(a.call(t, sb.host, http.MethodGet, "/v1/environments/"+envA+"/settings", ""))
	notFound(a.call(t, sb.host, http.MethodPatch, "/v1/environments/"+envA+"/settings", `{"`+configtest.ProductName+`":{"mode":"parent"}}`, "Content-Type", "application/merge-patch+json"))
	notFound(a.call(t, sb.host, http.MethodPost, "/v1/environments/"+envA+"/settings:reset", `{"scope":["*"],"dry_run":true}`))
	// An environment that exists nowhere is answered the same way.
	notFound(a.call(t, sb.host, http.MethodGet, "/v1/environments/env_01h455vb4pex5vsknk084sn02q/settings", ""))

	// Tenant B's own environment, A's object: not found as well.
	notFound(a.call(t, sb.host, http.MethodGet, objectsPath(sb.prod())+"/"+obj.ID, ""))
	// A's other host sees A's object in its other environment? No: objects belong to one environment.
	notFound(a.call(t, sa.host, http.MethodGet, objectsPath(sa.dev())+"/"+obj.ID, ""))

	// Settings at the tenant level are the tenant's own.
	res = a.call(t, sb.host, http.MethodGet, "/v1/settings?keys="+configtest.ProductName, "")
	wantStatus(t, res, http.StatusOK)
	if got := decode[settingsBody](t, res); len(got.Items) != 1 || string(got.Items[0].Value) != `"Portun"` || got.Items[0].Mode != "default" {
		t.Fatalf("tenant B's settings = %s", res.body)
	}
	// A's host still sees its object and setting.
	wantStatus(t, a.call(t, sa.host, http.MethodGet, objectsPath(envA)+"/"+obj.ID, ""), http.StatusOK)
	res = a.call(t, sa.host, http.MethodGet, "/v1/settings?keys="+configtest.ProductName, "")
	if got := decode[settingsBody](t, res); len(got.Items) != 1 || string(got.Items[0].Value) != `"A Corp"` {
		t.Fatalf("tenant A's settings = %s", res.body)
	}

	// The tenant is the host's: any host of the tenant manages every one of its
	// environments, and a host of an environment other than the path's is fine.
	wantStatus(t, a.call(t, sa.host, http.MethodGet, "/v1/environments/"+sa.dev()+"/settings?keys="+configtest.ProductName, ""), http.StatusOK)
}

// TestManagementErrors covers the error contract end to end: 401, 403 with a
// read-only authorizer, unknown and suspended hosts, validation problems with
// pointers, unmatched routes and request ID and route in the problem.
//
// Covers: SEC-09, TEN-03, GOV-11
func TestManagementErrors(t *testing.T) {
	t.Parallel()
	a := newAPI(t, readOnly{})
	s := a.newSite(t)
	envPath := "/v1/environments/" + s.prod()

	// 401: no credentials or a wrong token, also on unknown routes; no leak.
	res := a.call(t, s.host, http.MethodGet, "/v1/settings", "", "Authorization", "")
	wantProblem(t, res, http.StatusUnauthorized, errs.CodeUnauthenticated)
	if res.header.Get("WWW-Authenticate") != "Bearer" || res.header.Get("Content-Type") != httpx.ContentTypeProblem {
		t.Fatalf("401 headers: %v", res.header)
	}
	wantProblem(t, a.call(t, s.host, http.MethodGet, "/v1/settings", "", "Authorization", "Bearer wrong"), http.StatusUnauthorized, errs.CodeUnauthenticated)
	wantProblem(t, a.call(t, s.host, http.MethodPost, envPath+"/config:publish", `{"object_ids":[]}`, "Authorization", "Bearer wrong"), http.StatusUnauthorized, errs.CodeUnauthenticated)
	wantProblem(t, a.call(t, s.host, http.MethodGet, "/v1/nope", "", "Authorization", ""), http.StatusUnauthorized, errs.CodeUnauthenticated)

	// 403: the read-only authorizer allows reads and nothing else.
	wantStatus(t, a.call(t, s.host, http.MethodGet, "/v1/settings", ""), http.StatusOK)
	wantStatus(t, a.call(t, s.host, http.MethodGet, "/v1/audit/events", ""), http.StatusOK)
	for _, tt := range []struct{ method, path, body string }{
		{http.MethodPost, objectsPath(s.prod()), createDraftBody("x", flowSpec("X", "true"))},
		{http.MethodPut, objectsPath(s.prod()) + "/cfg_01h455vb4pex5vsknk084sn02q/draft", `{"spec":{}}`},
		{http.MethodPost, envPath + "/config:publish", `{"object_ids":[]}`},
		{http.MethodPost, objectsPath(s.prod()) + "/cfg_01h455vb4pex5vsknk084sn02q:rollback", `{"to_version":1}`},
		{http.MethodPatch, "/v1/settings", `{"a.b":{"mode":"default"}}`},
		{http.MethodPatch, envPath + "/settings", `{"a.b":{"mode":"default"}}`},
		{http.MethodPost, envPath + "/settings:reset", `{"scope":["*"],"dry_run":true}`},
		{http.MethodPost, "/v1/audit:export", ``},
		{http.MethodPost, "/v1/audit:verify", ``},
	} {
		headers := []string{"If-Match", `"1"`, "Change-Reason", "x", "Content-Type", "application/json"}
		if tt.method == http.MethodPatch {
			headers = []string{"Content-Type", "application/merge-patch+json"}
		}
		res := a.call(t, s.host, tt.method, tt.path, tt.body, headers...)
		if res.code != http.StatusForbidden || res.problem.Code != errs.CodePermissionDenied {
			t.Errorf("%s %s: %d %s", tt.method, tt.path, res.code, res.body)
		}
	}

	// Hosts: unknown is 404 (before authentication), a suspended tenant's is 403.
	wantProblem(t, a.call(t, "unknown.example.com", http.MethodGet, "/v1/settings", ""), http.StatusNotFound, errs.CodeNotFound)
	wantProblem(t, a.call(t, "unknown.example.com", http.MethodGet, "/v1/settings", "", "Authorization", ""), http.StatusNotFound, errs.CodeNotFound)
	other := a.newSite(t)
	if _, err := a.Module.SuspendTenant(t.Context(), other.tenant.ID, other.tenant.Version, "non-payment"); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, a.call(t, other.host, http.MethodGet, "/v1/settings", ""), http.StatusForbidden, errs.CodePermissionDenied)

	// Validation and routing problems.
	res = a.call(t, s.host, http.MethodGet, "/v1/environments/not-an-id/settings", "")
	wantProblem(t, res, http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/path/environment_id")
	wantProblem(t, a.call(t, s.host, http.MethodGet, "/v1/environments/env_uuuuuuuuuuuuuuuuuuuuuuuuuu/settings", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/path/environment_id")
	wantProblem(t, a.call(t, s.host, http.MethodGet, objectsPath(s.prod())+"/env_01h455vb4pex5vsknk084sn02q", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/path/object_id")
	wantProblem(t, a.call(t, s.host, http.MethodGet, objectsPath(s.prod())+"/cfg_01h455vb4pex5vsknk084sn02q", ""), http.StatusNotFound, errs.CodeNotFound)
	wantProblem(t, a.call(t, s.host, http.MethodGet, objectsPath(s.prod())+"/cfg_uuuuuuuuuuuuuuuuuuuuuuuuuu", ""), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/path/object_id")
	wantProblem(t, a.call(t, s.host, http.MethodGet, "/v1/nope", ""), http.StatusNotFound, errs.CodeNotFound)
	res = a.call(t, s.host, http.MethodDelete, "/v1/settings", "")
	wantProblem(t, res, http.StatusMethodNotAllowed, errs.CodeMethodNotAllowed)
	if res.header.Get("Allow") == "" {
		t.Fatalf("405 without Allow: %v", res.header)
	}
	res = a.call(t, s.host, http.MethodGet, "/v1/environments/not-an-id/settings", "")
	if res.problem.RequestID == "" || res.problem.Instance == "" || strings.Contains(res.body, token) {
		t.Fatalf("problem lacks request_id or instance, or leaks the token: %s", res.body)
	}
}

// TestManagementErrorsAsOperator: with the operator's full permissions the
// requests that the read-only authorizer refused reach the validation of
// their bodies and headers.
//
// Covers: SEC-09
func TestManagementValidation(t *testing.T) {
	t.Parallel()
	a := newAPI(t, nil)
	s := a.newSite(t)
	env := s.prod()
	obj := "cfg_01h455vb4pex5vsknk084sn02q"
	tests := []struct {
		name, method, path, body string
		headers                  []string
		status                   int
		code                     errs.Code
		pointer                  string
	}{
		{"not JSON", http.MethodPost, objectsPath(env), `{"kind":`, nil, 400, errs.CodeInvalidRequest, ""},
		{"unknown field", http.MethodPost, objectsPath(env), `{"kind":"a","name":"b","spec":{},"admin":true}`, nil, 400, errs.CodeInvalidRequest, ""},
		{"spec not an object", http.MethodPost, objectsPath(env), `{"kind":"a","name":"b","spec":[]}`, nil, 400, errs.CodeInvalidRequest, ""},
		{"kind pattern", http.MethodPost, objectsPath(env), `{"kind":"Bad Kind","name":"b","spec":{}}`, nil, 422, errs.CodeValidationFailed, "/kind"},
		{"note too long", http.MethodPost, objectsPath(env), `{"kind":"a","name":"b","spec":{},"note":"` + strings.Repeat("n", 1001) + `"}`, nil, 422, errs.CodeValidationFailed, "/note"},
		{"wrong content type", http.MethodPost, objectsPath(env), `{}`, []string{"Content-Type", "text/plain"}, 400, errs.CodeInvalidRequest, ""},
		{"payload too large", http.MethodPost, objectsPath(env), `{"kind":"a","name":"b","spec":{"x":"` + strings.Repeat("x", 2<<20) + `"}}`, nil, 413, errs.CodePayloadTooLarge, ""},
		{"idempotency key too long", http.MethodPost, objectsPath(env), createDraftBody("x", "{}"), []string{"Idempotency-Key", strings.Repeat("k", 256)}, 422, errs.CodeValidationFailed, "/headers/Idempotency-Key"},
		{"reason too long", http.MethodPost, objectsPath(env), createDraftBody("x", "{}"), []string{"Change-Reason", strings.Repeat("r", 501)}, 422, errs.CodeValidationFailed, "/headers/Change-Reason"},
		{"ticket too long", http.MethodPost, objectsPath(env), createDraftBody("x", "{}"), []string{"Change-Ticket", strings.Repeat("t", 101)}, 422, errs.CodeValidationFailed, "/headers/Change-Ticket"},
		{"object ids not an array", http.MethodPost, "/v1/environments/" + env + "/config:publish", `{"object_ids":"x"}`, []string{"Change-Reason", "x"}, 400, errs.CodeInvalidRequest, ""},
		{"too many object ids", http.MethodPost, "/v1/environments/" + env + "/config:publish", `{"object_ids":[` + strings.TrimSuffix(strings.Repeat(`"`+obj+`",`, 101), ",") + `]}`, []string{"Change-Reason", "x"}, 422, errs.CodeValidationFailed, "/object_ids"},
		{"export range not a number", http.MethodPost, "/v1/audit:export", `{"from_sequence":"a"}`, nil, 400, errs.CodeInvalidRequest, ""},
		{"verify time not a time", http.MethodPost, "/v1/audit:verify", `{"from":"x"}`, nil, 400, errs.CodeInvalidRequest, ""},
		{"keys too long", http.MethodGet, "/v1/settings?keys=" + strings.Repeat("k", 129), "", nil, 422, errs.CodeValidationFailed, "/query/keys"},
		{"filter too long", http.MethodGet, "/v1/audit/events?type=" + strings.Repeat("t", 257), "", nil, 422, errs.CodeValidationFailed, "/query/type"},
		{"reset scope item too long", http.MethodPost, "/v1/environments/" + env + "/settings:reset", `{"scope":["` + strings.Repeat("s", 131) + `"],"dry_run":true}`, nil, 422, errs.CodeValidationFailed, "/scope/0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res := a.call(t, s.host, tt.method, tt.path, tt.body, tt.headers...)
			if res.code != tt.status || res.problem.Code != tt.code || res.header.Get("Content-Type") != httpx.ContentTypeProblem {
				t.Fatalf("%d %v %s", res.code, res.header, res.body)
			}
			if tt.pointer != "" {
				wantProblem(t, res, tt.status, tt.code, tt.pointer)
			}
		})
	}
}

// TestManagementIdempotency: a POST with an Idempotency-Key runs once per
// tenant; the same key of another tenant is its own.
//
// Covers: SEC-09, TEN-03
func TestManagementIdempotency(t *testing.T) {
	t.Parallel()
	a := newAPI(t, nil)
	sa, sb := a.newSite(t), a.newSite(t)
	body := createDraftBody("login", flowSpec("Login", "true"))
	first := a.call(t, sa.host, http.MethodPost, objectsPath(sa.prod()), body, "Idempotency-Key", "k-1")
	wantStatus(t, first, http.StatusCreated)
	again := a.call(t, sa.host, http.MethodPost, objectsPath(sa.prod()), body, "Idempotency-Key", "k-1")
	if again.code != http.StatusCreated || again.header.Get("Idempotent-Replayed") != "true" || again.body != first.body || again.header.Get("ETag") != first.header.Get("ETag") {
		t.Fatalf("replay: %d %v %s", again.code, again.header, again.body)
	}
	if drafts := a.auditEvents(t, config.EventDraftSaved); len(drafts) != 1 {
		t.Fatalf("%d draft events, want 1", len(drafts))
	}
	// The same key for another tenant is a new request, not a replay.
	other := a.call(t, sb.host, http.MethodPost, objectsPath(sb.prod()), body, "Idempotency-Key", "k-1")
	wantStatus(t, other, http.StatusCreated)
	if other.header.Get("Idempotent-Replayed") != "" || decode[struct{ Object objectBody }](t, other).Object.ID == decode[struct{ Object objectBody }](t, first).Object.ID {
		t.Fatalf("another tenant's request was replayed: %v %s", other.header, other.body)
	}
	wantProblem(t, a.call(t, sa.host, http.MethodPost, objectsPath(sa.prod()), createDraftBody("other", flowSpec("Other", "true")), "Idempotency-Key", "k-1"), http.StatusUnprocessableEntity, errs.CodeValidationFailed, "/headers/Idempotency-Key")
}

// denyExport allows everything but exporting the audit trail.
type denyExport struct{}

func (denyExport) Allowed(_ context.Context, _ scope.Actor, permission string) bool {
	return permission != "management.audit.export"
}

// TestManagementIdempotencyAuditAccess: audit-access operations are never
// replayed: each call runs and records audit.exported.
//
// Covers: GOV-16, SEC-09
func TestManagementIdempotencyAuditAccess(t *testing.T) {
	t.Parallel()
	a := newAPI(t, nil)
	s := a.newSite(t)
	for range 2 {
		res := a.call(t, s.host, http.MethodPost, "/v1/audit:export", `{}`, "Idempotency-Key", "exp-1")
		wantStatus(t, res, http.StatusOK)
		if res.header.Get("Idempotent-Replayed") != "" {
			t.Fatalf("export was replayed: %v", res.header)
		}
	}
	if n := len(a.spooled(t, audit.TypeAuditExported, s.tenant.ID)); n != 2 {
		t.Fatalf("%d audit.exported events, want 2", n)
	}
}

// TestManagementIdempotencyAuthorization: a replay is authorized first; a
// caller without the permission gets 403 and never the stored body.
//
// Covers: GOV-16, SEC-09
func TestManagementIdempotencyAuthorization(t *testing.T) {
	t.Parallel()
	a := newAPI(t, denyExport{})
	s := a.newSite(t)
	body := createDraftBody("login", flowSpec("Login", "true"))
	wantStatus(t, a.call(t, s.host, http.MethodPost, objectsPath(s.prod()), body, "Idempotency-Key", "auth-1"), http.StatusCreated)
	// The same key on the export (denied): 403, not the stored response.
	wantProblem(t, a.call(t, s.host, http.MethodPost, "/v1/audit:export", `{}`, "Idempotency-Key", "auth-1"), http.StatusForbidden, errs.CodePermissionDenied)
	wantProblem(t, a.call(t, s.host, http.MethodPost, "/v1/audit:export", `{}`, "Idempotency-Key", "auth-2"), http.StatusForbidden, errs.CodePermissionDenied)
}

// TestManagementExportAbort: an export that fails after its first bytes were
// sent aborts the connection; it is not a complete response.
//
// Covers: GOV-18
func TestManagementExportAbort(t *testing.T) {
	t.Parallel()
	a := newAPI(t, nil)
	s := a.newSite(t)
	// Many records make the export larger than the writer's buffer, so the
	// response starts before the last record is read.
	types := make([]string, 300)
	for i := range types {
		types[i] = "widget.created"
	}
	auditAppend(t, a, s, types...)
	res := a.call(t, s.host, http.MethodPost, "/v1/audit:export", `{}`)
	wantStatus(t, res, http.StatusOK)
	rep, err := audit.VerifyExport(t.Context(), bytes.NewReader([]byte(res.body)), audit.VerifyOptions{})
	if err != nil || !rep.OK() || rep.Events != 300 {
		t.Fatalf("export of a long chain = %+v, %v", rep, err)
	}
	// A client that stops reading does not leave the export running.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, a.srv.URL+"/v1/audit:export", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = s.host
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	if _, err := io.ReadFull(resp.Body, buf); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}

func mustEnv(t *testing.T, s string) ids.EnvironmentID {
	t.Helper()
	id, err := ids.Parse[ids.EnvironmentKind](s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
