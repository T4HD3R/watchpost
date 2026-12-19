<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/brand/watchpost-lockup-dark.svg" />
  <source media="(prefers-color-scheme: light)" srcset="assets/brand/watchpost-lockup-light.svg" />
  <img alt="Watchpost" src="assets/brand/watchpost-lockup-light.svg" height="60" />
</picture>

<h3>单文件、零外部依赖、可自托管的文件与制品交付网关</h3>

<p>
  支持目录监听、定时采集与 HTTP 流式推送三种接入方式；入队即锁定不可变 CAS 快照，<br/>
  以 <code>O(1)</code> 恒定内存流式传输大文件，将制品与签名下载链接可靠交付给人与系统。
</p>

<p>
  <a href="https://github.com/T4HD3R/watchpost/releases"><img src="https://img.shields.io/github/v/release/T4HD3R/watchpost?color=186066&label=Release" alt="Release" /></a>
  <a href="https://github.com/T4HD3R/watchpost/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/T4HD3R/watchpost/ci.yml?branch=main&label=CI" alt="CI Status" /></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.27+" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-186066" alt="Apache 2.0 License" /></a>
  <a href="https://t4hd3r.github.io/watchpost/"><img src="https://img.shields.io/badge/Docs-GitHub_Pages-186066" alt="Documentation" /></a>
  <a href="https://github.com/T4HD3R/watchpost/pkgs/container/watchpost"><img src="https://img.shields.io/badge/GHCR-multi--arch-186066?logo=docker&logoColor=white" alt="GHCR Image" /></a>
</p>

<p>
  <a href="README.md">English</a> · <strong>简体中文</strong>
</p>

<p>
  <a href="https://t4hd3r.github.io/watchpost/">完整文档</a> ·
  <a href="https://t4hd3r.github.io/watchpost/guide/quickstart.html">60 秒上手</a> ·
  <a href="https://t4hd3r.github.io/watchpost/guide/architecture.html">系统架构</a> ·
  <a href="https://t4hd3r.github.io/watchpost/channels/overview.html">12 种渠道</a> ·
  <a href="https://t4hd3r.github.io/watchpost/api/streaming-ingest.html">HTTP 流式推送</a> ·
  <a href="https://t4hd3r.github.io/watchpost/operations/security.html">安全模型</a>
</p>

</div>

---

## 为什么选择 Watchpost？

几乎每个研发与运维团队都写过一批脆弱的“胶水脚本”——用 Cron 调 `mailx` 发日报、写 `inotifywait` 死循环监听导出目录、或在 CI 里 `curl` 传包——直到某一天，文件写到一半就被发出去、一个 400 MiB 的归档把容器跑出 OOM、服务重启刷屏 50 条重复告警，或者 30 MiB 的 PDF 直接被邮箱退信。

**Watchpost** 用**单个纯 Go 静态二进制（`CGO_ENABLED=0`）**彻底替代这类脆弱脚本，内置 React 控制台、纯 Go SQLite（`WAL`）、内容寻址存储（CAS）保险库与 12 种流式发送驱动：

| 常见痛点 | 传统 Cron / Bash 脚本 | 重型消息队列 / 工作流引擎 | **Watchpost** |
| :--- | :--- | :--- | :--- |
| **部署复杂度** | 散落各处的脚本与定时任务 | Redis + Postgres + Worker + UI | **单二进制文件，零外部依赖** |
| **半成品与过期旧文件** | 静默发错或把昨天报表当今天发 | 需要自行补齐防抖与校验逻辑 | **落盘防抖、`required: true`、`max_age_minutes` 时效门禁** |
| **大文件与邮箱超限** | 内存飙升 OOM 或 25 MiB 退信 | 手写对象存储上传与预签名胶水 | **`O(1)` 恒定流式内存（`<= 16 MiB`/Worker）+ 自动 S3 / `/d/{token}` 链接** |
| **源文件轮转后的重试** | 源目录文件被覆盖或删除导致失败 | 依赖额外中转存储 | **入队即锁定 SHA-256 CAS 快照 + 声明式固定 GC** |
| **安全边界** | 明文密钥、缺少路径与 SSRF 防护 | 运维加固成本高 | **`PathSandbox`、拨号级 `SSRFPolicy`、AES-256-GCM、规则级 `wpk_` 密钥** |

