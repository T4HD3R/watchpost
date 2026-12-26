---
description: "Distinguish a missing report, a failed channel and a delivery still queued."
---
# Check a daily report arrived

Distinguish a missing report, a failed channel and a delivery still queued.

## Before running

Configure the schedule in its explicit time zone. Know the expected filename and cutoff. Check both the input event and the delivery; an empty queue is not proof that a report existed.

## Run

```sh
watchpost events list --limit 25 --json
watchpost deliveries list --rule "$RULE_ID" --limit 25 --json
watchpost deliveries diagnose --id "$DELIVERY_ID" --json
```

## Verify and recover

If no matching event exists, check the producer, mount and watch-root policy. For a failed channel verify the current credential; preview one retry before redriving a set. Alert on absence at a business-defined deadline, not every empty polling interval.

[Streaming protocol](../api/streaming-ingest) · [Troubleshooting](../operations/troubleshooting)
