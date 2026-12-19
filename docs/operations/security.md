---
description: "Watchpost defense-in-depth security model: PathSandbox filesystem isolation, dial-time SSRFPolicy, AES-256-GCM secret encryption, JWKS-verified OIDC, and production checklist."
---

# Security Model

Watchpost handles sensitive filesystem paths, outbound credentials, and public download tokens. Its security model enforces defense-in-depth invariants across filesystem access, outbound networking, cryptography, identity, and production bootstrapping.

## 1. Filesystem Sandbox (`PathSandbox`)

Every Watch Source path, attachment Glob, preview walk, and manual `source_path` must pass `security.PathSandbox.Resolve` (`internal/security/sandbox.go`):

- **Canonicalization**: Expands `~`, resolves absolute paths via `filepath.Abs`, and evaluates symlinks via `filepath.EvalSymlinks` (walking up to the deepest existing ancestor if the leaf does not yet exist).
- **Root containment**: Rejects any target that escapes `WATCHPOST_WATCH_ROOTS` with `403 Forbidden` (`ERR_PATH_OUTSIDE_SANDBOX`).
- **Unconditional `DataDir` denial**: `WATCHPOST_DATA_DIR` (housing `watchpost.sqlite3`, `.master.key`, `.setup.token`, and `blobs/`) is **always** in `deniedRoots`—even if an operator explicitly sets `WATCHPOST_WATCH_ROOTS="*"`.
- **TOCTOU defense**: `blob.Store.PutFile` re-runs `PathSandbox.Resolve` immediately before calling `os.Open`.
- **Path redaction**:
  - **Outbound Webhook `envelope` payloads** are built from an explicit allowlist of safe fields and omit host absolute paths (`file.path`, `file.root`, `attachment.source_path`, `attachment.snapshot_path`).
  - **Authenticated Delivery API responses** (`sanitizeDeliveryForAPI`) clear internal CAS `snapshot_path` fields, while retaining operational source path metadata (`source_path` / trigger context) for authorized console and API users—grant `viewer`/`operator` access accordingly.

## 2. Outbound SSRF Guard (`SSRFPolicy`)

All outbound HTTP, S3, OIDC, and SMTP network dials pass through `security.NewSafeDialContext` (`internal/security/ssrf.go`):

