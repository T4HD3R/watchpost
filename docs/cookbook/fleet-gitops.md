---
description: "Review desired state on each independent node and reject stale plans."
---
# Reconcile multiple instances

Review desired state on each independent node and reject stale plans.

## Before running

Treat each origin, SQLite data directory and encryption key as its own instance. Do not share a state directory between replicas. Pin the document and review which resources are in scope; omission never deletes resources.

## Run

```sh
watchpost export -o before.yaml
watchpost diff -f desired.yaml --json
watchpost apply -f desired.yaml --plan-hash "$REVIEWED_PLAN_HASH" --apply --json
watchpost diff -f desired.yaml --json
```

## Verify and recover

A changed revision invalidates the old hash even if the desired file is unchanged. Recompute on the intended node; never reuse a plan from another environment. For rollback, plan from before.yaml and verify service readiness and one authorized delivery.

[Streaming protocol](../api/streaming-ingest) · [Troubleshooting](../operations/troubleshooting)
