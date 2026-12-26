<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/brand/watchpost-lockup-dark.svg" />
  <source media="(prefers-color-scheme: light)" srcset="assets/brand/watchpost-lockup-light.svg" />
  <img alt="Watchpost" src="assets/brand/watchpost-lockup-light.svg" height="60" />
</picture>

<h3>单文件、零外部依赖的开源自托管文件与报表自动投递网关</h3>

<p>
  告别脆弱的 Cron 脚本与邮件胶水代码。自动从监听目录、定时任务或 CI/CD 捕获文件，<br/>
  可靠地将文件本体或限时下载链接投递至邮件、飞书、钉钉、Slack、Discord、Telegram、S3 与 Webhook。
</p>

<p>
  <a href="https://github.com/T4HD3R/watchpost/releases"><img src="https://img.shields.io/github/v/release/T4HD3R/watchpost?color=186066&label=Release" alt="Release" /></a>
  <a href="https://github.com/T4HD3R/watchpost/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/T4HD3R/watchpost/ci.yml?branch=main&label=CI" alt="CI Status" /></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.27+" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-186066" alt="Apache 2.0 License" /></a>
  <a href="https://t4hd3r.github.io/watchpost/zh/"><img src="https://img.shields.io/badge/%E4%B8%AD%E6%96%87%E6%96%87%E6%A1%A3-VitePress-186066" alt="中文文档" /></a>
  <a href="https://github.com/T4HD3R/watchpost/pkgs/container/watchpost"><img src="https://img.shields.io/badge/GHCR-multi--arch-186066?logo=docker&logoColor=white" alt="GHCR Image" /></a>
</p>

<p>
  <a href="README.md">English</a> · <strong>简体中文</strong>
</p>

<p>
  <a href="https://t4hd3r.github.io/watchpost/zh/">中文文档</a> ·
  <a href="https://t4hd3r.github.io/watchpost/zh/guide/quickstart">60 秒上手</a> ·
  <a href="https://t4hd3r.github.io/watchpost/zh/channels/overview">12 种渠道</a> ·
  <a href="https://t4hd3r.github.io/watchpost/zh/api/streaming-ingest">CI/CD 推送</a> ·
  <a href="https://t4hd3r.github.io/watchpost/zh/guide/architecture">系统架构</a> ·
  <a href="https://t4hd3r.github.io/watchpost/zh/operations/security">安全模型</a>
</p>

<br/>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/public/screenshots/dashboard-zh-dark.webp" />
  <source media="(prefers-color-scheme: light)" srcset="docs/public/screenshots/dashboard-zh-light.webp" />
  <img alt="Watchpost 内置 Web 控制台" src="docs/public/screenshots/dashboard-zh-light.webp" width="960" />
</picture>

</div>

---

## 运维入口（develop）

**本机：** 安装匹配版本二进制后运行 `watchpost serve`，打开 http://127.0.0.1:8080；另开终端执行 `watchpost status --json`。

**发给 AI：**「读取同版本的 [Watchpost 运维 Skill](skills/watchpost-ops/SKILL.md)，在指定主机回环地址启动，验证就绪和一次测试投递；变更先预演，汇报中不要包含密钥。」

[生产部署](docs/zh/guide/installation.md) · [备份恢复](docs/zh/operations/recovery.md) · [MCP 客户端配置](integrations/mcp) · [工程验收与复现](engineering/GATEWAY-ACCEPTANCE.md)

受控交付与分片直传：

```sh
watchpost quick-share ./report.pdf --ttl 1h --max-downloads 1 --password-env SHARE_PASSWORD
watchpost push ./release.tar --rule "$RULE_ID" --dry-run --json
watchpost skill integrate
```

## 为什么选择 Watchpost？

几乎每个研发与运维团队都维护过一批脆弱的文件分发脚本——用 Cron 调 `mailx` 发日报、写 `inotifywait` 循环监听导出目录、或在 CI 里手写 `curl` 上传构建包——直到某一天，文件写到一半就被发出去、400 MB 归档把容器跑出 OOM、服务重启刷屏 50 条重复告警，或者 30 MB PDF 直接被邮箱退信。

