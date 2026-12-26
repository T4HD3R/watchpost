package auth

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

// Principal describes the authenticated caller attached to a request context.
type Principal struct {
	UserID         string          `json:"user_id,omitempty"`
	Username       string          `json:"username"`
	DisplayName    string          `json:"display_name,omitempty"`
	Email          string          `json:"email,omitempty"`
	AvatarURL      string          `json:"avatar_url,omitempty"`
	Role           domain.UserRole `json:"role"`
	IsMachine      bool            `json:"is_machine"`
	Anonymous      bool            `json:"anonymous"`
	APIKeyID       string          `json:"api_key_id,omitempty"`
	IngestOnly     bool            `json:"ingest_only,omitempty"`
	AllowedRuleIDs []string        `json:"allowed_rule_ids,omitempty"`
}

const (
	maxAvatarURLLength  = 512 * 1024 // 512 KiB (supports data:image/* base64 uploads)
	maxLockoutEntries   = 4096
	apiKeyTouchDebounce = 60 * time.Second
	setupTokenFileName  = ".setup.token"
)

// ValidateAvatarURL ensures user avatar URLs are empty, http(s), or safe raster image data URLs.
func ValidateAvatarURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > maxAvatarURLLength {
		return "", domain.ValidationError("avatar image is too large (max 512 KiB)", map[string]any{"field": "avatar_url"})
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		if len(trimmed) > 2048 {
			return "", domain.ValidationError("avatar URL is too long", map[string]any{"field": "avatar_url"})
		}
		return trimmed, nil
	}
	if strings.HasPrefix(lower, "data:image/png;base64,") ||
		strings.HasPrefix(lower, "data:image/jpeg;base64,") ||
		strings.HasPrefix(lower, "data:image/jpg;base64,") ||
		strings.HasPrefix(lower, "data:image/webp;base64,") ||
		strings.HasPrefix(lower, "data:image/gif;base64,") {
		return trimmed, nil
	}
	return "", domain.ValidationError("avatar must be an http(s) URL or PNG/JPEG/WebP/GIF image", map[string]any{"field": "avatar_url"})
}

type lockoutState struct {
	failures    int
	lockedUntil time.Time
	lastAttempt time.Time
}

type Options struct {
	Store            *store.Store
	Clock            domain.Clock
	Environment      string
	DataDir          string
	SetupToken       string
	TrustedProxies   []string
	RequireAuthEnv   bool
	APIToken         string
	SessionTTL       time.Duration
	LoginMaxFailures int
	LoginLockout     time.Duration
}

// Service manages user authentication, opaque bearer sessions, scoped API keys, login rate limiting, and RBAC policy.
type Service struct {
	opts           Options
	trustedProxies []netip.Prefix

	cacheMu        sync.Mutex
	authReqCached  bool
	authReqVal     bool
	authReqExpires time.Time

	setupMu    sync.Mutex
	setupToken string

	lockMu  sync.Mutex
	lockout map[string]lockoutState

	keyTouchMu   sync.Mutex
	keyLastTouch map[string]time.Time
}

func NewService(opts Options) *Service {
	if opts.Clock == nil {
		opts.Clock = domain.SystemClock{}
	}
	if opts.SessionTTL <= 0 {
		opts.SessionTTL = 72 * time.Hour
	}
	if opts.LoginMaxFailures <= 0 {
		opts.LoginMaxFailures = 5
	}
	if opts.LoginLockout <= 0 {
		opts.LoginLockout = 15 * time.Minute
	}
	return &Service{
		opts:           opts,
		trustedProxies: parseTrustedProxies(opts.TrustedProxies),
		setupToken:     strings.TrimSpace(opts.SetupToken),
		lockout:        make(map[string]lockoutState),
		keyLastTouch:   make(map[string]time.Time),
	}
}

func (s *Service) InvalidateCache() {
	s.cacheMu.Lock()
	s.authReqCached = false
	s.cacheMu.Unlock()
}

