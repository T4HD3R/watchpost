package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

const (
	oidcStateTTL      = 10 * time.Minute
	oidcDiscoveryTTL  = 10 * time.Minute
	oidcHTTPBodyLimit = 1 << 20 // 1 MiB
	maxOIDCStates     = 2048
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,47}$`)

type oidcPendingState struct {
	CodeVerifier string
	Nonce        string
	RedirectURI  string
	ReturnTo     string
	ExpiresAt    time.Time
}

type oidcDiscoveryDoc struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserInfoEndpoint      string `json:"userinfo_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
	fetchedAt             time.Time
}

type OIDCOptions struct {
	Store          *store.Store
	Auth           *Service
	Cipher         *security.Cipher
	SSRFPolicy     security.SSRFPolicy
	Clock          domain.Clock
	StateSecret    []byte
	AllowedOrigins []string
}

// OIDCService manages OIDC/OAuth2 provider discovery, PKCE S256 authorization,
// HMAC-SHA256 signed state validation, JWT/JWKS verification, and user provisioning.
type OIDCService struct {
	store          *store.Store
	auth           *Service
	cipher         *security.Cipher
	ssrfPolicy     security.SSRFPolicy
	clock          domain.Clock
	stateKey       []byte
	allowedOrigins map[string]struct{}

	stateMu sync.Mutex
	states  map[string]oidcPendingState

	discMu    sync.Mutex
	discCache map[string]oidcDiscoveryDoc
}

func NewOIDCService(opts OIDCOptions) *OIDCService {
	if opts.Clock == nil {
		opts.Clock = domain.SystemClock{}
	}
	key := opts.StateSecret
	if len(key) == 0 {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
	}
	sum := sha256.Sum256(append([]byte("watchpost-oidc-state-v1:"), key...))
	origins := make(map[string]struct{}, len(opts.AllowedOrigins))
	for _, raw := range opts.AllowedOrigins {
		if norm := normalizeOrigin(raw); norm != "" {
			origins[norm] = struct{}{}
		}
	}
	return &OIDCService{
		store:          opts.Store,
		auth:           opts.Auth,
		cipher:         opts.Cipher,
		ssrfPolicy:     opts.SSRFPolicy,
		clock:          opts.Clock,
		stateKey:       sum[:],
		allowedOrigins: origins,
		states:         make(map[string]oidcPendingState),
		discCache:      make(map[string]oidcDiscoveryDoc),
	}
}

// ValidateRedirectURI verifies that redirectURI is a valid http(s) URL and, when allowed origins
// are configured (or provided via extraAllowedOrigins), matches one of those origins.
func (s *OIDCService) ValidateRedirectURI(redirectURI string, extraAllowedOrigins ...string) error {
	parsed, err := url.Parse(strings.TrimSpace(redirectURI))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return domain.ValidationError("redirect_uri must be a valid http(s) URL", map[string]any{"field": "redirect_uri"})
	}
	gotOrigin := strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host)
	hasAllowlist := len(s.allowedOrigins) > 0
	if _, ok := s.allowedOrigins[gotOrigin]; ok {
		return nil
	}
	for _, extra := range extraAllowedOrigins {
		if norm := normalizeOrigin(extra); norm != "" {
			hasAllowlist = true
			if norm == gotOrigin {
				return nil
			}
		}
	}
	if hasAllowlist {
		return domain.ValidationError("redirect_uri origin is not allowed", map[string]any{"field": "redirect_uri"})
	}
	return nil
}

