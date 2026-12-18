package security

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

var (
	cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")
	benchPrefix = netip.MustParsePrefix("198.18.0.0/15")
)

// SSRFPolicy governs outbound HTTP, S3, OIDC, and SMTP destinations.
type SSRFPolicy struct {
	AllowPrivate  bool
	AllowedHosts  map[string]struct{}
	AllowEnvProxy bool
}

func NewSSRFPolicy(allowPrivate bool, allowedHosts []string) SSRFPolicy {
	hosts := make(map[string]struct{}, len(allowedHosts))
	for _, h := range allowedHosts {
		if normalized := strings.ToLower(strings.TrimSpace(h)); normalized != "" {
			hosts[normalized] = struct{}{}
		}
	}
	return SSRFPolicy{
		AllowPrivate: allowPrivate,
		AllowedHosts: hosts,
	}
}

func (p SSRFPolicy) isHostExplicitlyAllowed(host string) bool {
	if len(p.AllowedHosts) == 0 {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(host))
	if _, ok := p.AllowedHosts[h]; ok {
		return true
	}
	for pattern := range p.AllowedHosts {
		if strings.HasPrefix(pattern, "*.") && strings.HasSuffix(h, pattern[1:]) {
			return true
		}
	}
	return false
}

// IsBlockedIP reports whether an IP belongs to loopback, private, link-local, metadata, multicast, or CGNAT ranges.
func IsBlockedIP(addr netip.Addr) bool {
	ip := addr.Unmap()
	return !ip.IsValid() ||
		ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified() ||
		cgnatPrefix.Contains(ip) ||
		benchPrefix.Contains(ip)
}

// NewSafeDialContext returns a DialContext function that validates resolved target IPs inside
// net.Dialer.Control, blocking DNS rebinding and non-public IP connections for HTTP, S3, OIDC, and SMTP.
func NewSafeDialContext(policy SSRFPolicy) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			host = address
		}
		allowThisHost := policy.AllowPrivate || policy.isHostExplicitlyAllowed(host)

		dialer := &net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
			Control: func(_ string, rawAddr string, _ syscall.RawConn) error {
				if allowThisHost {
					return nil
				}
				ipStr, _, splitErr := net.SplitHostPort(rawAddr)
				if splitErr != nil {
					return domain.PermanentDeliveryError(
						domain.ErrCodeSSRFBlocked,
						fmt.Sprintf("invalid dial address %q", rawAddr),
						splitErr,
						map[string]any{"address": rawAddr},
					)
				}
				addr, parseErr := netip.ParseAddr(ipStr)
				if parseErr != nil || IsBlockedIP(addr) {
					return domain.PermanentDeliveryError(
						domain.ErrCodeSSRFBlocked,
						fmt.Sprintf("outbound connection to non-public IP %s is blocked by SSRF policy", ipStr),
						nil,
						map[string]any{"ip": ipStr, "host": host},
					)
				}
				return nil
			},
		}
		return dialer.DialContext(ctx, network, address)
	}
}

func newSafeTransport(policy SSRFPolicy, responseHeaderTimeout time.Duration) *http.Transport {
	var proxyFunc func(*http.Request) (*url.URL, error)
	if policy.AllowEnvProxy {
		proxyFunc = http.ProxyFromEnvironment
	}
	return &http.Transport{
		Proxy:                 proxyFunc,
		MaxIdleConns:          64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: responseHeaderTimeout,
		DialContext:           NewSafeDialContext(policy),
	}
}

// NewSafeHTTPClient creates an HTTP client that:
// 1. Validates resolved target IPs inside net.Dialer.Control (blocking DNS rebinding SSRF).
// 2. Disables environment proxies by default (Proxy: nil unless policy.AllowEnvProxy is true).
// 3. Does NOT follow redirects automatically (preventing credential leakage across hosts).
func NewSafeHTTPClient(policy SSRFPolicy, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: newSafeTransport(policy, 0),
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// NewSafeStreamingHTTPClient creates an SSRF-guarded HTTP client suitable for multi-GB streaming uploads.
// It leaves http.Client.Timeout at 0 (bounded by the request context) and enforces ResponseHeaderTimeout.
func NewSafeStreamingHTTPClient(policy SSRFPolicy, responseHeaderTimeout time.Duration) *http.Client {
	if responseHeaderTimeout <= 0 {
		responseHeaderTimeout = 30 * time.Second
	}
	return &http.Client{
		Timeout:   0,
		Transport: newSafeTransport(policy, responseHeaderTimeout),
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
