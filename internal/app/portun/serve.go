package portun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/antonyrejith/portun/internal/api/apimw"
	"github.com/antonyrejith/portun/internal/api/management"
	"github.com/antonyrejith/portun/internal/api/platform"
	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/config"
	"github.com/antonyrejith/portun/internal/modules/tenancy"
	"github.com/antonyrejith/portun/internal/platform/bus"
	"github.com/antonyrejith/portun/internal/platform/db"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/httpx"
	"github.com/antonyrejith/portun/internal/platform/idempotency"
	"github.com/antonyrejith/portun/internal/platform/keystore"
	"github.com/antonyrejith/portun/internal/platform/kms"
	plog "github.com/antonyrejith/portun/internal/platform/log"
	"github.com/antonyrejith/portun/internal/platform/outbox"
	"github.com/antonyrejith/portun/internal/platform/secret"
	"github.com/antonyrejith/portun/internal/platform/telemetry"
	"github.com/antonyrejith/portun/internal/platform/version"
)

const (
	// idempotencyPurgeInterval is how often expired idempotency records are
	// removed.
	idempotencyPurgeInterval = 10 * time.Minute

	// pendingDestroyInterval is how often KMS key destructions left pending
	// by a tenant deletion are retried.
	pendingDestroyInterval = time.Minute
	// closeGrace is the least time the resources get to close, even when the
	// graceful shutdown used up its budget.
	closeGrace = 2 * time.Second
	// checkTimeout bounds each health check.
	checkTimeout = 2 * time.Second
)

// Options are the injection points of Serve. The zero value is what the
// binary uses.
type Options struct {
	// Listener serves HTTP; nil listens on the configured address.
	Listener net.Listener
	// ConfigRegistry returns the configuration kinds and settings; nil
	// means an empty registry (B0 has no kinds of its own; later modules
	// register theirs here).
	ConfigRegistry func() (*config.Registry, error)
	// Logger replaces the JSON logger written to LogOutput.
	Logger *slog.Logger
	// LogOutput is where the JSON log goes; os.Stdout when nil.
	LogOutput io.Writer
}

// worker is a long-running task of the process.
type worker struct {
	name string
	run  func(ctx context.Context) error
}

// closer releases a resource at shutdown.
type closer struct {
	name string
	fn   func(ctx context.Context) error
}

// App is an assembled server. Run starts it.
type App struct {
	cfg     ServeConfig
	logger  *slog.Logger
	ln      net.Listener
	server  *httpx.Server
	workers []worker
	closers []closer
}

// Serve assembles the server from cfg and runs it until ctx is canceled or a
// worker fails. It returns nil after a clean shutdown.
func Serve(ctx context.Context, cfg ServeConfig, opts Options) error {
	app, err := Assemble(ctx, cfg, opts)
	if err != nil {
		return err
	}
	return app.Run(ctx)
}

// Assemble builds every component in startup order (see the package
// documentation) and returns the App. On failure it releases what it built.
func Assemble(ctx context.Context, cfg ServeConfig, opts Options) (*App, error) {
	a := &App{cfg: cfg}
	if err := a.build(ctx, opts); err != nil {
		a.logger.ErrorContext(ctx, "startup failed", slog.String("error", err.Error()))
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeGrace)
		defer cancel()
		_ = a.closeAll(cctx)
		return nil, err
	}
	return a, nil
}

func (a *App) onClose(name string, fn func(ctx context.Context) error) {
	a.closers = append(a.closers, closer{name: name, fn: fn})
}

func (a *App) addWorker(name string, run func(ctx context.Context) error) {
	a.workers = append(a.workers, worker{name: name, run: run})
}

// parts are the components the startup stages build, in order.
type parts struct {
	tel           *telemetry.Telemetry
	d             *db.DB
	ring          keyring
	b             *bus.Bus
	keys          *keystore.Store
	spool         *audit.Spool
	auditor       *audit.Auditor
	checkpointKey kms.KeyRef
	tn            *tenancy.Module
	cfgMod        *config.Module
	idem          *idempotency.Store
	roots         tsaRoots
}

