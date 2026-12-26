package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/config"
)

type Client struct {
	origin, token string
	transport     *http.Client
}

func NewClient(origin, token string) (Client, error) {
	u, e := url.Parse(origin)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return Client{}, errors.New("target must be an HTTP(S) origin")
	}
	ip := net.ParseIP(u.Hostname())
	loopbackHTTP := u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback()))
	if u.Scheme != "https" && !loopbackHTTP {
		return Client{}, errors.New("use HTTPS for remote hosts or HTTP loopback for local probes")
	}
	return Client{strings.TrimRight(origin, "/"), token, &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c Client) request(ctx context.Context, method, path string, body any, auth bool) (map[string]any, error) {
	var data []byte
	if body != nil {
		var e error
		data, e = json.Marshal(body)
		if e != nil {
			return nil, e
		}
	}
	req, e := http.NewRequestWithContext(ctx, method, c.origin+path, bytes.NewReader(data))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, e := c.transport.Do(req)
	if e != nil {
		return nil, fmt.Errorf("target unavailable: %w", e)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s: HTTP %d; check readiness, token role and rule scope", path, resp.StatusCode)
	}
	var m map[string]any
	if e = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); e != nil {
		return nil, errors.New("expected JSON from Watchpost; check configured origin")
	}
	return m, nil
}
func (c Client) Status(ctx context.Context) (map[string]any, error) {
	health, e := c.request(ctx, "GET", "/healthz", nil, false)
	if e != nil {
		return nil, e
	}
	ready, e := c.request(ctx, "GET", "/readyz", nil, false)
	if e != nil {
		return nil, e
	}
	if health["status"] != "ok" || ready["status"] != "ready" {
		return nil, errors.New("target is not a ready Watchpost instance")
	}
	return map[string]any{"target": c.origin, "live": true, "ready": true, "version": health["version"]}, nil
}
func (c Client) Share(ctx context.Context, id string, index, ttl int, apply bool) (map[string]any, error) {
	if c.token == "" {
		return nil, errors.New("set WATCHPOST_CLIENT_TOKEN to an operator key scoped to the delivery rule")
	}
	if id == "" || len(id) > 128 || strings.ContainsAny(id, "/\\?#%") || id == "." || id == ".." || index < 0 || ttl < 60 || ttl > 604800 {
		return nil, errors.New("provide a delivery ID, nonnegative attachment index and TTL of 60–604800 seconds")
	}
	result, e := c.request(ctx, "POST", "/api/v1/deliveries/"+url.PathEscape(id)+"/attachments/"+strconv.Itoa(index)+"/share", map[string]any{"apply": apply, "ttl_seconds": ttl}, true)
	if e != nil {
		return nil, e
	}
	if s, ok := result["share_url"].(string); ok && strings.HasPrefix(s, "/share/") {
		result["share_url"] = c.origin + s
	}
	return result, nil
}
func Doctor(cfg config.Config) map[string]any {
	findings := []string{}
	if cfg.WebOrigin == "" {
		findings = append(findings, "Set web_origin to the recipient-facing HTTPS origin before sharing outside this host.")
	}
	if strings.EqualFold(cfg.Environment, "development") {
		findings = append(findings, "Use production mode before exposing bootstrap to a network.")
	}
	for _, root := range cfg.WatchRoots {
		if root == "*" {
			findings = append(findings, "Replace unrestricted watch roots with explicit directories.")
			continue
		}
		if fi, e := os.Stat(root); e != nil || !fi.IsDir() {
			findings = append(findings, "A watch root is missing or inaccessible; create it or fix the mount.")
		}
	}
	_, dbErr := os.Stat(cfg.DBPath())
	return map[string]any{"valid": true, "database_present": dbErr == nil, "findings": findings, "mode": "read-only", "environment": cfg.Environment}
}
