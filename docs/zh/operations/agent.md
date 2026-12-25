# Agent 运维

使用与本文档相同版本的二进制。默认通过 stdio 启动子进程，不开放新网络端口，不执行任意 shell，巡检无需令牌。Claude Desktop、Cursor、Antigravity 配置中只合并 Watchpost 条目，不覆盖其他服务。GUI 如不继承 PATH，请使用绝对可执行路径。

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

| 接口 | 默认行为 | 写入条件 |
| --- | --- | --- |
| `status` | 探测预设目标，探针不发送令牌 | 只读 |
| `doctor`、`config_validate` | 读取 MCP 所在主机配置，而非远端服务器 | 只读 |
| `share` | 默认不暴露 | `--allow-share`、通过 `WATCHPOST_CLIENT_TOKEN` 注入规则受限的 operator 凭证、显式 `apply:true` |
| `config_log_level` | 默认不暴露 | `--allow-config`、预选 `WATCHPOST_CONFIG`、预演版本以及 `apply:true`；不会自动热重载 |

资源 `watchpost://operations/runbook` 和提示词 `inspect` 提供巡检流程。签发不建议盲目重试。离线维护请用[恢复手册](./recovery)，不要赋予 MCP 任意 shell 权限。

<a href="../../operations-kit/SKILL.txt" download="SKILL.md">运维 Skill</a> · <a href="../../operations-kit/claude-desktop.json" download>Claude Desktop</a> · <a href="../../operations-kit/cursor.json" download>Cursor</a> · <a href="../../operations-kit/antigravity.json" download>Antigravity</a> · [CLI](../api/cli)。每次构建自动在站点根目录发布 `llms.txt` 和 `llms-full.txt`。
