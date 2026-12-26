# AI 原生运维手册

MCP 是本地 stdio 子进程，不额外开放 TCP 端口。只读档位不意味着“可以匿名读取全部信息”：健康探针可不发送凭证，业务数据仍由服务端角色与规则范围授权。先确认你将连接哪台主机。

## 首次接入

1. 在控制台 **设置 → AI 与 CLI** 选择客户端。未安装命令时，应先校验与实例匹配的二进制；GUI 不继承 PATH 时把 command 换成绝对路径。
2. 从只读档开始。如确需为某条规则创建链接，选择日常运维、指定一条规则，再确认签发。向导创建七天有效的凭证；设置页不自动创建管理员令牌。
3. 将令牌保存在客户端私有环境或本机 CLI 上下文，不要直接写进仓库 JSON。配置中只合并 Watchpost 条目，保留其他服务。

```json
{"mcpServers":{"watchpost":{"command":"watchpost","args":["mcp","--profile","readonly","--url","http://127.0.0.1:8080"]}}}
```

```sh
watchpost login --url http://127.0.0.1:8080 --token-stdin --apply
watchpost whoami --json
watchpost status --json
watchpost skill ops
```

## 分级与变更护栏

| 级别 | 代表工具 | 行为与范围 |
| --- | --- | --- |
| readonly | `status`、`list_rules`、`diagnose_delivery`、`diff_declarative_spec` | 不发布变更。doctor 和配置校验运行在 MCP 主机，不是远端探针。某些查询仍要求管理员。 |
| operator | `run_rule`、`bulk_redrive_failed`、`create_share_link`、`revoke_share_link` | 同一 stdio 会话先预演，再提交匹配参数、短期单次 revision 和 apply:true。真实投递可造成外部副作用。 |
| admin | `apply_declarative_spec`、`config_log_level`、`run_storage_gc` | 除工具档位外还需相应权限。GitOps 核对实例自己的 plan_hash；修改本机日志配置使用文件预演版本，不自动重载。 |

不要因为工具可见就提升令牌权限。403 时先核对目标、角色与规则范围；409 表示状态已变，重新预演。不要因客户端超时而重新签发，先查询记录和受影响对象。

## 内置工作流与可下载配置

用 `inspect` 巡检、`triage-failures` 定位失败、`share-safely` 安全交付、`gitops-sync` 检查配置漂移。

`watchpost://operations/runbook` · `watchpost://operations/error-codes` · `watchpost://operations/declarative-schema`

- <a href="../../operations-kit/claude-code.json" download>Claude Code</a>
- <a href="../../operations-kit/claude-desktop.json" download>Claude Desktop</a>
- <a href="../../operations-kit/cursor.json" download>Cursor</a>
- <a href="../../operations-kit/antigravity.json" download>Antigravity</a>
- <a href="../../operations-kit/generic.json" download>MCP JSON</a>
- <a href="../../operations-kit/SKILL.txt" download>watchpost-ops</a>
- <a href="../../operations-kit/INTEGRATE.txt" download>watchpost-integrate</a>

文档同次构建生成 `llms.txt`、`llms-full.txt` 与每页 Markdown。旧版 `--allow-share`、`--allow-config` 仅用于显式启用的旧客户端；新的集成优先使用上述档位。
