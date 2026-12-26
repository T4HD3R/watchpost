package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"reflect"
	"slices"
	"strings"
	"syscall"
	_ "time/tzdata"

	"github.com/T4HD3R/watchpost/internal/serviceunit"

	"github.com/T4HD3R/watchpost/internal/operations"

	"github.com/T4HD3R/watchpost/internal/api"
	"github.com/T4HD3R/watchpost/internal/app"
	"github.com/T4HD3R/watchpost/internal/config"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/webui"
)

func main() {
	if len(os.Args) < 2 {
		runServe(nil)
		return
	}
	switch os.Args[1] {
	case "login", "logout", "whoami", "rules", "channels", "deliveries", "shares", "events", "audit", "storage", "keys", "queue", "sources", "templates", "diff", "apply", "export", "skill":
		os.Exit(runCatalog(os.Args[1:], os.Stdout, os.Stderr))
	case "push", "quick-share":
		os.Exit(transferCLI(os.Args[1:], os.Stdout, os.Stderr))
	case "config", "doctor", "status", "backup", "restore", "share", "mcp":
		os.Exit(runOps(os.Args[1:], os.Stdout, os.Stderr))
	case "serve":
		args, j := without(os.Args[2:], "--json")
		args, plan := without(args, "--dry-run")
		args, apply := without(args, "--apply")
		if plan && apply {
			exitError(fmt.Errorf("choose --dry-run or --apply"), 2, j)
		}
		if plan {
			cfg, e := parseConfigFlags(args)
			if e != nil {
				exitError(e, 2, j)
			}
			emit(map[string]any{"operation": "serve", "applied": false, "addr": cfg.HTTPAddr}, j)
			return
		}
		if j {
			_ = os.Setenv("WATCHPOST_LOG_FORMAT", "json")
		}
		runServe(args)
	case "check":
		args, j := without(os.Args[2:], "--json")
		args, preview := without(args, "--dry-run")
		args, apply := without(args, "--apply")
		if preview && apply {
			exitError(fmt.Errorf("choose --dry-run or --apply"), 2, j)
		}
		runCheck(args, j, preview)
	case "user":
		runUser(os.Args[2:])
	case "openapi":
		runOpenAPI()
	case "version", "--version", "-v":
		if len(os.Args) > 2 {
			os.Exit(runOps(append([]string{"version"}, os.Args[2:]...), os.Stdout, os.Stderr))
		}
		fmt.Printf("watchpost %s\n", app.Version)
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Println("Agent and operator commands: login, logout, whoami, push, quick-share, shares, rules, channels, deliveries, events, audit, storage, keys, diff, apply, export, skill, mcp")
	fmt.Println("Examples: watchpost skill ops | watchpost rules list --json | watchpost push ./artifact.tar --rule RULE_ID --dry-run | watchpost diff -f desired.yaml --json")

	fmt.Println(`Watchpost — Self-hosted File & Artifact Delivery Gateway

Usage:
  watchpost serve [flags]            Start all-in-one server (HTTP API + UI + Watcher + Scheduler + Worker)
  watchpost check                    Validate configuration, database, and watch roots
  watchpost user create [flags]      Create an account from the command line (emergency recovery)
  watchpost openapi                  Print OpenAPI 3.1 schema JSON to stdout
  watchpost config validate [--json]  Validate effective configuration, without opening the database
  watchpost doctor [--sqlite-check] [--json]           Inspect local configuration and filesystem without writing
  watchpost status [--url URL]        Probe a running instance (--json)
  watchpost backup|restore --from DIR --to NEW_DIR [--dry-run | --apply] [--json]
  watchpost share --delivery ID [--index N] [--ttl-seconds N] [--apply] [--json]
  watchpost mcp [--profile readonly|operator|admin] [--url URL]  Start stdio MCP; no network listener
  watchpost version [--json]         Print version information`)
}

func loadConfigWithFlags(args []string) config.Config {
	cfg, e := parseConfigFlags(args)
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(2)
	}
	return cfg
}
func parseConfigFlags(args []string) (config.Config, error) {
	cfg, err := config.LoadSources()
	if err != nil {
		return cfg, err
	}
	fs := flag.NewFlagSet("watchpost", flag.ContinueOnError)
	addr := fs.String("addr", cfg.HTTPAddr, "HTTP listen address")
	dataDir := fs.String("data-dir", cfg.DataDir, "Data directory for SQLite, snapshots, and keys")
	watchRoot := fs.String("watch-root", strings.Join(cfg.WatchRoots, ","), "Comma-separated allowed watch roots (or '*')")
	if e := fs.Parse(args); e != nil {
		return cfg, e
	}
	if fs.NArg() > 0 {
		return cfg, fmt.Errorf("unexpected positional arguments")
	}

	cfg.HTTPAddr = *addr
	cfg.DataDir = *dataDir
	if strings.TrimSpace(*watchRoot) == "" {
		return cfg, fmt.Errorf("watch roots must not be empty")
	}
	{
		parts := strings.Split(*watchRoot, ",")
		roots := make([]string, 0, len(parts))
		for _, p := range parts {
			if t := strings.TrimSpace(p); t != "" {
				roots = append(roots, t)
			}
		}
		cfg.WatchRoots = roots
	}
	return cfg, cfg.Validate()
}

