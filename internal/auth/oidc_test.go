package auth_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/auth"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

func TestOIDCPKCEHMACStateAndJWKSFlow(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	var expectedChallenge, expectedNonce string
	var idpURL string
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 idpURL,
				"authorization_endpoint": idpURL + "/authorize",
				"token_endpoint":         idpURL + "/token",
				"userinfo_endpoint":      idpURL + "/userinfo",
				"jwks_uri":               idpURL + "/jwks",
			})
		case "/jwks":
			eBytes := big.NewInt(int64(rsaKey.E)).Bytes()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA",
					"kid": "key-1",
					"alg": "RS256",
					"n":   base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(eBytes),
				}},
			})
		case "/token":
			_ = r.ParseForm()
			verifier := r.FormValue("code_verifier")
			sum := sha256.Sum256([]byte(verifier))
			gotChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
			if gotChallenge != expectedChallenge {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			idToken := signTestRS256JWT(t, rsaKey, "key-1", map[string]any{
				"iss":                idpURL,
				"sub":                "sub_alice_123",
				"aud":                "watchpost-web",
				"exp":                now.Add(10 * time.Minute).Unix(),
				"nonce":              expectedNonce,
				"email":              "alice@corp.example",
				"preferred_username": "alice",
				"name":               "Alice Ops",
			})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "idp-access-token",
				"id_token":     idToken,
				"token_type":   "Bearer",
			})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":                "sub_alice_123",
				"email":              "alice@corp.example",
				"preferred_username": "alice",
				"name":               "Alice Ops",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer idp.Close()
	idpURL = idp.URL

	st, err := store.Open(ctx, store.Options{
		Path:  filepath.Join(t.TempDir(), "oidc.sqlite3"),
		Clock: clk,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	masterKey := make([]byte, 32)
	cipher, err := security.NewCipher(masterKey)
	if err != nil {
		t.Fatal(err)
	}
	encSecret, err := cipher.EncryptString("idp-client-secret")
	if err != nil {
		t.Fatal(err)
	}

	_, err = st.CreateOIDCProvider(ctx, domain.OIDCProvider{
		Slug:            "corp-sso",
		Name:            "Corp SSO",
		IssuerURL:       idpURL,
		ClientID:        "watchpost-web",
		ClientSecret:    encSecret,
		DefaultRole:     domain.RoleOperator,
		AutoCreateUsers: true,
		AllowedDomains:  []string{"corp.example"},
		Enabled:         true,
	})
	if err != nil {
		t.Fatal(err)
	}

	authSvc := auth.NewService(auth.Options{Store: st, Clock: clk})
	oidcSvc := auth.NewOIDCService(auth.OIDCOptions{
		Store:       st,
		Auth:        authSvc,
		Cipher:      cipher,
		SSRFPolicy:  security.NewSSRFPolicy(true, nil),
		Clock:       clk,
		StateSecret: masterKey,
	})

	redirectURI := "https://watchpost.example/auth/oidc/callback"
	startRes, err := oidcSvc.StartLogin(ctx, "corp-sso", redirectURI, "/rules")
	if err != nil {
		t.Fatalf("StartLogin failed: %v", err)
	}
	parsedAuthURL, err := url.Parse(startRes.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	expectedChallenge = parsedAuthURL.Query().Get("code_challenge")
	expectedNonce = parsedAuthURL.Query().Get("nonce")
	if parsedAuthURL.Query().Get("code_challenge_method") != "S256" || expectedChallenge == "" {
		t.Fatalf("expected PKCE S256 parameters in authorization URL: %s", startRes.AuthorizationURL)
	}

	// Tampered state must be rejected.
	if _, err := oidcSvc.CompleteCallback(ctx, "corp-sso", "auth-code-1", startRes.State+"tamper", redirectURI, "127.0.0.1", "test"); err == nil {
		t.Fatal("expected tampered HMAC state to be rejected")
	}

	// Valid callback exchanges code with PKCE verifier, verifies RS256 JWKS signature, and provisions user.
	cbRes, err := oidcSvc.CompleteCallback(ctx, "corp-sso", "auth-code-1", startRes.State, redirectURI, "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("CompleteCallback failed: %v", err)
	}
	if cbRes.User.Username != "alice" || cbRes.User.Role != domain.RoleOperator || !strings.HasPrefix(cbRes.Token, "wps_") || cbRes.ReturnTo != "/rules" {
		t.Fatalf("unexpected callback result: %+v", cbRes)
	}

	// State replay must be rejected.
	if _, err := oidcSvc.CompleteCallback(ctx, "corp-sso", "auth-code-1", startRes.State, redirectURI, "127.0.0.1", "test"); err == nil {
		t.Fatal("expected replayed state to fail")
	}
}

func TestOIDCHardeningMandatoryJWKSVerifiedEmailAndOrigin(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	var expectedNonce string
	var sendAlgNone, sendUnverifiedEmail, omitJWKS bool
	var idpURL string
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			doc := map[string]any{
				"issuer":                 idpURL,
				"authorization_endpoint": idpURL + "/authorize",
				"token_endpoint":         idpURL + "/token",
			}
			if !omitJWKS {
				doc["jwks_uri"] = idpURL + "/jwks"
			}
			_ = json.NewEncoder(w).Encode(doc)
		case "/jwks":
			eBytes := big.NewInt(int64(rsaKey.E)).Bytes()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA",
					"kid": "k1",
					"alg": "RS256",
					"n":   base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(eBytes),
				}},
			})
		case "/token":
			claims := map[string]any{
				"iss":                idpURL,
				"sub":                "sub_attacker",
				"aud":                "watchpost-web",
				"exp":                now.Add(10 * time.Minute).Unix(),
				"nonce":              expectedNonce,
				"email":              "admin@corp.example",
				"email_verified":     !sendUnverifiedEmail,
				"preferred_username": "attacker",
			}
			var idToken string
			if sendAlgNone {
				hdrBytes, _ := json.Marshal(map[string]any{"alg": "none", "typ": "JWT"})
				payBytes, _ := json.Marshal(claims)
				idToken = base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(payBytes) + "."
			} else {
				idToken = signTestRS256JWT(t, rsaKey, "k1", claims)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok",
				"id_token":     idToken,
				"token_type":   "Bearer",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer idp.Close()
	idpURL = idp.URL

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "oidc_sec.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	// Seed an existing local admin with admin@corp.example.
	authSvc := auth.NewService(auth.Options{Store: st, Clock: clk})
	if _, _, err := authSvc.SetupAdmin(ctx, "admin", "admin@corp.example", "strong-password-123", "127.0.0.1", "ua"); err != nil {
		t.Fatal(err)
	}

	masterKey := make([]byte, 32)
	cipher, _ := security.NewCipher(masterKey)
	encSecret, _ := cipher.EncryptString("secret")

	// Provider has manual auth/token endpoints but blank JWKSURI -> MUST still fetch discovery!
	_, err = st.CreateOIDCProvider(ctx, domain.OIDCProvider{
		Slug:                  "strict-idp",
		Name:                  "Strict IdP",
		IssuerURL:             idpURL,
		ClientID:              "watchpost-web",
		ClientSecret:          encSecret,
		AuthorizationEndpoint: idpURL + "/authorize",
		TokenEndpoint:         idpURL + "/token",
		AutoCreateUsers:       false,
		Enabled:               true,
	})
	if err != nil {
		t.Fatal(err)
	}

	oidcSvc := auth.NewOIDCService(auth.OIDCOptions{
		Store:          st,
		Auth:           authSvc,
		Cipher:         cipher,
		SSRFPolicy:     security.NewSSRFPolicy(true, nil),
		Clock:          clk,
		StateSecret:    masterKey,
		AllowedOrigins: []string{"https://app.watchpost.local"},
	})

	// 1. Disallowed redirect_uri origin must be rejected.
	if _, err := oidcSvc.StartLogin(ctx, "strict-idp", "https://evil.example/cb", "/"); err == nil {
		t.Fatal("expected disallowed redirect_uri origin to fail")
	}

	allowedRedirect := "https://app.watchpost.local/auth/oidc/callback"

	// 2. alg=none must be rejected.
	sendAlgNone = true
	start1, err := oidcSvc.StartLogin(ctx, "strict-idp", allowedRedirect, "/")
	if err != nil {
		t.Fatalf("StartLogin failed: %v", err)
	}
	u1, _ := url.Parse(start1.AuthorizationURL)
	expectedNonce = u1.Query().Get("nonce")
	if _, err := oidcSvc.CompleteCallback(ctx, "strict-idp", "c1", start1.State, allowedRedirect, "127.0.0.1", "ua"); err == nil {
		t.Fatal("expected alg=none id_token to be rejected")
	}
	sendAlgNone = false

	// 3. Unverified email MUST NOT auto-link to existing local admin.
	sendUnverifiedEmail = true
	start2, err := oidcSvc.StartLogin(ctx, "strict-idp", allowedRedirect, "/")
	if err != nil {
		t.Fatal(err)
	}
	u2, _ := url.Parse(start2.AuthorizationURL)
	expectedNonce = u2.Query().Get("nonce")
	if _, err := oidcSvc.CompleteCallback(ctx, "strict-idp", "c2", start2.State, allowedRedirect, "127.0.0.1", "ua"); err == nil {
		t.Fatal("expected unverified email not to link existing admin when auto-create is false")
	}

	// 4. Verified email links cleanly to existing local admin.
	sendUnverifiedEmail = false
	start3, err := oidcSvc.StartLogin(ctx, "strict-idp", allowedRedirect, "/")
	if err != nil {
		t.Fatal(err)
	}
	u3, _ := url.Parse(start3.AuthorizationURL)
	expectedNonce = u3.Query().Get("nonce")
	cb3, err := oidcSvc.CompleteCallback(ctx, "strict-idp", "c3", start3.State, allowedRedirect, "127.0.0.1", "ua")
	if err != nil || cb3.User.Username != "admin" {
		t.Fatalf("expected verified email to link local admin, got user=%+v err=%v", cb3.User, err)
	}

	// 5. Empty redirect_uri on callback MUST be rejected.
	start4, err := oidcSvc.StartLogin(ctx, "strict-idp", allowedRedirect, "/")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := oidcSvc.CompleteCallback(ctx, "strict-idp", "c4", start4.State, "", "127.0.0.1", "ua"); err == nil {
		t.Fatal("expected empty redirect_uri on callback to be rejected")
	}
}

