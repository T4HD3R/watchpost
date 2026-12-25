# Agent operations

Use the binary shipped with this source revision. Start a stdio MCP child with **no network listener**, no shell execution and no token for routine inspection. Claude Desktop, Cursor and Antigravity accept a servers map; merge only its Watchpost entry into the appropriate client profile, do not overwrite other servers. Use the binary's absolute path if the GUI does not inherit PATH.

```json
{
  "mcpServers": {
    "watchpost": {
      "command": "watchpost",
      "args": [
        "mcp",
        "--url",
        "http://127.0.0.1:8080"
      ]
    }
  }
}
```

| Interface | Default | Explicit write gate |
| --- | --- | --- |
| Live `status` | Fixed operator-selected URL; no bearer token on health probes | None |
| `doctor`, `config_validate` | MCP host environment, not the remote server | None |
| `share` | Tool absent | `--allow-share`, scoped operator token in `WATCHPOST_CLIENT_TOKEN`, then `apply:true` |
| `config_log_level` | Tool absent | `--allow-config`, a local `WATCHPOST_CONFIG`, preview revision and `apply:true`; no automatic reload |

The runbook resource is `watchpost://operations/runbook`. The `inspect` prompt asks for read-only checks first. Never retry issuance blindly. For offline maintenance use [recovery](./recovery), not general-purpose shell access via MCP.

<a href="../operations-kit/SKILL.txt" download="SKILL.md">Operations skill</a> · <a href="../operations-kit/claude-desktop.json" download>Claude Desktop</a> · <a href="../operations-kit/cursor.json" download>Cursor</a> · <a href="../operations-kit/antigravity.json" download>Antigravity</a> · [CLI](../api/cli). The site publishes `llms.txt` and `llms-full.txt` next to its homepage on each docs build.