func runServe(args []string) {
	cfg := loadConfigWithFlags(args)
	if err := cfg.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := os.MkdirAll(cfg.DataDir, 0750); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	dataLock, err := operations.LockData(cfg.DataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() { _ = dataLock.Close() }()
	level := new(slog.LevelVar)
	setLevel(level, cfg.LogLevel)
	var handler slog.Handler = slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	if cfg.LogFormat == "json" {
		handler = slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	}
	logger := slog.New(handler)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	reload := make(chan os.Signal, 1)
	watchReload(reload)
	defer signal.Stop(reload)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-reload:
				func() {
					_ = serviceunit.Reloading()
					defer func() { _ = serviceunit.Notify("READY=1") }()
					next, e := parseConfigFlags(args)
					if e != nil {
						logger.Warn("reload rejected", "reason", "invalid configuration")
						return
					}
					levelName := next.LogLevel
					next.LogLevel = cfg.LogLevel
					if !reflect.DeepEqual(next, cfg) {
						logger.Warn("reload rejected", "reason", "non-log-level change requires restart")
						return
					}
					setLevel(level, levelName)
					logger.Info("log level reloaded", "level", levelName)
				}()
			}
		}
	}()
	application, err := app.Build(ctx, app.BuildOptions{
		Config: cfg,
		Logger: logger,
		UI:     webui.Handler(),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "startup failed: %v\n", err)
		os.Exit(1)
	}
	if err := application.Run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "runtime error: %v\n", err)
		os.Exit(1)
	}
}

func runOpenAPI() {
	cfg := config.Default()
	cfg.DocsEnabled = true
	srv := api.NewServer(api.Dependencies{
		Version: app.Version,
		Config:  cfg,
	})
	raw, err := srv.OpenAPIJSON()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to marshal OpenAPI schema: %v\n", err)
		os.Exit(1)
	}
	_, _ = os.Stdout.Write(raw)
	_, _ = os.Stdout.Write([]byte("\n"))
}

func runCheck(args []string, jsonOut, preview bool) {
	cfg, err := parseConfigFlags(args)
	if err != nil {
		exitError(err, 2, jsonOut)
	}
	if preview {
		emit(operations.Doctor(cfg), jsonOut)
		return
	}
	lock := offlineLock(cfg, jsonOut)
	defer func() { _ = lock.Close() }()
	ctx := context.Background()
	application, err := app.Build(ctx, app.BuildOptions{Config: cfg, Logger: slog.New(slog.NewTextHandler(os.Stderr, nil))})
	if err != nil {
		exitError(err, 1, jsonOut)
	}
	defer func() { _ = application.Store.Close() }()

	if err := application.Store.Ping(ctx); err != nil {
		exitError(err, 1, jsonOut)
	}
	if jsonOut {
		emit(map[string]any{"database": "ok", "watch_roots": application.Sandbox.Roots(), "drivers": application.Registry.RegisteredDrivers()}, true)
		return
	}
	fmt.Printf("OK  database: %s\n", cfg.DBPath())
	fmt.Printf("OK  watch_roots: %v (unrestricted=%v)\n", application.Sandbox.Roots(), application.Sandbox.Unrestricted())
	fmt.Printf("OK  drivers: %v\n", application.Registry.RegisteredDrivers())
}

