---
description: "Watchpost 完整配置参考：所有环境变量与 YAML 配置键说明、优先级、启动校验规则及带注释的生产级 watchpost.yaml 模板。"
---

# 配置项全参考 {#configuration-reference}

Watchpost 无需任何外部依赖，默认即可单机开箱运行。所有配置项均支持通过环境变量或可选 YAML 配置文件设置（`internal/config/config.go`）。

## 配置生效优先级 {#configuration-precedence}

上层优先级高于下层：

```text
命令行参数 (--addr, --data-dir, --watch-root)
  > 环境变量 (WATCHPOST_*)
    > 可选 YAML 配置文件 (WATCHPOST_CONFIG)
      > 内置默认值
```

## 启动前快速失败校验 {#startup-validation-rules}

Watchpost 启动时会对关键配置执行严格校验（`Config.Validate()`），发现非法配置立刻中止启动：

- `data_dir` 不可为空，`watch_roots` 至少需包含一个目录（或 `*`）。
- `queue_concurrency`、`queue_batch_size` 与 `queue_max_attempts` 必须 `>= 1`。
- `queue_heartbeat_interval` **必须严格小于** `queue_lease_duration`。
- `max_attachment_bytes`、`max_webhook_bytes`、`max_blob_disk_bytes` 与 `max_ingest_bytes` 必须 `> 0`。
- `default_timezone` 必须是合法的 IANA 时区名（二进制内已嵌入完整 `time/tzdata`）。
- 当 `WATCHPOST_ENVIRONMENT=production` 时，**禁止**开启 `WATCHPOST_DRY_RUN=true`。

---

## 完整环境变量对照表 {#complete-environment-variable-table}

### 核心运行时与 HTTP {#core-runtime-http}

| 环境变量 | YAML 键名 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `WATCHPOST_CONFIG` | *(无)* | *(空)* | 可选 YAML 配置文件路径。 |
| `WATCHPOST_ENVIRONMENT` | `environment` | `development` | 运行模式：`development` 或 `production`。 |
| `WATCHPOST_DATA_DIR` | `data_dir` | `./data` | 数据目录，存放 `watchpost.sqlite3`、CAS `blobs/`、`.master.key` 与 `.setup.token`。 |
| `WATCHPOST_WATCH_ROOTS` | `watch_roots` | `./watch` | 逗号分隔的允许监听根目录（填 `*` 则允许除 `DataDir` 外的所有目录）。 |
| `WATCHPOST_TRANSFER_CONCURRENCY` | `transfer_concurrency` | `32` | 并发原始传输上限（1–65536）；饱和退避，返回 429 与 Retry-After。 |
| `WATCHPOST_HTTP_ADDR` | `http_addr` | `127.0.0.1:8080` | HTTP 监听地址（`host:port`）。 |
| `WATCHPOST_WEB_ORIGIN` | `web_origin` | *(空)* | 对外公网源地址（如 `https://watchpost.example.com`），用于 `/d/{token}` 链接、详情链接与 OIDC 回调校验。 |
| `WATCHPOST_CORS_ORIGINS` | `cors_origins` | `http://localhost:5173` | 逗号分隔的允许 CORS 来源（或 `*`）。 |
| `WATCHPOST_DOCS_ENABLED` | `docs_enabled` | `true` | 是否暴露内置交互式 `/docs` 与 `/openapi.json`。 |
| `WATCHPOST_LOG_LEVEL` | `log_level` | `info` | 结构化日志级别：`debug`、`info`、`warn` 或 `error`。 |
| `WATCHPOST_LOG_FORMAT` | `log_format` | `auto` | 日志格式：`auto`、`json` 或 `text`（`json` 输出 `slog.JSONHandler`，`auto`/`text` 输出键值文本）。 |
| `WATCHPOST_DEFAULT_TIMEZONE` | `default_timezone` | `UTC` | 定时规则、日期占位符及邮件/IM 时间戳的默认 IANA 时区。 |
| `WATCHPOST_DRY_RUN` | `dry_run` | `false` | 全局模拟演练开关（`production` 模式下禁止开启）。 |

### SQLite 与队列 Worker {#sqlite-queue-workers}

