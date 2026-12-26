# Declarative GitOps

Watch sources, channels, templates and rules are imported in one SQLite transaction. Watch sources, channels and rules match by name; templates match by key. Omitted resources are not deleted. Back up an existing instance offline first.

```yaml
apiVersion: watchpost.dev/v1
watch_sources:
  - name: reports
    path: /srv/reports
    recursive: false
    enabled: false
```

Create the directory and allow it in the configured watch roots before planning. With administrator credentials run `watchpost diff -f desired.yaml --json`. Review each create/update against the reported revision, then use `watchpost apply -f desired.yaml --apply --plan-hash "$HASH" --json`. HTTP 409 means state changed. Refresh the plan; do not retry the old hash.

For driver-designated secret fields, use `${ENV:WATCHPOST_GITOPS_SECRET_NAME}`. Only explicitly provided service-process variables with that prefix are eligible. Do not commit resolved secrets. The manifest cannot select arbitrary process variables such as the master key.

`watchpost export -o before.yaml` refuses to overwrite existing files. Keep versioned exports in a protected folder. To roll back, diff the earlier export and apply the reviewed result. A configuration export does not replace an offline backup of SQLite, CAS and keys.

Webhook `config.url` must also use a dedicated environment reference: the path or query can itself be a credential. Old stored endpoints remain readable, but historical backups are not rewritten. Re-enter and rotate legacy URLs after upgrading. Keep credentials out of rule variables, `url_override` and static headers; use the designated authentication fields.