// AuthRequired resolves effective authentication enforcement:
// 1. WATCHPOST_REQUIRE_AUTH=true hard switch always enforces auth.
// 2. Before initial setup (0 users), auth is CLOSED (returns true) so anonymous callers never receive RoleAdmin.
// 3. Once users exist, auth is enforced unless an admin explicitly disabled settings.auth.require_login.
func (s *Service) AuthRequired(ctx context.Context) (bool, error) {
	if s.opts.RequireAuthEnv {
		return true, nil
	}
	now := s.opts.Clock.Now()
	s.cacheMu.Lock()
	if s.authReqCached && now.Before(s.authReqExpires) {
		val := s.authReqVal
		s.cacheMu.Unlock()
		return val, nil
	}
	s.cacheMu.Unlock()

	count, err := s.opts.Store.CountUsers(ctx)
	if err != nil {
		return true, err
	}
	required := true
	if count > 0 {
		if setting, ok, sErr := s.opts.Store.GetAppSetting(ctx, "auth"); sErr == nil && ok {
			if reqLogin, exists := setting["require_login"].(bool); exists && !reqLogin {
				required = false
			}
		}
	}

	s.cacheMu.Lock()
	s.authReqCached = true
	s.authReqVal = required
	s.authReqExpires = now.Add(5 * time.Second)
	s.cacheMu.Unlock()
	return required, nil
}

// SetupTokenRequired reports whether initial admin setup requires a bootstrap setup token.
// Production deployments and explicit WATCHPOST_SETUP_TOKEN always enforce it, including
// loopback requests arriving through a same-host reverse proxy. Development mode without
// an explicit setup token remains frictionless for local setups and tests.
func (s *Service) SetupTokenRequired(_ string) bool {
	if strings.TrimSpace(s.opts.SetupToken) != "" {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(s.opts.Environment), "production")
}

// EnsureSetupToken returns the configured or startup-generated bootstrap token (wpb_...) while no users exist.
// When DataDir is set, the token is persisted at <DataDir>/.setup.token (mode 0600) and removed after setup completes.
func (s *Service) EnsureSetupToken(ctx context.Context) (string, error) {
	if explicit := strings.TrimSpace(s.opts.SetupToken); explicit != "" {
		return explicit, nil
	}
	count, err := s.opts.Store.CountUsers(ctx)
	if err != nil {
		return "", err
	}
	if count > 0 {
		s.removeSetupTokenFile()
		return "", nil
	}

	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.setupToken != "" {
		return s.setupToken, nil
	}
	if s.opts.DataDir != "" {
		tokenPath := filepath.Join(s.opts.DataDir, setupTokenFileName)
		if raw, readErr := os.ReadFile(tokenPath); readErr == nil { //nolint:gosec // controlled DataDir path
			if existing := strings.TrimSpace(string(raw)); existing != "" {
				s.setupToken = existing
				return s.setupToken, nil
			}
		}
	}

	tok, err := security.GenerateOpaqueToken("wpb_")
	if err != nil {
		return "", fmt.Errorf("generate setup token: %w", err)
	}
	if s.opts.DataDir != "" {
		if err := os.MkdirAll(s.opts.DataDir, 0o750); err != nil {
			return "", fmt.Errorf("create data dir for setup token: %w", err)
		}
		tokenPath := filepath.Join(s.opts.DataDir, setupTokenFileName)
		if err := os.WriteFile(tokenPath, []byte(tok+"\n"), 0o600); err != nil {
			return "", fmt.Errorf("write setup token: %w", err)
		}
	}
	s.setupToken = tok
	return s.setupToken, nil
}

// VerifySetupToken validates a caller-provided setup token when SetupTokenRequired(remoteIP) is true.
func (s *Service) VerifySetupToken(ctx context.Context, provided, remoteIP string) error {
	if !s.SetupTokenRequired(remoteIP) {
		return nil
	}
	expected, err := s.EnsureSetupToken(ctx)
	if err != nil {
		return err
	}
	got := strings.TrimSpace(provided)
	if expected == "" || got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
		return domain.UnauthorizedError("valid setup token is required to complete initial setup")
	}
	return nil
}