- **Dial-time IP validation (defeats DNS rebinding)**: Target IPs are inspected inside `net.Dialer.Control` *after* DNS resolution and immediately before the kernel connects.
- **Blocked ranges by default**: Loopback (`127.0.0.0/8`, `::1`), RFC1918 private networks (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`), IPv6 ULA (`fc00::/7`), link-local and cloud metadata (`169.254.0.0/16`, `fe80::/10`), multicast, unspecified (`0.0.0.0`, `::`), CGNAT (`100.64.0.0/10`), and benchmark (`198.18.0.0/15`) ranges.
- **No silent proxy bypass**: `http.Transport.Proxy` is `nil` by default (`WATCHPOST_OUTBOUND_ALLOW_ENV_PROXY=false`), preventing `HTTP_PROXY`/`HTTPS_PROXY` from routing around `Dialer.Control`.
- **No automatic redirects**: `CheckRedirect` returns `http.ErrUseLastResponse`, preventing `Authorization`, OAuth2, or HMAC headers from leaking across `3xx` redirects.
- **Targeted internal opt-in**: Prefer `WATCHPOST_WEBHOOK_ALLOWED_HOSTS` (exact hostnames or `*.internal.example` wildcards) over enabling `WATCHPOST_WEBHOOK_ALLOW_PRIVATE=true` globally.

## 3. Secret Encryption & Redaction (AES-256-GCM)

Channel secrets and OIDC `client_secret` values are encrypted at rest (`internal/security/crypto.go`):

- **Algorithm**: AES-256-GCM with fresh cryptographic nonces per encryption, stored as `enc:v1:<base64>`.
- **Master key**: Provided via `WATCHPOST_MASTER_KEY` (32 bytes encoded as base64 or hex) or auto-generated once into `<DataDir>/.master.key` with `0600` permissions.
- **Zero secret leakage**:
  - API responses replace stored secrets with `********`.
  - Frozen `Delivery.Plan` JSON strips all secret fields (`security.StripSecrets`).
  - Secrets are decrypted strictly in memory during `channels.Registry.ResolveForAttempt`.
  - Telegram errors explicitly scrub `/bot<token>/` URL segments before persisting error messages.
  - Configuration exports (`GET /api/v1/settings/export`) redact all secrets.

::: warning Back Up Your Master Key
If you restore `watchpost.sqlite3` onto a new host without restoring `<DataDir>/.master.key` (or supplying the same `WATCHPOST_MASTER_KEY`), encrypted channel and OIDC secrets cannot be decrypted and must be re-entered.
:::

## 4. Authentication, OIDC & Login Lockout

### Local Passwords & Sessions
- Passwords require at least 8 characters and are hashed with bcrypt (`internal/security/password.go`).
- Session tokens (`wps_...`) and API keys (`wpk_...`) are stored solely as SHA-256 hashes. Signed download lookup records (`signed_downloads.token_hash`) also store SHA-256 hashes, while minted full download URLs (`.../d/wpd_...`) are persisted in `deliveries.attachments_json` and rendered delivery bodies so Stage 2 templates and audit views can reference them—treat `watchpost.sqlite3` and database backups as sensitive data containing active download links until they expire.
- **Brute-force lockout**: Tracked per `(lowercase_username, client_ip)` with bounded memory (`maxLockoutEntries = 4096`). Exceeding `WATCHPOST_LOGIN_MAX_FAILURES` (default `5`) locks logins for `WATCHPOST_LOGIN_LOCKOUT` (default `15m`) returning `429 Too Many Requests` (`ERR_RATE_LIMITED`).
- **Reverse-proxy client IP extraction**: `X-Forwarded-For` (right-to-left untrusted hop walk) and `X-Real-IP` are honored **only** when the direct peer IP belongs to `WATCHPOST_TRUSTED_PROXIES`.

### OIDC / OAuth2 Hardening (`internal/auth/oidc.go`)
- **PKCE S256 + HMAC-signed state**: Every login generates a 32-byte PKCE verifier (`S256`), random nonce, and single-use HMAC-SHA256 signed state (10-minute TTL).
- **Origin-locked `redirect_uri`**: Validated against allowed origins derived from `WATCHPOST_WEB_ORIGIN` (or loopback listen port when unset) and explicit `WATCHPOST_CORS_ORIGINS`.
- **Mandatory JWKS cryptographic verification**: Rejects empty algorithms and `alg: none`; verifies `RS256` and `ES256` (`P-256`) JWT signatures against the provider's `jwks_uri` fetched over `SSRFPolicy`. Validates `exp` (30s skew tolerance), `iss`, `aud`, and `nonce`.
- **Safe account linking**: Never allows `userinfo` to overwrite verified `id_token` security claims (`sub`, `iss`, `aud`, `exp`, `nonce`, `email`, `email_verified`). Matches an existing local Watchpost account by email **only when `email_verified == true`**.
- **Domain & provisioning controls**: Optional `allowed_domains`, `auto_create_users` (JIT provisioning), and `default_role` per provider.

## 5. Production Bootstrap Checklist

Before exposing Watchpost to users or CI/CD runners:

- [ ] Set `WATCHPOST_ENVIRONMENT=production` (enforces `.setup.token` on `/setup` and forbids `WATCHPOST_DRY_RUN=true`).
- [ ] Set `WATCHPOST_REQUIRE_AUTH=true` if you want to prevent accidental disabling of login via UI settings.
- [ ] Set `WATCHPOST_WEB_ORIGIN=https://watchpost.example.com` for accurate `/d/{token}` links and OIDC callbacks.
- [ ] Configure `WATCHPOST_TRUSTED_PROXIES` to match your reverse proxy CIDR so brute-force lockout cannot lock out all users under `127.0.0.1`.
- [ ] Keep `WATCHPOST_METRICS_PUBLIC=false` unless `/metrics` is isolated to an internal scrape network.
- [ ] Mount watch directories read-only (`:ro`) in Docker/systemd and keep `WATCHPOST_WATCH_ROOTS` narrowly scoped.
- [ ] Issue rule-scoped `wpk_` API keys with `ingest_only: true` **and** explicit `allowed_rule_ids` for every CI/CD pipeline (leaving `allowed_rule_ids` empty permits ingestion on any rule) instead of sharing `WATCHPOST_API_TOKEN`.
- [ ] Back up `<DataDir>/.master.key` (or manage `WATCHPOST_MASTER_KEY` via your secret store) alongside SQLite backups.

To report a security vulnerability privately, see [SECURITY.md](https://github.com/T4HD3R/watchpost/blob/main/SECURITY.md).
