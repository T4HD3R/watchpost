package operations

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/T4HD3R/watchpost/internal/config"
)

type obj = map[string]any
type rpcReq struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

const runbook = "Validate local configuration before starting. Probe health and readiness. Use rule-scoped operator credentials for sharing. Preview changes first; never include bearer tokens or recipient URLs in reports. For an offline backup, stop the server, back up to a new directory, verify with restore --dry-run, restore to an unused location, then start and probe the isolated copy. Never overwrite the original or rotate the master encryption key in place."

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
			result = obj{"tools": toolsFor(share, edit)}
		case "resources/list":
			result = obj{"resources": []obj{{"uri": "watchpost://operations/runbook", "name": "Operations runbook", "mimeType": "text/plain"}}}
		case "resources/read":
			var p struct{ URI string }
			if json.Unmarshal(q.Params, &p) != nil || p.URI != "watchpost://operations/runbook" {
				code = -32602
				msg = "Unknown resource"
				break
			}
			result = obj{"contents": []obj{{"uri": p.URI, "mimeType": "text/plain", "text": runbook}}}
		case "prompts/list":
			result = obj{"prompts": []obj{{"name": "inspect", "description": "Read-only first-run inspection"}}}
		case "prompts/get":
			var p struct{ Name string }
			if json.Unmarshal(q.Params, &p) != nil || p.Name != "inspect" {
				code = -32602
				msg = "Unknown prompt"
				break
			}
			result = obj{"messages": []obj{{"role": "user", "content": obj{"type": "text", "text": "Run config_validate, doctor and status. Report facts, concrete fixes, and what could not be checked. Do not issue links or change configuration."}}}}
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
				if !edit {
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
				code = -32602
				msg = "Unknown tool"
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