// build is the startup sequence (see the package documentation).
func (a *App) build(ctx context.Context, opts Options) error {
	if err := a.initLogger(ctx, opts); err != nil {
		return err
	}
	p := &parts{}
	for _, stage := range []func(context.Context, *parts) error{
		a.startTelemetry, a.openStores, a.connectBus, a.setupAudit,
	} {
		if err := stage(ctx, p); err != nil {
			return err
		}
	}
	if err := a.createModules(p, opts); err != nil {
		return err
	}
	if err := a.setupHTTP(ctx, p, opts.Listener); err != nil {
		return err
	}
	return a.buildWorkers(p)
}

// initLogger builds the logger of the process.
func (a *App) initLogger(ctx context.Context, opts Options) error {
	cfg := a.cfg
	level, err := plog.ParseLevel(cfg.LogLevel)
	if err != nil {
		a.logger = slog.New(slog.DiscardHandler)
		return err //nolint:wrapcheck // already an *errs.Error
	}
	logger := opts.Logger
	if logger == nil {
		out := opts.LogOutput
		if out == nil {
			out = os.Stdout
		}
		logger = plog.New(out, level)
	}
	a.logger = logger.With(slog.String("service", "portun"), slog.String("instance_id", cfg.InstanceID))
	vi := version.Get()
	a.logger.InfoContext(ctx, "starting", slog.String("version", vi.Version), slog.String("commit", vi.Commit))
	return nil
}

func (a *App) startTelemetry(ctx context.Context, p *parts) error {
	tel, err := telemetry.Setup(ctx, a.cfg.Telemetry, a.logger)
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	tel.Install() //nolint:contextcheck // sets the process-wide OpenTelemetry globals
	a.onClose("telemetry", tel.Shutdown)
	p.tel = tel
	return nil
}

// openStores opens the database and the KMS.
func (a *App) openStores(ctx context.Context, p *parts) error {
	d, err := db.Open(ctx, a.cfg.DB, a.logger)
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	a.onClose("database", func(context.Context) error { d.Close(); return nil })
	p.d = d
	p.ring, err = newKeyring(ctx, a.cfg.KMS)
	return err
}

func (a *App) connectBus(ctx context.Context, p *parts) error {
	b, err := bus.Connect(ctx, a.cfg.Bus, a.logger)
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	a.onClose("bus", b.Close)
	p.b = b
	return b.EnsureStreams(ctx) //nolint:wrapcheck // already an *errs.Error
}

// setupAudit builds the key store, the spool and the Auditor and creates the
// keys the audit trail needs (see the package documentation, Bootstrap).
func (a *App) setupAudit(ctx context.Context, p *parts) error {
	cfg := a.cfg
	p.keys = keystore.New(p.ring.kms, keystore.Config{})
	reg := audit.NewRegistry()
	if err := registerEvents(reg); err != nil {
		return err
	}
	spool, err := audit.OpenSpool(audit.SpoolConfig{Dir: cfg.Audit.SpoolDir, MaxBytes: cfg.Audit.SpoolMaxBytes}, p.b, a.logger)
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	a.onClose("audit spool", func(context.Context) error { return spool.Close() })
	p.spool = spool
	root, err := decodeFingerprintRoot(cfg.Audit.FingerprintRoot)
	if err != nil {
		return err
	}
	p.auditor, err = audit.New(audit.Deps{
		DB: p.d, Registry: reg, Keystore: p.keys, Spool: spool, FingerprintRoot: secret.NewBytes(root),
		Origin: audit.Origin{Service: "portun", Region: cfg.Region, Cell: cfg.Cell}, Logger: a.logger,
	})
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	if err := ensurePlatformKEK(ctx, p.d, p.auditor, p.keys, a.logger); err != nil {
		return err
	}
	p.checkpointKey, err = p.ring.ensureCheckpointKey(ctx, a.logger)
	return err
}

