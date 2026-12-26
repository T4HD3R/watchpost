# AI-native operations

MCP is a local stdio subprocess, not a new TCP listener. A read-only tool is not anonymous access: health probes do not send a credential; protected business data is still constrained by the server role and rule scope. Verify the target host before connecting.

## First connection

1. Select the client at **Settings → AI & CLI**. Install and verify a matching binary; use its absolute path when the GUI does not inherit your shell’s PATH.
2. Start with the read-only profile. To issue a link for one rule, select Operator, identify the rule, and explicitly confirm issuance. The wizard creates a seven-day credential, never an implicit administrator key.
3. Keep the credential in the client’s private environment or the local CLI context. Merge the Watchpost entry into existing configuration; never commit a token or replace unrelated entries.

```json
{"mcpServers":{"watchpost":{"command":"watchpost","args":["mcp","--profile","readonly","--url","http://127.0.0.1:8080"]}}}
```

```sh
watchpost login --url http://127.0.0.1:8080 --token-stdin --apply
watchpost whoami --json
watchpost status --json
watchpost skill ops
```

## Profiles and change guards

| Profile | Representative tools | Behavior and scope |
| --- | --- | --- |
| readonly | `status`, `list_rules`, `diagnose_delivery`, `diff_declarative_spec` | Never exposes mutation tools. Doctor and config validation run on the MCP host, not the remote server. Some queries require administrator credentials. |
| operator | `run_rule`, `bulk_redrive_failed`, `create_share_link`, `revoke_share_link` | Preview, then send matching arguments, a short-lived one-use revision and apply:true in the same stdio session. An actual delivery can contact an external receiver. |
| admin | `apply_declarative_spec`, `config_log_level`, `run_storage_gc` | The profile is necessary, not sufficient. GitOps also checks the target’s plan hash; local log-level edits use the file revision and do not reload a service. |

Do not widen a token just because a tool is listed. On 403, inspect the origin, role and scope. On 409, make a new plan. If a client times out after issuing a link, inspect the recorded operation before trying again.

## Workflows and client files

Use `inspect` for health, `triage-failures` for incidents, `share-safely` for handoff and `gitops-sync` for drift.

`watchpost://operations/runbook` · `watchpost://operations/error-codes` · `watchpost://operations/declarative-schema`

- <a href="../operations-kit/claude-code.json" download>Claude Code</a>
- <a href="../operations-kit/claude-desktop.json" download>Claude Desktop</a>
- <a href="../operations-kit/cursor.json" download>Cursor</a>
- <a href="../operations-kit/antigravity.json" download>Antigravity</a>
- <a href="../operations-kit/generic.json" download>MCP JSON</a>
- <a href="../operations-kit/SKILL.txt" download>watchpost-ops</a>
- <a href="../operations-kit/INTEGRATE.txt" download>watchpost-integrate</a>

The same build generates `llms.txt`, `llms-full.txt` and individual Markdown pages. Legacy clients can still explicitly opt into `--allow-share` or `--allow-config`; new installations should use the profiles above.
