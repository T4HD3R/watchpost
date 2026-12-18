package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/auth"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

func TestAuthClosedPreSetupAndSetupTokenLifecycle(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)
	dataDir := t.TempDir()

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(dataDir, "auth.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	svc := auth.NewService(auth.Options{
		Store:       st,
		Clock:       clk,
		Environment: "production",
		DataDir:     dataDir,
	})

	// Pre-setup (CountUsers == 0) MUST be closed (AuthRequired() == true).
	req, err := svc.AuthRequired(ctx)
	if err != nil || !req {
		t.Fatalf("expected AuthRequired()==true before setup, got req=%v err=%v", req, err)
	}
	if _, err := svc.Authenticate(ctx, ""); err == nil {
		t.Fatal("expected anonymous request to be rejected before setup")
	}

	// Production always requires .setup.token even for loopback requests (e.g. behind a local reverse proxy).
	for _, ip := range []string{"127.0.0.1", "::1", "localhost", "203.0.113.10"} {
		if !svc.SetupTokenRequired(ip) {
			t.Fatalf("expected production setup to require setup token for %q", ip)
		}
	}

	// Development without explicit SetupToken remains frictionless; explicit SetupToken always enforces it.
	devSvc := auth.NewService(auth.Options{
		Store:       st,
		Clock:       clk,
		Environment: "development",
		DataDir:     dataDir,
	})
	if devSvc.SetupTokenRequired("127.0.0.1") {
		t.Fatal("expected development setup without SetupToken to be frictionless")
	}
	explicitSvc := auth.NewService(auth.Options{
		Store:       st,
		Clock:       clk,
		Environment: "development",
		SetupToken:  "wpb_explicit_secret",
	})
	if !explicitSvc.SetupTokenRequired("127.0.0.1") {
		t.Fatal("expected explicit SetupToken to be enforced even on loopback in development")
	}

	tok, err := svc.EnsureSetupToken(ctx)
	if err != nil || !strings.HasPrefix(tok, "wpb_") {
		t.Fatalf("expected wpb_ setup token, got %q err=%v", tok, err)
	}
	tokenFile := filepath.Join(dataDir, ".setup.token")
	if _, err := os.Stat(tokenFile); err != nil {
		t.Fatalf("expected .setup.token file to exist: %v", err)
	}

	// Missing or wrong token from loopback or remote IP fails in production.
	if _, _, err := svc.SetupAdminWithToken(ctx, "admin", "admin@example.com", "strong-password-123", "", "127.0.0.1", "ua"); err == nil {
		t.Fatal("expected empty setup token from loopback to fail in production")
	}
	if _, _, err := svc.SetupAdminWithToken(ctx, "admin", "admin@example.com", "strong-password-123", "wpb_wrong", "203.0.113.10", "ua"); err == nil {
		t.Fatal("expected wrong setup token to fail")
	}

	// Correct token succeeds from loopback and deletes .setup.token.
	user, sessionTok, err := svc.SetupAdminWithToken(ctx, "admin", "admin@example.com", "strong-password-123", tok, "127.0.0.1", "ua")
	if err != nil || user.Username != "admin" || !strings.HasPrefix(sessionTok, "wps_") {
		t.Fatalf("expected SetupAdminWithToken to succeed, got user=%+v tok=%q err=%v", user, sessionTok, err)
	}
	if _, err := os.Stat(tokenFile); !os.IsNotExist(err) {
		t.Fatalf("expected .setup.token to be deleted after setup, stat err=%v", err)
	}
}