func runUser(args []string) {
	if len(args) == 0 || args[0] != "create" {
		fmt.Fprintln(os.Stderr, "Usage: watchpost user create --username <name> --password <pass> [--role admin|operator|viewer]")
		os.Exit(2)
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration error: %v\n", err)
		os.Exit(1)
	}
	fs := flag.NewFlagSet("user create", flag.ExitOnError)
	jsonOut := fs.Bool("json", false, "Emit JSON output")
	apply := fs.Bool("apply", false, "Create the account (default unless --dry-run)")
	preview := fs.Bool("dry-run", false, "Check inputs without writing")
	passwordStdin := fs.Bool("password-stdin", false, "Read password from stdin instead of process arguments")
	username := fs.String("username", "", "Username")
	email := fs.String("email", "", "Email address")
	password := fs.String("password", "", "Password (min 8 chars)")
	role := fs.String("role", "admin", "Role: viewer | operator | admin")
	dataDir := fs.String("data-dir", cfg.DataDir, "Data directory")
	_ = fs.Parse(args[1:])
	if *preview && *apply {
		exitError(fmt.Errorf("choose --dry-run or --apply"), 2, *jsonOut)
	}
	cfg.DataDir = *dataDir

	if *passwordStdin {
		if *password != "" {
			exitError(fmt.Errorf("choose one password input"), 2, *jsonOut)
		}
		b, e := io.ReadAll(io.LimitReader(os.Stdin, 1025))
		if e != nil || len(b) > 1024 {
			exitError(fmt.Errorf("invalid password input"), 2, *jsonOut)
		}
		*password = strings.TrimRight(string(b), "\r\n")
	}
	if *username == "" || *password == "" {
		exitError(fmt.Errorf("--username and a password are required"), 2, *jsonOut)
	}
	r := domain.UserRole(*role)
	if !r.Valid() {
		exitError(fmt.Errorf("invalid user role"), 2, *jsonOut)
	}

	hash, err := security.HashPassword(*password)
	if err != nil {
		exitError(err, 2, *jsonOut)
	}
	if *preview {
		emit(map[string]any{"operation": "user.create", "applied": false, "role": r}, *jsonOut)
		return
	}
	lock := offlineLock(cfg, *jsonOut)
	defer func() { _ = lock.Close() }()
	ctx := context.Background()
	application, err := app.Build(ctx, app.BuildOptions{Config: cfg, Logger: slog.New(slog.NewTextHandler(os.Stderr, nil))})
	if err != nil {
		exitError(fmt.Errorf("open store: %w", err), 1, *jsonOut)
	}
	defer func() { _ = application.Store.Close() }()

	u, err := application.Store.CreateUser(ctx, domain.User{
		Username:     *username,
		Email:        *email,
		DisplayName:  *username,
		PasswordHash: hash,
		Role:         r,
		Enabled:      true,
	})
	if err != nil {
		exitError(fmt.Errorf("create user: %w", err), 1, *jsonOut)
	}
	if *jsonOut {
		emit(map[string]any{"username": u.Username, "id": u.ID, "role": u.Role}, true)
		return
	}
	fmt.Printf("Created user %s (id=%s role=%s)\n", u.Username, u.ID, u.Role)
}

func setLevel(l *slog.LevelVar, s string) {
	if s == "warning" {
		s = "warn"
	}
	var lv slog.Level
	_ = lv.UnmarshalText([]byte(s))
	l.Set(lv)
}

func emit(v any, j bool) {
	if j {
		if m, ok := v.(map[string]any); ok {
			op := os.Args[1]
			if op == "user" {
				op = "user.create"
			}
			if _, exists := m["operation"]; !exists {
				m["operation"] = op
			}
			if _, exists := m["ok"]; !exists {
				result := map[string]any{}
				for k, x := range m {
					if k != "operation" {
						result[k] = x
					}
				}
				m["ok"] = true
				m["result"] = result
			}
		}
	}
	e := json.NewEncoder(os.Stdout)
	if !j {
		e.SetIndent("", "  ")
	}
	_ = e.Encode(v)
}
func exitError(e error, n int, j bool) {
	if j {
		emit(map[string]any{"ok": false, "error": e.Error(), "code": n}, true)
	} else {
		fmt.Fprintln(os.Stderr, e)
	}
	os.Exit(n)
}
func without(args []string, key string) ([]string, bool) {
	has := slices.Contains(args, key)
	return slices.DeleteFunc(slices.Clone(args), func(x string) bool { return x == key }), has
}
func offlineLock(c config.Config, j bool) *os.File {
	if e := os.MkdirAll(c.DataDir, 0750); e != nil {
		exitError(e, 1, j)
	}
	f, e := operations.LockData(c.DataDir)
	if e != nil {
		exitError(e, 1, j)
	}
	return f
}
