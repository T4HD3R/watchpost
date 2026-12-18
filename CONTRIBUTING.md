# Contributing to Watchpost

Thank you for your interest in contributing to Watchpost!

## Language Policy

Watchpost is developed for a global audience. All issues, pull requests, commit messages, branch names, code comments, and technical documentation must be written in **English**. User-facing translations live in `web/src/i18n/locales/` and `README.zh-CN.md`.

## Prerequisites

- **Go 1.27+** (`CGO_ENABLED=0` supported across Linux, macOS, and Windows)
- **Node.js 24+** and **pnpm 12+** (for the embedded Web Console in `web/`)
- `golangci-lint` v2+ and `lefthook` (recommended for local pre-commit checks)

## Local Setup

```bash
lefthook install
pnpm --dir web install --frozen-lockfile
go test -count=1 ./...
pnpm --dir web check
```

To build the single embedded binary on any platform (Linux, macOS, or Windows):

```bash
node scripts/build.mjs
```

## Branch & Commit Conventions

- Create focused branches off `main` using `<type>/<scope>-<slug>` (for example, `feat/s3-kms-headers` or `fix/watcher-windows-symlink`).
- All commits must follow [Conventional Commits](https://www.conventionalcommits.org/) in **English**:

```text
feat(channels): add Slack Block Kit driver
fix(watcher): handle symlink escape check on Windows
docs(readme): update Docker Compose deployment guide
```

The `lefthook` `commit-msg` hook validates commit messages automatically via `scripts/check-commit-msg.mjs`.

## Pull Request Checklist

- `gofmt`, `go vet ./...`, and `golangci-lint run ./...` report zero issues
- `go test -count=1 ./...` (and `go test -race -count=1 ./...` where CGO is available) passes
- When HTTP routes or schemas change, run `pnpm --dir web openapi:gen` and commit the updated `web/src/api/schema.d.ts`
- When frontend files change, run `pnpm --dir web check` and keep `en.json` and `zh-CN.json` keys in sync
- No private hostnames, internal IPs, local paths, or real credentials are committed
