package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/T4HD3R/watchpost/internal/serviceunit"

	"github.com/T4HD3R/watchpost/internal/api"
	"github.com/T4HD3R/watchpost/internal/auth"
	"github.com/T4HD3R/watchpost/internal/blob"
	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/channels/email"
	"github.com/T4HD3R/watchpost/internal/channels/im"
	"github.com/T4HD3R/watchpost/internal/channels/storage"
	"github.com/T4HD3R/watchpost/internal/channels/webhook"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/config"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/metrics"
	"github.com/T4HD3R/watchpost/internal/notify"
	"github.com/T4HD3R/watchpost/internal/queue"
	"github.com/T4HD3R/watchpost/internal/scheduler"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
	"github.com/T4HD3R/watchpost/internal/watcher"
)

// Version is injected at build time via -ldflags; defaults to dev build tag.
var Version = "1.0.0-dev"

// App wires together every subsystem for single-binary All-in-One operation.
type App struct {
	Config    config.Config
	Clock     domain.Clock
	Logger    *slog.Logger
	Store     *store.Store
	BlobStore *blob.Store
	Cipher    *security.Cipher
	Sandbox   *security.PathSandbox
	Metrics   *metrics.Metrics
	Registry  *channels.Registry
	Notify    *notify.Service
	Planner   *queue.Planner
	Worker    *queue.WorkerPool
	Watcher   *watcher.Service
	Scheduler *scheduler.Service
	Auth      *auth.Service
	OIDC      *auth.OIDCService
	API       *api.Server
}

type BuildOptions struct {
	Config config.Config
	Clock  domain.Clock
	Logger *slog.Logger
	UI     http.Handler
}