// SetupAdminWithToken verifies the bootstrap setup token (when required) before creating the first admin.
func (s *Service) SetupAdminWithToken(ctx context.Context, username, email, password, setupToken, ip, ua string) (domain.User, string, error) {
	if err := s.VerifySetupToken(ctx, setupToken, ip); err != nil {
		return domain.User{}, "", err
	}
	return s.SetupAdmin(ctx, username, email, password, ip, ua)
}

func (s *Service) removeSetupTokenFile() {
	s.setupMu.Lock()
	s.setupToken = ""
	s.setupMu.Unlock()
	if s.opts.DataDir != "" {
		_ = os.Remove(filepath.Join(s.opts.DataDir, setupTokenFileName))
	}
}

// SetupAdmin creates the very first administrator account when the database has zero users.
func (s *Service) SetupAdmin(ctx context.Context, username, email, password, ip, ua string) (domain.User, string, error) {
	count, err := s.opts.Store.CountUsers(ctx)
	if err != nil {
		return domain.User{}, "", err
	}
	if count > 0 {
		return domain.User{}, "", domain.ConflictError("initial setup has already been completed", nil)
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return domain.User{}, "", domain.ValidationError(err.Error(), map[string]any{"field": "password"})
	}
	user, err := s.opts.Store.CreateUser(ctx, domain.User{
		Username:     strings.TrimSpace(username),
		Email:        strings.TrimSpace(email),
		DisplayName:  strings.TrimSpace(username),
		PasswordHash: hash,
		Role:         domain.RoleAdmin,
		Enabled:      true,
	})
	if err != nil {
		return domain.User{}, "", err
	}
	s.removeSetupTokenFile()
	s.InvalidateCache()

	token, err := s.issueSession(ctx, user.ID, ip, ua)
	if err != nil {
		return user, "", err
	}
	return user, token, nil
}

func (s *Service) Login(ctx context.Context, username, password, ip, ua string) (domain.User, string, error) {
	key := strings.ToLower(strings.TrimSpace(username)) + "|" + ip
	now := s.opts.Clock.Now()

	s.lockMu.Lock()
	st := s.lockout[key]
	if !st.lockedUntil.IsZero() && now.Before(st.lockedUntil) {
		retryAfter := int(st.lockedUntil.Sub(now).Seconds())
		s.lockMu.Unlock()
		return domain.User{}, "", domain.NewError(
			domain.ErrCodeRateLimited,
			http.StatusTooManyRequests,
			"too many failed login attempts; please wait before retrying",
		).WithParams(map[string]any{"retry_after_seconds": retryAfter})
	}
	s.lockMu.Unlock()

	user, err := s.opts.Store.GetUserByUsername(ctx, strings.TrimSpace(username))
	if err != nil || !user.Enabled || !security.VerifyPassword(password, user.PasswordHash) {
		s.recordLoginFailure(key, now)
		return domain.User{}, "", domain.UnauthorizedError("invalid username or password")
	}

	s.clearLoginFailure(key)
	token, err := s.issueSession(ctx, user.ID, ip, ua)
	if err != nil {
		return user, "", err
	}
	return user, token, nil
}

func (s *Service) Logout(ctx context.Context, bearerToken string) error {
	if bearerToken == "" {
		return nil
	}
	return s.opts.Store.DeleteSessionByTokenHash(ctx, security.HashToken(bearerToken))
}