// createModules builds the business modules and the idempotency store.
func (a *App) createModules(p *parts, opts Options) error {
	cfg := a.cfg
	var err error
	p.tn, err = tenancy.New(tenancy.Deps{
		DB: p.d, Auditor: p.auditor, Keys: p.keys, BaseDomain: cfg.BaseDomain,
		ExportDir: filepath.Join(cfg.DataDir, "exports"), Logger: a.logger,
	})
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	a.onClose("tenancy", p.tn.Close)
	registry, err := newConfigRegistry(opts)
	if err != nil {
		return err
	}
	p.cfgMod, err = config.New(config.Deps{
		DB: p.d, Auditor: p.auditor, Bus: p.b, Registry: registry, InstanceID: cfg.InstanceID, Logger: a.logger,
	})
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	p.idem, err = idempotency.New(idempotency.Config{DB: p.d, Logger: a.logger})
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	p.roots, err = loadTSARoots(cfg.Audit.TSARootsFile)
	return err
}

// setupHTTP builds the handler, listens and creates the server.
func (a *App) setupHTTP(ctx context.Context, p *parts, ln net.Listener) error {
	handler, err := a.buildHTTP(p)
	if err != nil {
		return err
	}
	if ln == nil {
		ln, err = (&net.ListenConfig{}).Listen(ctx, "tcp", a.cfg.HTTP.Addr)
		if err != nil {
			return errs.Wrap(errs.CodeUnavailable, err, "listen on the HTTP address")
		}
	}
	a.ln = ln
	a.onClose("http listener", func(context.Context) error { _ = ln.Close(); return nil })
	a.server = httpx.NewServer(a.cfg.HTTP, handler, a.logger)
	return nil
}

func newConfigRegistry(opts Options) (*config.Registry, error) {
	if opts.ConfigRegistry == nil {
		return config.NewRegistry(), nil
	}
	return opts.ConfigRegistry()
}

