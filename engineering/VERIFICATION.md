# Develop verification

Run from the checkout root. Use the Go version in `go.mod`, Node 24 and the committed web/docs lockfiles. Build web assets **before** the release binary: an API-only Go build does not prove the embedded UI works.

```sh
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
golangci-lint run ./...
pnpm --dir web install --frozen-lockfile
pnpm --dir web openapi:gen
pnpm --dir web check
pnpm --dir web build
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/watchpost ./cmd/watchpost
node scripts/operations-smoke.mjs ./bin/watchpost
pnpm --dir web exec playwright install chromium
pnpm --dir web test:e2e
pnpm --dir docs install --frozen-lockfile
pnpm --dir docs openapi:sync
pnpm --dir docs build
python3 docs/scripts/check-built-links.py
node web/e2e-docs.cjs
git diff --exit-code -- docs/public/openapi.json web/src/api/schema.d.ts docs/api/error-codes.md docs/zh/api/error-codes.md
```

## What was observed

- Go unit/race runs and vet ran on Linux; golangci-lint v2.13.1 reported zero issues. Frontend check included lint, formatting, TypeScript, 44 Vitest tests across eight files, and production Vite compilation. Linux executable was built CGO-disabled and inspected as a statically linked ELF. Pure-Go builds for Windows/amd64 and macOS/arm64 were cross-compiled and inspected; this is not a substitute for executing each on that OS.
- Chromium drove the compiled service: setup, dark/light and language selection, templates, watch source, channels, two-stage rule, scoped ingest key, upload, delivery, preview/issue, recipient page and byte ranges. The test uses real SQLite, retained blobs and HTTP; S3/Feishu are local protocol sink fixtures, not third-party accounts.
- A real scoped operator key previewed via CLI and issued via stdio MCP; a 16 MiB artifact fetched in eight concurrent ranges returned eight 206 responses and reassembled byte-for-byte. This is a correctness/concurrency check, **not** a throughput benchmark or capacity guarantee.
- Read-only CLI previews created no data; the three clients' shipped stdio profiles completed initialization, discovery and status against a real process. Read-only mode rejected config writes. Opt-in config preview/revision/apply, Unix SIGHUP and controlled shutdown were exercised. Online backup was refused; offline backup, restore verification and restored service readiness succeeded. Desktop vendor applications themselves were not launched.
- Built **51 HTML pages**. The local-link checker resolved **3,119** site references (including headings and assets); all **52** machine-source documents matched the generated full text. Desktop/light and mobile/dark Chromium navigated the Chinese manual and used its actual full-text search and checked visible channel icons for successfully loaded images. The packaged skill and all three downloadable MCP profiles matched the repository source byte-for-byte. Remote third-party link availability is not implied.
- Caddy v2.10.2 validated the shipped Caddyfile and proxied an HTTP readiness request on isolated loopback. systemd-analyze verified the shipped unit with its binary path relocated to the build. This was not a deployment on the operator's host, a public TLS issuance, or a persistent systemd activation.

`PLAYWRIGHT_EXECUTABLE_PATH` can select an installed Chromium. No public credentials, provider messages or production data are required for these checks. GitHub Pages and release publishing remain restricted to their existing release branches; developing the documentation does not publish a stable release.
