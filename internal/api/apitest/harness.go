//go:build integration

package apitest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonyrejith/portun/internal/api/apimw"
	"github.com/antonyrejith/portun/internal/api/management"
	"github.com/antonyrejith/portun/internal/api/platform"
	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/config"
	"github.com/antonyrejith/portun/internal/modules/config/configtest"
	"github.com/antonyrejith/portun/internal/modules/tenancy"
	"github.com/antonyrejith/portun/internal/modules/tenancy/tenancytest"
	"github.com/antonyrejith/portun/internal/platform/db/dbtest"
	"github.com/antonyrejith/portun/internal/platform/db/migrate"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/httpx"
	"github.com/antonyrejith/portun/internal/platform/idempotency"
	"github.com/antonyrejith/portun/internal/platform/keystore"
	"github.com/antonyrejith/portun/internal/platform/outbox"
	"github.com/antonyrejith/portun/internal/platform/scope"
)

// OperatorToken is the bootstrap operator token of the harness.
const OperatorToken = "apitest-operator-token-0123456789abcdef"

// Main runs a test package of the matrices against a database with every
// migration set the two APIs need. Call it from TestMain.
func Main(m *testing.M) int {
	return dbtest.Main(m, dbtest.Options{Sets: []migrate.Set{
		outbox.Migrations(), keystore.Migrations(), audit.StoreMigrations(), tenancy.Migrations(), config.Migrations(), idempotency.Migrations(),
	}})
}

// denyHeader asks the harness's authorizer to refuse one permission for the
// request; it is test-only and read by the harness, never by the APIs.
const denyHeader = "X-Apitest-Deny-Permission"

type denyKey struct{}

// authorizer is the Authorizer of the harness: the actor holds every
// permission except the one the request asked to lose.
type authorizer struct{}

func (authorizer) Allowed(ctx context.Context, actor scope.Actor, permission string) bool {
	if denied, _ := ctx.Value(denyKey{}).(string); denied != "" && denied == permission {
		return false
	}
	return apimw.OperatorAuthorizer{}.Allowed(ctx, actor, permission)
}

// withDeny copies the deny header into the request context.
func withDeny(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.Header.Get(denyHeader); p != "" {
			r = r.WithContext(context.WithValue(r.Context(), denyKey{}, p))
		}
		next.ServeHTTP(w, r)
	})
}

// Harness is the Platform and Management APIs on one real database behind an
// httptest.Server, with the middleware of a production server. Every row
// written is reconciled against the audit records when the test ends
// (tenancytest.Fixture).
type Harness struct {
	*tenancytest.Fixture
	// Config is the configuration module the Management API serves.
	Config *config.Module
	// URL is the base URL of the server.
	URL string

	spoolMu sync.Mutex
}

// NewHarness returns a Harness. The server stops when the test ends.
func NewHarness(t *testing.T) *Harness {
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
		DB: f.Env.DB, Auditor: f.Stack.Auditor, Registry: reg, InstanceID: "apitest", PollInterval: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := idempotency.New(idempotency.Config{DB: f.Env.DB})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(OperatorToken))
	auth := apimw.AuthConfig{OperatorTokenSHA256: hex.EncodeToString(sum[:])}
	plat, err := platform.New(platform.Deps{Tenancy: f.Module, Config: cfg, Auth: auth, Authorizer: authorizer{}, Idempotency: store})
	if err != nil {
		t.Fatal(err)
	}
	mgmt, err := management.New(management.Deps{
		Tenancy: f.Module, Config: cfg, Audit: audit.NewSearch(f.Env.DB, f.Stack.Auditor), PlatformDatabaseURL: f.Env.PlatformURL,
		Auth: auth, Authorizer: authorizer{}, Idempotency: store,
	})
	if err != nil {
		t.Fatal(err)
	}
	rt := httpx.NewRouter()
	rt.Handle(platform.Prefix, plat)
	rt.Handle(management.Prefix, mgmt)
	logger := slog.New(slog.DiscardHandler)
	srv := httptest.NewServer(httpx.Chain(rt,
		httpx.Recover(logger), httpx.RequestID(httpx.RequestIDConfig{}), httpx.AccessLog(logger), httpx.MaxBytes(1<<20), withDeny))
	t.Cleanup(srv.Close)
	return &Harness{Fixture: f, Config: cfg, URL: srv.URL}
}

