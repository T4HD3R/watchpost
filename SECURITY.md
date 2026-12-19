# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in Watchpost (such as a `PathSandbox` escape, `SSRFPolicy` bypass, credential leakage, OIDC verification bypass, or authentication bypass), please **do not** open a public GitHub issue.

Instead, report it privately via [GitHub Security Advisories](https://github.com/T4HD3R/watchpost/security/advisories/new) on this repository. Include:

- Affected version or commit hash
- Reproduction steps or proof of concept
- Expected impact and any suggested mitigation

We will acknowledge reports within 72 hours and coordinate a fix before public disclosure.

## Security Design Defaults

For full architectural details and the production hardening checklist, see the [Watchpost Security Model Documentation](https://t4hd3r.github.io/watchpost/operations/security.html).

- **Filesystem Sandbox (`PathSandbox`)**: Watchpost restricts watched directories, attachment globs, preview walks, and manual trigger paths to configured `WATCHPOST_WATCH_ROOTS` (canonicalized with `EvalSymlinks` + `Abs`) and unconditionally denies `WATCHPOST_DATA_DIR` even when `WATCHPOST_WATCH_ROOTS="*"`.
- **Outbound SSRF Protection (`SSRFPolicy`)**: Private, loopback, link-local, CGNAT, and cloud metadata IP ranges are blocked at dial time (`net.Dialer.Control`) across HTTP, S3, OIDC, and SMTP by default. Environment HTTP proxies and automatic redirects are disabled by default.
- **Credential Encryption & Redaction**: Channel credentials and OIDC client secrets are encrypted at rest with AES-256-GCM, excluded from frozen delivery snapshots, decrypted only at send time, and redacted from API responses, logs, and `delivery_attempts`.
- **Identity & Scoped Access**: Pre-setup APIs stay closed until initialized (gated by `.setup.token` in `production`), OIDC verifies JWKS signatures (`RS256`/`ES256`) and requires `email_verified: true` before linking local accounts, and scoped `wpk_` API keys are strictly confined to allowed ingest/run/inspect routes.
