---
description: "Limit access to a retained file and verify revocation without logging its URL."
---
# Deliver a protected client file

Limit access to a retained file and verify revocation without logging its URL.

## Before running

Set the public HTTPS web_origin. The password should come from the approved secret manager; communicate it through a separate channel. Links control future requests, not bytes already downloaded.

## Run

```sh
watchpost quick-share statement.pdf --ttl 24h --max-downloads 1 --password-env SHARE_PASSWORD
watchpost shares list --status active --json
watchpost shares revoke --id "$SHARE_ID" --dry-run --json
watchpost shares revoke --id "$SHARE_ID" --apply --json
```

## Verify and recover

Use the recipient page: without its unlock cookie neither a file title nor its bytes should be visible. Link expiry, revocation and exhaustion are separate states. Hash checks verify byte identity; they do not encrypt downloaded files.

[Streaming protocol](../api/streaming-ingest) · [Troubleshooting](../operations/troubleshooting)
