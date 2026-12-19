# Contributing to Watchpost

Thank you for your interest in contributing to **Watchpost**! Whether you are fixing a bug, adding a driver feature, or improving the [documentation site](https://t4hd3r.github.io/watchpost/), we appreciate your help.

## Language Policy

Watchpost is developed for a global audience. All issues, pull requests, commit messages, branch names, code comments, and technical documentation (including `docs/`) must be written in **English**. User-facing translations live in `web/src/i18n/locales/` (`en`, `zh-CN`) and `README.zh-CN.md`.

## Repository Architecture

```text
cmd/watchpost/        CLI entry point (serve, check, user create, openapi, version)
internal/
  api/                Chi router + Huma v2 OpenAPI 3.1 handlers & streaming ingest/download routes
  app/                All-in-one dependency wiring, lifecycle, and hourly maintenance GC
  auth/               Opaque bearer sessions, RBAC, login lockout, and JWKS-verified OIDC
  blob/               Enqueue-time CAS Blob Vault (<DataDir>/blobs/) and 4-stage declarative GC
  channels/           Unified driver registry + 12 streaming drivers (email, im, storage, webhook)
  composer/           Sandboxed Pongo2 template engine, email blocks, IM dialect adapters, S3 keys
  config/             Flags > WATCHPOST_* env vars > optional YAML config loader & validation
  domain/             Models, enums, clock abstraction, and structured AppError codes
  metrics/            Isolated Prometheus registry and live SQLite queue depth collector
  notify/             Bypass status notification fan-out with deduplication
  queue/              Rule planner (two-stage Store -> Notify) and atomic lease worker pool
  scheduler/          5-field timezone cron scheduler
  security/           PathSandbox, dial-time SSRFPolicy, AES-256-GCM cipher, bcrypt hashing
  store/              Split writer/reader WAL SQLite pools and embedded goose migrations
  watcher/            fsnotify/polling watcher, settle debouncing, glob/date/regex matching
  webui/              Embedded React build (internal/webui/dist/)
web/                  React 19 + TypeScript + Vite + Tailwind CSS v4 console
docs/                 Standalone VitePress documentation site (GitHub Pages)
deploy/               Hardened multi-stage Dockerfile & Docker Compose setup
scripts/              Cross-platform build helper (build.mjs) & commit-msg checker
```

## Prerequisites

- **Go 1.27+** (`CGO_ENABLED=0` supported across Linux, macOS, and Windows)
- **Node.js 24+** and **pnpm 12+** (for `web/` and `docs/`)
- `golangci-lint` v2+ and `lefthook` (recommended for local pre-commit checks)

## Local Setup & Verification

```bash
# Install git hooks
lefthook install

# Backend tests & static checks
go vet ./...
golangci-lint run ./...
go test -count=1 ./...

# Embedded Web Console
pnpm --dir web install --frozen-lockfile
pnpm --dir web check

# Build the single embedded binary (Linux, macOS, or Windows)
node scripts/build.mjs
```

### Documentation Site (`docs/`)

The VitePress documentation site in `docs/` has its own `package.json` and `pnpm-lock.yaml`, completely decoupled from `web/` so it never bloats the embedded Go binary:

```bash
# Install docs dependencies
pnpm --dir docs install --frozen-lockfile

# Sync docs/public/openapi.json from `go run ../cmd/watchpost openapi`
pnpm --dir docs openapi:sync

# Run local hot-reloading dev server
pnpm --dir docs dev

# Run production build (verifies zero broken links)
pnpm --dir docs build
```

## Branch & Commit Conventions

- Create focused branches off `main` using `<type>/<scope>-<slug>` (for example `feat/s3-kms-headers`, `fix/watcher-windows-symlink`, or `docs/webhook-examples`).
- All commits must follow [Conventional Commits](https://www.conventionalcommits.org/) in **English**:

```text
feat(channels): add Slack Block Kit driver
fix(watcher): handle symlink escape check on Windows
docs(guide): expand S3 provider configuration examples
```

The `lefthook` `commit-msg` hook validates commit messages automatically via `scripts/check-commit-msg.mjs`.

## Pull Request Checklist

- `gofmt`, `go vet ./...`, and `golangci-lint run ./...` report zero issues
- `go test -count=1 ./...` (and `go test -race -count=1 ./...` where CGO is available) passes
- When HTTP routes or schemas change, run `pnpm --dir web openapi:gen` (commit `web/src/api/schema.d.ts`) and `pnpm --dir docs openapi:sync` (commit `docs/public/openapi.json`)
- When frontend files change, run `pnpm --dir web check` and keep `en.json` and `zh-CN.json` keys in 100% parity
- When documentation changes, run `pnpm --dir docs build` and verify zero dead links
- Security invariants (`PathSandbox`, `SSRFPolicy`, `O(1)` streaming, AES-256-GCM redaction) are preserved
- No private hostnames, internal IPs, personal emails, local paths, or real credentials are committed