// Request is one HTTP request of a fixture.
type Request struct {
	Method string
	// Path is the path with its query.
	Path string
	// Host is the Host header: the tenant's host for the Management API;
	// empty for the Platform API.
	Host string
	Body string
	// Header holds the request headers (Content-Type defaults to
	// application/json when there is a body).
	Header map[string]string
}

// With returns a copy of r with the header set.
func (r Request) With(name, value string) Request {
	h := make(map[string]string, len(r.Header)+1)
	for k, v := range r.Header {
		h[k] = v
	}
	h[name] = value
	r.Header = h
	return r
}

// Result is a response.
type Result struct {
	Code    int
	Header  http.Header
	Body    string
	Problem httpx.Problem
}

// RequestID is the X-Request-Id of the response.
func (r Result) RequestID() string { return r.Header.Get(httpx.HeaderRequestID) }

// IsProblem reports whether the response is a problem document with the
// status and code.
func (r Result) IsProblem(status int, code errs.Code) bool {
	return r.Code == status && r.Problem.Code == code && strings.HasPrefix(r.Header.Get("Content-Type"), httpx.ContentTypeProblem)
}

// Option changes how Do sends a request.
type Option func(*sendOptions)

type sendOptions struct {
	deny      string
	token     string
	anonymous bool
	host      *string
}

// Deny makes the actor lose one permission (all others are granted).
func Deny(permission string) Option { return func(o *sendOptions) { o.deny = permission } }

// Anonymous sends no credentials.
func Anonymous() Option { return func(o *sendOptions) { o.anonymous = true } }

// Token sends a bearer token other than the operator's.
func Token(token string) Option { return func(o *sendOptions) { o.token = token } }

// OnHost sends the request to another host than the request's.
func OnHost(host string) Option { return func(o *sendOptions) { o.host = &host } }

// Do sends r with the operator token (see the options) and returns the
// response.
func (h *Harness) Do(tb testing.TB, r Request, opts ...Option) Result {
	tb.Helper()
	o := sendOptions{token: OperatorToken}
	for _, opt := range opts {
		opt(&o)
	}
	req, err := http.NewRequestWithContext(tb.Context(), r.Method, h.URL+r.Path, strings.NewReader(r.Body))
	if err != nil {
		tb.Fatal(err)
	}
	host := r.Host
	if o.host != nil {
		host = *o.host
	}
	if host != "" {
		req.Host = host
	}
	if !o.anonymous {
		req.Header.Set("Authorization", "Bearer "+o.token)
	}
	if r.Body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.Header {
		req.Header.Set(k, v)
	}
	if o.deny != "" {
		req.Header.Set(denyHeader, o.deny)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		tb.Fatalf("%s %s: %v", r.Method, r.Path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		tb.Fatal(err)
	}
	res := Result{Code: resp.StatusCode, Header: resp.Header, Body: string(b)}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), httpx.ContentTypeProblem) {
		if err := json.Unmarshal(b, &res.Problem); err != nil {
			tb.Fatalf("problem body: %v: %s", err, b)
		}
	}
	return res
}

// Must sends r and fails the test unless the response has the status.
func (h *Harness) Must(tb testing.TB, r Request, status int, opts ...Option) Result {
	tb.Helper()
	res := h.Do(tb, r, opts...)
	if res.Code != status {
		tb.Fatalf("%s %s: status %d, want %d: %s", r.Method, r.Path, res.Code, status, res.Body)
	}
	return res
}

// Decode decodes the body of a response.
func Decode[T any](tb testing.TB, r Result) T {
	tb.Helper()
	var v T
	if err := json.Unmarshal([]byte(r.Body), &v); err != nil {
		tb.Fatalf("decode %s: %v", r.Body, err)
	}
	return v
}

// spooled ships the spool and returns every event it has shipped. Parallel
// subtests share one spool.
func (h *Harness) spooled(tb testing.TB) []audit.Event {
	tb.Helper()
	h.spoolMu.Lock()
	defer h.spoolMu.Unlock()
	return h.Stack.Spooled(tb)
}