---

## 系统架构

```mermaid
flowchart LR
    subgraph Ingest["三种接入方式"]
        W["监听目录<br/>fsnotify + SQLite 水位持久化"]
        S["定时采集<br/>时区 Cron + 必填/时效校验"]
        A["HTTP 流式推送<br/>POST /api/v1/rules/{id}/ingest"]
    end

    subgraph Core["入队快照与持久队列"]
        CAS["CAS 制品保险库<br/>&lt;DataDir&gt;/blobs/ + 声明式 GC"]
        Q["SQLite WAL 队列<br/>原子租约与指数退避重试"]
    end

    subgraph Stage1["阶段 1 · 存储 / 签发链接"]
        S3["S3 兼容对象存储<br/>&gt; 32 MiB 分片上传 + SigV4 预签名"]
        DL["内置下载保险库<br/>GET /d/{token} · HTTP Range"]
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

- **一次快照，多端扇出**：所有文件在入队瞬间即流式写入 `<DataDir>/blobs/<sha256[:2]>/<sha256>`（`0600`）。同一份制品扇出到 5 个渠道并经历多次重试，磁盘上始终只保留 **1 份物理副本**，并由基于活跃任务的 SQL 声明式固定（Declarative Pinning）保护，彻底避免引用计数漂移。
- **两阶段 `存储 -> 通知` 自动编排**：当同一条规则同时包含 `s3` 存储动作与邮件 / IM / Webhook 通知动作时，Watchpost 自动先完成阶段 1 上传并生成 SigV4 预签名 GET 链接，随后原子释放阶段 2 通知并注入 `download_url`；未配 S3 时则自动签发支持 HTTP Range 断点续传的内置 `/d/{token}` 下载链接。

---

## 三种文件接入模式

1. **监听目录（`file_change`）**：结合 `fsnotify` 与轮询降级、文件落盘静默防抖（`WATCHPOST_WATCHER_SETTLE_SECONDS`）、有界后台 SHA-256 哈希池与 SQLite 持久化水位（`watch_file_states`）。停机数小时或数天重启后自动补齐变更且不重发。统一支持 Glob（`*`、`?`、`**`）、日期占位符（`{YYYY}`、`{MM}`、`{DD}`、`{date-1}`）、`regex:` 正则前缀及控制台实时磁盘匹配预览。
2. **定时采集（`schedule`）**：支持 IANA 时区的 5 字段 Cron 规则；提供 `required: true`（未匹配文件时明确失败而不发空消息）、`max_age_minutes` 时效校验、`latest_only: true` 仅取最新文件，以及无损正则重命名映射。
3. **HTTP 流式推送与手动触发（`POST /api/v1/rules/{id}/ingest`）**：使用控制台创建的规则级 `wpk_...` API 密钥（`ingest_only: true`、`allowed_rule_ids`），直接以 `multipart/form-data` 或原始二进制 `application/octet-stream`（`X-Filename`）流式推送最高 `2 GiB` 制品；支持 `Idempotency-Key` 幂等重放、`dry_run` 模拟试跑及运行时 `variables` / `recipients` / `url_override` 覆盖。

---

## 12 种流式发送渠道驱动

| 分类 | 驱动列表 | 核心能力 |
| :--- | :--- | :--- |
| **邮件（5 种）** | `smtp`、`resend`、`sendgrid`、`mailgun`、`http_mail` | `O(1)` 流式 MIME / Base64 / Multipart 附件，完整支持 `To` / `CC` / `BCC` / `Reply-To`，可视化模块 / Markdown / HTML 模板与版本回滚，超过 `25 MiB` 自动降级为签名下载链接。 |
| **即时通讯（5 种）** | `slack`、`feishu`、`dingtalk`、`discord`、`telegram` | 统一消息工作台与 5 平台原生卡片实时预览、原生下载按钮；`discord` 与 `telegram` 支持流式上传附件（Telegram 多文件采用原子 `sendMediaGroup` 避免重试重复）。 |
| **对象存储（1 种）** | `s3` | 纯 Go SigV4，兼容 AWS S3、Cloudflare R2、MinIO、Backblaze B2（支持 `force_path_style`）；`<= 32 MiB` 单次 PUT、`> 32 MiB` 自动 16 MiB 分片上传，支持 SigV4 预签名链接与 `{YYYY}/{MM}/{DD}/{file.name}` 路径模板。 |
| **Webhook（1 种）** | `webhook` | 支持标准默认格式（自动剥离宿主机路径）、自定义 JSON 模板、原始文件流、Multipart 表单，最高 `2 GiB`；支持 Bearer、Basic、自定义 Header、OAuth2 客户端凭据（401 自动刷新）及 HMAC-SHA256 验签。 |

完整配置字段与云厂商示例请参阅 [渠道配置文档](https://t4hd3r.github.io/watchpost/channels/overview.html)。

---

## 60 秒快速启动

### 方式一：单文件二进制

从 [GitHub Releases](https://github.com/T4HD3R/watchpost/releases) 下载对应平台压缩包（Linux / macOS / Windows，`amd64` 与 `arm64`），或从源码构建（Go 1.27+、Node 24+、pnpm 12+）：

```bash
# 方式一 A：下载 GitHub Releases 预编译包解压后直接运行（二进制名为 watchpost）
mkdir -p ./watch ./data
watchpost serve --watch-root ./watch --data-dir ./data --addr 127.0.0.1:8080

