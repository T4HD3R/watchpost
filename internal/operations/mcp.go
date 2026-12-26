package operations

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/skills"

	"github.com/T4HD3R/watchpost/internal/config"
)

type obj = map[string]any
type rpcReq struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func schema(props obj, required ...string) obj {
	s := obj{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}
func tool(name, desc string, inputs obj, readonly bool) obj {
	return obj{"name": name, "description": desc, "inputSchema": inputs, "annotations": obj{"readOnlyHint": readonly, "destructiveHint": false}}
}
func toolsFor(share, edit bool) []obj {
	tools := []obj{tool("status", "Read live health, readiness and version from the configured target.", schema(obj{}), true), tool("doctor", "Inspect local effective configuration without modifying state.", schema(obj{}), true), tool("config_validate", "Validate local YAML and environment, without echoing secrets.", schema(obj{}), true)}
	if share {
		tools = append(tools, tool("share", "Preview a recipient link, or set apply=true to issue one. Issuing twice creates two links.", schema(obj{"delivery": obj{"type": "string", "minLength": 1}, "index": obj{"type": "integer", "minimum": 0}, "ttl_seconds": obj{"type": "integer", "minimum": 60, "maximum": 86400}, "apply": obj{"type": "boolean", "default": false}}, "delivery"), false))
	}
	if edit {
		tools = append(tools, tool("config_log_level", "Preview a local log-level change. Apply requires the preview revision. Does not reload the service.", schema(obj{"level": obj{"type": "string", "enum": []string{"debug", "info", "warn", "error"}}, "revision": obj{"type": "string"}, "apply": obj{"type": "boolean", "default": false}}, "level"), false))
	}
	return tools
}
func ServeMCP(in io.Reader, out io.Writer, c Client, share, edit bool, version string) error {
	return ServeMCPProfile(in, out, c, share, edit, version, "readonly")
}
func ServeMCPProfile(in io.Reader, out io.Writer, c Client, share, edit bool, version, profile string) error {
	tier := 0
	switch profile {
	case "readonly":
	case "operator":
		tier = 1
	case "admin":
		tier = 2
	default:
		return errors.New("profile must be readonly, operator or admin")
	}
	c = c.Agent()
	plans := map[string]time.Time{}
	resources := map[string]string{"runbook": skills.Ops, "error-codes": "Use the stable error_code, not localized text. ERR_VALIDATION: correct inputs. ERR_CONFLICT: refresh the plan. Check the release HTTP reference for the complete dictionary.", "declarative-schema": "apiVersion: watchpost.dev/v1; arrays: watch_sources, channels, templates, rules. Use name or template key; secrets use service-approved environment references; apply requires the hash from diff."}
	prompts := map[string]string{"inspect": "Inspect status, doctor and queue_stats; do not mutate.", "triage-failures": "List failed deliveries; diagnose one ID and inspect its channel. Preview retry only after correcting the cause.", "share-safely": "Verify the recipient, retained file, expiry and cap. Preview before issuance. Do not log the share URL.", "gitops-sync": "Read current state and diff a versioned spec. Present scope and rollback. Only apply the approved plan_hash."}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 4096), 256<<10)
	enc := json.NewEncoder(out)
	initialized := false
	ready := false
	for sc.Scan() {
		var q rpcReq
		parse := json.Unmarshal(sc.Bytes(), &q)
		reply := func(v any, code int, msg string) error {
			id := q.ID
			if len(id) == 0 {
				id = json.RawMessage("null")
			}
			m := obj{"jsonrpc": "2.0", "id": id}
			if code != 0 {
				m["error"] = obj{"code": code, "message": msg}
			} else {
				m["result"] = v
			}
			return enc.Encode(m)
		}
		if parse != nil {
			if e := reply(nil, -32700, "Parse error"); e != nil {
				return e
			}
			continue
		}
		if q.Version != "2.0" || q.Method == "" {
			if e := reply(nil, -32600, "Invalid request"); e != nil {
				return e
			}
			continue
		}
		if len(q.ID) == 0 {
			if q.Method == "notifications/initialized" && initialized {
				ready = true
			}
			continue
		}
		if !ready && q.Method != "initialize" && q.Method != "ping" {
			if e := reply(nil, -32002, "Complete initialization first"); e != nil {
				return e
			}
			continue
		}
		result, code, msg := any(nil), 0, ""
		switch q.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			if initialized || json.Unmarshal(q.Params, &p) != nil || p.ProtocolVersion == "" {
				code = -32602
				msg = "Invalid initialize request"
				break
			}
			initialized = true
			protocol := p.ProtocolVersion
			switch protocol {
			case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
			default:
				protocol = "2025-11-25"
			}
			result = obj{"protocolVersion": protocol, "capabilities": obj{"tools": obj{}, "resources": obj{}, "prompts": obj{}}, "serverInfo": obj{"name": "watchpost", "version": version}}
		case "ping":
			result = obj{}
		case "tools/list":
			list := toolsFor(share, edit || tier == 2)
			for _, a := range Catalog {
				if a.Tier > tier {
					continue
				}
				props := obj{"id": obj{"type": "string"}, "status": obj{"type": "string"}, "rule_id": obj{"type": "string"}, "limit": obj{"type": "integer", "minimum": 1, "maximum": 100}}
				if a.Verb != "GET" {
					props["body"] = obj{"type": "object"}
				}
				if a.Mutates() {
					props["apply"] = obj{"type": "boolean", "default": false}
					props["revision"] = obj{"type": "string"}
				}
				t := tool(a.Name, a.Description, schema(props), !a.Mutates())
				if a.Mutates() {
					t["annotations"] = obj{"readOnlyHint": false, "destructiveHint": true}
				}
				list = append(list, t)
			}
			result = obj{"tools": list}
		case "resources/list":
			list := []obj{}
			for _, n := range []string{"runbook", "error-codes", "declarative-schema"} {
				list = append(list, obj{"uri": "watchpost://operations/" + n, "name": n, "mimeType": "text/plain"})
			}
			result = obj{"resources": list}
		case "resources/read":
			var p struct{ URI string }
			_ = json.Unmarshal(q.Params, &p)
			name, ok := strings.CutPrefix(p.URI, "watchpost://operations/")
			text := resources[name]
			if !ok || text == "" {
				code = -32602
				msg = "Unknown resource"
				break
			}
			result = obj{"contents": []obj{{"uri": p.URI, "mimeType": "text/plain", "text": text}}}
		case "prompts/list":
			list := []obj{}
			for _, n := range []string{"inspect", "triage-failures", "share-safely", "gitops-sync"} {
				list = append(list, obj{"name": n, "description": prompts[n]})
			}
			result = obj{"prompts": list}
		case "prompts/get":
			var p struct{ Name string }
			_ = json.Unmarshal(q.Params, &p)
			txt := prompts[p.Name]
			if txt == "" {
				code = -32602
				msg = "Unknown prompt"
				break
			}
			result = obj{"messages": []obj{{"role": "user", "content": obj{"type": "text", "text": txt}}}}
		case "tools/call":
			var p struct {
				Name      string
				Arguments json.RawMessage
			}
			if json.Unmarshal(q.Params, &p) != nil {
				code = -32602
				msg = "Invalid tool parameters"
				break
			}
			a := p.Arguments
			if len(a) == 0 {
				a = json.RawMessage("{}")
			}
			if !strings.HasPrefix(strings.TrimSpace(string(a)), "{") {
				code = -32602
				msg = "Expected arguments object"
				break
			}
			decode := func(v any) error {
				d := json.NewDecoder(strings.NewReader(string(a)))
				d.DisallowUnknownFields()
				return d.Decode(v)
			}
			var data any
			var e error
			switch p.Name {
			case "status", "doctor", "config_validate":
				if e = decode(&struct{}{}); e != nil {
					break
				}
				if p.Name == "status" {
					data, e = c.Status(context.Background())
					break
				}
				var cfg config.Config
				cfg, e = config.Load()
				if e == nil {
					if p.Name == "doctor" {
						data = Doctor(cfg)
					} else {
						data = obj{"valid": true}
					}
				}
			case "share":
				if !share {
					code = -32602
					msg = "Tool unavailable"
					break
				}
				var v struct {
					Delivery string
					Index    int
					TTL      int `json:"ttl_seconds"`
					Apply    bool
				}
				v.TTL = 900
				if e = decode(&v); e == nil {
					data, e = c.Share(context.Background(), v.Delivery, v.Index, v.TTL, v.Apply)
				}
			case "config_log_level":
				if !edit && tier != 2 {
					code = -32602
					msg = "Tool unavailable"
					break
				}
				var v struct {
					Level, Revision string
					Apply           bool
				}
				if e = decode(&v); e == nil {
					data, e = SetLogLevel(v.Level, v.Revision, v.Apply)
				}
			default:
				act, ok := FindAction(p.Name)
				if !ok || act.Name != p.Name || act.Tier > tier {
					code = -32602
					msg = "Unknown tool"
					break
				}
				var v ActionArgs
				if e = decode(&v); e != nil {
					break
				}
				key := previewKey(act.Name, v)
				if act.Mutates() && v.Apply {
					if v.Revision != key || !time.Now().Before(plans[key]) {
						e = errors.New("preview first; provide its current revision")
						break
					}
					delete(plans, key)
				}
				var out map[string]any
				out, e = c.Execute(context.Background(), act, v)
				if e == nil {
					if act.Mutates() && !v.Apply {
						now := time.Now()
						for k, t := range plans {
							if !now.Before(t) {
								delete(plans, k)
							}
						}
						if len(plans) >= 128 {
							e = errors.New("too many pending previews")
							break
						}
						plans[key] = now.Add(2 * time.Minute)
						out["revision"] = key
					}
					data = compact(out)
				}
			}
			if code == 0 {
				var b []byte
				if e != nil {
					b = []byte(e.Error())
				} else {
					b, _ = json.Marshal(data)
				}
				result = obj{"isError": e != nil, "content": []obj{{"type": "text", "text": string(b)}}}
			}
		default:
			code = -32601
			msg = "Method not found"
		}
		if e := reply(result, code, msg); e != nil {
			return fmt.Errorf("write response: %w", e)
		}
	}
	return sc.Err()
}
