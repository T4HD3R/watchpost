# Gateway acceptance and reproduction

This is an engineering acceptance record for the managed-transfer candidate on `develop`, not a claim about deployments, releases, or production availability. The [design record](GATEWAY-DESIGN.md) explains the tradeoffs and cites the underlying issues.

## Reproduce against an isolated checkout

Install the Go version in `go.mod`, Node 24+ and pnpm 12; the running gateway has no Node, Redis or external database requirement. CI runs these gates on branch pushes.

```sh
pnpm --dir web install --frozen-lockfile
pnpm --dir docs install --frozen-lockfile
pnpm --dir web openapi:gen && pnpm --dir docs openapi:sync
go vet ./... && golangci-lint run ./...
go test -count=1 ./... && go test -race -count=1 ./...
pnpm --dir web check && pnpm --dir web build
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/watchpost ./cmd/watchpost
node scripts/operations-smoke.mjs ./bin/watchpost
pnpm --dir web exec playwright install chromium
pnpm --dir web test:e2e
pnpm --dir docs build && python3 docs/scripts/check-built-links.py
node web/e2e-docs.cjs
git diff --exit-code -- web/src/api/schema.d.ts docs/public/openapi.json \
  docs/api/error-codes.md docs/zh/api/error-codes.md docs/.vitepress/theme/components/error-data.json
```

The systemd test sends real datagrams. Linux environments denying AF_UNIX cannot run that test; use a normal Linux runner rather than suppressing the test. The CI matrix also runs pure-Go tests and executes the resulting binary on macOS/Windows, then builds and executes the Docker image on Linux.

## What exercises the actual system

| Boundary | Evidence | What success does not imply |
| --- | --- | --- |
| Stream → CAS → recipient ZIP | `go test -v -count=1 ./internal/app -run TestStreamingHeapBudget` generates two 32 MiB files, sends them over HTTP and reads back each ZIP entry to verify its length and CRC. The test caps cumulative additional Go heap allocation separately for upload and ZIP at 16 MiB. | The limit is not process RSS, page cache, or the separate bounded password-hash work. This is not an Internet throughput benchmark. |
| Streaming, recovery, GitOps | Real CLI subprocesses and HTTP, stdin and a 17 MiB upload across restart, idempotent receipt, stale-plan refusal, redacted export, local configuration reload, backup, restored fresh data directory and readiness. | One writer per state directory. Configuration exports do not contain secrets or replace backups. |
| Agent authorization | Starts three independent stdio profiles, tests reads, required previews, one-use approval and HTTP scope. Reads the actual embedded skill bytes; starts all five packaged client configurations. | The adapter configuration is verified; third-party desktop apps were not remotely installed or driven. |
| Operator and recipient | Chromium uses a real gateway process, isolated SQLite and CAS. Exercises setup, channel, rule, rehearsal, share issuance, three-chunk upload, password unlock, ZIP, extension, revocation, AI/CLI access, then a local HTTP 503 → diagnosis → preview → recovery. | S3-compatible and messaging traffic terminates at test receivers, not real accounts. A download count represents admission, not proof of human receipt. |
| Documents and visual regression | Both languages, both themes, 1600×900 and 390×844; five original landing components, real keyboard tab navigation, decoded gallery assets, local search, install builder, error explorer, clean Markdown and both clipboard actions on every article. | External links and vendor availability are not guaranteed by the internal link checker. |

A development verification run measured **342,088** additional allocated Go heap bytes for a 64 MiB multipart upload and **164,040** for the same 64 MiB downloaded as ZIP. The optional full-limit run (also run in Linux CI) generated and delivered **2,147,483,648 bytes**, allocated **874,192** additional Go heap bytes on upload and **673,168** during streaming ZIP, and checked both 1 GiB entries by CRC and length. Reproduce with `WATCHPOST_TEST_2GIB=1 go test -v -count=1 ./internal/app -run "^TestStreamingHeapBudget$"` on a temporary volume with at least 5 GiB free. These are measurements from one run, not stable performance promises. The contract is the test's 16 MiB ceiling, not a claim about process memory. The documentation check covered 63 HTML files, 4,131 internal references and 65 machine sources; Chromium compared the actual clipboard contents on all 60 articles. The web unit suite had 44 passing tests.

## Visual evidence without production data

Use the compiled version above. Both destinations are optional: without them assertions still run. Never seed from a production database or take screenshots of an actual recipient URL or matching password.

```sh
WATCHPOST_BIN="$PWD/bin/watchpost" \
WATCHPOST_GALLERY_DIR="$PWD/docs/public/screenshots" \
WATCHPOST_SCREENSHOT_DIR="$PWD/.qa-evidence" pnpm --dir web test:e2e
pnpm --dir docs build
WATCHPOST_SCREENSHOT_DIR="$PWD/.qa-evidence" node web/e2e-docs.cjs
```

The seven surfaces are dashboard, channels, template studio, deliveries, share management, agent access, and recipient portal. Each is checked in eight viewport/theme/locale combinations; only the 28 desktop WebPs ship in the repository. A second build from an archived main revision can be compared without checking out or modifying that branch: point `WATCHPOST_MAIN_BASELINE_DIR` at its built docs and set `WATCHPOST_SCREENSHOT_DIR` before running the same docs driver.

## Proxy examples

With Nginx, Caddy and OpenSSL installed, run `python3 docs/scripts/check-proxy-examples.py`. It validates the blocks extracted from both language editions using temporary test certificates. Only the Nginx listener is substituted with an unprivileged loopback port. No proxy is started and no public certificate is requested. The bundled systemd unit can be checked with `systemd-analyze verify deploy/watchpost.service` after installing the binary at its declared path.

## Upgrade and rollback boundaries

Migrations 5–7 add managed shares, persistent upload sessions and configuration revisions. Keep old HTTP routes. Before upgrading, make and verify an offline backup; test restore into a new directory. Do not run an old binary on a migrated live database. A share's password travels separately from its bearer link. First admission can be audited transactionally; the gateway does not auto-notify an external recipient. Revocation cannot cancel a response already admitted. Individual files support HTTP ranges; a sequentially generated ZIP does not. A single-node test is not evidence of multi-node HA.
