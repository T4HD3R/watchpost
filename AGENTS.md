# Watchpost Engineering Guide

This repository hosts **Watchpost** — a single-binary, zero-dependency, self-hosted File & Artifact Delivery Gateway written in Go with an embedded React console.

## Source of Truth

1. **Running code** (`cmd/`, `internal/`, `web/src/`).
2. **Automated tests** (`go test ./...`, `pnpm --dir web test`, `pnpm --dir web test:e2e`).
3. **OpenAPI contract** generated directly by `huma/v2` (`web/src/api/schema.d.ts` is generated via `pnpm --dir web openapi:gen`, never hand-edited).

## Repository Conventions

- **English first**: All code, comments, commit messages, branch names, pull requests, issues, and engineering documentation in this repository must be written in English. User-facing localization lives strictly in `web/src/i18n/locales/` (`en` default, `zh-CN` built-in), `docs/zh/` (VitePress Simplified Chinese locale), and `README.zh-CN.md`.
- **Conventional Commits (English)** are enforced by `lefthook` via `scripts/check-commit-msg.mjs`:
  - Format: `<type>(<optional-scope>): <english summary>`
  - Allowed types: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`, `revert`.
- Never commit private domains, internal IPs, personal email addresses, local machine paths, or real credentials.

## Core Architecture Invariants

1. **Single-binary, zero-CGO SQLite**:
   - Database driver is `modernc.org/sqlite` (pure Go, `CGO_ENABLED=0`).
   - Always keep separate write (`MaxOpenConns(1)`) and concurrent read pools with `WAL`, `busy_timeout`, `foreign_keys(1)`, and `synchronous(NORMAL)`.
2. **Single clock source**:
   - Obtain time through the injected `Clock` (`internal/domain/clock.go`) and store timestamps in UTC RFC3339Nano.
3. **Structured errors & i18n**:
   - Domain errors carry a stable `Code`, `Retryable bool`, and structured `Params` (including `field` when applicable) serialized through Huma `APIError` into OpenAPI.
   - Keep backend error prose in English; translate user-facing copy in the frontend via `Code` + `Params` without discarding concrete validation reasons.
4. **Unified channels, `O(1)` streaming & two-stage delivery**:
   - All delivery destinations share the unified `channels` table and `ChannelDriver` interface.
   - **`O(1)` streaming invariant (`<= 16 MiB` per worker)**: Never call `os.ReadFile` or buffer entire user artifacts in `bytes.Buffer`; stream from `internal/blob.Store` (`*os.File`, `io.SectionReader`, `io.Pipe`).
   - **Enqueue-time CAS snapshots & two-stage `Store -> Notify`**: Materialize snapshots into `<DataDir>/blobs/` at enqueue time with declarative pin-based GC. Stage 1 storage (`S3` presigned URLs) or built-in `/d/{token}` signed streaming downloads inject `download_url` into Stage 2 notifications. Exclude secrets from frozen delivery snapshots and decrypt only at send time.
5. **Security boundaries (non-negotiable)**:
   - **Filesystem sandbox**: Every watch source, attachment glob, and manual `source_path` must pass `security.PathSandbox` (`EvalSymlinks` + `Abs`) before disk access. `Config.DataDir` is always denied, even when `WatchRoots = ["*"]`.
   - **SSRF guard**: All outbound HTTP, S3, OIDC, and SMTP connections must use `security.SSRFPolicy` (`NewSafeDialContext` / `NewSafeHTTPClient` / `NewSafeStreamingHTTPClient`) with environment proxy disabled and automatic redirects disabled by default.
   - **Auth, OIDC & secret handling**: Encrypt channel and OAuth client secrets with AES-256-GCM; never log secrets or store auth headers in `delivery_attempts`. OIDC requires JWKS cryptographic signature verification and `email_verified == true` before linking existing local accounts. Pre-setup APIs stay closed (`CountUsers == 0`), and login lockout tracks real client IPs.
6. **Atomic queue state machine**:
   - Queue transitions (`Claim`, `Heartbeat`, `Complete`, `ScheduleRetry`, `MarkFailed`, `Cancel`, `ReapExpired`) must execute as single atomic SQL statements with explicit state guards in `WHERE`.
7. **Frontend structure & consistency**:
   - Stack: React 19 + TypeScript + Vite + Tailwind CSS v4 + Base UI primitives (`web/src/components/ui/`) + data visualization components (`web/src/components/charts/`) + `motion/react` + `react-i18next`.
   - Reuse existing UI primitives in `web/src/components/ui/`, domain compositions in `web/src/components/watchpost/`, and chart components in `web/src/components/charts/` rather than hand-rolling duplicate controls or custom SVG charts.
   - Theme all surfaces and charts through semantic CSS tokens in `web/src/styles/tokens.css`, respect `prefers-reduced-motion`, handle all four data states (loading, empty, query error via `QueryErrorPanel`, field-level validation error), and keep feature modules focused under `web/src/features/<domain>/`.
   - Keep `en.json` and `zh-CN.json` in 100% key parity with zero hardcoded user-facing strings.

## Verification Commands

- Go format: `gofmt -w .`
- Go vet: `go vet ./...`
- Go lint: `golangci-lint run ./...`
- Go tests: `go test -count=1 ./...` (or `go test -race -count=1 ./...` with CGO enabled)
- OpenAPI sync: `pnpm --dir web openapi:gen`
- Frontend check: `pnpm --dir web check`
- Frontend embed build: `pnpm --dir web build`
- End-to-end smoke test: `pnpm --dir web test:e2e`
- Install git hooks: `lefthook install`

## Operating a running instance

Use [the shipped operator skill](skills/watchpost-ops/SKILL.md). Prefer read-only CLI/MCP discovery and scoped credentials. Never put recipient links or token material in logs. Backup and restore use a new directory and require all writers to stop. Run the operational smoke test against the built binary as part of any CLI/MCP change.