**Watchpost** 用**单个轻量二进制文件**彻底替代这类胶水脚本：内置现代化 Web 控制台、嵌入式存储、不可变文件保险库与 **12 种交付渠道**，无需额外部署和维护任何数据库或消息队列。

| 常见痛点 | 传统 Cron / Shell 脚本 | 重型消息队列 / 工作流引擎 | **Watchpost** |
| :--- | :--- | :--- | :--- |
| **部署与维护** | 散落各处的脚本与 Crontab | Redis + Postgres + Worker + UI | **单二进制文件，零外部依赖** |
| **半成品与过期旧文件** | 静默发错或把昨天报表当今天发 | 需自行补齐防抖与校验逻辑 | **落盘防抖、缺文件强报错、时效门禁** |
| **大文件（> 25 MB）** | 内存飙升 OOM 或邮箱直接退信 | 手写对象存储上传与签名胶水 | **流式传输 + 自动 S3 / 内置下载链接** |
| **源文件清理后的重试** | 源目录轮转或删除导致重试失败 | 依赖额外中转存储 | **入队即锁定不可变文件副本** |
| **安全与审计** | 密钥明文写在脚本与环境变量里 | 运维加固成本高 | **目录沙箱、防内网穿透、凭据加密、完整审计记录** |

---

## 工作原理

```mermaid
flowchart LR
    subgraph Ingest["1 · 自动捕获"]
        W["目录监听<br/>落盘防抖与停机补齐"]
        S["定时采集<br/>时区 Cron 与时效校验"]
        A["CI/CD HTTP 推送<br/>单次最高直传 2 GiB"]
    end

    subgraph Core["2 · 锁定与排队"]
        V["文件保险库<br/>去重不可变副本"]
        Q["持久化队列<br/>指数重试与备用渠道"]
    end

    subgraph Stage1["3 · 存储 / 签发链接（可选）"]
        S3["S3 / R2 / MinIO / B2<br/>自动分片上传与预签名链接"]
        DL["内置下载保险库<br/>限时且支持断点续传"]
    end

    subgraph Stage2["4 · 多端投递通知"]
        EM["邮件（5 种）<br/>SMTP · Resend · SendGrid · Mailgun · HTTP Mail"]
        IM["团队群聊（5 种）<br/>Slack · 飞书 · 钉钉 · Discord · Telegram"]
        WH["Webhook<br/>JSON · 原始文件流 · Multipart + HMAC"]
    end

    W --> V
    S --> V
    A --> V
    V --> Q
    Q --> S3
    Q --> DL
    S3 -->|"自动注入 download_url"| Stage2
    DL -->|"自动注入 download_url"| Stage2
```

- **一次锁定，多端扇出**：文件进入队列瞬间即在本地保险库保留唯一去重副本。同一份报表发往 5 个渠道并经历多次重试，磁盘上始终只存一份；源目录定时清理或覆盖也绝不影响投递与重试。
- **自动编排「先存后发」**：同一条规则同时配置对象存储与邮件/群聊/Webhook 时，Watchpost 先完成上传并生成预签名链接（或你配置的 `public_base_url`），再将 `download_url` 注入阶段 2——在支持的邮件/IM 卡片中渲染下载按钮，并在 Webhook 信封中暴露链接字段。未配置 S3 时，内置可断点续传的 `/d/{token}` 下载保险库默认对 Slack、飞书、钉钉及超限邮件附件（> 25 MiB）自动启用，也支持在任意渠道动作按需开启（公网访问需配置 `WATCHPOST_WEB_ORIGIN`）。

---

## 三种文件接入方式

