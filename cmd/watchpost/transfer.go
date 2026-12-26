package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/operations"
)

func transferCLI(args []string, stdout, stderr io.Writer) int {
	op := args[0]
	args = args[1:]
	var o operations.TransferOptions
	o.Quick = op == "quick-share"
	fs := flag.NewFlagSet(op, flag.ContinueOnError)
	fs.SetOutput(stderr)
	origin := operations.DefaultOrigin()
	fs.StringVar(&origin, "url", origin, "Watchpost HTTPS or loopback origin")
	fs.StringVar(&o.Rule, "rule", "", "Target rule ID")
	fs.StringVar(&o.Name, "name", "", "Delivered filename (required for stdin)")
	fs.StringVar(&o.ResumeID, "resume", "", "Resume an existing upload of the same local file")
	fs.BoolVar(&o.DryRun, "dry-run", false, "Validate inputs without transmitting anything")
	apply := fs.Bool("apply", false, "Explicitly transmit the file (the default unless --dry-run)")
	js := fs.Bool("json", false, "Emit stable JSON without progress")
	ttl := fs.Duration("ttl", 15*time.Minute, "Recipient link lifetime")
	fs.IntVar(&o.Limit, "max-downloads", 0, "Download cap (0 = unlimited)")
	fs.StringVar(&o.Label, "label", "", "Recipient-facing label")
	pvar := fs.String("password-env", "", "Environment variable holding the recipient password")
	if len(args) > 0 && (!strings.HasPrefix(args[0], "-") || args[0] == "-") {
		o.Filename = args[0]
		args = args[1:]
	}
	if e := fs.Parse(args); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *apply && o.DryRun {
		_, _ = fmt.Fprintln(stderr, "--dry-run and --apply are mutually exclusive")
		return 2
	}
	if fs.NArg() > 1 || (o.Filename != "" && fs.NArg() > 0) {
		return 2
	}
	if fs.NArg() == 1 {
		o.Filename = fs.Arg(0)
	}
	o.TTL = int(ttl.Seconds())
	if *pvar != "" {
		o.Password = os.Getenv(*pvar)
		if o.Password == "" {
			_, _ = fmt.Fprintln(stderr, "Password environment variable is unset")
			return 2
		}
	}
	start := time.Now()
	if !*js {
		if st, e := os.Stderr.Stat(); e == nil && (st.Mode()&os.ModeCharDevice) != 0 {
			o.Progress = func(n, total int64) {
				_, _ = fmt.Fprintf(stderr, "\r%3d%% · %.1f MiB/s", 100*n/total, float64(n)/(1<<20)/time.Since(start).Seconds())
			}
		}
	}
	c, e := operations.ContextClient(origin)
	var out map[string]any
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if e == nil {
		out, e = c.Transfer(ctx, o, os.Stdin)
	}
	if e != nil {
		if *js {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"ok": false, "operation": op, "error": e.Error(), "code": 1})
		} else {
			_, _ = fmt.Fprintln(stderr, e)
		}
		return 1
	}
	if *js {
		_ = json.NewEncoder(stdout).Encode(map[string]any{"ok": true, "operation": op, "result": out})
		return 0
	}
	if s, ok := out["share_url"].(string); ok {
		_, _ = fmt.Fprintln(stdout, s)
	} else {
		b, _ := json.MarshalIndent(out, "", "  ")
		_, _ = fmt.Fprintln(stdout, string(b))
	}
	return 0
}