func normalizeOrigin(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "*" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

// ValidateProvider validates OIDC provider configuration before persistence.
func ValidateOIDCProvider(p domain.OIDCProvider) error {
	if !slugRe.MatchString(p.Slug) {
		return domain.ValidationError("OIDC provider slug must be 2-48 lowercase letters, digits, '-' or '_'", map[string]any{"field": "slug"})
	}
	if strings.TrimSpace(p.Name) == "" {
		return domain.ValidationError("OIDC provider name is required", map[string]any{"field": "name"})
	}
	if !strings.HasPrefix(p.IssuerURL, "http://") && !strings.HasPrefix(p.IssuerURL, "https://") {
		return domain.ValidationError("issuer_url must start with http:// or https://", map[string]any{"field": "issuer_url"})
	}
	if strings.TrimSpace(p.ClientID) == "" {
		return domain.ValidationError("client_id is required", map[string]any{"field": "client_id"})
	}
	if p.DefaultRole != "" && !p.DefaultRole.Valid() {
		return domain.ValidationError("default_role must be viewer, operator, or admin", map[string]any{"field": "default_role"})
	}
	return nil
}

// StartResult returns the IdP authorization URL and signed state token for the browser redirect.
type StartResult struct {
	AuthorizationURL string `json:"authorization_url"`
	State            string `json:"state"`
}

// StartLogin initiates an OIDC authorization code flow with PKCE S256 and HMAC-signed state.
func (s *OIDCService) StartLogin(ctx context.Context, slug, redirectURI, returnTo string, extraAllowedOrigins ...string) (StartResult, error) {
	if err := s.ValidateRedirectURI(redirectURI, extraAllowedOrigins...); err != nil {
		return StartResult{}, err
	}
	prov, err := s.store.GetOIDCProviderBySlug(ctx, slug)
	if err != nil {
		return StartResult{}, err
	}
	if !prov.Enabled {
		return StartResult{}, domain.ForbiddenError("OIDC provider is disabled")
	}

	endpoints, err := s.resolveEndpoints(ctx, prov)
	if err != nil {
		return StartResult{}, err
	}
	if endpoints.AuthorizationEndpoint == "" {
		return StartResult{}, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "OIDC provider authorization_endpoint is unavailable")
	}

	stateID, err := randomHex(16)
	if err != nil {
		return StartResult{}, err
	}
	nonce, err := randomBase64URL(24)
	if err != nil {
		return StartResult{}, err
	}
	codeVerifier, err := randomBase64URL(32)
	if err != nil {
		return StartResult{}, err
	}
	chHash := sha256.Sum256([]byte(codeVerifier))
	codeChallenge := base64.RawURLEncoding.EncodeToString(chHash[:])

	now := s.clock.Now()
	exp := now.Add(oidcStateTTL)
	stateToken, err := s.signState(stateID, prov.Slug, exp)
	if err != nil {
		return StartResult{}, err
	}

	s.stateMu.Lock()
	// Sweep expired entries opportunistically and enforce upper bound (maxOIDCStates).
	for k, v := range s.states {
		if now.After(v.ExpiresAt) {
			delete(s.states, k)
		}
	}
	for len(s.states) >= maxOIDCStates {
		var oldestKey string
		var oldestExp time.Time
		for k, v := range s.states {
			if oldestKey == "" || v.ExpiresAt.Before(oldestExp) {
				oldestKey = k
				oldestExp = v.ExpiresAt
			}
		}
		if oldestKey == "" {
			break
		}
		delete(s.states, oldestKey)
	}
	s.states[stateID] = oidcPendingState{
		CodeVerifier: codeVerifier,
		Nonce:        nonce,
		RedirectURI:  redirectURI,
		ReturnTo:     sanitizeReturnTo(returnTo),
		ExpiresAt:    exp,
	}
	s.stateMu.Unlock()

	authURL, err := url.Parse(endpoints.AuthorizationEndpoint)
	if err != nil {
		return StartResult{}, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "invalid authorization_endpoint URL").WithCause(err)
	}
	q := authURL.Query()
	q.Set("response_type", "code")
	q.Set("client_id", prov.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", prov.Scopes)
	q.Set("state", stateToken)
	q.Set("nonce", nonce)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	authURL.RawQuery = q.Encode()

	return StartResult{
		AuthorizationURL: authURL.String(),
		State:            stateToken,
	}, nil
}

// CallbackResult returns the authenticated user, Watchpost session token, and safe post-login path.
type CallbackResult struct {
	User     domain.User `json:"user"`
	Token    string      `json:"token"`
	ReturnTo string      `json:"return_to,omitempty"`
}

