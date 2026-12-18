# Watchpost

[English](README.md) | 简体中文

**Watchpost** 是一个单文件、零外部依赖、可自托管的**文件与制品交付网关（File & Artifact Delivery Gateway）**，基于 Go（`CGO_ENABLED=0`）、纯 Go SQLite（`WAL`）与内嵌 React 控制台构建。

它支持通过监听目录、定时采集或 HTTP API 流式推送接入文件，在入队阶段即锁定不可变的内容寻址存储（CAS）快照，以 `O(1)` 恒定内存（单 Worker `<= 16 MiB`）流式上传，并将文件与签名下载链接可靠交付给**人**（邮件、飞书、钉钉、Slack、Discord、Telegram）与**系统**（S3 兼容对象存储、Webhook）。

---

## 系统架构

```mermaid
flowchart LR
    subgraph Ingest["三种接入方式"]
        W["监听目录<br/>(fsnotify + SQLite 水位持久化)"]
        S["定时采集<br/>(时区 Cron + 必填/时效校验)"]
        A["HTTP 流式推送<br/>(POST /api/v1/rules/{id}/ingest)"]
    end

    subgraph Core["入队快照与持久队列"]
        CAS["CAS 制品存储<br/>(<DataDir>/blobs/ + 声明式 GC)"]
        Q["SQLite WAL 队列<br/>(原子租约与指数退避重试)"]
    end

    subgraph Stage1["阶段 1 · 存储 / 签发链接"]
        S3["S3 兼容对象存储<br/>(>32 MiB 分片上传 + SigV4 预签名)"]
        DL["内置下载保险库<br/>(GET /d/{token} · HTTP Range)"]
    end

    subgraph Stage2["阶段 2 · 通知外发"]
        EM["邮件（5 种驱动）<br/>SMTP · SendGrid · Resend · Mailgun · HTTP Mail"]
        IM["即时通讯（5 种驱动）<br/>Slack · 飞书 · 钉钉 · Discord · Telegram"]
        WH["Webhook<br/>标准格式 · JSON · 原始文件 · Multipart + HMAC"]
    end

    W --> CAS
    S --> CAS
    A --> CAS
    CAS --> Q
    Q --> S3
    Q --> DL
    S3 -->|"自动注入 download_url"| Stage2
    DL -->|"自动注入 download_url"| Stage2
```

---

## 核心能力

### 1. 三种文件接入模式

- **监听目录（`file_change`）**：结合 `fsnotify`、文件落盘静默防抖（`WATCHPOST_WATCHER_SETTLE_SECONDS`）、有界后台 SHA-256 哈希池与 SQLite 持久化文件状态（`watch_file_states`、`last_reconciled_at`）。即使服务停机数小时或数天，重启后仍能补齐新增/变更文件且不产生重复事件。统一支持 Glob（`*`、`?`、`**`）、日期占位符（`{YYYY}`、`{MM}`、`{DD}`、`{date-1}`）与 `regex:` 正则前缀，并在控制台提供实时磁盘匹配预览。
- **定时采集（`schedule`）**：支持时区的 Cron 规则，显式绑定监听目录与文件匹配规则；提供 `required: true`（未匹配到文件时明确报错，避免发出空通知）与 `max_age_minutes`（拒绝过期旧文件，防止把昨天的报表当成今天的发送）。
- **Scoped API 密钥 HTTP 流式推送（`POST /api/v1/rules/{id}/ingest` 与手动触发）**：支持数据库管理的 `wpk_...` API 密钥（`POST /api/v1/api-keys` 支持 `ingest_only: true` 与可选 `allowed_rule_ids` 规则级作用域），直接将 `multipart/form-data` 或原始二进制 `application/octet-stream`（`X-Filename`）流式写入 CAS 制品存储；支持 `Idempotency-Key` 幂等键、单次模拟试跑（`dry_run`）以及运行时 `variables` / `recipients` / `url_override` 覆盖。

### 2. CAS 制品存储与声明式 GC