func Build(ctx context.Context, opts BuildOptions) (*App, error) {
	cfg := opts.Config
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}

	clk := opts.Clock
	if clk == nil {
		clk = domain.SystemClock{}
	}
	logger := opts.Logger
	if logger == nil {
		logger = NewLogger(cfg.LogLevel, cfg.LogFormat)
	}

	masterKey, generated, err := security.LoadOrCreateMasterKey(cfg.MasterKey, cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("load master key: %w", err)
	}
	if generated {
		logger.Info("generated persistent master encryption key", "path", filepath.Join(cfg.DataDir, ".master.key"))
	}
	cipher, err := security.NewCipher(masterKey)
	if err != nil {
		return nil, err
	}

	sandbox, err := security.NewPathSandbox(cfg.WatchRoots, cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("init path sandbox: %w", err)
	}
	if sandbox.Unrestricted() {
		logger.Warn("filesystem sandbox is disabled (watch_roots='*'); DataDir remains protected")
	}

	st, err := store.Open(ctx, store.Options{
		Path:          cfg.DBPath(),
		BusyTimeoutMS: cfg.SQLiteBusyTimeoutMS,
		ReadConns:     cfg.SQLiteReadConns,
		Clock:         clk,
	})
	if err != nil {
		return nil, err
	}

	blobStore, err := blob.NewStore(cfg.BlobsDir(), cfg.SnapshotsDir(), st, cfg.MaxBlobDiskBytes, clk)
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("init blob store: %w", err)
	}

	if err := seedBuiltinTemplates(ctx, st); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("seed builtin templates: %w", err)
	}

	met := metrics.New(st)

	ssrfPolicy := security.NewSSRFPolicy(cfg.WebhookAllowPrivate, cfg.WebhookAllowedHosts)
	ssrfPolicy.AllowEnvProxy = cfg.OutboundAllowEnvProxy
	reg := channels.NewRegistry(st, cipher, clk)
	email.RegisterAll(reg, ssrfPolicy, Version)
	whDriver := webhook.NewDriver(ssrfPolicy, cfg.MaxWebhookBytes, clk, Version)
	whDriver.SetSpoolDir(filepath.Join(cfg.BlobsDir(), "tmp"))
	whDriver.SetSandbox(sandbox)
	reg.Register(whDriver)
	im.RegisterAll(reg, ssrfPolicy, clk, Version)
	storage.RegisterAllWithSandbox(reg, ssrfPolicy, sandbox, clk, Version)

	notifySvc := notify.NewService(notify.Options{
		Store:           st,
		Registry:        reg,
		Cipher:          cipher,
		Clock:           clk,
		Logger:          logger.With("component", "notify"),
		Metrics:         met,
		WebOrigin:       cfg.WebOrigin,
		DefaultFromAddr: cfg.MailFromAddress,
		DefaultFromName: cfg.MailFromName,
	})

	attResolver := watcher.NewAttachmentResolver(sandbox, cfg.SnapshotsDir(), cfg.MaxAttachmentBytes, clk)

	workerPool := queue.NewWorkerPool(queue.WorkerOptions{
		Store:             st,
		Registry:          reg,
		Attachments:       attResolver,
		Metrics:           met,
		Clock:             clk,
		Logger:            logger.With("component", "worker"),
		Concurrency:       cfg.QueueConcurrency,
		BatchSize:         cfg.QueueBatchSize,
		PollInterval:      cfg.QueuePollInterval,
		LeaseDuration:     cfg.QueueLeaseDuration,
		HeartbeatInterval: cfg.QueueHeartbeatInterval,
		DefaultFromAddr:   cfg.MailFromAddress,
		DefaultFromName:   cfg.MailFromName,
		WebOrigin:         cfg.WebOrigin,
		EnvDryRun:         cfg.DryRun,
		OnAutoPause: func(cbCtx context.Context, tr store.AutoPauseTransition) {
			logger.Warn("rule auto-paused after consecutive failures",
				"rule_id", tr.RuleID, "rule_name", tr.RuleName,
				"failures", tr.ConsecutiveFailures, "canceled", tr.CanceledDeliveries)
			notifySvc.NotifyAutoPause(cbCtx, tr)
		},
		OnDeliveryTerminal: func(cbCtx context.Context, ev notify.TerminalEvent) {
			notifySvc.NotifyDeliveryTerminal(cbCtx, ev)
		},
	})

	planner := queue.NewPlanner(st, reg, cfg.QueueMaxAttempts, clk, workerPool.Notify)
	planner.SetMetrics(met)
	planner.SetDefaultTimezone(cfg.DefaultTimezone)
	planner.SetBlobVault(blobStore, attResolver, sandbox, cfg.WebOrigin, cfg.SignedDownloadTTL, cfg.MaxAttachmentBytes)
	planner.SetOnDeliveryTerminal(func(cbCtx context.Context, ev notify.TerminalEvent) {
		notifySvc.NotifyDeliveryTerminal(cbCtx, ev)
	})

	watchSvc := watcher.NewService(watcher.ServiceOptions{
		Store:                st,
		Sandbox:              sandbox,
		Clock:                clk,
		Logger:               logger.With("component", "watcher"),
		OnFile:               planner.PlanForFile,
		Backend:              cfg.WatcherBackend,
		DefaultTimezone:      cfg.DefaultTimezone,
		DefaultSettleSeconds: cfg.WatcherSettleSeconds,
		ReconcileInterval:    cfg.WatcherReconcileInterval,
		ReconcileLookback:    cfg.WatcherReconcileLookback,
	})

	schedSvc := scheduler.NewService(st, clk, logger.With("component", "scheduler"), func(ctx context.Context, rule domain.Rule, slot time.Time) error {
		_, err := planner.PlanForSchedule(ctx, rule, slot)
		return err
	})

	authSvc := auth.NewService(auth.Options{
		Store:            st,
		Clock:            clk,
		Environment:      cfg.Environment,
		DataDir:          cfg.DataDir,
		SetupToken:       cfg.SetupToken,
		TrustedProxies:   cfg.TrustedProxies,
		RequireAuthEnv:   cfg.RequireAuth,
		APIToken:         cfg.APIToken,
		SessionTTL:       cfg.SessionTTL,
		LoginMaxFailures: cfg.LoginMaxFailures,
		LoginLockout:     cfg.LoginLockout,
	})
	if strings.EqualFold(cfg.Environment, "production") || strings.TrimSpace(cfg.SetupToken) != "" {
		if tok, tokErr := authSvc.EnsureSetupToken(ctx); tokErr == nil && tok != "" && strings.TrimSpace(cfg.SetupToken) == "" {
			logger.Info("generated initial setup token for production bootstrap", "path", cfg.DataDir+"/.setup.token")
		}
	}

	oidcAllowedOrigins := buildOIDCAllowedOrigins(cfg)
	oidcSvc := auth.NewOIDCService(auth.OIDCOptions{
		Store:          st,
		Auth:           authSvc,
		Cipher:         cipher,
		SSRFPolicy:     ssrfPolicy,
		Clock:          clk,
		StateSecret:    masterKey,
		AllowedOrigins: oidcAllowedOrigins,
	})

	apiSrv := api.NewServer(api.Dependencies{
		Version:      Version,
		Config:       cfg,
		Store:        st,
		BlobStore:    blobStore,
		Cipher:       cipher,
		Sandbox:      sandbox,
		Registry:     reg,
		Planner:      planner,
		Worker:       workerPool,
		Watcher:      watchSvc,
		Auth:         authSvc,
		OIDC:         oidcSvc,
		Notify:       notifySvc,
		Metrics:      met,
		TicketSecret: masterKey,
		Logger:       logger.With("component", "http"),
		UI:           opts.UI,
	})

	return &App{
		Config:    cfg,
		Clock:     clk,
		Logger:    logger,
		Store:     st,
		BlobStore: blobStore,
		Cipher:    cipher,
		Sandbox:   sandbox,
		Metrics:   met,
		Registry:  reg,
		Notify:    notifySvc,
		Planner:   planner,
		Worker:    workerPool,
		Watcher:   watchSvc,
		Scheduler: schedSvc,
		Auth:      authSvc,
		OIDC:      oidcSvc,
		API:       apiSrv,
	}, nil
}