// CompleteCallback verifies HMAC state + PKCE verifier, exchanges the authorization code,
// validates OIDC claims, links/provisions the user, and mints a Watchpost session.
func (s *OIDCService) CompleteCallback(ctx context.Context, slug, code, stateToken, redirectURI, ip, ua string) (CallbackResult, error) {
	if strings.TrimSpace(code) == "" || strings.TrimSpace(stateToken) == "" {
		return CallbackResult{}, domain.ValidationError("code and state are required", nil)
	}

	stateID, err := s.verifyState(stateToken, slug)
	if err != nil {
		return CallbackResult{}, err
	}

	s.stateMu.Lock()
	pending, exists := s.states[stateID]
	delete(s.states, stateID) // single-use consumption
	s.stateMu.Unlock()

	if !exists || s.clock.Now().After(pending.ExpiresAt) {
		return CallbackResult{}, domain.UnauthorizedError("OIDC login state is expired or already used")
	}
	if strings.TrimSpace(redirectURI) == "" || redirectURI != pending.RedirectURI {
		return CallbackResult{}, domain.UnauthorizedError("OIDC redirect_uri mismatch")
	}

	prov, err := s.store.GetOIDCProviderBySlug(ctx, slug)
	if err != nil {
		return CallbackResult{}, err
	}
	if !prov.Enabled {
		return CallbackResult{}, domain.ForbiddenError("OIDC provider is disabled")
	}

	endpoints, err := s.resolveEndpoints(ctx, prov)
	if err != nil {
		return CallbackResult{}, err
	}
	if endpoints.TokenEndpoint == "" {
		return CallbackResult{}, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "OIDC provider token_endpoint is unavailable")
	}

	clientSecret, err := s.cipher.DecryptString(prov.ClientSecret)
	if err != nil {
		return CallbackResult{}, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusInternalServerError, "failed to decrypt OIDC client secret").WithCause(err)
	}

	tokResp, err := s.exchangeCode(ctx, endpoints.TokenEndpoint, prov.ClientID, clientSecret, code, pending.RedirectURI, pending.CodeVerifier)
	if err != nil {
		return CallbackResult{}, err
	}

	if strings.TrimSpace(tokResp.IDToken) == "" {
		return CallbackResult{}, domain.UnauthorizedError("OIDC token response missing required id_token")
	}
	idClaims, idErr := s.verifyIDToken(ctx, tokResp.IDToken, prov, endpoints, pending.Nonce)
	if idErr != nil {
		return CallbackResult{}, idErr
	}
	claims := make(map[string]any, len(idClaims))
	for k, v := range idClaims {
		claims[k] = v
	}
	idTokenSub, _ := idClaims["sub"].(string)

	if endpoints.UserInfoEndpoint != "" && tokResp.AccessToken != "" {
		uiClaims, uiErr := s.fetchUserInfo(ctx, endpoints.UserInfoEndpoint, tokResp.AccessToken)
		if uiErr == nil {
			if uiSub, _ := uiClaims["sub"].(string); idTokenSub != "" && uiSub != "" && uiSub != idTokenSub {
				return CallbackResult{}, domain.UnauthorizedError("OIDC userinfo subject does not match id_token subject")
			}
			// Never allow userinfo to overwrite verified id_token security claims.
			for k, v := range uiClaims {
				switch k {
				case "sub", "iss", "aud", "exp", "nonce", "email", "email_verified":
					continue
				}
				if _, exists := claims[k]; !exists {
					claims[k] = v
				}
			}
		}
	}

	sub := claimStr(claims, "sub")
	if sub == "" {
		return CallbackResult{}, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "OIDC identity response missing 'sub' claim")
	}
	email := strings.TrimSpace(claimStr(claims, prov.EmailClaim))
	if email == "" {
		email = strings.TrimSpace(claimStr(claims, "email"))
	}
	username := strings.TrimSpace(claimStr(claims, prov.UsernameClaim))
	if username == "" {
		username = strings.TrimSpace(claimStr(claims, "preferred_username"))
	}
	displayName := strings.TrimSpace(claimStr(claims, prov.NameClaim))
	if displayName == "" {
		displayName = strings.TrimSpace(claimStr(claims, "name"))
	}
	if displayName == "" {
		displayName = username
	}
	rawAvatar := strings.TrimSpace(claimStr(claims, "picture"))
	if rawAvatar == "" {
		rawAvatar = strings.TrimSpace(claimStr(claims, "avatar_url"))
	}
	avatarURL, _ := ValidateAvatarURL(rawAvatar)

	if len(prov.AllowedDomains) > 0 && !domainAllowed(email, prov.AllowedDomains) {
		return CallbackResult{}, domain.ForbiddenError("email domain is not permitted for this OIDC provider")
	}

	emailVerified := claimBool(claims, "email_verified")
	user, err := s.resolveOrProvisionUser(ctx, prov, sub, username, email, emailVerified, displayName, avatarURL)
	if err != nil {
		return CallbackResult{}, err
	}
	if !user.Enabled {
		return CallbackResult{}, domain.ForbiddenError("user account is disabled")
	}

	sessionToken, err := s.auth.IssueSessionForUser(ctx, user.ID, ip, ua)
	if err != nil {
		return CallbackResult{}, err
	}
	return CallbackResult{
		User:     user,
		Token:    sessionToken,
		ReturnTo: pending.ReturnTo,
	}, nil
}