- 所有匹配或上传的文件均在**入队瞬间**流式写入 `<DataDir>/blobs/<sha256[:2]>/<sha256>`（`0600`），而非在重试时再去读取源目录。
- 同一份文件扇出到 5 个发送渠道并经历多次重试，磁盘仅存 **1 份物理副本**；源目录后续覆盖、轮转或删除文件不会影响进行中的发送任务。
- 垃圾回收采用基于活跃任务（`staged` / `pending` / `running`）的**声明式固定（Declarative Pinning）**，无可变引用计数漂移风险。GC 在启动后异步执行、每小时定时运行，也可通过 `POST /api/v1/storage/gc` 手动触发，严格控制 `WATCHPOST_STORAGE_RETENTION_DAYS`（默认 `30` 天）与 `WATCHPOST_MAX_BLOB_DISK_BYTES`（默认 `10 GiB`）配额。

### 3. 两阶段 `存储 -> 通知` 流水线与签名下载

- **S3 预签名下载链接**：当同一条规则同时包含 `s3` 存储动作与邮件 / IM / Webhook 通知动作时，Watchpost 自动拆分为两阶段：阶段 1 流式上传至 S3 兼容存储（超过 `32 MiB` 自动切换 16 MiB 分片上传）并生成 SigV4 预签名 GET 链接（或 `public_base_url`），完成后原子解锁阶段 2 通知并自动注入 `download_url`。
- **内置 `/d/{token}` 签名下载保险库**：未配置 S3 或邮件附件总大小超过 `WATCHPOST_MAX_ATTACHMENT_BYTES`（默认 `25 MiB`）时，自动签发 SHA-256 哈希存储的 `wpd_...` 限时下载链接（默认有效期 `168h`，支持最大下载次数限制）。下载接口通过 `http.ServeContent` 流式输出，支持 HTTP Range 断点续传（Range 分段请求不重复扣减次数），并强制下发 `Content-Disposition: attachment`、`X-Content-Type-Options: nosniff`、`Content-Security-Policy: default-src 'none'; sandbox` 安全响应头。

### 4. 12 种 `O(1)` 流式发送渠道驱动

| 分类 | 驱动列表 | 说明 |
| :--- | :--- | :--- |
| **邮件（5 种）** | `smtp`、`sendgrid`、`resend`、`mailgun`、`http_mail` | 流式 MIME / Base64 / Multipart 附件，完整支持 `To` / `CC` / `BCC` / `Reply-To`，超限自动降级为签名下载链接，内置可视化邮件内容模块 / Markdown / HTML 模板编辑器。 |
| **即时通讯（5 种）** | `slack`、`feishu`、`dingtalk`、`discord`、`telegram` | 统一消息模板工作台与 5 平台原生卡片实时预览、原生下载按钮；`discord` 与 `telegram` 支持流式上传附件（Telegram 多文件采用原子 `sendMediaGroup` 防重试重复）。 |
| **对象存储（1 种）** | `s3` | 纯 Go SigV4，兼容 AWS S3、Cloudflare R2、MinIO、Backblaze B2（支持 `force_path_style` 路径风格开关）；`<= 32 MiB` 单次 PUT、`> 32 MiB` 自动分片上传，支持 SigV4 预签名链接与 `{YYYY}/{MM}/{DD}/{file.name}` 对象键模板。 |
| **Webhook（1 种）** | `webhook` | 支持标准默认格式（自动剥离宿主机绝对路径）、自定义 JSON 模板、原始二进制流、Multipart 表单，流式上限默认 `2 GiB`，支持 HMAC-SHA256 签名与单次 `url_override`。 |

---

## 60 秒快速启动

### 方式一：单文件二进制

从 Releases 下载对应平台压缩包，或从源码构建（需 Go 1.27+、Node 24+、pnpm 12+）：

```bash
# 跨平台构建（Linux / macOS / Windows 通用；Unix 环境也可运行 `make build`）
node scripts/build.mjs
mkdir -p ./watch ./data
./bin/watchpost serve --watch-root ./watch --data-dir ./data --addr 127.0.0.1:8080
```