# 方式一 B：或从源码一键构建内嵌前端与零 CGO 二进制（Linux / macOS / Windows 通用）
node scripts/build.mjs
./bin/watchpost serve --watch-root ./watch --data-dir ./data --addr 127.0.0.1:8080
```

在浏览器打开 `http://127.0.0.1:8080` 创建初始管理员账号，随后配置监听目录、发送渠道与发送规则。

### 方式二：Docker Compose（非 root 安全加固）

官方多架构镜像发布于 `ghcr.io/t4hd3r/watchpost:latest`（配置见 [deploy/docker-compose.yml](deploy/docker-compose.yml) 与 [deploy/Dockerfile](deploy/Dockerfile)）：

```bash
cd deploy
mkdir -p watch
docker compose up -d

# 生产模式下首次访问 /setup 强制校验一次性引导令牌：
docker compose exec watchpost cat /data/.setup.token
```

容器默认以非 root 用户（UID/GID `10001:10001`）和只读根文件系统运行，`/data` 挂载持久化卷，`./watch` 以只读模式挂载至 `/watch`。

---

## 从 CI/CD 流式推送制品（`curl`）

在控制台 **系统设置 → API 密钥** 创建最小权限的规则级密钥（`wpk_...`），**同时勾选 `ingest_only` 并明确选择目标规则（`allowed_rule_ids`）**（规则列表留空表示允许推送至任意规则），即可在 GitHub Actions、GitLab CI 或脚本中直接推送文件：

```bash
# Multipart 表单上传（附带自定义模板变量与幂等键）
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Idempotency-Key: release-2026-03-15-v1" \
  -F "file=@./dist/daily-report.pdf" \
  -F 'variables={"env":"production","release":"v1.0.0"}'

# 或以原始二进制流直接上传数 GB 归档包（--upload-file 支持客户端 O(1) 磁盘流式上传）
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Content-Type: application/octet-stream" \
  -H "X-Filename: nightly-backup.tar.gz" \
  -H "Idempotency-Key: backup-2026-03-15" \
  --upload-file ./nightly-backup.tar.gz
```