| 环境变量 | YAML 键名 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `WATCHPOST_SQLITE_BUSY_TIMEOUT_MS` | `sqlite_busy_timeout_ms` | `15000` | SQLite `busy_timeout` 等待毫秒数。 |
| `WATCHPOST_SQLITE_READ_CONNS` | `sqlite_read_conns` | `4` | 并发只读 SQLite 连接池最大连接数。 |
| `WATCHPOST_QUEUE_CONCURRENCY` | `queue_concurrency` | `4` | 并发投递 Worker 协程数。 |
| `WATCHPOST_QUEUE_BATCH_SIZE` | `queue_batch_size` | `16` | 单轮轮询最多认领的到期任务数。 |
| `WATCHPOST_QUEUE_POLL_INTERVAL` | `queue_poll_interval` | `2s` | 队列轮询间隔（新入队及阶段 1 完成时会立即唤醒）。 |
| `WATCHPOST_QUEUE_LEASE_DURATION` | `queue_lease_duration` | `120s` | Worker 租约超时时长，超期后任务被自动回收重试。 |
| `WATCHPOST_QUEUE_HEARTBEAT_INTERVAL` | `queue_heartbeat_interval` | `20s` | 租约续期心跳间隔（必须 `< WATCHPOST_QUEUE_LEASE_DURATION`）。 |
| `WATCHPOST_QUEUE_MAX_ATTEMPTS` | `queue_max_attempts` | `5` | 每条投递任务的默认最大尝试次数。 |

### 目录监听器 {#directory-watcher}

| 环境变量 | YAML 键名 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `WATCHPOST_WATCHER_BACKEND` | `watcher_backend` | `auto` | 监听后端：`auto`（`fsnotify` + 自动降级）、`native` 或 `polling`。 |
| `WATCHPOST_WATCHER_SETTLE_SECONDS` | `watcher_settle_seconds` | `5` | 默认文件落盘静默防抖秒数。 |
| `WATCHPOST_WATCHER_RECONCILE_INTERVAL` | `watcher_reconcile_interval` | `60s` | 持久化水位周期性对账扫描间隔。 |
| `WATCHPOST_WATCHER_RECONCILE_LOOKBACK` | `watcher_reconcile_lookback` | `5m` | 手动按需扫描（`POST /watch-sources/{id}/scan`）的默认回溯窗口。 |

### 载荷上限、CAS 存储与邮件默认值 {#payload-limits-cas-storage-mail-defaults}

| 环境变量 | YAML 键名 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `WATCHPOST_MAX_ATTACHMENT_BYTES` | `max_attachment_bytes` | `26214400`（`25 MiB`） | 当邮件渠道未单独配置 `max_attachment_bytes` 时，队列规划器据此决定是否自动签发 `/d/{token}` 下载链接。注意：邮件驱动本身未设上限时默认仍为 `25 MiB`，若调高此值请同时在对应邮件渠道中显式配置 `max_attachment_bytes`。 |
| `WATCHPOST_MAX_WEBHOOK_BYTES` | `max_webhook_bytes` | `2147483648`（`2 GiB`） | `webhook` 渠道单次流式发送载荷上限。 |
| `WATCHPOST_MAX_INGEST_BYTES` | `max_ingest_bytes` | `2147483648`（`2 GiB`） | `POST /api/v1/rules/{id}/ingest` 单次流式接收上限。 |
| `WATCHPOST_MAX_BLOB_DISK_BYTES` | `max_blob_disk_bytes` | `10737418240`（`10 GiB`） | CAS 制品保险库磁盘配额上限，由 GC 自动维护。 |
| `WATCHPOST_SIGNED_DOWNLOAD_TTL` | `signed_download_ttl` | `168h`（`7 天`） | 内置 `/d/{token}` 下载链接默认有效期。 |
| `WATCHPOST_STORAGE_RETENTION_DAYS` | `storage_retention_days` | `30` | 投递记录、文件动态、过期会话/下载、审计日志及未固定 Blob 的保留天数。 |
| `WATCHPOST_MAIL_FROM_ADDRESS` | `mail_from_address` | `watchpost@localhost` | 全局兜底发件人邮箱地址。 |
| `WATCHPOST_MAIL_FROM_NAME` | `mail_from_name` | `Watchpost` | 全局兜底发件人显示名称。 |

### 安全边界、SSRF、认证与可观测性 {#security-ssrf-auth-observability}

