---
description: "Push a build with one scoped token and resume a regular file after interruption."
---
# Deliver a large CI artifact

Push a build with one scoped token and resume a regular file after interruption.

## Before running

Pin the Watchpost binary to the same supported revision as the server. Configure the job's secret store with WATCHPOST_URL and an ingest-only WATCHPOST_CLIENT_TOKEN scoped to this release rule. Never upload an entire runner workspace.

## Run

```sh
watchpost push ./dist/release.tar --rule "$RULE_ID" --dry-run --json
watchpost push ./dist/release.tar --rule "$RULE_ID" --json
# Only after an interruption; use the reported session ID
watchpost push ./dist/release.tar --rule "$RULE_ID" --resume "$UPLOAD_ID" --json
```

## Verify and recover

Above 16 MiB the CLI declares the file length and SHA-256, sends bounded chunks and checks the durable offset. A different file, expired session or checksum mismatch requires a fresh session. Poll the delivery rather than rerunning the upload on a downstream error.

[Streaming protocol](../api/streaming-ingest) · [Troubleshooting](../operations/troubleshooting)