func (s *OIDCService) resolveOrProvisionUser(ctx context.Context, prov domain.OIDCProvider, sub, username, email string, emailVerified bool, displayName, avatarURL string) (domain.User, error) {
	persistedEmail := ""
	if emailVerified {
		persistedEmail = email
	}
	syncProfile := func(u domain.User) domain.User {
		nextName := u.DisplayName
		nextEmail := u.Email
		nextAvatar := u.AvatarURL
		changed := false
		if displayName != "" && (strings.TrimSpace(nextName) == "" || nextName == u.Username) && displayName != nextName {
			nextName = displayName
			changed = true
		}
		if persistedEmail != "" && strings.TrimSpace(nextEmail) == "" {
			nextEmail = persistedEmail
			changed = true
		}
		if avatarURL != "" && strings.TrimSpace(nextAvatar) == "" {
			nextAvatar = avatarURL
			changed = true
		}
		if !changed {
			return u
		}
		if updated, err := s.store.UpdateUserProfile(ctx, u.ID, nextName, nextEmail, nextAvatar); err == nil {
			return updated
		}
		return u
	}

	// 1. Existing linked OIDC identity.
	if u, err := s.store.GetUserByOIDCIdentity(ctx, prov.ID, sub); err == nil {
		_ = s.store.UpsertUserOIDCIdentity(ctx, u.ID, prov.ID, sub, email)
		return syncProfile(u), nil
	}

	// 2. Match existing local user by email and link ONLY when email_verified is explicitly true.
	if email != "" && emailVerified {
		if u, err := s.store.GetUserByEmail(ctx, email); err == nil {
			if linkErr := s.store.UpsertUserOIDCIdentity(ctx, u.ID, prov.ID, sub, email); linkErr != nil {
				return domain.User{}, linkErr
			}
			return syncProfile(u), nil
		}
	}

	// 3. JIT provision new account if enabled on provider.
	if !prov.AutoCreateUsers {
		return domain.User{}, domain.ForbiddenError("no Watchpost account matches this OIDC identity and auto-provisioning is disabled")
	}

	baseName := sanitizeUsername(username, email, sub)
	candidate := baseName
	for attempt := 0; attempt < 5; attempt++ {
		u, err := s.store.CreateUser(ctx, domain.User{
			Username:     candidate,
			Email:        persistedEmail,
			DisplayName:  displayName,
			AvatarURL:    avatarURL,
			PasswordHash: "", // OIDC-provisioned account cannot sign in with empty password
			Role:         prov.DefaultRole,
			Enabled:      true,
		})
		if err == nil {
			if linkErr := s.store.UpsertUserOIDCIdentity(ctx, u.ID, prov.ID, sub, email); linkErr != nil {
				return domain.User{}, linkErr
			}
			s.auth.InvalidateCache()
			return u, nil
		}
		if appErr, ok := domain.AsAppError(err); ok && appErr.Code == domain.ErrCodeConflict {
			suffix, _ := randomHex(3)
			candidate = baseName + "_" + suffix
			continue
		}
		return domain.User{}, err
	}
	return domain.User{}, domain.ConflictError("could not allocate unique username for OIDC user", nil)
}