// buildHTTP assembles the router, the API handlers, the health endpoints and
// the middleware chain.
func (a *App) buildHTTP(h *parts) (http.Handler, error) {
	cfg := a.cfg
	auth := apimw.AuthConfig{OperatorTokenSHA256: cfg.API.OperatorTokenSHA256}
	platformAPI, err := platform.New(platform.Deps{Tenancy: h.tn, Config: h.cfgMod, Auth: auth, Idempotency: h.idem})
	if err != nil {
		return nil, err //nolint:wrapcheck // already an *errs.Error
	}
	managementAPI, err := management.New(management.Deps{
		Tenancy: h.tn, Config: h.cfgMod, Audit: audit.NewSearch(h.d, h.auditor), PlatformDatabaseURL: cfg.DB.PlatformURL,
		Verify: h.roots.verify, Auth: auth, Idempotency: h.idem,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // already an *errs.Error
	}

	health := httpx.NewHealth(a.logger)
	dbCheck := func(ctx context.Context) error { return h.d.Ping(ctx) }
	busCheck := func(ctx context.Context) error { return h.b.Ready(ctx) }
	health.AddStartupCheck("database", checkTimeout, dbCheck)
	health.AddStartupCheck("bus", checkTimeout, busCheck)
	health.AddReadinessCheck("database", checkTimeout, dbCheck)
	health.AddReadinessCheck("bus", checkTimeout, busCheck)
	health.AddReadinessCheck("spool", checkTimeout, spoolWritable(cfg.Audit.SpoolDir))

	rt := httpx.NewRouter()
	health.Register(rt)
	rt.Handle(platform.Prefix, platformAPI)
	rt.Handle(management.Prefix, managementAPI)

	proxies, err := httpx.ParsePrefixes(cfg.TrustedProxies)
	if err != nil {
		return nil, err //nolint:wrapcheck // already an *errs.Error
	}
	instrument, err := httpx.Instrument(httpx.InstrumentConfig{
		TracerProvider: h.tel.TracerProvider(), MeterProvider: h.tel.MeterProvider(), Propagator: h.tel.Propagator(),
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // already an *errs.Error
	}
	security, err := httpx.SecurityHeaders(httpx.SecurityHeadersConfig{})
	if err != nil {
		return nil, err //nolint:wrapcheck // already an *errs.Error
	}
	return httpx.Chain(rt,
		httpx.Recover(a.logger),
		httpx.RequestID(httpx.RequestIDConfig{TrustedProxies: proxies}),
		instrument,
		httpx.AccessLog(a.logger),
		security,
		httpx.MaxBytes(0),
	), nil
}

// spoolWritable checks that the spool directory accepts writes.
func spoolWritable(dir string) httpx.Check {
	return func(context.Context) error {
		f, err := os.CreateTemp(dir, ".probe-*")
		if err != nil {
			return errs.Wrap(errs.CodeUnavailable, err, "the audit spool is not writable")
		}
		_, werr := f.Write([]byte{0})
		cerr := f.Close()
		rerr := os.Remove(f.Name())
		if err := errors.Join(werr, cerr, rerr); err != nil {
			return errs.Wrap(errs.CodeUnavailable, err, "the audit spool is not writable")
		}
		return nil
	}
}

// buildWorkers registers the background workers.
func (a *App) buildWorkers(w *parts) error {
	cfg, logger := a.cfg, a.logger
	a.addWorker("outbox relay", outbox.NewRelay(w.d, w.b, cfg.Outbox, logger).Run)
	a.addWorker("audit spool shipper", w.spool.Run)

	writer, err := audit.NewWriter(audit.WriterConfig{Bus: w.b, DB: w.d, LockURL: cfg.DB.PlatformURL, Logger: logger})
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	a.addWorker("audit writer", writer.Run)

	cp, err := audit.NewCheckpointer(audit.CheckpointConfig{
		DB: w.d, KMS: w.ring.kms, Key: w.checkpointKey, TSA: audit.NewHTTPStamper(cfg.Audit.TSAURL, w.roots.pool), Interval: cfg.Audit.CheckpointInterval, Logger: logger,
	})
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	a.addWorker("audit checkpointer", cp.Run)

	ret, err := audit.NewRetention(audit.RetentionConfig{DB: w.d, KMS: w.ring.kms, Key: w.checkpointKey, Logger: logger}, w.auditor)
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	a.addWorker("audit retention", every(cfg.Audit.RetentionInterval, func(ctx context.Context) {
		if _, err := ret.ApplyAll(ctx); err != nil {
			logger.ErrorContext(ctx, "audit retention failed", slog.String("error", err.Error()))
		}
	}))
	a.addWorker("idempotency purge", every(idempotencyPurgeInterval, func(ctx context.Context) {
		if _, err := w.idem.Purge(ctx); err != nil {
			logger.ErrorContext(ctx, "idempotency purge failed", slog.String("error", err.Error()))
		}
	}))
	a.addWorker("tenant key destroy retry", every(pendingDestroyInterval, func(ctx context.Context) {
		if err := w.tn.RetryPendingDestroys(ctx); err != nil {
			logger.ErrorContext(ctx, "pending tenant key destruction failed", slog.String("error", err.Error()))
		}
	}))
	a.addWorker("configuration module", w.cfgMod.Run)

	if cfg.Reconciler.ReplicationURL.IsEmpty() {
		logger.Info("audit reconciler disabled: PORTUN_RECONCILER_REPLICATION_URL is not set")
		return nil
	}
	rec, err := audit.NewReconciler(audit.ReconcilerConfig{
		ReplicationURL: cfg.Reconciler.ReplicationURL, Slot: cfg.Reconciler.Slot, Publication: cfg.Reconciler.Publication,
		MeterProvider: w.tel.MeterProvider(), Logger: logger,
	})
	if err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	a.addWorker("audit reconciler", rec.Run)
	return nil
}

// every returns a worker that calls fn each interval until ctx ends.
func every(interval time.Duration, fn func(ctx context.Context)) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-t.C:
				fn(ctx)
			}
		}
	}
}

