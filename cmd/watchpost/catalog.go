package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/T4HD3R/watchpost/internal/operations"
	"github.com/T4HD3R/watchpost/skills"
)

func runCatalog(args []string, stdout, stderr io.Writer) int {
	op := args[0]
	args = args[1:]
	if op == "skill" {
		name := "ops"
		jsonOut := false
		for _, a := range args {
			switch a {
			case "--json":
				jsonOut = true
			case "--help":
				_, _ = fmt.Fprintln(stdout, "watchpost skill [ops|integrate] [--json]")
				return 0
			default:
				name = a
			}
		}
		text := skills.Ops
		if name == "integrate" {
			text = skills.Integrate
		} else if name != "ops" {
			_, _ = fmt.Fprintln(stderr, "expected ops or integrate")
			return 2
		}
		if jsonOut {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"ok": true, "operation": "skill", "result": map[string]any{"name": name, "markdown": text}})
		} else {
			_, _ = io.WriteString(stdout, text)
		}
		return 0
	}
	switch op {
	case "rules", "channels", "deliveries", "events", "audit", "storage", "keys", "shares", "sources", "templates", "queue":
		if len(args) == 0 || args[0] == "--help" {
			_, _ = fmt.Fprintln(stdout, "Commands:")
			for _, a := range operations.Catalog {
				if strings.HasPrefix(a.CLI, op+" ") {
					_, _ = fmt.Fprintf(stdout, "  watchpost %-22s %s\n", a.CLI, a.Description)
				}
			}
			return 0
		}
		op += " " + args[0]
		args = args[1:]
	}
	fs := flag.NewFlagSet(op, flag.ContinueOnError)
	fs.SetOutput(stderr)
	origin := fs.String("url", operations.DefaultOrigin(), "HTTPS origin, or loopback origin for local tests")
	js := fs.Bool("json", false, "Stable JSON envelope")
	apply := fs.Bool("apply", false, "Perform a state change (default: preview)")
	dry := fs.Bool("dry-run", false, "Preview only")
	stdinToken := fs.Bool("token-stdin", false, "Read token from standard input, never argv")
	input := fs.String("f", "", "YAML or JSON manifest / request body; - reads stdin")
	outFile := fs.String("o", "", "Write exported YAML to a NEW file")
	body := fs.String("body", "", "Non-secret JSON object, e.g. a bulk selection")
	hash := fs.String("plan-hash", "", "Server plan hash from a trusted preview")
	id := fs.String("id", "", "Resource ID")
	status := fs.String("status", "", "Status filter")
	rule := fs.String("rule", "", "Rule ID filter")
	limit := fs.Int("limit", 0, "Page size, up to 100")
	if e := fs.Parse(args); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	fail := func(e error, code int) int {
		if *js {
			v := map[string]any{"ok": false, "operation": op, "code": code, "error": e.Error()}
			var remote *operations.RemoteError
			if errors.As(e, &remote) {
				v["http_status"] = remote.Status
				v["error_code"] = remote.Code
			}
			_ = json.NewEncoder(stdout).Encode(v)
		} else {
			_, _ = fmt.Fprintln(stderr, e)
		}
		return code
	}
	emit := func(v map[string]any) int {
		if *js {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"ok": true, "operation": op, "result": v})
			return 0
		}
		items, ok := v["items"].([]any)
		if ok {
			w := tabwriter.NewWriter(stdout, 0, 2, 3, ' ', 0)
			_, _ = fmt.Fprintln(w, "ID\tNAME / FILE\tSTATUS")
			for _, item := range items {
				r, ok := item.(map[string]any)
				if !ok {
					continue
				}
				pick := func(keys ...string) string {
					for _, k := range keys {
						if x, ok := r[k].(string); ok && x != "" {
							return x
						}
					}
					return "-"
				}
				_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", pick("id", "key"), pick("name", "filename", "channel_name", "action"), pick("status", "role", "driver"))
			}
			_ = w.Flush()
			return 0
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		_, _ = fmt.Fprintln(stdout, string(b))
		return 0
	}
	if *dry && *apply || fs.NArg() > 1 {
		return fail(errors.New("conflicting flags or unexpected positional arguments"), 2)
	}
	if fs.NArg() == 1 {
		if *id != "" {
			return fail(errors.New("ID specified twice"), 2)
		}
		*id = fs.Arg(0)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if op == "logout" {
		if *apply {
			if e := operations.Logout(); e != nil {
				return fail(e, 1)
			}
		}
		return emit(map[string]any{"applied": *apply, "effect": "remove local saved credentials only"})
	}
	if op == "login" {
		if !*apply {
			return emit(map[string]any{"applied": false, "target": *origin, "effect": "verify token and save private local CLI context"})
		}
		if !*stdinToken {
			return fail(errors.New("supply --token-stdin with --apply; do not pass secrets on argv"), 2)
		}
		b, e := io.ReadAll(io.LimitReader(os.Stdin, 8193))
		if e != nil || len(b) > 8192 {
			return fail(errors.New("cannot read token"), 2)
		}
		token := strings.TrimSpace(string(b))
		c, e := operations.NewClient(*origin, token)
		if e != nil {
			return fail(e, 2)
		}
		a, _ := operations.FindAction("whoami")
		if _, e = c.Execute(ctx, a, operations.ActionArgs{}); e != nil {
			return fail(e, 3)
		}
		if e = operations.SaveLogin(*origin, token); e != nil {
			return fail(e, 1)
		}
		return emit(map[string]any{"applied": true, "target": *origin})
	}
	a, ok := operations.FindAction(op)
	if !ok {
		return fail(errors.New("unknown command"), 2)
	}
	v := operations.ActionArgs{ID: *id, Rule: *rule, Status: *status, Limit: *limit, Apply: *apply, Body: map[string]any{}}
	if *body != "" && *input != "" {
		return fail(errors.New("choose --body or -f"), 2)
	}
	if *body != "" {
		if e := json.Unmarshal([]byte(*body), &v.Body); e != nil {
			return fail(e, 2)
		}
	}
	if *input != "" {
		var source io.Reader = os.Stdin
		if *input != "-" {
			f, e := os.Open(*input) //nolint:gosec // Explicit operator-selected manifest, not a remote request path.
			if e != nil {
				return fail(e, 2)
			}
			defer func() { _ = f.Close() }()
			source = f
		}
		b, e := io.ReadAll(io.LimitReader(source, 1<<20+1))
		if e != nil || len(b) > 1<<20 {
			return fail(errors.New("manifest exceeds 1 MiB or cannot be read"), 2)
		}
		var spec map[string]any
		d := yaml.NewDecoder(bytes.NewReader(b))
		if e = d.Decode(&spec); e != nil || !errors.Is(d.Decode(&map[string]any{}), io.EOF) {
			return fail(errors.New("provide one YAML or JSON object"), 2)
		}
		if op == "diff" || op == "apply" {
			v.Body["spec"] = spec
		} else {
			v.Body = spec
		}
	}
	if *hash != "" {
		v.Body["plan_hash"] = *hash
	}
	c, e := operations.ContextClient(*origin)
	if e != nil {
		return fail(e, 2)
	}
	result, e := c.Execute(ctx, a, v)
	if e != nil {
		return fail(e, 3)
	}
	if op == "export" && (!*js || *outFile != "") {
		b, e := yaml.Marshal(result)
		if e != nil {
			return fail(e, 1)
		}
		if *outFile != "" {
			if *dry {
				return emit(map[string]any{"applied": false, "destination": *outFile})
			}
			dir, e := os.OpenRoot(filepath.Dir(*outFile))
			if e != nil {
				return fail(e, 1)
			}
			defer func() { _ = dir.Close() }()
			f, e := dir.OpenFile(filepath.Base(*outFile), os.O_WRONLY|os.O_EXCL|os.O_CREATE, 0600)
			if e != nil {
				return fail(e, 1)
			}
			_, e = f.Write(b)
			ec := f.Close()
			if e == nil {
				e = ec
			}
			if e != nil {
				return fail(e, 1)
			}
			return emit(map[string]any{"file": *outFile, "bytes": len(b)})
		}
		_, _ = stdout.Write(b)
		return 0
	}
	return emit(result)
}