func (s *OIDCService) resolveEndpoints(ctx context.Context, prov domain.OIDCProvider) (oidcDiscoveryDoc, error) {
	doc := oidcDiscoveryDoc{
		Issuer:                strings.TrimRight(prov.IssuerURL, "/"),
		AuthorizationEndpoint: prov.AuthorizationEndpoint,
		TokenEndpoint:         prov.TokenEndpoint,
		UserInfoEndpoint:      prov.UserInfoEndpoint,
		JWKSURI:               prov.JWKSURI,
	}
	if doc.AuthorizationEndpoint != "" && doc.TokenEndpoint != "" && doc.JWKSURI != "" {
		return doc, nil
	}

	issuer := strings.TrimRight(prov.IssuerURL, "/")
	s.discMu.Lock()
	cached, ok := s.discCache[issuer]
	s.discMu.Unlock()
	if ok && s.clock.Now().Sub(cached.fetchedAt) < oidcDiscoveryTTL {
		mergeDiscovery(&doc, cached)
		return doc, nil
	}

	client := security.NewSafeHTTPClient(s.ssrfPolicy, 15*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return doc, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "invalid OIDC discovery URL").WithCause(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return doc, err
		}
		return doc, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "OIDC discovery request failed").WithCause(err)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, oidcHTTPBodyLimit))
	_ = resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return doc, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, fmt.Sprintf("OIDC discovery returned HTTP %d", resp.StatusCode))
	}
	var fetched oidcDiscoveryDoc
	if err := json.Unmarshal(raw, &fetched); err != nil {
		return doc, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "invalid OIDC discovery JSON").WithCause(err)
	}
	fetched.fetchedAt = s.clock.Now()
	s.discMu.Lock()
	s.discCache[issuer] = fetched
	s.discMu.Unlock()

	mergeDiscovery(&doc, fetched)
	return doc, nil
}

func mergeDiscovery(dst *oidcDiscoveryDoc, src oidcDiscoveryDoc) {
	if dst.AuthorizationEndpoint == "" {
		dst.AuthorizationEndpoint = src.AuthorizationEndpoint
	}
	if dst.TokenEndpoint == "" {
		dst.TokenEndpoint = src.TokenEndpoint
	}
	if dst.UserInfoEndpoint == "" {
		dst.UserInfoEndpoint = src.UserInfoEndpoint
	}
	if dst.JWKSURI == "" {
		dst.JWKSURI = src.JWKSURI
	}
}

type oidcTokenResponse struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
	TokenType   string `json:"token_type"`
}

func (s *OIDCService) exchangeCode(ctx context.Context, tokenEndpoint, clientID, clientSecret, code, redirectURI, codeVerifier string) (oidcTokenResponse, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", clientID)
	form.Set("code_verifier", codeVerifier)
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}

	client := security.NewSafeHTTPClient(s.ssrfPolicy, 15*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return oidcTokenResponse{}, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "invalid token_endpoint URL").WithCause(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return oidcTokenResponse{}, err
		}
		return oidcTokenResponse{}, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "OIDC token exchange failed").WithCause(err)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, oidcHTTPBodyLimit))
	_ = resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return oidcTokenResponse{}, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusUnauthorized, fmt.Sprintf("OIDC token endpoint rejected code with HTTP %d", resp.StatusCode))
	}
	var tok oidcTokenResponse
	if err := json.Unmarshal(raw, &tok); err != nil {
		return oidcTokenResponse{}, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "invalid OIDC token JSON").WithCause(err)
	}
	return tok, nil
}

func (s *OIDCService) fetchUserInfo(ctx context.Context, endpoint, accessToken string) (map[string]any, error) {
	client := security.NewSafeHTTPClient(s.ssrfPolicy, 15*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "invalid userinfo_endpoint").WithCause(err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return nil, err
		}
		return nil, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "OIDC userinfo request failed").WithCause(err)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, oidcHTTPBodyLimit))
	_ = resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusUnauthorized, fmt.Sprintf("OIDC userinfo returned HTTP %d", resp.StatusCode))
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "invalid OIDC userinfo JSON").WithCause(err)
	}
	return claims, nil
}

