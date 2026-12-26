package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

type gitDesired struct {
	Version   string           `json:"apiVersion"`
	Sources   []map[string]any `json:"watch_sources,omitempty"`
	Channels  []map[string]any `json:"channels,omitempty"`
	Templates []map[string]any `json:"templates,omitempty"`
	Rules     []map[string]any `json:"rules,omitempty"`
}
type gitIn struct {
	Body struct {
		Spec gitDesired `json:"spec"`
		Hash string     `json:"plan_hash,omitempty"`
	}
}
type gitChange struct {
	Resource string `json:"resource"`
	Name     string `json:"name"`
	Action   string `json:"action"`
}
type gitOut struct {
	Body struct {
		Hash     string      `json:"plan_hash"`
		Revision int64       `json:"revision"`
		Applied  bool        `json:"applied"`
		Changes  []gitChange `json:"changes"`
	}
}

func (g *gitDesired) groups() []*[]map[string]any {
	return []*[]map[string]any{&g.Sources, &g.Channels, &g.Templates, &g.Rules}
}

var envRef = regexp.MustCompile(`^\$\{ENV:(WATCHPOST_GITOPS_SECRET_[A-Z0-9_]+)\}$`)
var nonWord = regexp.MustCompile(`[^A-Z0-9]+`)
var resourceNames = []string{"watch_sources", "channels", "templates", "rules"}

func gitName(v map[string]any, i int) string {
	k := "name"
	if i == 2 {
		k = "key"
	}
	n, _ := v[k].(string)
	return n
}
func (s *Server) desiredState(ctx context.Context) (gitDesired, error) {
	b, e := s.readExport(ctx, false)
	if e != nil {
		return gitDesired{}, e
	}
	raw, e := json.Marshal(b.Body)
	if e != nil {
		return gitDesired{}, e
	}
	var spec gitDesired
	if e = json.Unmarshal(raw, &spec); e != nil {
		return spec, e
	}
	spec.Version = "watchpost.dev/v1"
	for i, group := range spec.groups() {
		for _, v := range *group {
			for _, k := range []string{"id", "created_at", "updated_at", "last_reconciled_at", "consecutive_failures", "last_success_at", "last_failure_at", "last_error_code", "last_error_message", "is_builtin", "version"} {
				delete(v, k)
			}
			if i == 1 {
				ch, _ := v["config"].(map[string]any)
				drv, _ := v["driver"].(string)
				for _, k := range s.deps.Registry.SecretFields(domain.ChannelDriver(drv)) {
					if ch[k] == security.RedactedMask {
						ch[k] = "${ENV:WATCHPOST_GITOPS_SECRET_" + nonWord.ReplaceAllString(strings.ToUpper(gitName(v, 1)+"_"+k), "_") + "}"
					}
				}
			}
		}
		sort.Slice(*group, func(a, b int) bool { return gitName((*group)[a], i) < gitName((*group)[b], i) })
	}
	return spec, nil
}
func (s *Server) registerGitOps() {
	huma.Register(s.huma, huma.Operation{OperationID: "gitops-export", Method: "GET", Path: "/api/v1/gitops/export", Tags: []string{"GitOps"}}, func(ctx context.Context, in *struct{}) (*struct{ Body gitDesired }, error) {
		state, e := s.desiredState(ctx)
		if e != nil {
			return nil, mapError(e)
		}
		return &struct{ Body gitDesired }{state}, nil
	})
	for _, op := range []string{"diff", "apply"} {
		huma.Register(s.huma, huma.Operation{OperationID: "gitops-" + op, Method: "POST", Path: "/api/v1/gitops/" + op, Tags: []string{"GitOps"}}, func(ctx context.Context, in *gitIn) (*gitOut, error) { return s.reconcile(ctx, in, op == "apply") })
	}
}
func (s *Server) reconcile(ctx context.Context, in *gitIn, apply bool) (*gitOut, error) {
	if in.Body.Spec.Version != "watchpost.dev/v1" {
		return nil, huma.Error400BadRequest("expected apiVersion: watchpost.dev/v1")
	}
	rev, e := s.deps.Store.ConfigRevision(ctx)
	if e != nil {
		return nil, mapError(e)
	}
	live, e := s.desiredState(ctx)
	if e != nil {
		return nil, mapError(e)
	}
	desired := in.Body.Spec
	encoded, e := json.Marshal(desired)
	if e != nil {
		return nil, mapError(e)
	}
	mac := hmac.New(sha256.New, s.deps.TicketSecret)
	_, _ = fmt.Fprintf(mac, "watchpost-gitops-v1:%d:", rev)
	_, _ = mac.Write(encoded)
	out := &gitOut{}

	out.Body.Revision = rev
	out.Body.Changes = []gitChange{}
	delta := gitDesired{Version: desired.Version}
	old := live.groups()
	pending := delta.groups()
	for i, group := range desired.groups() {
		existing := map[string]map[string]any{}
		for _, v := range *old[i] {
			existing[gitName(v, i)] = v
		}
		seen := map[string]bool{}
		for _, v := range *group {
			n := gitName(v, i)
			if n == "" || seen[n] {
				return nil, huma.Error422UnprocessableEntity("missing or duplicate resource name/key")
			}
			seen[n] = true
			current, found := existing[n]
			if i == 0 {
				if raw, ok := v["path"]; ok {
					p, ok := raw.(string)
					if !ok {
						return nil, huma.Error422UnprocessableEntity("watch source path must be a string")
					}
					safe, err := s.deps.Sandbox.Resolve(p)
					if err != nil {
						return nil, mapError(err)
					}
					v = maps.Clone(v)
					v["path"] = safe
				}
			}
			// Treat omissions as "leave alone", not implicit resets.
			merged := maps.Clone(current)
			if merged == nil {
				merged = map[string]any{}
			}
			for k, x := range v {
				if !gitFieldAllowed(i, k) {
					return nil, huma.Error422UnprocessableEntity("unknown or read-only " + resourceNames[i] + " field: " + k)
				}
				merged[k] = x
			}
			equal := found && matchesDeclared(v, current)
			if i == 1 {
				drv, _ := merged["driver"].(string)
				driver, ok := s.deps.Registry.Get(domain.ChannelDriver(drv))
				if !ok {
					return nil, huma.Error422UnprocessableEntity("unknown channel driver")
				}
				var actual map[string]any
				if found {
					stored, err := s.deps.Store.GetChannelByName(ctx, n)
					if err != nil {
						return nil, mapError(err)
					}
					if stored.Driver != domain.ChannelDriver(drv) {
						return nil, huma.Error422UnprocessableEntity("changing a channel driver requires a new name")
					}
					actual, err = s.deps.Cipher.DecryptConfig(stored.Config, driver.SecretFields())
					if err != nil {
						return nil, mapError(err)
					}
				}
				cfg := maps.Clone(actual)
				if cfg == nil {
					cfg = map[string]any{}
				}
				patch, ok := v["config"].(map[string]any)
				if _, declared := v["config"]; declared && !ok {
					return nil, huma.Error422UnprocessableEntity("channel config must be an object")
				}
				for k, val := range patch {
					cfg[k] = val
				}
				for _, k := range driver.SecretFields() {
					raw, declared := patch[k]
					if !declared || raw == "" {
						continue
					}
					ref, _ := raw.(string)
					match := envRef.FindStringSubmatch(ref)
					if len(match) != 2 {
						return nil, huma.Error422UnprocessableEntity("secret field " + k + " must reference a WATCHPOST_GITOPS_SECRET_ environment variable")
					}
					secret, ok := os.LookupEnv(match[1])
					if !ok || secret == "" {
						return nil, huma.Error422UnprocessableEntity("required GitOps secret is not configured: " + match[1])
					}
					entry, _ := json.Marshal([]string{n, k, match[1], secret})
					_, _ = mac.Write(entry)
					cfg[k] = secret
				}
				// Compare resolved credentials inside the process only; never put them in a response or log.
				merged["config"] = cfg
				liveComparable := maps.Clone(current)
				if liveComparable != nil {
					liveComparable["config"] = actual
				}
				equal = found && matchesDeclared(merged, liveComparable)
			}
			if equal {
				continue
			}
			action := "create"
			if found {
				action = "update"
			}
			out.Body.Changes = append(out.Body.Changes, gitChange{resourceNames[i], n, action})
			*pending[i] = append(*pending[i], merged)
		}
	}
	if next, err := s.deps.Store.ConfigRevision(ctx); err != nil || next != rev {
		return nil, huma.Error409Conflict("configuration changed while planning; retry")
	}
	out.Body.Hash = hex.EncodeToString(mac.Sum(nil))
	if apply && in.Body.Hash != out.Body.Hash {
		return nil, huma.Error409Conflict("plan_hash is missing or stale; run diff again")
	}
	if len(out.Body.Changes) == 0 {
		out.Body.Applied = apply
		return out, nil
	}
	body, e := json.Marshal(map[string]any{"watch_sources": delta.Sources, "channels": delta.Channels, "rules": delta.Rules, "templates": delta.Templates})
	if e != nil {
		return nil, mapError(e)
	}
	var bundle ExportBundle
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if e = decoder.Decode(&bundle); e != nil {
		return nil, huma.Error422UnprocessableEntity("invalid resource shape or unknown nested field")
	}
	preview, e := s.applyImportBundle(ctx, bundle, true, principalFromCtx(ctx).Username)
	if e != nil {
		return nil, huma.Error422UnprocessableEntity("configuration failed validation; check required fields, channel settings and rule references")
	}
	if len(preview.Warnings) > 0 {
		return nil, huma.Error422UnprocessableEntity("configuration contains unresolved references or unsupported values")
	}
	if apply {
		_, e = s.applyImportBundleGuard(ctx, bundle, false, principalFromCtx(ctx).Username, &rev)
		if e != nil {
			return nil, mapError(e)
		}
		out.Body.Applied = true
	}
	return out, nil
}

