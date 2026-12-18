package security

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

func TestCipherEncryptDecryptAndMaskPreserve(t *testing.T) {
	dir := t.TempDir()
	key, created, err := LoadOrCreateMasterKey("", dir)
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey failed: %v", err)
	}
	if !created {
		t.Fatalf("expected newly generated key")
	}

	key2, created2, err := LoadOrCreateMasterKey("", dir)
	if err != nil {
		t.Fatalf("second LoadOrCreateMasterKey failed: %v", err)
	}
	if created2 || string(key) != string(key2) {
		t.Fatalf("expected persisted key to be reloaded identically")
	}

	c, err := NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}

	cfg := map[string]any{"host": "smtp.example.com", "password": "top-secret-password"}
	enc, err := c.EncryptConfig(cfg, []string{"password"}, nil)
	if err != nil {
		t.Fatalf("EncryptConfig failed: %v", err)
	}
	if enc["password"] == "top-secret-password" {
		t.Fatalf("password was not encrypted")
	}

	// Submitting masked password preserves previous encrypted secret.
	updated, err := c.EncryptConfig(
		map[string]any{"host": "smtp2.example.com", "password": RedactedMask},
		[]string{"password"},
		enc,
	)
	if err != nil {
		t.Fatalf("EncryptConfig with mask failed: %v", err)
	}
	dec, err := c.DecryptConfig(updated, []string{"password"})
	if err != nil {
		t.Fatalf("DecryptConfig failed: %v", err)
	}
	if dec["password"] != "top-secret-password" {
		t.Fatalf("expected preserved secret, got %v", dec["password"])
	}

	redacted := RedactConfig(enc, []string{"password"})
	if redacted["password"] != RedactedMask {
		t.Fatalf("expected redacted mask, got %v", redacted["password"])
	}
}

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword("correct-horse-battery", hash) {
		t.Fatalf("expected password to verify")
	}
	if VerifyPassword("wrong-password", hash) {
		t.Fatalf("expected wrong password to fail")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatalf("expected short password error")
	}
}

func TestPathSandbox(t *testing.T) {
	base := t.TempDir()
	allowed := filepath.Join(base, "watch")
	sibling := filepath.Join(base, "watch-evil")
	if err := os.MkdirAll(filepath.Join(allowed, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sibling, 0o750); err != nil {
		t.Fatal(err)
	}

	sb, err := NewPathSandbox([]string{allowed})
	if err != nil {
		t.Fatalf("NewPathSandbox failed: %v", err)
	}

	// Valid file inside root (even if not created yet)
	good := filepath.Join(allowed, "sub", "report.csv")
	if _, err := sb.Resolve(good); err != nil {
		t.Fatalf("expected valid path inside root, got: %v", err)
	}

	// Traversal attempt
	if _, err := sb.Resolve(filepath.Join(allowed, "..", "watch-evil", "secret.txt")); err == nil {
		t.Fatalf("expected traversal path to be rejected")
	}

	// Prefix collision attempt (/watch-evil vs /watch)
	if _, err := sb.Resolve(filepath.Join(sibling, "secret.txt")); err == nil {
		t.Fatalf("expected sibling prefix path to be rejected")
	}
}

func TestSSRFBlocksLoopbackAndAllowsAllowlist(t *testing.T) {
	if !IsBlockedIP(netip.MustParseAddr("127.0.0.1")) {
		t.Fatal("loopback must be blocked")
	}
	if !IsBlockedIP(netip.MustParseAddr("169.254.169.254")) {
		t.Fatal("cloud metadata IP must be blocked")
	}
	if !IsBlockedIP(netip.MustParseAddr("10.0.0.1")) {
		t.Fatal("RFC1918 private IP must be blocked")
	}
	if IsBlockedIP(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("public IP must be allowed")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Default policy must block loopback httptest server.
	blockedClient := NewSafeHTTPClient(NewSSRFPolicy(false, nil), 5*time.Second)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	resp, err := blockedClient.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err == nil {
		t.Fatalf("expected SSRF error when calling loopback server")
	}
	if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodeSSRFBlocked {
		t.Fatalf("expected ERR_SSRF_BLOCKED, got %v", err)
	}

	// Explicit allowPrivate permits internal endpoint.
	allowedClient := NewSafeHTTPClient(NewSSRFPolicy(true, nil), 5*time.Second)
	req2, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	resp2, err := allowedClient.Do(req2)
	if err != nil {
		t.Fatalf("expected allowPrivate request to succeed, got: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp2.StatusCode)
	}

	if tr, ok := blockedClient.Transport.(*http.Transport); !ok || tr.Proxy != nil {
		t.Fatalf("expected Proxy to be nil by default (AllowEnvProxy=false)")
	}

	// Streaming client must keep Timeout == 0 and ResponseHeaderTimeout > 0 while enforcing SSRF.
	streamClient := NewSafeStreamingHTTPClient(NewSSRFPolicy(false, nil), 12*time.Second)
	if streamClient.Timeout != 0 {
		t.Fatalf("expected streaming client Timeout=0, got %s", streamClient.Timeout)
	}
	if tr, ok := streamClient.Transport.(*http.Transport); !ok || tr.ResponseHeaderTimeout != 12*time.Second || tr.Proxy != nil {
		t.Fatalf("unexpected streaming transport config: %+v", tr)
	}

	// Explicit AllowEnvProxy opt-in enables ProxyFromEnvironment.
	proxyPolicy := NewSSRFPolicy(false, nil)
	proxyPolicy.AllowEnvProxy = true
	proxyClient := NewSafeHTTPClient(proxyPolicy, 5*time.Second)
	if tr, ok := proxyClient.Transport.(*http.Transport); !ok || tr.Proxy == nil {
		t.Fatalf("expected Proxy to be non-nil when AllowEnvProxy=true")
	}

	// NewSafeDialContext blocks loopback directly (used by SMTPDriver).
	dialFn := NewSafeDialContext(NewSSRFPolicy(false, nil))
	if conn, dialErr := dialFn(context.Background(), "tcp", srv.Listener.Addr().String()); dialErr == nil {
		_ = conn.Close()
		t.Fatalf("expected NewSafeDialContext to block loopback")
	}
}

func TestPathSandboxAlwaysDeniesDataDirEvenUnderWildcard(t *testing.T) {
	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	watchDir := filepath.Join(base, "watch")
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(watchDir, 0o750); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(dataDir, ".master.key")
	if err := os.WriteFile(secretPath, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(watchDir, "leak.key")
	if err := os.Symlink(secretPath, linkPath); err != nil {
		t.Fatal(err)
	}

	sb, err := NewPathSandbox([]string{"*"}, dataDir)
	if err != nil {
		t.Fatalf("NewPathSandbox failed: %v", err)
	}
	if !sb.Unrestricted() {
		t.Fatalf("expected unrestricted sandbox")
	}
	if _, err := sb.Resolve(filepath.Join(watchDir, "ok.csv")); err != nil {
		t.Fatalf("expected non-data path to succeed under wildcard, got: %v", err)
	}
	if _, err := sb.Resolve(secretPath); err == nil {
		t.Fatalf("expected DataDir/.master.key to be rejected even under '*'")
	}
	if _, err := sb.Resolve(linkPath); err == nil {
		t.Fatalf("expected symlink into DataDir to be rejected even under '*'")
	}
}
