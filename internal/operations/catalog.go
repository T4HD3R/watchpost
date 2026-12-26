package operations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

type Action struct {
	Name, CLI, Verb, Path, Description string
	Tier                               int
}

var Catalog = []Action{
	{"whoami", "whoami", "GET", "/auth/me", "Inspect the authenticated identity and role.", 0}, {"queue_stats", "queue stats", "GET", "/stats/queue", "Inspect queue depth and worker state.", 0}, {"storage_stats", "storage stats", "GET", "/storage/stats", "Inspect retained and pinned bytes.", 0}, {"list_rules", "rules list", "GET", "/rules", "List configured rules.", 0}, {"get_rule", "rules get", "GET", "/rules/{id}", "Inspect one rule without secret settings.", 0}, {"list_channels", "channels list", "GET", "/channels", "List channels without credential configuration.", 0}, {"list_watch_sources", "sources list", "GET", "/watch-sources", "List enabled directory sources.", 0}, {"list_deliveries", "deliveries list", "GET", "/deliveries", "List recent deliveries; filter by status or rule ID.", 0}, {"get_delivery", "deliveries get", "GET", "/deliveries/{id}", "Inspect a delivery without payload bodies.", 0}, {"diagnose_delivery", "deliveries diagnose", "GET", "/deliveries/{id}/diagnose", "Inspect cause, attempts, retention and repair action.", 0}, {"list_shares", "shares list", "GET", "/shares", "List share metadata, not bearer URLs.", 0}, {"list_events", "events list", "GET", "/events", "Inspect recent file events.", 0}, {"list_audit_logs", "audit list", "GET", "/audit-logs", "Inspect audit records without detail payloads.", 0}, {"list_templates", "templates list", "GET", "/templates", "List template metadata.", 0}, {"diff_declarative_spec", "diff", "POST", "/gitops/diff", "Preview a declarative spec. API requires an administrator.", 0},
	{"test_channel", "channels test", "POST", "/channels/{id}/test", "Test the configured channel. May contact its external service.", 1}, {"run_rule", "rules run", "POST", "/rules/{id}/run", "Run an existing rule; real deliveries may be sent.", 1}, {"retry_delivery", "deliveries retry", "POST", "/deliveries/{id}/retry", "Retry one failed or canceled delivery.", 1}, {"bulk_redrive_failed", "deliveries bulk-retry", "POST", "/deliveries/bulk-retry", "Redrive up to 100 matching deliveries.", 1}, {"bulk_cancel", "deliveries bulk-cancel", "POST", "/deliveries/bulk-cancel", "Cancel up to 100 matching pending or staged deliveries.", 1}, {"cancel_delivery", "deliveries cancel", "POST", "/deliveries/{id}/cancel", "Cancel one queued delivery.", 1}, {"resume_paused_rule", "rules resume", "POST", "/rules/{id}/resume", "Probe a failed delivery or resume a paused rule.", 1}, {"create_share_link", "shares create", "POST", "/shares", "Issue an expiring link for selected retained attachments.", 1}, {"revoke_share_link", "shares revoke", "POST", "/shares/{id}/revoke", "Immediately withdraw a recipient link.", 1}, {"extend_share_link", "shares extend", "POST", "/shares/{id}/extend", "Extend validity or adjust the download cap.", 1}, {"enable_rule", "rules enable", "POST", "/rules/{id}/enabled", "Enable a rule not paused by its circuit breaker.", 1}, {"disable_rule", "rules disable", "POST", "/rules/{id}/enabled", "Stop a rule from accepting new work.", 1},
	{"apply_declarative_spec", "apply", "POST", "/gitops/apply", "Apply a reviewed declarative plan using its plan_hash.", 2}, {"run_storage_gc", "storage gc", "POST", "/storage/gc", "Run storage retention and quota collection.", 2}, {"list_keys", "keys list", "GET", "/api-keys", "List key metadata, never token values.", 3}, {"create_key", "keys create", "POST", "/api-keys", "Issue a scoped credential; keep its one-time output private.", 3}, {"revoke_key", "keys revoke", "DELETE", "/api-keys/{id}", "Revoke one operator credential.", 3}, {"export_declarative", "export", "GET", "/gitops/export", "Export portable desired state with secret references.", 3},
}

