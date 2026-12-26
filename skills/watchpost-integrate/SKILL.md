---
name: watchpost-integrate
description: Integrate CI jobs, shell pipelines and controlled recipient delivery with one authorized Watchpost instance. Use for upload offsets, bounded retry and declarative desired state.
---
# Watchpost integration

1. Read `watchpost version --json`, `watchpost skill ops`, and this revision’s HTTP reference. Confirm the origin, target rule, maximum size and approved recipients. Do not transmit secrets or files to a different origin.
2. Put the scoped upload key in the CI secret store as `WATCHPOST_CLIENT_TOKEN`. Prefer an ingest-only operator key restricted to the one rule. Never use an administrator key in a build job. Set `WATCHPOST_URL` to an HTTPS origin or loopback during a test.
3. Preview with `watchpost push ./artifact.tar --rule "$RULE_ID" --dry-run --json`. After authorization, run the same command without dry-run. For a stream, use `tar -czf - ./logs | watchpost push --rule "$RULE_ID" --name logs.tar.gz -`. Do not pipe sensitive data to an unverified rule.
4. Large regular files use the upload session protocol. If interrupted, resume **the same file** with the provided `--resume` ID. Read the durable offset with HEAD. Never blindly resend a PATCH at an inferred offset. Treat checksum mismatch as a new upload, not permission to ignore integrity.
5. Inspect the delivery ID and `watchpost deliveries diagnose --id "$ID" --json`. Fix the cause before retrying. For an external share, use a distinct authorized operator credential. Send its URL only to the approved recipient. Supply passwords from an environment variable; do not print them in job logs.
6. Export desired state before modifying configuration. Review `watchpost diff -f desired.yaml --json`; apply only the returned plan hash to the approved origin. Store credentials in the service secret environment, never in manifests. Re-read the spec and verify the next diff has zero changes. To roll back, preview and apply the previous approved revision, then verify readiness and one isolated test transfer.