// verifyIDToken validates JWT structure, claims (iss, aud, exp, nonce), and cryptographic signature via JWKS when available.
func (s *OIDCService) verifyIDToken(ctx context.Context, jwtStr string, prov domain.OIDCProvider, ep oidcDiscoveryDoc, expectedNonce string) (map[string]any, error) {
	parts := strings.Split(jwtStr, ".")
	if len(parts) != 3 {
		return nil, domain.UnauthorizedError("malformed OIDC id_token")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, domain.UnauthorizedError("invalid OIDC id_token header")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, domain.UnauthorizedError("invalid OIDC id_token payload")
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, domain.UnauthorizedError("invalid OIDC id_token signature")
	}

	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return nil, domain.UnauthorizedError("invalid OIDC id_token header JSON")
	}

	if hdr.Alg == "" || strings.EqualFold(hdr.Alg, "none") {
		return nil, domain.UnauthorizedError("OIDC id_token algorithm is missing or unsupported")
	}
	if strings.TrimSpace(ep.JWKSURI) == "" {
		return nil, domain.UnauthorizedError("OIDC provider jwks_uri is required to verify id_token signature")
	}
	signingInput := parts[0] + "." + parts[1]
	if err := s.verifyJWTSignature(ctx, ep.JWKSURI, hdr.Alg, hdr.Kid, []byte(signingInput), sigBytes); err != nil {
		return nil, err
	}

	var claims map[string]any
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, domain.UnauthorizedError("invalid OIDC id_token claims JSON")
	}

	expFloat, ok := claims["exp"].(float64)
	if !ok {
		return nil, domain.UnauthorizedError("OIDC id_token missing required exp claim")
	}
	if s.clock.Now().Unix() > int64(expFloat)+30 {
		return nil, domain.UnauthorizedError("OIDC id_token is expired")
	}
	iss := strings.TrimRight(claimStr(claims, "iss"), "/")
	if iss == "" || iss != strings.TrimRight(prov.IssuerURL, "/") {
		return nil, domain.UnauthorizedError("OIDC id_token issuer mismatch")
	}
	if !audMatches(claims["aud"], prov.ClientID) {
		return nil, domain.UnauthorizedError("OIDC id_token audience mismatch")
	}
	if expectedNonce != "" {
		gotNonce := claimStr(claims, "nonce")
		if gotNonce == "" || gotNonce != expectedNonce {
			return nil, domain.UnauthorizedError("OIDC id_token nonce mismatch")
		}
	}
	return claims, nil
}

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (s *OIDCService) verifyJWTSignature(ctx context.Context, jwksURI, alg, kid string, signingInput, sig []byte) error {
	client := security.NewSafeHTTPClient(s.ssrfPolicy, 10*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "invalid jwks_uri").WithCause(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "failed to fetch OIDC JWKS").WithCause(err)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, oidcHTTPBodyLimit))
	_ = resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, fmt.Sprintf("JWKS endpoint returned HTTP %d", resp.StatusCode))
	}
	var set struct {
		Keys []jwkKey `json:"keys"`
	}
	if err := json.Unmarshal(raw, &set); err != nil || len(set.Keys) == 0 {
		return domain.NewError(domain.ErrCodeOIDCFailed, http.StatusBadGateway, "invalid or empty JWKS document")
	}

	hash := sha256.Sum256(signingInput)
	for _, k := range set.Keys {
		if kid != "" && k.Kid != "" && k.Kid != kid {
			continue
		}
		switch {
		case alg == "RS256" && k.Kty == "RSA":
			pub, err := parseRSAPublicKey(k)
			if err != nil {
				continue
			}
			if rsa.VerifyPKCS1v15(pub, crypto.SHA256, hash[:], sig) == nil {
				return nil
			}
		case alg == "ES256" && k.Kty == "EC" && k.Crv == "P-256":
			pub, err := parseECPublicKey(k)
			if err != nil || len(sig) != 64 {
				continue
			}
			r := new(big.Int).SetBytes(sig[:32])
			sv := new(big.Int).SetBytes(sig[32:])
			if ecdsa.Verify(pub, hash[:], r, sv) {
				return nil
			}
		}
	}
	return domain.UnauthorizedError("OIDC id_token signature verification failed")
}