1. **目录监听**：实时监控指定目录，内置落盘静默防抖（拒绝发送半成品）、Glob/正则/日期变量（`{YYYY}`、`{date-1}`）与控制台实时文件匹配预览，停机重启后自动补齐增量且不重复刷屏。
2. **定时采集**：支持时区感知的 5 字段 Cron 调度，提供缺文件强报错（`required: true`）、文件新鲜度校验（`max_age_minutes`）、仅取最新文件与无损重命名。
3. **CI/CD HTTP 推送（`POST /api/v1/rules/{id}/ingest`）**：在控制台生成仅限指定规则的最小权限 `wpk_` 密钥，一条 `curl` 命令即可流式推送最高 `2 GiB` 构建产物，支持幂等重放、模拟试跑与运行时变量覆盖。

---

## 12 种统一投递渠道

| 分类 | 支持驱动 | 核心亮点 |
| :--- | :--- | :--- |
| **邮件（5 种）** | `smtp`、`resend`、`sendgrid`、`mailgun`、`http_mail` | 可视化积木 / Markdown / HTML 模板与历史版本回滚，流式附件发送，完整支持抄送/密送，超过 `25 MiB` 自动转为安全下载链接卡片。 |
| **即时通讯（5 种）** | `slack`、`feishu`（飞书）、`dingtalk`（钉钉）、`discord`、`telegram` | 统一消息工作台实时预览 5 大平台原生卡片与一键下载按钮；Discord 与 Telegram 支持流式直传附件。 |
| **对象存储（1 种）** | `s3` | 原生兼容 AWS S3、Cloudflare R2、MinIO、Backblaze B2 与 DigitalOcean Spaces；大文件自动分片上传并生成限时预签名链接。 |
| **Webhook（1 种）** | `webhook` | 支持标准事件信封、自定义 JSON、原始文件流与 Multipart 表单（最高 `2 GiB`），内置 Bearer、Basic、OAuth2 自动刷新与 HMAC-SHA256 签名。 |