type ActionArgs struct {
	ID       string         `json:"id,omitempty"`
	Status   string         `json:"status,omitempty"`
	Rule     string         `json:"rule_id,omitempty"`
	Limit    int            `json:"limit,omitempty"`
	Body     map[string]any `json:"body,omitempty"`
	Apply    bool           `json:"apply,omitempty"`
	Revision string         `json:"revision,omitempty"`
}

func (a Action) Mutates() bool { return a.Verb != "GET" && a.Name != "diff_declarative_spec" }
func (a Action) PathFor(v ActionArgs) (string, error) {
	p := a.Path
	if strings.Contains(p, "{id}") {
		if v.ID == "" || len(v.ID) > 128 || strings.ContainsAny(v.ID, "/\\%?#") || v.ID == "." || v.ID == ".." {
			return "", errors.New("expected a valid resource ID")
		}
		p = strings.Replace(p, "{id}", url.PathEscape(v.ID), 1)
	}
	if a.Verb == "GET" && (v.Status != "" || v.Rule != "" || v.Limit != 0) {
		q := url.Values{}
		if v.Status != "" {
			q.Set("status", v.Status)
		}
		if v.Rule != "" {
			q.Set("rule_id", v.Rule)
		}
		if v.Limit < 0 || v.Limit > 100 {
			return "", errors.New("limit must be 1–100")
		}
		if v.Limit > 0 {
			q.Set("limit", fmt.Sprint(v.Limit))
		}
		p += "?" + q.Encode()
	}
	return "/api/v1" + p, nil
}
func (c Client) Execute(ctx context.Context, a Action, v ActionArgs) (map[string]any, error) {
	p, e := a.PathFor(v)
	if e != nil {
		return nil, e
	}
	body := map[string]any{}
	for k, x := range v.Body {
		body[k] = x
	}
	if a.Name == "enable_rule" || a.Name == "disable_rule" {
		body["enabled"] = a.Name == "enable_rule"
	}
	if a.Verb == "GET" {
		if len(body) > 0 {
			return nil, errors.New("GET does not accept a body")
		}
		return c.request(ctx, "GET", p, nil, true)
	}
	if !a.Mutates() {
		return c.request(ctx, a.Verb, p, body, true)
	}
	switch a.Name {
	case "bulk_redrive_failed", "bulk_cancel", "resume_paused_rule", "create_share_link", "revoke_share_link", "extend_share_link", "enable_rule", "disable_rule":
		body["apply"] = v.Apply
	case "apply_declarative_spec":
		if !v.Apply {
			return c.request(ctx, "POST", "/api/v1/gitops/diff", map[string]any{"spec": body["spec"]}, true)
		}
		if _, ok := body["plan_hash"].(string); !ok {
			return nil, errors.New("a plan_hash from diff is required")
		}
	default:
		if !v.Apply {
			return map[string]any{"applied": false, "operation": a.Name, "id": v.ID, "impact": a.Description}, nil
		}
	}
	return c.request(ctx, a.Verb, p, body, true)
}
func FindAction(name string) (Action, bool) {
	for _, a := range Catalog {
		if a.Name == name || a.CLI == name {
			return a, true
		}
	}
	return Action{}, false
}
func (c Client) Agent() Client { c.via = "mcp"; return c }
func previewKey(name string, v ActionArgs) string {
	v.Apply = false
	v.Revision = ""
	if v.Body != nil {
		b := make(map[string]any, len(v.Body))
		for k, x := range v.Body {
			if k != "plan_hash" {
				b[k] = x
			}
		}
		v.Body = b
	}
	data, _ := json.Marshal(v)
	h := sha256.Sum256(append([]byte(name+"\x00"), data...))
	return hex.EncodeToString(h[:])
}
func compact(v any) any {
	switch t := v.(type) {
	case []any:
		if len(t) > 25 {
			t = t[:25]
		}
		for i, x := range t {
			t[i] = compact(x)
		}
	case map[string]any:
		for k, x := range t {
			switch k {
			case "config", "target_config", "response_summary", "detail", "request_preview", "rendered_body", "html_tpl", "markdown_tpl", "text_tpl", "json_tpl", "blocks", "session_token", "avatar_url", "variables", "snapshot_path", "password", "token", "secret", "blob_sha256":
				delete(t, k)
			default:
				t[k] = compact(x)
			}
		}
	}
	return v
}
