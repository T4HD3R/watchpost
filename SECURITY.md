# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in Watchpost (such as path sandbox bypass, SSRF bypass, credential leakage, or authentication bypass), please **do not** open a public GitHub issue.

Instead, report it privately via GitHub Security Advisories on this repository. Include:

- Affected version or commit hash
- Reproduction steps or proof of concept
- Expected impact and any suggested mitigation

We will acknowledge reports within 72 hours and coordinate a fix before public disclosure.

## Security Design Defaults

- **Filesystem Sandbox**: Watchpost restricts watched directories, attachment rules, and manual trigger paths to configured `WATCHPOST_WATCH_ROOTS` (symlink-resolved).
- **Webhook SSRF Protection**: Private, loopback, link-local, and cloud metadata IP ranges are blocked at dial time by default unless explicitly opted in for trusted internal deployments.
- **Credential Encryption**: Channel credentials and OAuth client secrets are encrypted at rest with AES-256-GCM and redacted from API responses, logs, and delivery attempt records.