// Addr is the address the HTTP server listens on.
func (a *App) Addr() net.Addr { return a.ln.Addr() }

// Run serves until ctx is canceled or a worker fails, then shuts down in
// reverse order: the HTTP server drains first, then the workers stop, then
// the resources close. The whole sequence is bounded by the shutdown
// timeout. It returns nil after a clean shutdown.
func (a *App) Run(ctx context.Context) error {
	g, gctx := errgroup.WithContext(ctx)
	// Workers outlive the HTTP server: they are canceled only after it has
	// stopped (or when the shutdown budget is spent).
	workCtx, stopWork := context.WithCancel(context.WithoutCancel(ctx))
	defer stopWork()
	httpDone := make(chan struct{})
	g.Go(func() error {
		defer close(httpDone)
		return a.server.Serve(gctx, a.ln)
	})
	g.Go(func() error {
		<-httpDone
		stopWork()
		return nil
	})
	for _, w := range a.workers {
		g.Go(func() error {
			err := w.run(workCtx)
			switch {
			case err != nil && workCtx.Err() == nil:
				return fmt.Errorf("%s: %w", w.name, err)
			case err != nil:
				a.logger.WarnContext(ctx, "worker stopped with an error during shutdown", slog.String("worker", w.name), slog.String("error", err.Error()))
			case workCtx.Err() == nil:
				return fmt.Errorf("%s: stopped unexpectedly", w.name)
			}
			return nil
		})
	}
	waited := make(chan error, 1)
	go func() { waited <- g.Wait() }()

	a.logger.InfoContext(ctx, "serving", slog.String("addr", a.ln.Addr().String()), slog.Int("workers", len(a.workers)))
	<-gctx.Done()
	a.logger.InfoContext(ctx, "shutting down")
	deadline := time.Now().Add(a.cfg.ShutdownTimeout)

	var runErr error
	timer := time.NewTimer(a.cfg.ShutdownTimeout)
	select {
	case runErr = <-waited:
	case <-timer.C:
		stopWork()
		runErr = errs.New(errs.CodeUnavailable, "graceful shutdown timed out")
	}
	timer.Stop()

	closeBy := deadline
	if least := time.Now().Add(closeGrace); closeBy.Before(least) {
		closeBy = least
	}
	cctx, cancel := context.WithDeadline(context.WithoutCancel(ctx), closeBy)
	defer cancel()
	closeErr := a.closeAll(cctx)
	if err := errors.Join(runErr, closeErr); err != nil {
		a.logger.ErrorContext(ctx, "stopped with errors", slog.String("error", err.Error()))
		return err
	}
	a.logger.InfoContext(ctx, "stopped")
	return nil
}

// minCloseWait is the least time a resource gets to close, even when the
// shutdown budget is spent, so that one hanging resource does not keep the
// others (telemetry flush, for one) from trying.
const minCloseWait = 250 * time.Millisecond

// closeAll closes the resources in reverse order of creation, each bounded
// by ctx (but for at least minCloseWait), and reports every failure. A
// resource that does not close in time is abandoned.
func (a *App) closeAll(ctx context.Context) error {
	var problems []error
	for i := len(a.closers) - 1; i >= 0; i-- {
		c := a.closers[i]
		done := make(chan error, 1)
		go func() { done <- c.fn(ctx) }()
		wait := minCloseWait
		if dl, ok := ctx.Deadline(); ok {
			wait = max(wait, time.Until(dl))
		}
		timer := time.NewTimer(wait)
		select {
		case err := <-done:
			if err != nil {
				problems = append(problems, fmt.Errorf("close %s: %w", c.name, err))
			}
		case <-timer.C:
			problems = append(problems, fmt.Errorf("close %s: did not finish in time", c.name))
		}
		timer.Stop()
	}
	a.closers = nil
	return errors.Join(problems...)
}