在浏览器打开 `http://127.0.0.1:8080`，完成初始管理员创建，随后配置监听目录、发送渠道与发送规则。

### 方式二：Docker Compose

配置文件位于 [deploy/docker-compose.yml](deploy/docker-compose.yml) 与 [deploy/Dockerfile](deploy/Dockerfile)：

```bash
cd deploy
mkdir -p watch
docker compose up -d
```

容器默认以非 root 用户（UID/GID `10001:10001`）和只读根文件系统运行，`/data` 挂载命名卷，`./watch` 以只读方式挂载到 `/watch`。

> **生产环境首次初始化提示**：只要 `WATCHPOST_ENVIRONMENT=production`（包括经本机反向代理访问的场景），Watchpost 均强制校验初始化令牌，并在未显式配置 `WATCHPOST_SETUP_TOKEN` 时自动生成一次性令牌写入 `/data/.setup.token`。可通过 `docker compose exec watchpost cat /data/.setup.token` 查看并在 `/setup` 页面填入。

---

## 常用 CLI 命令

```bash
# 启动一体化服务（HTTP API + 内嵌 Web 控制台 + 目录监听 + 定时调度 + 队列 Worker）
watchpost serve [--addr 0.0.0.0:8080] [--data-dir ./data] [--watch-root ./watch]

# 检查配置、SQLite 数据库、监听根目录与已注册驱动
watchpost check [--data-dir ./data] [--watch-root ./watch]

# 命令行创建账号（适用于自动化部署或紧急恢复）
watchpost user create --username admin --password 'change-me-now' [--email admin@example.com] [--role admin|operator|viewer] [--data-dir ./data]

# 导出由 Huma 生成的 OpenAPI 3.1 JSON 契约到标准输出
watchpost openapi

# 查看构建版本
watchpost version
```

---

## HTTP 流式推送示例（`curl`）

在控制台 **系统设置 -> API 密钥** 创建仅限推送的 `wpk_...` 密钥（或调用 `POST /api/v1/api-keys` 传入 `ingest_only: true` 与可选 `allowed_rule_ids`），随后可从 CI/CD、脚本或业务系统直接推送文件：

### Multipart 表单上传（支持变量覆盖、`url_override`、幂等键与单次模拟试跑）

```bash
curl -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Idempotency-Key: release-2026-01-15-v1" \
  -F "file=@./dist/daily-report.pdf" \
  -F 'variables={"env":"production","release":"v1.0.0"}' \
  -F "url_override=https://hooks.example.com/custom-sink" \
  -F "dry_run=false"
```

### 原始二进制流上传（`application/octet-stream`）

```bash
curl -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Content-Type: application/octet-stream" \
  -H "X-Filename: nightly-backup.tar.gz" \
  -H "Idempotency-Key: backup-2026-01-15" \
  --data-binary @./nightly-backup.tar.gz
```

---

## 环境变量配置表（`WATCHPOST_*`）

优先级：**CLI 参数 > 环境变量（`WATCHPOST_*`） > 可选 YAML 配置文件（`WATCHPOST_CONFIG`） > 默认值**。

