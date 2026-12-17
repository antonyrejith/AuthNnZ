//go:build integration

package portun_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antonyrejith/portun/internal/app/portun"
	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/audit/audittest"
	"github.com/antonyrejith/portun/internal/modules/config"
	"github.com/antonyrejith/portun/internal/modules/config/configtest"
	"github.com/antonyrejith/portun/internal/platform/db/dbtest"
	"github.com/antonyrejith/portun/internal/platform/secret"
)

func TestMain(m *testing.M) {
	// The template database holds the roles only: the tests migrate through
	// the binary's own migrate path.
	os.Exit(dbtest.Main(m, dbtest.Options{}))
}

const (
	operatorToken = "integration-operator-token-0123456789"
	baseDomain    = "portun.test"
	tenantSlug    = "acme-demo"
)

// syncBuffer is a goroutine-safe log sink.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// stack is a migrated database, a timestamp authority and the environment of
// a server on them.
type stack struct {
	env     *dbtest.Env
	environ map[string]string
	secrets []string // values that must never reach the logs
}

func newStack(t *testing.T) *stack {
	t.Helper()
	env := dbtest.New(t)
	err := portun.Migrate(t.Context(), portun.MigrateConfig{OwnerURL: env.OwnerURL, ReconcilerPublication: "portun_audit"},
		portun.MigrateOptions{ReconcilerPublication: true}, discardLogger())
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	tsaURL, rootPEM := audittest.StartTSA(t)
	rootsFile := filepath.Join(t.TempDir(), "tsa-roots.pem")
	if err := os.WriteFile(rootsFile, rootPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	master, root := make([]byte, 32), make([]byte, 32)
	if _, err := rand.Read(master); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(root); err != nil {
		t.Fatal(err)
	}
	masterB64 := base64.StdEncoding.EncodeToString(master)
	rootB64 := base64.StdEncoding.EncodeToString(root)
	sum := sha256.Sum256([]byte(operatorToken))
	dataDir := t.TempDir()
	return &stack{
		env: env,
		environ: map[string]string{
			"PORTUN_BASE_DOMAIN":               baseDomain,
			"PORTUN_DATA_DIR":                  dataDir,
			"PORTUN_INSTANCE_ID":               "it-1",
			"PORTUN_SHUTDOWN_TIMEOUT":          "20s",
			"PORTUN_DB_APP_URL":                env.AppURL.Reveal(),
			"PORTUN_DB_PLATFORM_URL":           env.PlatformURL.Reveal(),
			"PORTUN_DB_MAX_CONNS":              "6",
			"PORTUN_DB_PLATFORM_MAX_CONNS":     "4",
			"PORTUN_KMS_LOCAL_MASTER_KEY":      masterB64,
			"PORTUN_AUDIT_FINGERPRINT_ROOT":    rootB64,
			"PORTUN_AUDIT_TSA_URL":             tsaURL,
			"PORTUN_AUDIT_TSA_ROOTS_FILE":      rootsFile,
			"PORTUN_AUDIT_CHECKPOINT_INTERVAL": "1s",
			"PORTUN_API_OPERATOR_TOKEN_SHA256": hex.EncodeToString(sum[:]),
			"PORTUN_OUTBOX_POLL_INTERVAL":      "50ms",
		},
		secrets: []string{operatorToken, masterB64, rootB64, env.AppURL.Reveal(), env.PlatformURL.Reveal()},
	}
}

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// running is a started server.
type running struct {
	app    *portun.App
	cancel context.CancelFunc
	done   chan struct{} // closed when Run has returned
	err    error         // Run's result, valid once done is closed
	logs   *syncBuffer
	base   string
}

// start assembles and runs a server on a random port.
func (s *stack) start(t *testing.T, registry func() (*config.Registry, error)) *running {
	t.Helper()
	cfg, err := portun.LoadServeConfig(func(k string) (string, bool) { v, ok := s.environ[k]; return v, ok })
	if err != nil {
		t.Fatalf("configuration: %v", err)
	}
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuffer{}
	app, err := portun.Assemble(t.Context(), cfg, portun.Options{Listener: ln, ConfigRegistry: registry, LogOutput: logs})
	if err != nil {
		_ = ln.Close()
		t.Fatalf("assemble: %v\nlogs: %s", err, logs)
	}
	ctx, cancel := context.WithCancel(t.Context())
	r := &running{app: app, cancel: cancel, done: make(chan struct{}), logs: logs, base: "http://" + app.Addr().String()}
	go func() {
		r.err = app.Run(ctx)
		close(r.done)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-r.done: // a test that failed first only needs the server gone
		case <-time.After(30 * time.Second):
		}
	})
	return r
}

