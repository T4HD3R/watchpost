---
description: "Watchpost 命令行工具参考：serve 启动、check 配置自检、user create 无头创建账号、openapi 导出契约与 version 查看版本。"
---

# CLI 命令参考 {#cli-reference}

Watchpost 编译为单个自包含可执行文件（`cmd/watchpost/main.go`）。不带参数直接运行 `watchpost` 等同于 `watchpost serve`。

## 子命令一览 {#command-overview}

```text
watchpost serve [flags]            启动一体化服务（HTTP API + Web 控制台 + 监听器 + 调度器 + Worker）
watchpost check [flags]            校验配置文件、SQLite 数据库、监听目录沙箱与驱动注册
watchpost user create [flags]      无头创建本地用户账号（适合自动化初始化或紧急恢复管理员）
watchpost openapi                  向 stdout 输出 Huma 生成的 OpenAPI 3.1 JSON 契约
watchpost version                  打印构建版本（支持 --version、-v）
watchpost help                     打印帮助信息（支持 --help、-h）
```

---

## `watchpost serve` {#watchpost-serve}

在单一进程内启动完整 Watchpost 运行时：HTTP API 与内嵌 React 控制台、目录监听器、Cron 调度器、投递 Worker 池以及每小时存储 GC 维护循环。

### 参数 {#flags}

| 参数 | 覆盖的环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `--addr` | `WATCHPOST_HTTP_ADDR` | `127.0.0.1:8080` | HTTP 监听地址（`host:port`）。 |
| `--data-dir` | `WATCHPOST_DATA_DIR` | `./data` | 数据目录，存放 `watchpost.sqlite3`、CAS `blobs/`、`.master.key` 与 `.setup.token`。 |
| `--watch-root` | `WATCHPOST_WATCH_ROOTS` | `./watch` | 逗号分隔的允许监听根目录（填 `*` 则允许除 `DataDir` 外的所有目录）。 |

### 示例 {#example}

```bash
watchpost serve \
  --addr 127.0.0.1:8080 \
  --data-dir /var/lib/watchpost/data \
  --watch-root /srv/reports,/srv/exports
```

收到 `SIGINT` 或 `SIGTERM` 时，Watchpost 启动最长 20 秒的优雅退出流程：停止接收新 HTTP 连接、排空在途 Worker（或立即释放未完成任务租约回 `pending`），并安全关闭 SQLite。

---

## `watchpost check` {#watchpost-check}

校验配置加载链（`WATCHPOST_CONFIG` + `WATCHPOST_*` + 命令行参数）、初始化 `PathSandbox`、打开并检测 SQLite，以及输出已注册的渠道驱动列表。非常适合 CI 冒烟检查与 systemd `ExecStartPre`。

### 参数 {#flags-1}

与 `watchpost serve` 共享 `--addr`、`--data-dir` 与 `--watch-root` 参数。

### 示例输出 {#example-output}

```bash
$ watchpost check --data-dir ./data --watch-root ./watch
OK  database: data/watchpost.sqlite3
OK  watch_roots: [/path/to/watch] (unrestricted=false)
OK  drivers: [dingtalk discord feishu http_mail mailgun resend s3 sendgrid slack smtp telegram webhook]
```

校验全部通过退出码为 `0`；配置、沙箱或数据库异常时返回 `1`。

---

## `watchpost user create` {#watchpost-user-create}

直接向 SQLite 创建本地用户账号，适用于全自动部署初始化或忘记管理员密码时的紧急恢复，无需打开网页 `/setup`。

### 参数 {#flags-2}

| 参数 | 必填 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `--username` | **是** | `""` | 唯一用户名。 |
| `--password` | **是** | `""` | 登录密码（至少 8 位，使用 bcrypt 哈希存储）。 |
| `--email` | 否 | `""` | 可选邮箱地址（供 OIDC `email_verified: true` 账号关联使用）。 |
| `--role` | 否 | `admin` | 角色：`admin`、`operator` 或 `viewer`。 |
| `--data-dir` | 否 | `WATCHPOST_DATA_DIR`（`./data`） | 包含 `watchpost.sqlite3` 的数据目录。 |

### 示例 {#example-1}

```bash
watchpost user create \
  --username ops-admin \
  --email ops@example.com \
  --password 'replace-with-strong-passphrase' \
  --role admin \
  --data-dir /var/lib/watchpost/data
```

---

## `watchpost openapi` {#watchpost-openapi}

无需运行数据库或配置目录，直接将实时 Huma v2 OpenAPI 3.1.0 JSON 契约打印到 `stdout`：

```bash
# 保存本地契约副本
watchpost openapi > openapi.json
```

---

## `watchpost version` {#watchpost-version}

打印编译时通过 `-ldflags="-X github.com/T4HD3R/watchpost/internal/app.Version=..."` 注入的版本号（同样支持 `--version` 与 `-v`）：

```bash
$ watchpost version
watchpost 1.0.0
```

## 面向自动化的命令

```sh
watchpost version --json
watchpost config validate --json
watchpost doctor --json
watchpost status --url http://127.0.0.1:8080 --json
watchpost serve --dry-run --json
watchpost check --dry-run --json
watchpost backup --from "$DATA" --to "$BUNDLE" --dry-run --json
watchpost restore --from "$BUNDLE" --to "$NEW" --dry-run --json
watchpost share --delivery "$ID" --index 0 --ttl-seconds 900 --dry-run --json
watchpost mcp --url http://127.0.0.1:8080
```

新增运维命令使用退出码 0 成功、1 执行失败、2 用法或配置不正确、3 在线探测失败。backup、restore、share 默认仅预演，明确传入 `--apply` 才执行。通过标准输入配合 `user create --password-stdin` 提供密码。

[安全运维](../operations/agent) · [离线恢复](../operations/recovery)