func (s *Service) Authenticate(ctx context.Context, authHeader string) (Principal, error) {
	token := extractBearer(authHeader)
	if token != "" {
		if s.opts.APIToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.opts.APIToken)) == 1 {
			return Principal{
				Username:  "api-token",
				Role:      domain.RoleAdmin,
				IsMachine: true,
			}, nil
		}
		if strings.HasPrefix(token, "wpk_") {
			apiKey, err := s.opts.Store.GetAPIKeyByTokenHash(ctx, security.HashToken(token))
			if err != nil {
				return Principal{}, domain.UnauthorizedError("invalid or expired API key")
			}
			now := s.opts.Clock.Now()
			if apiKey.ExpiresAt != nil && now.After(*apiKey.ExpiresAt) {
				return Principal{}, domain.UnauthorizedError("API key has expired")
			}
			s.touchAPIKeyDebounced(ctx, apiKey.ID, now)
			return Principal{
				Username:       "api-key:" + apiKey.Name,
				Role:           apiKey.Role,
				IsMachine:      true,
				APIKeyID:       apiKey.ID,
				IngestOnly:     apiKey.IngestOnly,
				AllowedRuleIDs: apiKey.AllowedRuleIDs,
			}, nil
		}
		sess, user, err := s.opts.Store.GetSessionByTokenHash(ctx, security.HashToken(token))
		if err != nil {
			return Principal{}, domain.UnauthorizedError("invalid or expired session token")
		}
		if !user.Enabled || s.opts.Clock.Now().After(sess.ExpiresAt) {
			return Principal{}, domain.UnauthorizedError("session expired or account disabled")
		}
		return Principal{
			UserID:      user.ID,
			Username:    user.Username,
			DisplayName: user.DisplayName,
			Email:       user.Email,
			AvatarURL:   user.AvatarURL,
			Role:        user.Role,
		}, nil
	}

	req, err := s.AuthRequired(ctx)
	if err != nil {
		return Principal{}, err
	}
	if !req {
		return Principal{
			Username:  "anonymous",
			Role:      domain.RoleAdmin,
			Anonymous: true,
		}, nil
	}
	return Principal{}, domain.UnauthorizedError("authentication required")
}

// RequiredRole is the single centralized RBAC policy mapping HTTP method + path to minimum role.
func RequiredRole(method, path string) domain.UserRole {
	p := strings.TrimPrefix(path, "/api/v1")
	adminPrefixes := []string{
		"/users",
		"/api-keys",
		"/audit-logs",
		"/storage/stats",
		"/storage/gc",
		"/settings/auth",
		"/settings/delivery",
		"/settings/notifications",
		"/settings/oidc-providers",
		"/settings/import",
		"/gitops",
		"/settings/export",
	}
	for _, prefix := range adminPrefixes {
		if strings.HasPrefix(p, prefix) {
			return domain.RoleAdmin
		}
	}
	if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
		return domain.RoleViewer
	}
	if method == http.MethodPut && p == "/auth/me" {
		return domain.RoleViewer
	}
	if method == http.MethodPost && (p == "/templates/preview" || p == "/composer/preview" || p == "/watch-sources/preview-match") {
		return domain.RoleViewer
	}
	return domain.RoleOperator
}

// IssueSessionForUser mints an opaque Watchpost bearer session for an already-verified user (e.g. OIDC callback).
func (s *Service) IssueSessionForUser(ctx context.Context, userID, ip, ua string) (string, error) {
	return s.issueSession(ctx, userID, ip, ua)
}

func (s *Service) issueSession(ctx context.Context, userID, ip, ua string) (string, error) {
	rawToken, err := security.GenerateOpaqueToken("wps_")
	if err != nil {
		return "", err
	}
	_, err = s.opts.Store.CreateSession(ctx, domain.UserSession{
		UserID:    userID,
		TokenHash: security.HashToken(rawToken),
		UserAgent: ua,
		IPAddress: ip,
		ExpiresAt: s.opts.Clock.Now().Add(s.opts.SessionTTL),
	})
	if err != nil {
		return "", err
	}
	return rawToken, nil
}

