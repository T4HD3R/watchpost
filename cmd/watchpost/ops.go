package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/T4HD3R/watchpost/internal/app"
	"github.com/T4HD3R/watchpost/internal/config"
	"github.com/T4HD3R/watchpost/internal/operations"
)

func runOps(args []string, stdout, stderr io.Writer) int {
	op := args[0]
	args = args[1:]
	if op == "config" {
		if len(args) == 0 || args[0] != "validate" {
			_, _ = fmt.Fprintln(stderr, "Usage: watchpost config validate [--json]")
			return 2
		}
		op = "config validate"
		args = args[1:]
	}
	fs := flag.NewFlagSet(op, flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "Emit a stable JSON envelope")
	var apply, dry, allow, edit, quick bool
	var from, to, url, dir, delivery string
	var index, ttl int
	var profile string
	if op == "backup" || op == "restore" || op == "share" {
		fs.BoolVar(&dry, "dry-run", false, "Preview only (the default)")
		fs.BoolVar(&apply, "apply", false, "Perform the previewed change")
	}
	if op == "backup" || op == "restore" {
		fs.StringVar(&from, "from", "", "Source directory")
		fs.StringVar(&to, "to", "", "New destination directory (required)")
	}
	if op == "doctor" {
		fs.BoolVar(&quick, "sqlite-check", false, "Run a bounded read-only SQLite quick_check")
	}
	if op == "doctor" || op == "config validate" {
		fs.StringVar(&dir, "data-dir", "", "Override local data directory")
	}
	if op == "status" || op == "share" || op == "mcp" {
		origin := operations.DefaultOrigin()
		fs.StringVar(&url, "url", origin, "Operator-selected Watchpost origin")
	}
	if op == "share" {
		fs.StringVar(&delivery, "delivery", "", "Delivery ID")
		fs.IntVar(&index, "index", 0, "Attachment index")
		fs.IntVar(&ttl, "ttl-seconds", 900, "Validity: 60–604800 seconds")
	}
	if op == "mcp" {
		fs.StringVar(&profile, "profile", "readonly", "Capability profile: readonly, operator or admin")
		fs.BoolVar(&edit, "allow-config", false, "Permit revision-guarded log_level changes to WATCHPOST_CONFIG")
		fs.BoolVar(&allow, "allow-share", false, "Expose share issuance (requires a scoped operator token)")
	}
	if e := fs.Parse(args); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	emit := func(result any, err error, code int) int {
		if err != nil {
			if *jsonOut {
				v := map[string]any{"ok": false, "operation": op, "code": code, "error": err.Error()}
				if result != nil {
					v["result"] = result
				}
				_ = json.NewEncoder(stdout).Encode(v)
			} else {
				if result != nil {
					human(stderr, result)
				}
				_, _ = fmt.Fprintln(stderr, err)
			}
			return code
		}
		if *jsonOut {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"ok": true, "operation": op, "result": result})
		} else {
			human(stdout, result)
		}
		return 0
	}
	if fs.NArg() != 0 || apply && dry {
		return emit(nil, fmt.Errorf("unexpected positional arguments or conflicting --apply and --dry-run"), 2)
	}
	switch op {
	case "version":
		return emit(map[string]string{"version": app.Version}, nil, 0)
	case "doctor", "config validate":
		cfg, e := config.LoadSources()
		if dir != "" {
			cfg.DataDir = dir
		}
		if e == nil {
			e = cfg.Validate()
		}
		if e != nil {
			return emit(nil, e, 2)
		}
		if op == "doctor" {
			r := operations.Inspect(cfg, quick)
			if r["valid"] == false {
				return emit(r, errors.New("one or more local checks failed"), 1)
			}
			return emit(r, nil, 0)
		}
		return emit(map[string]any{"valid": true, "side_effects": false}, nil, 0)
	case "backup", "restore":
		if from == "" || to == "" {
			return emit(nil, fmt.Errorf("provide --from and --to; destination must be new"), 2)
		}
		result, e := operations.CopyState(from, to, op == "restore", apply)
		return emit(result, e, 1)
	case "status", "share", "mcp":
		c, e := operations.ContextClient(strings.TrimSpace(url))
		if e != nil {
			return emit(nil, e, 2)
		}
		if op == "mcp" {
			if e = operations.ServeMCPProfile(os.Stdin, stdout, c, allow, edit, app.Version, profile); e != nil {
				_, _ = fmt.Fprintln(stderr, e)
				return 1
			}
			return 0
		}
		if op == "share" {
			result, e := c.Share(context.Background(), delivery, index, ttl, apply)
			return emit(result, e, 1)
		}
		result, e := c.Status(context.Background())
		return emit(result, e, 3)
	}
	return 2
}