func TestOIDCSecurityInvariants(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	var expectedNonce, idpURL string
	var omitIDToken, omitAud bool
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 idpURL,
				"authorization_endpoint": idpURL + "/auth",
				"token_endpoint":         idpURL + "/token",
				"userinfo_endpoint":      idpURL + "/userinfo",
				"jwks_uri":               idpURL + "/jwks",
			})
		case "/jwks":
			eBytes := big.NewInt(int64(rsaKey.E)).Bytes()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA", "kid": "r05", "alg": "RS256",
					"n": base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
					"e": base64.RawURLEncoding.EncodeToString(eBytes),
				}},
			})
		case "/token":
			if omitIDToken {
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer"})
				return
			}
			claims := map[string]any{
				"iss":                idpURL,
				"sub":                "sub_r05",
				"exp":                now.Add(10 * time.Minute).Unix(),
				"nonce":              expectedNonce,
				"preferred_username": "r05user",
				"email":              "unverified@corp.example",
				"email_verified":     false,
			}
			if !omitAud {
				claims["aud"] = "wp-r05"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "at",
				"id_token":     signTestRS256JWT(t, rsaKey, "r05", claims),
				"token_type":   "Bearer",
			})
		case "/userinfo":
			// Userinfo attempts to spoof email_verified=true and overwrite email -> MUST be ignored!
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":            "sub_r05",
				"email":          "admin@corp.example",
				"email_verified": true,
				"name":           "R05 Display",
			})
		}
	}))
	defer idp.Close()
	idpURL = idp.URL

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "r05.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	authSvc := auth.NewService(auth.Options{Store: st, Clock: clk})
	masterKey := make([]byte, 32)
	cipher, _ := security.NewCipher(masterKey)
	encSecret, _ := cipher.EncryptString("sec")

	_, err = st.CreateOIDCProvider(ctx, domain.OIDCProvider{
		Slug: "r05-idp", Name: "R05", IssuerURL: idpURL, ClientID: "wp-r05", ClientSecret: encSecret,
		DefaultRole: domain.RoleViewer, AutoCreateUsers: true, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	oidcSvc := auth.NewOIDCService(auth.OIDCOptions{
		Store: st, Auth: authSvc, Cipher: cipher, SSRFPolicy: security.NewSSRFPolicy(true, nil),
		Clock: clk, StateSecret: masterKey, AllowedOrigins: []string{"https://app.local"},
	})
	redir := "https://app.local/cb"

	// 1. Missing id_token rejected.
	omitIDToken = true
	s1, _ := oidcSvc.StartLogin(ctx, "r05-idp", redir, "/")
	if _, err := oidcSvc.CompleteCallback(ctx, "r05-idp", "c1", s1.State, redir, "127.0.0.1", "ua"); err == nil {
		t.Fatal("expected missing id_token to fail")
	}
	omitIDToken = false

	// 2. Missing aud claim rejected (audMatches(nil) == false).
	omitAud = true
	s2, _ := oidcSvc.StartLogin(ctx, "r05-idp", redir, "/")
	u2, _ := url.Parse(s2.AuthorizationURL)
	expectedNonce = u2.Query().Get("nonce")
	if _, err := oidcSvc.CompleteCallback(ctx, "r05-idp", "c2", s2.State, redir, "127.0.0.1", "ua"); err == nil {
		t.Fatal("expected missing aud claim to fail")
	}
	omitAud = false

	// 3. Valid id_token with email_verified=false: userinfo cannot overwrite email/email_verified, and unverified email is NOT persisted into users.email.
	s3, _ := oidcSvc.StartLogin(ctx, "r05-idp", redir, "/")
	u3, _ := url.Parse(s3.AuthorizationURL)
	expectedNonce = u3.Query().Get("nonce")
	cb3, err := oidcSvc.CompleteCallback(ctx, "r05-idp", "c3", s3.State, redir, "127.0.0.1", "ua")
	if err != nil {
		t.Fatalf("expected JIT provision to succeed: %v", err)
	}
	if cb3.User.Email != "" {
		t.Fatalf("expected unverified email NOT to be persisted into users.email, got %q", cb3.User.Email)
	}
	if cb3.User.DisplayName != "R05 Display" {
		t.Fatalf("expected non-security userinfo claim (name) to still populate, got %q", cb3.User.DisplayName)
	}
}

func signTestRS256JWT(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdrBytes, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": kid})
	payBytes, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(payBytes)
	h := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}
