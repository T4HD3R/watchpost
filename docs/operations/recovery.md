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

## Establish the recovery boundary

Record the binary and configuration revisions, last confirmed delivery and any in-flight sends. Stop incoming writes; never route live events to both the original node and its recovery copy. The manifest covers local SQLite and CAS; separately recover environment variables, service units, proxy certificates, external secret stores and object-store data.

## Rehearse in isolation

1. Select a new destination with space for the full bundle. A failed manifest, size or digest check means stop: preserve the original and test another backup.
2. Start the recovered copy on an unused loopback address. Keep the old writer offline and block egress to real email, webhook and storage destinations. Do not test recovery with a customer channel.
3. Run the checks below. Inspect a retained artifact and create a local rehearsal delivery to test CAS. Protect backup archives as credentials because they include the instance keys.
4. Reconcile the delivery timeline with the receiver before replaying anything. A timeout does not prove the receiving system discarded the request. Never blindly retry the whole queue.

```sh
WATCHPOST_DATA_DIR="$NEW" watchpost doctor --sqlite-check --json
watchpost status --url http://127.0.0.1:18080 --json
watchpost queue stats --url http://127.0.0.1:18080 --json
```

## Cut over or roll back

Switch ingress only after the recovery copy passes. Preserve the old directory; do not overwrite it. Before rolling back, stop the new writer and reconcile data received since the backup. Simply switching to the older snapshot loses those writes. Record the backup timestamp and verified-ready timestamp to measure this installation’s actual RPO and RTO.