// Omitted fields accept server defaults; explicitly supplied fields must match.
func matchesDeclared(want, have map[string]any) bool {
	for k, v := range want {
		actual, ok := have[k]
		if !ok {
			switch x := v.(type) {
			case float64:
				if x == 0 {
					continue
				}
			case bool:
				if !x {
					continue
				}
			case string:
				if x == "" {
					continue
				}
			}
			return false
		}
		if !matchesValue(v, actual) {
			return false
		}
	}
	return true
}

func gitFieldAllowed(group int, key string) bool {
	fields := []string{
		"name path recursive include_globs exclude_globs events ignore_hidden settle_seconds enabled",
		"name category driver enabled is_default config rate_limit_per_minute",
		"key name category mode theme subject_tpl blocks markdown_tpl html_tpl text_tpl json_tpl format_config enabled",
		"name description enabled trigger_kind watch_source_name path_pattern cron_expression timezone variables priority auto_pause_enabled auto_pause_threshold actions",
	}
	return strings.Contains(" "+fields[group]+" ", " "+key+" ")
}

func matchesValue(want, have any) bool {
	switch x := want.(type) {
	case map[string]any:
		y, ok := have.(map[string]any)
		return ok && matchesDeclared(x, y)
	case []any:
		y, ok := have.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !matchesValue(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	a, _ := json.Marshal(want)
	b, _ := json.Marshal(have)
	return bytes.Equal(a, b)
}