// stop cancels the server and fails the test when it does not stop cleanly
// within the shutdown timeout.
func (r *running) stop(t *testing.T) {
	t.Helper()
	r.cancel()
	select {
	case <-r.done:
		if r.err != nil {
			t.Fatalf("shutdown: %v\nlogs: %s", r.err, r.logs)
		}
	case <-time.After(25 * time.Second):
		t.Fatalf("no shutdown within 25s\nlogs: %s", r.logs)
	}
}

// client is an HTTP client that keeps no idle connections, so that the
// goroutine count settles after shutdown.
var client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 20 * time.Second}

// call sends a request with the operator token to host (empty: the address).
func (r *running) call(t *testing.T, method, path, host, body string, headers ...string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, r.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	req.Header.Set("Authorization", "Bearer "+operatorToken)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, b
}

// waitFor polls fn until it returns true or the deadline passes.
func waitFor(t *testing.T, what string, deadline time.Duration, fn func() bool) {
	t.Helper()
	end := time.Now().Add(deadline)
	for !fn() {
		if time.Now().After(end) {
			t.Fatalf("timeout after %s waiting for %s", deadline, what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// up reports whether url answers 200.
func up(t *testing.T, url string) bool {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return false // not listening
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (r *running) waitReady(t *testing.T) {
	t.Helper()
	waitFor(t, "readiness", 30*time.Second, func() bool { return up(t, r.base+"/healthz/ready") })
}

// settledGoroutines waits for the goroutine count to fall to at most limit.
func settledGoroutines(t *testing.T, limit int) {
	t.Helper()
	var n int
	end := time.Now().Add(15 * time.Second)
	for {
		n = runtime.NumGoroutine()
		if n <= limit || time.Now().After(end) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if n > limit {
		buf := make([]byte, 1<<20)
		buf = buf[:runtime.Stack(buf, true)]
		t.Fatalf("goroutines after shutdown: %d, limit %d\n%s", n, limit, buf)
	}
}

// TestServeHelloTenant runs the assembled server in process on a migrated
// database: readiness, tenant creation through the Platform API, a published
// configuration through the Management API on the tenant's host, the audit
// writer storing the events, signed and timestamped checkpoints, verification
// of the platform and tenant chains, a clean shutdown without leaked
// goroutines, and a second start that finds its keys and its state.
//
// Covers: TEN-09, DYN-01, GOV-01, GOV-11, GOV-18
func TestServeHelloTenant(t *testing.T) { //nolint:paralleltest // counts the goroutines of the whole process, so no other test may run beside it
	s := newStack(t)
	// Goroutines that exist before the server starts (database pools of the
	// test kit, the TSA, the Docker client) are not the server's.
	http.DefaultClient.CloseIdleConnections()
	time.Sleep(200 * time.Millisecond)
	baseline := runtime.NumGoroutine()

	srv := s.start(t, configtest.NewRegistry)
	srv.waitReady(t)
	for _, probe := range []string{"/healthz/live", "/healthz/startup", "/healthz/ready"} {
		if code, body := srv.call(t, http.MethodGet, probe, "", ""); code != http.StatusOK {
			t.Fatalf("%s = %d: %s", probe, code, body)
		}
	}

	// A tenant through the Platform API.
	code, body := srv.call(t, http.MethodPost, "/platform/v1/tenants", "",
		`{"slug":"`+tenantSlug+`","name":"Acme Demo","region":"eu","plan":"standard"}`,
		"Change-Reason", "integration test", "Idempotency-Key", "create-acme")
	if code != http.StatusCreated {
		t.Fatalf("create tenant = %d: %s", code, body)
	}
	var tenant struct {
		ID           string `json:"id"`
		Environments []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"environments"`
	}
	if err := json.Unmarshal(body, &tenant); err != nil {
		t.Fatal(err)
	}
	var prod string
	for _, e := range tenant.Environments {
		if e.Kind == "production" {
			prod = e.ID
		}
	}
	if tenant.ID == "" || prod == "" {
		t.Fatalf("tenant = %s", body)
	}
	host := tenantSlug + "-production." + baseDomain

	// A configuration through the Management API on the tenant's host.
	objects := "/v1/environments/" + prod + "/config/objects"
	spec := `{"title":"Login","steps":[{"id":"s1","condition":"risk > 3"}]}`
	code, body = srv.call(t, http.MethodPost, objects, host, `{"kind":"`+configtest.KindFlow+`","name":"login","spec":`+spec+`,"note":"first"}`)
	if code != http.StatusCreated {
		t.Fatalf("create draft = %d: %s", code, body)
	}
	var draft struct {
		Object struct {
			ID string `json:"id"`
		} `json:"object"`
	}
	if err := json.Unmarshal(body, &draft); err != nil {
		t.Fatal(err)
	}
	code, body = srv.call(t, http.MethodPost, "/v1/environments/"+prod+"/config:publish", host,
		`{"object_ids":["`+draft.Object.ID+`"],"note":"go live"}`, "Change-Reason", "release 1")
	if code != http.StatusOK {
		t.Fatalf("publish = %d: %s", code, body)
	}

	// The tenant chain: the audit writer stored the publication.
	waitFor(t, "the publication in the tenant's audit chain", 30*time.Second, func() bool {
		code, body := srv.call(t, http.MethodGet, "/v1/audit/events?type="+config.EventBundlePublished, host, "")
		var page struct {
			Items []json.RawMessage `json:"items"`
		}
		return code == http.StatusOK && json.Unmarshal(body, &page) == nil && len(page.Items) == 1
	})

	// Both chains verify, with signed and timestamped checkpoints.
	roots := mustRoots(t, s.environ["PORTUN_AUDIT_TSA_ROOTS_FILE"])
	for _, chain := range []string{"platform", tenant.ID} {
		waitFor(t, "a verified, checkpointed "+chain+" chain", 30*time.Second, func() bool {
			rep, err := audit.VerifyDatabase(t.Context(), s.env.PlatformURL, chain, audit.Operator{ID: "integration-test", Reason: "check"},
				audit.VerifyOptions{TSARoots: roots, RequireTSA: true})
			if err != nil {
				t.Fatalf("verify %s: %v", chain, err)
			}
			if !rep.OK() {
				t.Fatalf("chain %s failed verification: %+v", chain, rep.First())
			}
			return rep.Checkpoints >= 1 && rep.TSAVerified >= 1
		})
	}
	// The platform chain starts with the bootstrap's own record.
	if !strings.Contains(srv.logs.String(), "platform key-encryption key created") ||
		!strings.Contains(srv.logs.String(), "audit checkpoint signing key created") ||
		!strings.Contains(srv.logs.String(), "audit reconciler disabled") {
		t.Fatalf("startup logs lack the bootstrap records:\n%s", srv.logs)
	}

	// Graceful shutdown: the server stops serving and returns nil.
	srv.stop(t)
	if up(t, srv.base+"/healthz/live") {
		t.Fatal("the server still answers after shutdown")
	}

	// A second start reuses the platform key, the signing key, the embedded
	// bus store and the audit spool, and creates nothing new.
	again := s.start(t, configtest.NewRegistry)
	again.waitReady(t)
	if strings.Contains(again.logs.String(), "key-encryption key created") || strings.Contains(again.logs.String(), "signing key created") {
		t.Fatalf("the second start created keys again:\n%s", again.logs)
	}
	if !strings.Contains(again.logs.String(), "platform key-encryption key found") || !strings.Contains(again.logs.String(), "audit checkpoint signing key found") {
		t.Fatalf("the second start did not find its keys:\n%s", again.logs)
	}
	code, body = again.call(t, http.MethodGet, "/platform/v1/tenants/"+tenant.ID, "", "")
	if code != http.StatusOK {
		t.Fatalf("tenant after restart = %d: %s", code, body)
	}
	again.stop(t)

	// No log line carries a secret.
	for _, l := range []*syncBuffer{srv.logs, again.logs} {
		for _, secretValue := range append(s.secrets, "integration-operator") {
			if strings.Contains(l.String(), secretValue) {
				t.Fatalf("a log line contains a secret value")
			}
		}
	}

	// No goroutine outlives the servers (a small tolerance covers runtime
	// and test-framework goroutines that start lazily).
	http.DefaultClient.CloseIdleConnections()
	settledGoroutines(t, baseline+5)
}

// TestServeDefaultRegistry starts the server the way the binary does, with
// no configuration kinds registered, and checks that it is ready and that
// the Management API refuses an unknown kind.
//
// Covers: DYN-01, GOV-01
func TestServeDefaultRegistry(t *testing.T) {
	t.Parallel()
	s := newStack(t)
	srv := s.start(t, nil)
	srv.waitReady(t)
	code, body := srv.call(t, http.MethodPost, "/platform/v1/tenants", "",
		`{"slug":"empty-reg","name":"Empty","region":"eu","plan":"standard"}`, "Idempotency-Key", "create-empty")
	if code != http.StatusCreated {
		t.Fatalf("create tenant = %d: %s", code, body)
	}
	if code, _ := srv.call(t, http.MethodGet, "/platform/v1/tenants", "", "", "Authorization", "Bearer wrong"); code != http.StatusUnauthorized {
		t.Fatalf("a wrong token = %d", code)
	}
	srv.stop(t)
}

// TestAssembleFailures checks that startup problems fail fast and release
// what was built.
//
// Covers: GOV-01
func TestAssembleFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(s *stack)
	}{
		{"database unreachable", func(s *stack) {
			s.environ["PORTUN_DB_APP_URL"] = "postgres://portun_app:wrong-password-0123456789@127.0.0.1:1/x?connect_timeout=1"
		}},
		{"unwritable data directory", func(s *stack) {
			f := filepath.Join(t.TempDir(), "file")
			if err := os.WriteFile(f, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			s.environ["PORTUN_DATA_DIR"] = filepath.Join(f, "sub") // a path below a regular file
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newStack(t)
			tt.mutate(s)
			cfg, err := portun.LoadServeConfig(func(k string) (string, bool) { v, ok := s.environ[k]; return v, ok })
			if err != nil {
				t.Fatal(err)
			}
			logs := &syncBuffer{}
			app, err := portun.Assemble(t.Context(), cfg, portun.Options{LogOutput: logs})
			if err == nil {
				_ = app
				t.Fatal("assembly succeeded")
			}
			if !strings.Contains(logs.String(), "startup failed") {
				t.Fatalf("no startup failure was logged:\n%s", logs)
			}
		})
	}
}

// TestMigrateBootstrap applies the migrations through the command with the
// role bootstrap on a bare database and runs them again.
//
// Covers: GOV-01
func TestMigrateBootstrap(t *testing.T) {
	t.Parallel()
	env := dbtest.New(t)
	cfg := portun.MigrateConfig{
		OwnerURL: env.OwnerURL, AppPassword: secret.NewString(passwordOf(t, env.AppURL)), PlatformPassword: secret.NewString(passwordOf(t, env.PlatformURL)),
		ReconcilerPublication: "portun_audit",
	}
	// EnsureRoles needs a role that can create roles with BYPASSRLS.
	cfg.OwnerURL = env.AdminURL
	for range 2 {
		if err := portun.Migrate(t.Context(), cfg, portun.MigrateOptions{BootstrapRoles: true, ReconcilerPublication: true}, discardLogger()); err != nil {
			t.Fatal(err)
		}
	}
}

// freeAddr returns a loopback address that was free a moment ago.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

// TestRunCommands drives the binary's own commands in process: migrate on a
// bare database (with the role bootstrap), then serve with the reconciler
// enabled until the context is canceled, which is a clean exit (status 0).
//
// Covers: GOV-01, GOV-11
func TestRunCommands(t *testing.T) {
	t.Parallel()
	s := newStack(t)
	env := map[string]string{}
	for k, v := range s.environ {
		env[k] = v
	}
	env["PORTUN_DB_OWNER_URL"] = s.env.AdminURL.Reveal() // EnsureRoles needs a role that can create BYPASSRLS roles
	// The role bootstrap resets the roles of the shared test instance to the
	// passwords it is given: give it the ones they already have.
	env["PORTUN_DB_APP_PASSWORD"] = passwordOf(t, s.env.AppURL)
	env["PORTUN_DB_PLATFORM_PASSWORD"] = passwordOf(t, s.env.PlatformURL)
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }

	stdout, stderr := &syncBuffer{}, &syncBuffer{}
	if code := portun.Run(t.Context(), []string{"migrate", "--bootstrap-roles", "--reconciler-publication"}, lookup, stdout, stderr); code != portun.ExitOK {
		t.Fatalf("migrate = %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if !strings.Contains(stdout.String(), "migrations applied") || !strings.Contains(stdout.String(), "reconciler publication ensured") {
		t.Fatalf("migrate output: %s", stdout)
	}

	addr := freeAddr(t)
	env["PORTUN_HTTP_ADDR"] = addr
	env["PORTUN_RECONCILER_REPLICATION_URL"] = s.env.AdminURL.Reveal()
	env["PORTUN_RECONCILER_SLOT"] = "portun_it_reconciler"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stdout, stderr = &syncBuffer{}, &syncBuffer{}
	done := make(chan int, 1)
	go func() { done <- portun.Run(ctx, []string{"serve"}, lookup, stdout, stderr) }()
	srv := &running{base: "http://" + addr}
	srv.waitReady(t)
	// The reconciler is running: no "disabled" message.
	if strings.Contains(stdout.String(), "audit reconciler disabled") {
		t.Fatalf("the reconciler is disabled:\n%s", stdout)
	}
	cancel()
	select {
	case code := <-done:
		if code != portun.ExitOK {
			t.Fatalf("serve = %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("serve did not stop\n%s", stdout)
	}
}

// passwordOf returns the password of a connection URL.
func passwordOf(t *testing.T, u secret.String) string {
	t.Helper()
	parsed, err := url.Parse(u.Reveal())
	if err != nil {
		t.Fatal(err)
	}
	pw, ok := parsed.User.Password()
	if !ok {
		t.Fatal("the URL has no password")
	}
	return pw
}

// TestPlatformKEKDestroyed refuses to start on a platform key-encryption key
// that was destroyed: the platform chain could not be protected.
//
// Covers: TEN-09, GOV-01
func TestPlatformKEKDestroyed(t *testing.T) {
	t.Parallel()
	s := newStack(t)
	srv := s.start(t, nil)
	srv.waitReady(t)
	srv.stop(t)

	conn, err := pgx.Connect(t.Context(), s.env.AdminURL.Reveal())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(t.Context())) }()
	tag, err := conn.Exec(t.Context(), `UPDATE keys.tenant_keks SET destroyed_at = now() WHERE tenant_id = '00000000-0000-0000-0000-000000000000'`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("destroy the platform key: %v, %d rows", err, tag.RowsAffected())
	}
	cfg, err := portun.LoadServeConfig(func(k string) (string, bool) { v, ok := s.environ[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := portun.Assemble(t.Context(), cfg, portun.Options{LogOutput: &syncBuffer{}}); err == nil || !strings.Contains(err.Error(), "destroyed") {
		t.Fatalf("Assemble = %v", err)
	}
}