| 环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `WATCHPOST_CONFIG` | *(空)* | 可选 YAML 配置文件路径。 |
| `WATCHPOST_ENVIRONMENT` | `development` | 运行环境：`development` 或 `production`。 |
| `WATCHPOST_DATA_DIR` | `./data` | 数据目录，存放 `watchpost.sqlite3`、CAS `blobs/`、`.master.key` 与 `.setup.token`。 |
| `WATCHPOST_WATCH_ROOTS` | `./watch` | 逗号分隔的允许监听根目录（填 `*` 表示放开除 `DataDir` 外的所有目录）。 |
| `WATCHPOST_HTTP_ADDR` | `0.0.0.0:8080` | HTTP 监听地址（`host:port`）。 |
| `WATCHPOST_WEB_ORIGIN` | *(空)* | 对外访问来源地址（如 `https://watchpost.example.com`），用于 OIDC 回调与 `/d/{token}` 链接拼接。 |
| `WATCHPOST_CORS_ORIGINS` | `http://localhost:5173` | 逗号分隔的允许跨域来源。 |
| `WATCHPOST_DOCS_ENABLED` | `true` | 是否启用 OpenAPI 在线文档路由。 |
| `WATCHPOST_LOG_LEVEL` | `info` | 日志级别：`debug`、`info`、`warn`、`error`。 |
| `WATCHPOST_LOG_FORMAT` | `auto` | 日志格式：`auto`、`json` 或 `text`。 |
| `WATCHPOST_SQLITE_BUSY_TIMEOUT_MS` | `15000` | SQLite 写锁等待超时（毫秒）。 |
| `WATCHPOST_SQLITE_READ_CONNS` | `4` | SQLite 并发读连接池最大连接数。 |
| `WATCHPOST_QUEUE_CONCURRENCY` | `4` | 队列并发执行 Worker 数量。 |
| `WATCHPOST_QUEUE_BATCH_SIZE` | `16` | 单轮队列拉取的最大任务数。 |
| `WATCHPOST_QUEUE_POLL_INTERVAL` | `2s` | 队列轮询间隔。 |
| `WATCHPOST_QUEUE_LEASE_DURATION` | `120s` | Worker 任务租约时长，超时未续约将被回收重试。 |
| `WATCHPOST_QUEUE_HEARTBEAT_INTERVAL` | `20s` | 租约续期心跳间隔（必须小于 `WATCHPOST_QUEUE_LEASE_DURATION`）。 |
| `WATCHPOST_QUEUE_MAX_ATTEMPTS` | `5` | 单个任务最大重试次数。 |
| `WATCHPOST_WATCHER_BACKEND` | `auto` | 目录监听后端：`auto`、`native` 或 `polling`。 |
| `WATCHPOST_WATCHER_SETTLE_SECONDS` | `5` | 默认文件静默防抖秒数，防止读取尚未写完的文件。 |
| `WATCHPOST_WATCHER_RECONCILE_INTERVAL` | `60s` | 定时目录对账巡检间隔。 |
| `WATCHPOST_WATCHER_RECONCILE_LOOKBACK` | `5m` | 手动扫描默认回溯时间窗口。 |
| `WATCHPOST_MAX_ATTACHMENT_BYTES` | `26214400` (25 MiB) | 邮件附件默认大小上限，超出后自动降级为签名下载链接。 |
| `WATCHPOST_MAX_WEBHOOK_BYTES` | `2147483648` (2 GiB) | Webhook 流式载荷大小上限。 |
| `WATCHPOST_MAX_INGEST_BYTES` | `2147483648` (2 GiB) | `POST /api/v1/rules/{id}/ingest` 单次接收文件大小上限。 |
| `WATCHPOST_MAX_BLOB_DISK_BYTES` | `10737418240` (10 GiB) | CAS 制品存储磁盘配额上限，超限时由 GC 自动淘汰未固定副本。 |
| `WATCHPOST_SIGNED_DOWNLOAD_TTL` | `168h` | 内置 `/d/{token}` 签名下载链接默认有效期。 |
| `WATCHPOST_STORAGE_RETENTION_DAYS` | `30` | 发送记录、文件动态、会话、过期下载令牌、操作审计与未固定 Blob 的保留天数。 |
| `WATCHPOST_MAIL_FROM_ADDRESS` | `watchpost@localhost` | 默认发件人邮箱地址。 |
| `WATCHPOST_MAIL_FROM_NAME` | `Watchpost` | 默认发件人显示名称。 |
| `WATCHPOST_DEFAULT_TIMEZONE` | `UTC` | 定时规则与日期占位符默认时区。 |
| `WATCHPOST_DRY_RUN` | `false` | 全局模拟试跑（不真实外发），在 `production` 模式下禁止开启。 |
| `WATCHPOST_WEBHOOK_ALLOW_PRIVATE` | `false` | 是否允许外发请求访问内网/回环/链路本地 IP（默认禁止，仅限受信内网按需开启）。 |
| `WATCHPOST_WEBHOOK_ALLOWED_HOSTS` | *(空)* | 可选的逗号分隔外发目标域名白名单。 |
| `WATCHPOST_OUTBOUND_ALLOW_ENV_PROXY` | `false` | 是否允许外发客户端读取 `HTTP_PROXY`/`HTTPS_PROXY`（默认关闭以防绕过 SSRF 防护）。 |
| `WATCHPOST_MASTER_KEY` | *(自动生成)* | 可选 32 字节主密钥（Base64 或 Hex），用于 AES-256-GCM 凭据加密；留空则自动持久化至 `<DataDir>/.master.key`。 |
| `WATCHPOST_API_TOKEN` | *(空)* | 可选静态管理员 Bearer 令牌（推荐改用控制台创建的规则级 `wpk_` API 密钥）。 |
| `WATCHPOST_REQUIRE_AUTH` | `false` | 强制开启登录鉴权。 |
| `WATCHPOST_SETUP_TOKEN` | *(生产自动生成)* | `/api/v1/auth/setup` 首次初始化管理员所需的引导令牌。 |
| `WATCHPOST_TRUSTED_PROXIES` | *(空)* | 逗号分隔的受信反向代理 IP/CIDR，用于准确提取登录防爆破的真实客户端 IP。 |
| `WATCHPOST_METRICS_PUBLIC` | `false` | 是否允许未认证访问 `/metrics`（默认需登录或携带有效令牌）。 |
| `WATCHPOST_SESSION_TTL` | `72h` | Web 控制台登录会话有效期。 |
| `WATCHPOST_LOGIN_MAX_FAILURES` | `5` | 连续登录失败触发临时锁定的次数阈值。 |
| `WATCHPOST_LOGIN_LOCKOUT` | `15m` | 触发登录防爆破后的临时锁定时长。 |