// Run starts HTTP API, FileWatcher, CronScheduler, DeliveryWorkerPool, and periodic retention cleanup
// inside a single process, shutting down gracefully when ctx is canceled.
func (a *App) Run(ctx context.Context) error {
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	httpSrv := &http.Server{
		Addr:              a.Config.HTTPAddr,
		Handler:           a.API.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	listener, listenErr := (&net.ListenConfig{}).Listen(ctx, "tcp", a.Config.HTTPAddr)
	if listenErr != nil {
		_ = a.Store.Close()
		return fmt.Errorf("listen: %w", listenErr)
	}
	var wg sync.WaitGroup
	errCh := make(chan error, 5)

	runLoop := func(name string, fn func(context.Context) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fn(runCtx); err != nil && !errors.Is(err, context.Canceled) {
				errCh <- fmt.Errorf("%s: %w", name, err)
			}
		}()
	}

	runLoop("watcher", a.Watcher.Run)
	runLoop("scheduler", a.Scheduler.Run)
	runLoop("worker", a.Worker.Run)
	runLoop("maintenance", a.runMaintenance)

	wg.Add(1)
	go func() {
		defer wg.Done()
		a.Logger.Info("Watchpost started",
			"version", Version,
			"addr", a.Config.HTTPAddr,
			"data_dir", a.Config.DataDir,
			"watch_roots", a.Sandbox.Roots(),
			"environment", a.Config.Environment,
		)
		if err := httpSrv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()

	if e := serviceunit.Notify("READY=1"); e != nil {
		a.Logger.Warn("service manager readiness not delivered", "error", e)
	}
	runLoop("watchdog", func(c context.Context) error {
		serviceunit.Watchdog(c, func(probe context.Context) bool { return a.Store.Ping(probe) == nil })
		return nil
	})
	var runErr error
	select {
	case <-ctx.Done():
		a.Logger.Info("shutdown signal received; draining services")
	case err := <-errCh:
		runErr = err
		cancelRun()
	}

	_ = serviceunit.Notify("STOPPING=1")
	cancelRun()
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		a.Logger.Warn("HTTP drain exceeded deadline; closing connections")
		_ = httpSrv.Close()
		if runErr == nil {
			runErr = fmt.Errorf("drain HTTP: %w", err)
		}
	}
	wg.Wait()
	_ = a.Store.Close()
	return runErr
}

func (a *App) runMaintenance(ctx context.Context) error {
	runGC := func() {
		if a.BlobStore != nil {
			rep, err := a.BlobStore.RunGC(ctx, a.Config.StorageRetentionDays, a.Config.MaxBlobDiskBytes)
			if err != nil {
				a.Logger.Warn("storage GC failed", "err", err)
			} else if rep.PrunedDBRows > 0 || rep.EvictedBlobs > 0 || rep.SweptTempFiles > 0 || rep.SweptOrphanFile > 0 || rep.SweptLegacySnap > 0 {
				a.Logger.Info("storage GC completed",
					"pruned_db_rows", rep.PrunedDBRows,
					"evicted_blobs", rep.EvictedBlobs,
					"reclaimed_bytes", rep.ReclaimedBytes,
					"swept_tmp", rep.SweptTempFiles,
					"swept_orphans", rep.SweptOrphanFile,
					"swept_legacy_snaps", rep.SweptLegacySnap,
				)
			}
		} else if pruned, err := a.Store.PruneOldRecords(ctx, a.Config.StorageRetentionDays); err == nil && pruned > 0 {
			a.Logger.Info("pruned expired historical records", "count", pruned)
		}
	}

	// Run one async startup pass after boot, then hourly.
	runGC()

	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			runGC()
		}
	}
}

func buildOIDCAllowedOrigins(cfg config.Config) []string {
	var origins []string
	if strings.TrimSpace(cfg.WebOrigin) != "" {
		origins = append(origins, cfg.WebOrigin)
	} else if _, port, err := net.SplitHostPort(strings.TrimSpace(cfg.HTTPAddr)); err == nil && port != "" {
		// Derive loopback listen origins for default local single-binary OIDC without trusting spoofable Host headers.
		origins = append(origins,
			"http://localhost:"+port,
			"http://127.0.0.1:"+port,
		)
	}
	for _, co := range cfg.CORSOrigins {
		if trimmed := strings.TrimSpace(co); trimmed != "" && trimmed != "*" {
			origins = append(origins, trimmed)
		}
	}
	return origins
}

func seedBuiltinTemplates(ctx context.Context, st *store.Store) error {
	existing, err := st.ListTemplates(ctx, "")
	if err != nil {
		return err
	}
	byKey := make(map[string]struct{}, len(existing))
	for _, t := range existing {
		byKey[t.Key] = struct{}{}
	}
	for _, tpl := range composer.BuiltinTemplates() {
		if _, ok := byKey[tpl.Key]; ok {
			continue
		}
		if _, err := st.CreateTemplate(ctx, tpl, "system"); err != nil {
			if appErr, ok := domain.AsAppError(err); ok && appErr.Code == domain.ErrCodeConflict {
				continue
			}
			return err
		}
	}
	return nil
}

func NewLogger(levelStr, format string) *slog.Logger {
	var level slog.Level
	switch strings.ToLower(strings.TrimSpace(levelStr)) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}
	if strings.EqualFold(format, "json") {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}