| 环境变量 | YAML 键名 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `WATCHPOST_WEBHOOK_ALLOW_PRIVATE` | `webhook_allow_private` | `false` | 是否允许外发 HTTP/S3/OIDC/SMTP 拨号至私网、回环及链路本地 IP。非隔离网络务必保持 `false`。 |
| `WATCHPOST_WEBHOOK_ALLOWED_HOSTS` | `webhook_allowed_hosts` | *(空)* | 逗号分隔的放行域名白名单（支持精确主机名与 `*.domain.internal` 通配符），豁免非公网 IP 拦截。 |
| `WATCHPOST_OUTBOUND_ALLOW_ENV_PROXY` | `outbound_allow_env_proxy` | `false` | 是否允许外发客户端读取 `HTTP_PROXY` / `HTTPS_PROXY`（默认关闭以防绕过 SSRF 防护）。 |
| `WATCHPOST_MASTER_KEY` | `master_key` | *(自动生成)* | 可选 32 字节 AES-256-GCM 主密钥（支持标准 Base64、RawURL Base64 或 64 位 Hex）；省略时自动生成并持久化至 `<DataDir>/.master.key`。 |
| `WATCHPOST_API_TOKEN` | `api_token` | *(空)* | 可选静态管理员 Bearer 令牌（自动化场景推荐优先使用规则级 `wpk_` 密钥）。 |
| `WATCHPOST_REQUIRE_AUTH` | `require_auth` | `false` | 强制开启登录鉴权硬开关，即使控制台内关闭 `settings.auth.require_login` 也不受影响。 |
| `WATCHPOST_SETUP_TOKEN` | `setup_token` | *(生产自动生成)* | 显式指定 `POST /api/v1/auth/setup` 所需的初始化引导令牌。 |
| `WATCHPOST_TRUSTED_PROXIES` | `trusted_proxies` | *(空)* | 逗号分隔的受信反向代理 IP/CIDR，用于安全解析 `X-Forwarded-For` / `X-Real-IP`。 |
| `WATCHPOST_METRICS_PUBLIC` | `metrics_public` | `false` | 是否免鉴权公开 `/metrics`（`false` 时需非受限 Bearer 令牌）。 |
| `WATCHPOST_SESSION_TTL` | `session_ttl` | `72h` | `wps_...` 用户会话有效期。 |
| `WATCHPOST_LOGIN_MAX_FAILURES` | `login_max_failures` | `5` | 单个 `(username, client_ip)` 连续登录失败触发临时锁定的次数阈值。 |
| `WATCHPOST_LOGIN_LOCKOUT` | `login_lockout` | `15m` | 触发登录防爆破后的临时锁定时长。 |

---

## 带注释的 `watchpost.yaml` 生产示例 {#annotated-watchpost-yaml-example}

通过 `WATCHPOST_CONFIG=/etc/watchpost/watchpost.yaml` 加载：

```yaml
# 运行时与 HTTP
environment: production
data_dir: /var/lib/watchpost/data
watch_roots:
  - /srv/reports
  - /srv/exports
http_addr: 127.0.0.1:8080
web_origin: https://watchpost.example.com
cors_origins:
  - https://watchpost.example.com
docs_enabled: true
log_level: info
log_format: json
default_timezone: Asia/Shanghai

# SQLite 与投递队列
sqlite_busy_timeout_ms: 15000
sqlite_read_conns: 4
queue_concurrency: 4
queue_batch_size: 16
queue_poll_interval: 2s
queue_lease_duration: 120s
queue_heartbeat_interval: 20s
queue_max_attempts: 5

# 目录监听器
watcher_backend: auto
watcher_settle_seconds: 5
watcher_reconcile_interval: 60s
watcher_reconcile_lookback: 5m

# 上限、保留期与邮件兜底
max_attachment_bytes: 26214400       # 25 MiB
max_webhook_bytes: 2147483648        # 2 GiB
max_ingest_bytes: 2147483648         # 2 GiB
max_blob_disk_bytes: 10737418240     # 10 GiB
signed_download_ttl: 168h            # 7 天
storage_retention_days: 30
mail_from_address: reports@example.com
mail_from_name: Watchpost Reports

# 安全边界与认证
webhook_allow_private: false
webhook_allowed_hosts:
  - smtp.internal.example
  - minio.internal.example
outbound_allow_env_proxy: false
trusted_proxies:
  - 127.0.0.1/32
  - "::1/128"
metrics_public: false
require_auth: true
session_ttl: 72h
login_max_failures: 5
login_lockout: 15m
```