详细配置字段与云厂商示例请参阅 [中文渠道文档](https://t4hd3r.github.io/watchpost/zh/channels/overview)。

---

## 60 秒快速启动

### 方式一：单文件二进制

从 [GitHub Releases](https://github.com/T4HD3R/watchpost/releases) 下载对应平台预编译包（Linux / macOS / Windows，`amd64` 与 `arm64`），或从源码构建（Go 1.27+、Node 24+、pnpm 12+）：

```bash
# 方式一 A：下载预编译二进制直接运行
mkdir -p ./watch ./data
watchpost serve --watch-root ./watch --data-dir ./data --addr 127.0.0.1:8080

# 方式一 B：从源码一键构建内嵌前端与静态二进制
node scripts/build.mjs
./bin/watchpost serve --watch-root ./watch --data-dir ./data --addr 127.0.0.1:8080
```

打开浏览器访问 `http://127.0.0.1:8080` 创建初始管理员账号，添加发送渠道并创建第一条投递规则即可生效。

### 方式二：Docker Compose（非 root 安全加固）

官方多架构镜像托管于 `ghcr.io/t4hd3r/watchpost:latest`（配置见 [deploy/docker-compose.yml](deploy/docker-compose.yml) 与 [deploy/Dockerfile](deploy/Dockerfile)）：

```bash
cd deploy
mkdir -p watch
docker compose up -d

# 生产模式下首次访问 /setup 需校验一次性初始化令牌：
docker compose exec watchpost cat /data/.setup.token
```

容器默认以非 root 用户（UID/GID `10001:10001`）与只读根文件系统运行，`/data` 挂载持久化卷，`./watch` 以只读模式挂载。

---

## 从 CI/CD 一行命令推送制品（`curl`）

在控制台 **系统设置 → API 密钥** 创建最小权限的规则级密钥（`wpk_...`，勾选 `ingest_only` 并限定目标规则），即可在 GitHub Actions、GitLab CI 或任意脚本中推送文件：

```bash
# Multipart 表单上传（附带模板变量与幂等键）
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Idempotency-Key: release-2026-12-19-v1" \
  -F "file=@./dist/daily-report.pdf" \
  -F 'variables={"env":"production","release":"v1.0.0"}'

# 磁盘流式直传 GB 级归档包（零内存膨胀）
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Content-Type: application/octet-stream" \
  -H "X-Filename: nightly-backup.tar.gz" \
  -H "Idempotency-Key: backup-2026-12-19" \
  --upload-file ./nightly-backup.tar.gz
```

更多客户端集成示例（GitHub Actions、GitLab CI、Python、Go）见 [HTTP 流式推送指南](https://t4hd3r.github.io/watchpost/zh/api/streaming-ingest)。

---

## 生产级安全边界

- **严格目录沙箱**：仅允许访问白名单目录（`WATCHPOST_WATCH_ROOTS`），自动解析符号链接并无条件禁止访问自身数据目录（`WATCHPOST_DATA_DIR`）。
- **拨号级防内网穿透（SSRF）**：所有外发 HTTP、S3、OIDC 与 SMTP 连接在建立连接瞬间校验真实目标 IP，默认拦截回环、内网与云元数据地址，并关闭自动重定向。
- **凭据加密落盘与脱敏**：渠道与 OIDC 密钥采用 AES-256-GCM 加密存储，接口响应自动掩码，仅在发送瞬间解密，绝不泄露到日志或投递记录中。
- **认证与最小权限**：生产初始化强制校验一次性令牌；支持 JWKS 验签的 OIDC 单点登录；反代后精准识别真实客户端 IP 防爆破；支持规则级只写推送密钥。

完整安全架构见 [安全模型文档](https://t4hd3r.github.io/watchpost/zh/operations/security)，安全漏洞请按 [SECURITY.md](SECURITY.md) 私密上报。

---

## 核心配置速览

生效优先级：**CLI 参数 > `WATCHPOST_*` 环境变量 > 可选 YAML 文件（`WATCHPOST_CONFIG`） > 默认值**。

| 环境变量 | 默认值 | 用途说明 |
| :--- | :--- | :--- |
| `WATCHPOST_ENVIRONMENT` | `development` | 运行模式（`development` 或 `production`）。 |
| `WATCHPOST_DATA_DIR` | `./data` | 嵌入式数据库、文件保险库、`.master.key` 与 `.setup.token` 目录。 |
| `WATCHPOST_WATCH_ROOTS` | `./watch` | 允许监听的根目录（逗号分隔，或 `*` 且自动排除数据目录）。 |
| `WATCHPOST_WEB_ORIGIN` | *(空)* | 公网 HTTPS 访问地址，用于生成下载链接与 OIDC 回调地址。 |
| `WATCHPOST_TRUSTED_PROXIES` | *(空)* | 受信反向代理 IP/CIDR，用于提取真实客户端 IP。 |
| `WATCHPOST_MAX_BLOB_DISK_BYTES` | `10 GiB` | 本地文件保险库磁盘配额上限。 |
| `WATCHPOST_MAX_INGEST_BYTES` | `2 GiB` | HTTP 流式推送单次大小上限。 |
| `WATCHPOST_SIGNED_DOWNLOAD_TTL` | `168h` | 内置签名下载链接默认有效期。 |

查看全部 **服务端配置项**与带注释的 `watchpost.yaml` 示例，请参阅 [配置项全参考](https://t4hd3r.github.io/watchpost/zh/operations/configuration)。

---

## 文档、贡献与开源协议

- **官方文档站点**：[简体中文文档](https://t4hd3r.github.io/watchpost/zh/) · [English Docs](https://t4hd3r.github.io/watchpost/)
- **更新日志**：[CHANGELOG.md](CHANGELOG.md)
- **贡献指南**：[CONTRIBUTING.md](CONTRIBUTING.md)
- **行为准则**：[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
- **安全策略**：[SECURITY.md](SECURITY.md)
- **开源协议**：基于 [Apache License 2.0](LICENSE) 开源
