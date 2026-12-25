# Back up and recover

Stop **all writers**, including older servers and external SQLite tools. Choose a fresh destination outside the source. A preview of backup inventories paths and sizes; preview of restore verifies every retained file against the manifest. Neither preview creates the destination.

```sh
watchpost backup  --from "$DATA"   --to "$BUNDLE" --dry-run --json
watchpost backup  --from "$DATA"   --to "$BUNDLE" --apply   --json
watchpost restore --from "$BUNDLE" --to "$NEW"    --dry-run --json
watchpost restore --from "$BUNDLE" --to "$NEW"    --apply   --json
```

The bundle includes SQLite and WAL/journal if present, retained blobs, uploads, snapshots and on-disk master/setup keys if present. Not included: configuration, environment-supplied keys, watched originals, external S3 objects, proxy certificates or logs. Retain those separately. Restrict access to bundles like production credentials. A SHA-256 manifest detects corruption but is not a signature or encryption.

No existing target is overwritten. An unfinished target must not be served. Restore to an isolated host without outbound delivery network access, run `watchpost check --data-dir "$NEW" --json` while offline, then start on a separate loopback port, inspect readiness and your known file. Re-enable egress only after deciding how to handle queued work. Roll back using the previous binary with its matching pre-upgrade data.