func TestExtractClientIPAndScopedAPIKeyAuth(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "keys.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	svc := auth.NewService(auth.Options{
		Store:          st,
		Clock:          clk,
		TrustedProxies: []string{"10.0.0.0/8", "127.0.0.1"},
	})

	// Untrusted peer cannot spoof X-Forwarded-For.
	if got := auth.ExtractClientIP("198.51.100.5:4321", "203.0.113.9", "203.0.113.9", []string{"10.0.0.0/8"}); got != "198.51.100.5" {
		t.Fatalf("untrusted peer spoofed IP: got %q", got)
	}
	// Trusted proxy honors rightmost untrusted hop in X-Forwarded-For.
	if got := auth.ExtractClientIP("10.0.0.5:4321", "198.51.100.1, 203.0.113.9, 10.0.0.2", "", []string{"10.0.0.0/8"}); got != "203.0.113.9" {
		t.Fatalf("expected rightmost untrusted hop 203.0.113.9, got %q", got)
	}

	// Scoped API Key (wpk_...) authentication & expiration.
	rawKey, err := security.GenerateOpaqueToken("wpk_")
	if err != nil {
		t.Fatal(err)
	}
	exp := now.Add(1 * time.Hour)
	created, err := st.CreateAPIKey(ctx, domain.APIKey{
		Name:           "CI Uploader",
		KeyPrefix:      rawKey[:12],
		TokenHash:      security.HashToken(rawKey),
		Role:           domain.RoleOperator,
		IngestOnly:     true,
		AllowedRuleIDs: []string{"rul_1"},
		ExpiresAt:      &exp,
		CreatedBy:      "admin",
	})
	if err != nil {
		t.Fatal(err)
	}

	p, err := svc.Authenticate(ctx, "Bearer "+rawKey)
	if err != nil {
		t.Fatalf("expected wpk_ key to authenticate, got: %v", err)
	}
	if !p.IsMachine || !p.IngestOnly || p.APIKeyID != created.ID || p.Role != domain.RoleOperator || len(p.AllowedRuleIDs) != 1 || p.AllowedRuleIDs[0] != "rul_1" {
		t.Fatalf("unexpected principal for API key: %+v", p)
	}

	// Verify TouchAPIKeyLastUsed is debounced within 60s window.
	k1, _ := st.GetAPIKey(ctx, created.ID)
	if k1.LastUsedAt == nil || !k1.LastUsedAt.Equal(now) {
		t.Fatalf("expected initial last_used_at=%s, got %v", now, k1.LastUsedAt)
	}
	clk.Advance(10 * time.Second)
	if _, err := svc.Authenticate(ctx, "Bearer "+rawKey); err != nil {
		t.Fatal(err)
	}
	k2, _ := st.GetAPIKey(ctx, created.ID)
	if !k2.LastUsedAt.Equal(now) {
		t.Fatalf("expected last_used_at debounced within 60s, got %v", k2.LastUsedAt)
	}
	clk.Advance(60 * time.Second)
	if _, err := svc.Authenticate(ctx, "Bearer "+rawKey); err != nil {
		t.Fatal(err)
	}
	k3, _ := st.GetAPIKey(ctx, created.ID)
	if !k3.LastUsedAt.After(now) {
		t.Fatalf("expected last_used_at updated after 60s debounce window, got %v", k3.LastUsedAt)
	}

	// Expired API key is rejected.
	clk.Advance(2 * time.Hour)
	if _, err := svc.Authenticate(ctx, "Bearer "+rawKey); err == nil {
		t.Fatal("expected expired API key to be rejected")
	}

	// RBAC checks for v1 endpoints.
	if auth.RequiredRole(http.MethodGet, "/api/v1/audit-logs") != domain.RoleAdmin {
		t.Fatal("audit-logs must require admin")
	}
	if auth.RequiredRole(http.MethodPost, "/api/v1/storage/gc") != domain.RoleAdmin {
		t.Fatal("storage/gc must require admin")
	}
	if auth.RequiredRole(http.MethodPost, "/api/v1/watch-sources/preview-match") != domain.RoleViewer {
		t.Fatal("preview-match must require viewer")
	}
}

func TestLoginLockoutIsBoundedAndPerIP(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "lock.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	svc := auth.NewService(auth.Options{
		Store:            st,
		Clock:            clk,
		LoginMaxFailures: 2,
		LoginLockout:     5 * time.Minute,
	})
	if _, _, err := svc.SetupAdmin(ctx, "admin", "admin@example.com", "strong-password-123", "127.0.0.1", "ua"); err != nil {
		t.Fatal(err)
	}

	// Fail twice from attacker IP -> locked out for attacker IP, NOT for legitimate IP.
	_, _, _ = svc.Login(ctx, "admin", "wrong", "203.0.113.1", "ua")
	_, _, _ = svc.Login(ctx, "admin", "wrong", "203.0.113.1", "ua")
	if _, _, err := svc.Login(ctx, "admin", "strong-password-123", "203.0.113.1", "ua"); err == nil {
		t.Fatal("expected attacker IP to be rate limited")
	}
	if _, _, err := svc.Login(ctx, "admin", "strong-password-123", "198.51.100.2", "ua"); err != nil {
		t.Fatalf("expected legitimate IP to still log in, got: %v", err)
	}

	// Smoke-test map cap eviction with >4100 distinct keys (no panic, stays bounded).
	for i := 0; i < 4105; i++ {
		_, _, _ = svc.Login(ctx, "nobody", "wrong", fmt.Sprintf("198.51.%d.%d", i/256, i%256), "ua")
	}
}
