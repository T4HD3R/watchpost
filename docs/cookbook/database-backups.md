---
description: "Deliver a verified database export without another long-lived service."
---
# Ship a database backup

Deliver a verified database export without another long-lived service.

## Before running

Create a consistent dump using the database vendor’s supported backup tool. Never stream a live database directory or its secrets. A successful HTTP upload is not a successful restore.

## Run

```sh
watchpost push backup.dump --name ledger.dump --rule "$RULE_ID" --dry-run --json
watchpost push backup.dump --name ledger.dump --rule "$RULE_ID" --json
```

## Verify and recover

Retain the delivery ID and verify the object in a separate restore environment. Keep the prior known-good backup until recovery succeeds. A failed job should not delete its local backup.

[Streaming protocol](../api/streaming-ingest) · [Troubleshooting](../operations/troubleshooting)