---

## 安全边界

- **文件系统沙箱（`PathSandbox`）**：所有监听目录、附件 Glob 与手动路径在磁盘访问前均经 `EvalSymlinks` + `Abs` 校验，并在 `blob.PutFile` 打开文件瞬间二次复核以防符号链接竞态。`WATCHPOST_DATA_DIR`（含 `.master.key`、`.setup.token` 与数据库）始终位于强制拒绝名单，即使配置 `WATCHPOST_WATCH_ROOTS="*"` 也无法读取。
- **SSRF 网络防护（`SSRFPolicy`）**：所有外发 HTTP、S3、OIDC 以及 SMTP 拨号均在 `net.Dialer.Control` 阶段校验实际解析出的 IP，默认拦截回环、内网、链路本地与云元数据地址；默认禁用环境变量代理与自动重定向。
- **凭据加密与脱敏**：发送渠道密钥与 OIDC 客户端密钥使用 AES-256-GCM 落盘加密，绝不写入冻结的发送计划快照，仅在发送瞬间解密，且严禁记录到日志或 `delivery_attempts`。
- **认证、OIDC 与作用域密钥**：初始化完成前拒绝匿名访问受保护 API（`production` 模式下无论是否经反代均强制校验 `.setup.token`）；OIDC 强制执行 JWKS 签名验签（拒绝 `alg: none`）、校验 `exp`/`iss`/`aud`/`nonce` 与回调来源，且仅在 `email_verified: true` 时关联已有本地账号；仅限推送（`ingest_only: true`）或限定规则 ID 的 `wpk_` API 密钥严格受限于 `/ingest`、`/run` 与 `/deliveries/{id}`（访问管理接口、`/api/v1/meta` 与 `/metrics` 一律返回 `403`）。

安全漏洞报告请参见 [SECURITY.md](SECURITY.md)。

---

## 社区与开源协议

- [贡献指南](CONTRIBUTING.md)
- [行为准则](CODE_OF_CONDUCT.md)
- [安全策略](SECURITY.md)
- 基于 [Apache License 2.0](LICENSE) 开源。