func parseRSAPublicKey(k jwkKey) (*rsa.PublicKey, error) {
	nb, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil {
		return nil, err
	}
	eb, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil {
		return nil, err
	}
	eInt := int(new(big.Int).SetBytes(eb).Int64())
	if eInt <= 0 {
		return nil, fmt.Errorf("invalid RSA exponent")
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: eInt}, nil
}

func parseECPublicKey(k jwkKey) (*ecdsa.PublicKey, error) {
	xb, err := base64.RawURLEncoding.DecodeString(k.X)
	if err != nil {
		return nil, err
	}
	yb, err := base64.RawURLEncoding.DecodeString(k.Y)
	if err != nil {
		return nil, err
	}
	if len(xb) > 32 || len(yb) > 32 {
		return nil, fmt.Errorf("invalid P-256 coordinate length")
	}
	uncompressed := make([]byte, 65)
	uncompressed[0] = 0x04
	copy(uncompressed[1+32-len(xb):33], xb)
	copy(uncompressed[33+32-len(yb):65], yb)
	return ecdsa.ParseUncompressedPublicKey(elliptic.P256(), uncompressed)
}

type signedStatePayload struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Exp  int64  `json:"exp"`
}

func (s *OIDCService) signState(id, slug string, exp time.Time) (string, error) {
	b, err := json.Marshal(signedStatePayload{ID: id, Slug: slug, Exp: exp.Unix()})
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(b)
	mac := hmac.New(sha256.New, s.stateKey)
	_, _ = mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig, nil
}

func (s *OIDCService) verifyState(token, expectedSlug string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", domain.UnauthorizedError("invalid OIDC state format")
	}
	mac := hmac.New(sha256.New, s.stateKey)
	_, _ = mac.Write([]byte(parts[0]))
	wantSig := mac.Sum(nil)
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(gotSig, wantSig) {
		return "", domain.UnauthorizedError("OIDC state HMAC signature verification failed")
	}

	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", domain.UnauthorizedError("invalid OIDC state payload")
	}
	var p signedStatePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", domain.UnauthorizedError("corrupt OIDC state payload")
	}
	if p.Slug != expectedSlug {
		return "", domain.UnauthorizedError("OIDC state provider mismatch")
	}
	if s.clock.Now().Unix() > p.Exp {
		return "", domain.UnauthorizedError("OIDC state has expired")
	}
	return p.ID, nil
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func randomBase64URL(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func sanitizeReturnTo(raw string) string {
	r := strings.TrimSpace(raw)
	if r == "" || !strings.HasPrefix(r, "/") || strings.HasPrefix(r, "//") {
		return "/"
	}
	return r
}

func claimStr(m map[string]any, key string) string {
	if key == "" {
		return ""
	}
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func claimBool(m map[string]any, key string) bool {
	if key == "" {
		return false
	}
	if v, ok := m[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
		if s, ok := v.(string); ok {
			return strings.EqualFold(strings.TrimSpace(s), "true")
		}
	}
	return false
}

func audMatches(raw any, clientID string) bool {
	if raw == nil {
		return false
	}
	switch v := raw.(type) {
	case string:
		return v == clientID
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s == clientID {
				return true
			}
		}
		return false
	}
	return false
}

func domainAllowed(email string, allowed []string) bool {
	at := strings.LastIndex(email, "@")
	if at < 0 || at == len(email)-1 {
		return false
	}
	dom := strings.ToLower(strings.TrimSpace(email[at+1:]))
	for _, a := range allowed {
		if strings.ToLower(strings.TrimSpace(a)) == dom {
			return true
		}
	}
	return false
}

func sanitizeUsername(username, email, sub string) string {
	raw := username
	if raw == "" && email != "" {
		if idx := strings.Index(email, "@"); idx > 0 {
			raw = email[:idx]
		}
	}
	if raw == "" {
		raw = "oidc_" + sub
	}
	var b strings.Builder
	for _, r := range strings.ToLower(raw) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) < 2 {
		out = "oidc_user"
	}
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}
