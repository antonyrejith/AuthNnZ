package portun

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonyrejith/portun/internal/platform/httpx"
)

// testApp is an App with a real HTTP server, the given workers and closers
// that record their order.
func testApp(t *testing.T, shutdown time.Duration, workers []worker) (*App, *closeLog) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	logger := discardLogger()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	cfg := ServeConfig{ShutdownTimeout: shutdown}
	cfg.HTTP.ShutdownTimeout = shutdown
	app := &App{cfg: cfg, logger: logger, ln: ln, server: httpx.NewServer(cfg.HTTP, mux, logger), workers: workers}
	order := &closeLog{}
	for _, name := range []string{"first", "second", "third"} {
		app.onClose(name, func(context.Context) error { order.add(name); return nil })
	}
	return app, order
}

// closeLog records the order in which resources close.
type closeLog struct {
	mu    sync.Mutex
	names []string
}

func (l *closeLog) add(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.names = append(l.names, name)
}

func (l *closeLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.names, ",")
}

// runApp runs app and returns the channel of its result.
func runApp(ctx context.Context, app *App) chan error {
	done := make(chan error, 1)
	go func() { done <- app.Run(ctx) }()
	return done
}

func waitResult(t *testing.T, done chan error, within time.Duration) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(within):
		t.Fatalf("Run did not return within %s", within)
		return nil
	}
}

// TestRunShutdownOrder cancels a running app: the HTTP server stops first,
// the workers are canceled only afterwards, and the resources close in
// reverse order of their creation.
//
// Covers: GOV-01
func TestRunShutdownOrder(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var events []string
	record := func(e string) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, e)
	}
	started := make(chan struct{})
	var app *App
	w := worker{name: "loop", run: func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		// The server has stopped listening by the time workers are canceled.
		if c, err := (&net.Dialer{Timeout: 200 * time.Millisecond}).DialContext(context.WithoutCancel(ctx), "tcp", app.Addr().String()); err == nil {
			_ = c.Close()
			record("worker saw a live listener")
		}
		record("worker canceled")
		return nil
	}}
	app, order := testApp(t, 5*time.Second, []worker{w})
	ctx, cancel := context.WithCancel(t.Context())
	done := runApp(ctx, app)
	<-started
	resp, err := http.Get("http://" + app.Addr().String() + "/ping") //nolint:noctx // test request
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	cancel()
	if err := waitResult(t, done, 10*time.Second); err != nil {
		t.Fatalf("Run = %v", err)
	}
	if got := strings.Join(events, ","); got != "worker canceled" {
		t.Fatalf("events = %s", got)
	}
	if got := order.String(); got != "third,second,first" {
		t.Fatalf("close order = %s", got)
	}
}

// TestRunWorkerFailure shuts everything down, and reports the worker, when a
// worker fails or stops without being asked to.
//
// Covers: GOV-01
func TestRunWorkerFailure(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	tests := []struct {
		name string
		run  func(context.Context) error
		want string
	}{
		{"error", func(context.Context) error { return boom }, "failing worker: boom"},
		{"early nil", func(context.Context) error { return nil }, "failing worker: stopped unexpectedly"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			other := make(chan struct{})
			workers := []worker{
				{name: "failing worker", run: tt.run},
				{name: "bystander", run: func(ctx context.Context) error { <-ctx.Done(); close(other); return nil }},
			}
			app, order := testApp(t, 5*time.Second, workers)
			err := waitResult(t, runApp(t.Context(), app), 10*time.Second)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Run = %v, want %q", err, tt.want)
			}
			select {
			case <-other:
			default:
				t.Fatal("the other worker was not stopped")
			}
			if got := order.String(); got != "third,second,first" {
				t.Fatalf("resources closed: %s", got)
			}
		})
	}
}

// TestRunShutdownTimeout abandons a worker that ignores cancellation once
// the shutdown budget is spent, and still closes the resources.
//
// Covers: GOV-01
func TestRunShutdownTimeout(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	stuck := worker{name: "stuck", run: func(context.Context) error { <-release; return nil }}
	app, order := testApp(t, 300*time.Millisecond, []worker{stuck})
	ctx, cancel := context.WithCancel(t.Context())
	done := runApp(ctx, app)
	time.Sleep(100 * time.Millisecond)
	cancel()
	err := waitResult(t, done, 10*time.Second)
	if err == nil || !strings.Contains(err.Error(), "shutdown timed out") {
		t.Fatalf("Run = %v", err)
	}
	if got := order.String(); got != "third,second,first" {
		t.Fatalf("resources closed: %s", got)
	}
}

// TestCloseAllReportsFailures closes every resource even when one fails or
// hangs.
//
// Covers: GOV-01
func TestCloseAllReportsFailures(t *testing.T) {
	t.Parallel()
	app := &App{}
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	closed := make(chan string, 1)
	app.onClose("fine", func(context.Context) error { closed <- "fine"; return nil })
	app.onClose("hangs", func(context.Context) error { <-release; return nil })
	app.onClose("fails", func(context.Context) error { return errors.New("disk on fire") })
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	err := app.closeAll(ctx)
	if err == nil || !strings.Contains(err.Error(), "close fails: disk on fire") || !strings.Contains(err.Error(), "close hangs: did not finish in time") {
		t.Fatalf("closeAll = %v", err)
	}
	if len(closed) != 1 {
		t.Fatalf("the resources after a hanging one were not closed")
	}
	if err := app.closeAll(ctx); err != nil {
		t.Fatalf("a second closeAll = %v", err)
	}
}

// TestEvery calls the function on each tick and stops with the context.
//
// Covers: GOV-01
func TestEvery(t *testing.T) {
	t.Parallel()
	calls := make(chan struct{}, 16)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- every(10*time.Millisecond, func(context.Context) { calls <- struct{}{} })(ctx) }()
	<-calls
	<-calls
	cancel()
	if err := waitResult(t, done, 5*time.Second); err != nil {
		t.Fatal(err)
	}
}

// TestSpoolWritable reports a directory that cannot be written.
//
// Covers: GOV-01
func TestSpoolWritable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := spoolWritable(dir)(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".probe-*")); len(left) != 0 {
		t.Fatalf("probe files left behind: %v", left)
	}
	if err := spoolWritable(filepath.Join(dir, "missing"))(t.Context()); err == nil {
		t.Fatal("a missing directory is writable")
	}
}

// TestLoadTSARoots reads PEM roots and refuses a bad file.
//
// Covers: GOV-18
func TestLoadTSARoots(t *testing.T) {
	t.Parallel()
	if r, err := loadTSARoots(""); err != nil || r.pool != nil {
		t.Fatalf("no file: %+v, %v", r, err)
	}
	if _, err := loadTSARoots(filepath.Join(t.TempDir(), "missing.pem")); err == nil {
		t.Fatal("a missing file was accepted")
	}
	bad := filepath.Join(t.TempDir(), "bad.pem")
	if err := os.WriteFile(bad, []byte("not pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadTSARoots(bad); err == nil {
		t.Fatal("a file without certificates was accepted")
	}
}

// TestDefaultInstanceID is a valid bus name.
//
// Covers: GOV-01
func TestDefaultInstanceID(t *testing.T) {
	t.Parallel()
	if id := defaultInstanceID(); !instanceIDPattern.MatchString(id) {
		t.Fatalf("instance ID %q is not valid", id)
	}
}
