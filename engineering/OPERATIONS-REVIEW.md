# Infrastructure review · develop

## Scope and decisions

The gateway already combines fsnotify/reconciliation, cron collection and streaming ingest with a WAL-backed delivery queue, content-addressed retention and channel-specific drivers. Do not add another database, sidecar or JS runtime to the installed service. Development tools are not runtime dependencies.

- [tusd deployment discussion](https://github.com/tus/tusd/issues/429) and [proxy timeouts on large uploads](https://github.com/tus/tusd/issues/297): verify real streaming through a gateway and avoid a hard whole-request timeout. Bound concurrent raw transfers independently from queue workers; use Retry-After when saturated. A byte-range **download** is not resumable chunked upload; do not claim tus upload support.
- [MinIO presigned hostname discussion](https://github.com/minio/minio/issues/7857): internal storage addresses can be unusable for recipients. Build application recipient links from operator-provided public origin, not untrusted request headers. Keep the existing raw download endpoint for CI and Range clients.
- [SQLite backup guidance](https://sqlite.org/backup.html): copying an actively changing database is not a backup protocol. Use one offline lock and a new destination for metadata and retained objects together. Restore verifies hashes before a cutover. SQLite's online backup of the database alone would not produce a consistent object bundle.
- [MCP lifecycle](https://modelcontextprotocol.io/specification/2025-11-25/basic/lifecycle) and [stdio transport](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports): one bounded newline-framed process; read-only surface by default; write capabilities selected at launch, not by prompt. No arbitrary commands, network targets or file edits. A versioned setting change is intentionally narrower than declarative fleet management.
- [llms.txt proposal](https://llmstxt.org/): generate the index from published documentation at build time rather than maintaining a second, hand-written manual.

## Trust boundaries and tradeoffs

The public landing page exposes metadata only to a holder of a still-valid bearer link; displaying the page does not increment the download count. Return no-store/no-referrer, and redact application-side token paths. The operator must configure proxy logs separately. This is not end-to-end encryption or proof of recipient identity.

Untrusted webhook destinations and uploaded inputs remain behind existing SSRF, scoped-key, sandbox and content limits. A worker pool is not a limit on active HTTP bodies; the transfer admission limit is independent. Rate caps by source remain a reverse-proxy responsibility. No live multi-writer restore, cluster election or backup-to-third-party feature has been introduced. Only log level supports live reload; the rest requires a deliberate restart. Link issuance is intentionally **not idempotent**; never retry an ambiguous write without checking state.