GitHub Actions、GitLab CI、Python 与 Go 完整客户端示例见 [HTTP 流式推送指南](https://t4hd3r.github.io/watchpost/api/streaming-ingest.html)。

---

## 核心安全边界

- **文件系统沙箱（`PathSandbox`）**：所有监听目录、附件 Glob 与手动路径均经 `EvalSymlinks` + `Abs` 规范化校验，并在 `blob.PutFile` 打开文件前二次复核；`WATCHPOST_DATA_DIR` 始终处于硬拒绝名单，即使设置 `WATCHPOST_WATCH_ROOTS="*"` 也绝不可访问。
- **拨号级 SSRF 防护（`SSRFPolicy`）**：所有外发 HTTP、S3、OIDC 与 SMTP 连接都在 `net.Dialer.Control` 阶段校验实际解析 IP，默认拦截回环、RFC1918/ULA 内网、链路本地、CGNAT 与云元数据网段；默认关闭环境变量代理与自动重定向。
- **AES-256-GCM 凭据加密与脱敏**：发送渠道与 OIDC 密钥均以 AES-256-GCM 落盘加密，绝不写入冻结的发送计划快照，仅在发送瞬间内存解密，严禁输出至日志或 `delivery_attempts`。
- **认证、OIDC 与作用域密钥**：生产模式 `/setup` 强制校验 `.setup.token`；OIDC 强制执行 JWKS 签名验签（`RS256` / `ES256`）且仅在 `email_verified: true` 时关联已有本地账号；登录防爆破通过 `WATCHPOST_TRUSTED_PROXIES` 精准识别真实客户端 IP；规则级 `wpk_` 密钥严格隔离于管理接口与 `/metrics`。

详细安全架构与生产加固清单见 [安全模型文档](https://t4hd3r.github.io/watchpost/operations/security.html)，漏洞私密上报方式见 [SECURITY.md](SECURITY.md)。

---

## 核心配置速览

生效优先级：**CLI 参数 > `WATCHPOST_*` 环境变量 > 可选 YAML 文件（`WATCHPOST_CONFIG`） > 默认值**。

| 环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `WATCHPOST_ENVIRONMENT` | `development` | 运行模式（`development` 或 `production`）。 |
| `WATCHPOST_DATA_DIR` | `./data` | 数据目录，存放 SQLite、CAS `blobs/`、`.master.key` 与 `.setup.token`。 |
| `WATCHPOST_WATCH_ROOTS` | `./watch` | 允许监听的根目录（逗号分隔，或 `*` 且自动排除 `DataDir`）。 |
| `WATCHPOST_WEB_ORIGIN` | *(空)* | 公网 HTTPS 访问地址，用于拼接 `/d/{token}` 链接与 OIDC 回调校验。 |
| `WATCHPOST_TRUSTED_PROXIES` | *(空)* | 受信反向代理 IP/CIDR，用于准确提取登录防爆破的真实客户端 IP。 |
| `WATCHPOST_MAX_BLOB_DISK_BYTES` | `10 GiB` | CAS 制品保险库磁盘配额上限（由声明式 GC 自动维护）。 |
| `WATCHPOST_MAX_INGEST_BYTES` | `2 GiB` | `POST /api/v1/rules/{id}/ingest` 单次流式接收大小上限。 |
| `WATCHPOST_SIGNED_DOWNLOAD_TTL` | `168h` | 内置 `/d/{token}` 签名下载链接默认有效期。 |

查看全部 **44 项环境变量配置**与完整注释版 `watchpost.yaml`，请参阅 [配置参考文档](https://t4hd3r.github.io/watchpost/operations/configuration.html)。

---

## 社区、贡献与开源协议

- **官方文档站点**：[https://t4hd3r.github.io/watchpost/](https://t4hd3r.github.io/watchpost/)
- **更新日志**：[CHANGELOG.md](CHANGELOG.md)
- **贡献指南**：[CONTRIBUTING.md](CONTRIBUTING.md)
- **行为准则**：[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
- **安全策略**：[SECURITY.md](SECURITY.md)
- **开源协议**：基于 [Apache License 2.0](LICENSE) 开源
