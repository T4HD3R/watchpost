package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	_ "time/tzdata"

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
	case "serve":
		runServe(os.Args[2:])
	case "check":
		runCheck(os.Args[2:])
	case "user":
		runUser(os.Args[2:])
	case "openapi":
		runOpenAPI()
	case "version", "--version", "-v":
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
	fmt.Println(`Watchpost — Self-hosted File & Artifact Delivery Gateway

Usage:
  watchpost serve [flags]            Start all-in-one server (HTTP API + UI + Watcher + Scheduler + Worker)
  watchpost check                    Validate configuration, database, and watch roots
  watchpost user create [flags]      Create an account from the command line (emergency recovery)
  watchpost openapi                  Print OpenAPI 3.1 schema JSON to stdout
  watchpost version                  Print version information`)
}

func loadConfigWithFlags(args []string) config.Config {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration error: %v\n", err)
		os.Exit(1)
	}
	fs := flag.NewFlagSet("watchpost", flag.ExitOnError)
	addr := fs.String("addr", cfg.HTTPAddr, "HTTP listen address")
	dataDir := fs.String("data-dir", cfg.DataDir, "Data directory for SQLite, snapshots, and keys")
	watchRoot := fs.String("watch-root", strings.Join(cfg.WatchRoots, ","), "Comma-separated allowed watch roots (or '*')")
	_ = fs.Parse(args)

	cfg.HTTPAddr = *addr
	cfg.DataDir = *dataDir
	if strings.TrimSpace(*watchRoot) != "" {
		parts := strings.Split(*watchRoot, ",")
		roots := make([]string, 0, len(parts))
		for _, p := range parts {
			if t := strings.TrimSpace(p); t != "" {
				roots = append(roots, t)
			}
		}
		cfg.WatchRoots = roots
	}
	return cfg
}

func runServe(args []string) {
	cfg := loadConfigWithFlags(args)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	application, err := app.Build(ctx, app.BuildOptions{
		Config: cfg,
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

func runCheck(args []string) {
	cfg := loadConfigWithFlags(args)
	ctx := context.Background()
	application, err := app.Build(ctx, app.BuildOptions{Config: cfg})
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = application.Store.Close() }()

	if err := application.Store.Ping(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: database ping: %v\n", err)
		os.Exit(1)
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
	username := fs.String("username", "", "Username")
	email := fs.String("email", "", "Email address")
	password := fs.String("password", "", "Password (min 8 chars)")
	role := fs.String("role", "admin", "Role: viewer | operator | admin")
	dataDir := fs.String("data-dir", cfg.DataDir, "Data directory")
	_ = fs.Parse(args[1:])
	cfg.DataDir = *dataDir

	if *username == "" || *password == "" {
		fmt.Fprintln(os.Stderr, "--username and --password are required")
		os.Exit(2)
	}
	r := domain.UserRole(*role)
	if !r.Valid() {
		fmt.Fprintf(os.Stderr, "invalid role %q\n", *role)
		os.Exit(2)
	}

	ctx := context.Background()
	application, err := app.Build(ctx, app.BuildOptions{Config: cfg})
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open store: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = application.Store.Close() }()

	hash, err := security.HashPassword(*password)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid password: %v\n", err)
		os.Exit(1)
	}
	u, err := application.Store.CreateUser(ctx, domain.User{
		Username:     *username,
		Email:        *email,
		DisplayName:  *username,
		PasswordHash: hash,
		Role:         r,
		Enabled:      true,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "create user failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Created user %s (id=%s role=%s)\n", u.Username, u.ID, u.Role)
}