func (s *Service) recordLoginFailure(key string, now time.Time) {
	s.lockMu.Lock()
	defer s.lockMu.Unlock()
	if _, exists := s.lockout[key]; !exists && len(s.lockout) >= maxLockoutEntries {
		// First sweep expired lockouts and stale failure counters.
		for k, v := range s.lockout {
			if (!v.lockedUntil.IsZero() && !now.Before(v.lockedUntil)) ||
				(v.lockedUntil.IsZero() && now.Sub(v.lastAttempt) >= s.opts.LoginLockout) {
				delete(s.lockout, k)
			}
		}
		// If still at capacity, evict the oldest entry.
		for len(s.lockout) >= maxLockoutEntries {
			var oldestKey string
			var oldestTime time.Time
			for k, v := range s.lockout {
				if oldestKey == "" || v.lastAttempt.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.lastAttempt
				}
			}
			if oldestKey == "" {
				break
			}
			delete(s.lockout, oldestKey)
		}
	}
	st := s.lockout[key]
	st.failures++
	st.lastAttempt = now
	if st.failures >= s.opts.LoginMaxFailures {
		st.lockedUntil = now.Add(s.opts.LoginLockout)
		st.failures = 0
	}
	s.lockout[key] = st
}

// ExtractClientIP extracts the real client IP from an HTTP request, honoring X-Forwarded-For / X-Real-IP
// only when the direct peer IP belongs to configured TrustedProxies.
func (s *Service) ExtractClientIP(r *http.Request) string {
	if r == nil {
		return "unknown"
	}
	return extractClientIPWithPrefixes(r.RemoteAddr, r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Real-IP"), s.trustedProxies)
}

// ExtractClientIP is a stateless helper matching Service.ExtractClientIP.
func ExtractClientIP(remoteAddr, xForwardedFor, xRealIP string, trustedProxies []string) string {
	return extractClientIPWithPrefixes(remoteAddr, xForwardedFor, xRealIP, parseTrustedProxies(trustedProxies))
}

func extractClientIPWithPrefixes(remoteAddr, xff, xRealIP string, trusted []netip.Prefix) string {
	peerIP := parseHostIP(remoteAddr)
	if !peerIP.IsValid() {
		return "unknown"
	}
	if len(trusted) > 0 && isIPTrusted(peerIP, trusted) {
		if strings.TrimSpace(xff) != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				cand := parseHostIP(parts[i])
				if !cand.IsValid() {
					continue
				}
				if !isIPTrusted(cand, trusted) {
					return cand.String()
				}
			}
		}
		if realIP := parseHostIP(xRealIP); realIP.IsValid() {
			return realIP.String()
		}
	}
	return peerIP.String()
}

func parseTrustedProxies(entries []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(entries))
	for _, raw := range entries {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if pfx, err := netip.ParsePrefix(s); err == nil {
			out = append(out, pfx)
			continue
		}
		if addr, err := netip.ParseAddr(s); err == nil {
			addr = addr.Unmap()
			out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
		}
	}
	return out
}

func parseHostIP(raw string) netip.Addr {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.Trim(s, "[]")
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

func isIPTrusted(ip netip.Addr, trusted []netip.Prefix) bool {
	for _, pfx := range trusted {
		if pfx.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Service) clearLoginFailure(key string) {
	s.lockMu.Lock()
	delete(s.lockout, key)
	s.lockMu.Unlock()
}

func (s *Service) touchAPIKeyDebounced(ctx context.Context, keyID string, now time.Time) {
	s.keyTouchMu.Lock()
	if last, ok := s.keyLastTouch[keyID]; ok && now.Sub(last) < apiKeyTouchDebounce {
		s.keyTouchMu.Unlock()
		return
	}
	if len(s.keyLastTouch) >= maxLockoutEntries {
		for k, ts := range s.keyLastTouch {
			if now.Sub(ts) >= apiKeyTouchDebounce {
				delete(s.keyLastTouch, k)
			}
		}
	}
	s.keyLastTouch[keyID] = now
	s.keyTouchMu.Unlock()
	_ = s.opts.Store.TouchAPIKeyLastUsed(ctx, keyID)
}

func extractBearer(header string) string {
	const prefix = "Bearer "
	if len(header) > len(prefix) && strings.EqualFold(header[:len(prefix)], prefix) {
		return strings.TrimSpace(header[len(prefix):])
	}
	return ""
}
