---
description: "Watchpost 完整 REST API 端点清单（OpenAPI 3.1 共 56 路径 / 73 操作）与原始流式上传、下载及健康探针路由。"
---

# API 接口参考 {#api-endpoint-reference}

Watchpost 的 JSON REST API 使用 **Huma v2** 在代码中直接声明并生成 **OpenAPI 3.1.0** 契约（共 **56 个路径 / 73 个操作**），同时搭配专用的原始二进制流式上传、下载、健康探针与 Prometheus 指标路由。

::: tip 交互式文档与机器可读契约
- **下载 OpenAPI 3.1 JSON**：<a href="../../openapi.json" target="_blank" rel="noreferrer">`openapi.json`</a>（直接同步自 `go run ./cmd/watchpost openapi`）
- **运行实例内置交互界面**：在 `WATCHPOST_DOCS_ENABLED=true`（默认）时，每个实例均在 `GET /docs` 提供交互式调试界面，在 `GET /openapi.json` 输出实时契约。
:::

## 原始流式传输、下载与基础设施路由 {#raw-streaming-download-infrastructure-routes}

以下路由直接挂载在 Chi 路由器上（`internal/api/server.go`、`internal/api/routes_gateway.go`），绕过 JSON 封装层以确保大文件以 `O(1)` 内存流式传输：

| 方法 | 路径 | 鉴权 / 角色 | 用途 |
| :--- | :--- | :--- | :--- |
| `GET` | `/healthz` | 公开 | 存活探针（`{"status":"ok","version":"..."}`）。 |
| `GET` | `/readyz` | 公开 | 就绪探针；检测 SQLite 连通性（`200 ready` 或 `503 unavailable`）。 |
| `GET` | `/metrics` | 需登录认证（受限 `wpk_` 返回 `403`），或开启 `WATCHPOST_METRICS_PUBLIC=true` 后公开 | Prometheus 指标抓取端点。 |
| `GET` / `HEAD` | `/d/{token}` | 公开（随机不透明 `wpd_...` 令牌） | 内置签名下载保险库；支持 HTTP Range 断点续传、Range 安全计数与沙箱安全头。 |
| `POST` | `/api/v1/rules/{id}/ingest` | `operator`（或规则级 `wpk_` 密钥） | `multipart/form-data` 或 `application/octet-stream` 流式接入 CAS 保险库。 |
| `GET` | `/api/v1/deliveries/{id}/attachments/{index}/download` | `viewer` Bearer 令牌或 `?ticket=`（60 秒 HMAC 票据） | 以安全加固头流式下载保留的 CAS 附件。 |
| `GET` | `/docs` | 公开（`WATCHPOST_DOCS_ENABLED=true`） | 内置交互式 OpenAPI 文档界面。 |
| `GET` | `/openapi.json` | 公开（`WATCHPOST_DOCS_ENABLED=true`） | 实时生成的 OpenAPI 3.1 JSON 契约。 |

---

## OpenAPI 3.1 端点列表（56 路径 · 72 操作） {#openapi-3-1-endpoints-56-paths-·-72-operations}

### 认证与 API 密钥（12 个操作） {#auth-api-keys-12-operations}

| 方法 | 路径 | 最低角色 | Operation ID | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/auth/status` | 公开 | `auth-status` | 获取认证、初始化及引导令牌状态。 |
| `POST` | `/api/v1/auth/setup` | 公开（0 用户时） | `auth-setup` | 创建初始管理员账号（生产模式需传 `setup_token`）。 |
| `POST` | `/api/v1/auth/login` | 公开 | `auth-login` | 本地用户名密码登录（返回 `wps_...` 会话令牌）。 |
| `POST` | `/api/v1/auth/logout` | `operator` | `auth-logout` | 吊销当前 Bearer 会话。 |
| `GET` | `/api/v1/auth/me` | `viewer` | `auth-me` | 返回当前登录主体信息。 |
| `PUT` | `/api/v1/auth/me` | `viewer` | `auth-update-me` | 更新个人显示名、邮箱与头像。 |
| `GET` | `/api/v1/auth/oidc/providers` | 公开 | `auth-oidc-providers-public` | 列出已启用的 OIDC 登录提供商（`id`、`slug`、`name`）。 |
| `GET` | `/api/v1/auth/oidc/{slug}/start` | 公开 | `auth-oidc-start` | 发起 OIDC/OAuth2 PKCE S256 登录跳转。 |
| `POST` | `/api/v1/auth/oidc/{slug}/callback` | 公开 | `auth-oidc-callback` | 完成 OIDC 回调、JWKS 验签并签发会话。 |
| `GET` | `/api/v1/api-keys` | `admin` | `api-keys-list` | 列出数据库托管的 API 密钥。 |
| `POST` | `/api/v1/api-keys` | `admin` | `api-keys-create` | 创建规则级 `wpk_` API 密钥（明文仅返回一次）。 |
| `DELETE` | `/api/v1/api-keys/{id}` | `admin` | `api-keys-delete` | 吊销指定 API 密钥。 |

### 监听目录（7 个操作） {#watch-sources-7-operations}

| 方法 | 路径 | 最低角色 | Operation ID | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/watch-sources` | `viewer` | `watch-sources-list` | 列出所有监听目录配置。 |
| `POST` | `/api/v1/watch-sources` | `operator` | `watch-sources-create` | 新建监听目录（经 `PathSandbox` 校验）。 |
| `PUT` | `/api/v1/watch-sources/{id}` | `operator` | `watch-sources-update` | 更新监听目录并热重载监听器。 |
| `DELETE` | `/api/v1/watch-sources/{id}` | `operator` | `watch-sources-delete` | 删除监听目录。 |
| `POST` | `/api/v1/watch-sources/{id}/duplicate` | `operator` | `watch-sources-duplicate` | 复制监听目录（默认停用）。 |
| `POST` | `/api/v1/watch-sources/{id}/scan` | `operator` | `watch-sources-scan` | 立即执行一次回溯对账扫描。 |
| `POST` | `/api/v1/watch-sources/preview-match` | `viewer` | `watch-sources-preview-match` | 在磁盘上实时预览匹配文件、新鲜度与重命名结果。 |

### 发送渠道（6 个操作） {#channels-6-operations}

| 方法 | 路径 | 最低角色 | Operation ID | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/channels` | `viewer` | `channels-list` | 列出所有统一外发渠道（敏感字段掩码为 `********`）。 |
| `POST` | `/api/v1/channels` | `operator` | `channels-create` | 新建外发渠道（敏感字段 AES-256-GCM 加密落盘）。 |
| `PUT` | `/api/v1/channels/{id}` | `operator` | `channels-update` | 更新渠道（保留 `********` 不改原密文）。 |
| `DELETE` | `/api/v1/channels/{id}` | `operator` | `channels-delete` | 删除渠道。 |
| `POST` | `/api/v1/channels/{id}/duplicate` | `operator` | `channels-duplicate` | 连同加密凭据复制渠道（停用、非默认）。 |
| `POST` | `/api/v1/channels/{id}/test` | `operator` | `channels-test` | 连通性检测或发送测试消息（邮件可传 `test_recipient`）。 |

### 内容模板与工作台（11 个操作） {#templates-format-studio-11-operations}

| 方法 | 路径 | 最低角色 | Operation ID | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/templates` | `viewer` | `templates-list` | 列出内容模板（支持 `?category=` 筛选）。 |
| `GET` | `/api/v1/templates/{id}` | `viewer` | `templates-get` | 按 ID 获取单个模板详情。 |
| `POST` | `/api/v1/templates` | `operator` | `templates-create` | 新建自定义模板。 |
| `PUT` | `/api/v1/templates/{id}` | `operator` | `templates-update` | 更新模板并记录不可变版本快照。 |
| `DELETE` | `/api/v1/templates/{id}` | `operator` | `templates-delete` | 删除非内置模板。 |
| `POST` | `/api/v1/templates/{id}/duplicate` | `operator` | `templates-duplicate` | 复制模板（含内置模板）为独立可编辑模板。 |
| `GET` | `/api/v1/templates/{id}/revisions` | `viewer` | `templates-revisions-list` | 查询模板历史修订版本。 |
| `POST` | `/api/v1/templates/{id}/rollback` | `operator` | `templates-rollback` | 将模板一键回滚至指定历史版本。 |
| `POST` | `/api/v1/templates/preview` | `viewer` | `templates-preview` | 使用示例上下文渲染模板并检测未声明变量。 |
| `POST` | `/api/v1/composer/preview` | `viewer` | `composer-preview` | 无外发流量预览 IM、Webhook 或 S3 最终输出。 |
| `GET` | `/api/v1/composer/summary-fields` | `viewer` | `composer-summary-fields` | 列出 IM 结构化卡片可选摘要字段清单。 |

### 投递规则（7 个操作） {#rules-7-operations}

| 方法 | 路径 | 最低角色 | Operation ID | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/rules` | `viewer` | `rules-list` | 列出所有投递规则及 1..N 扇出动作。 |
| `POST` | `/api/v1/rules` | `operator` | `rules-create` | 新建投递规则及其扇出动作。 |
| `PUT` | `/api/v1/rules/{id}` | `operator` | `rules-update` | 更新规则及动作配置。 |
| `DELETE` | `/api/v1/rules/{id}` | `operator` | `rules-delete` | 删除规则。 |
| `POST` | `/api/v1/rules/{id}/duplicate` | `operator` | `rules-duplicate` | 复制规则与全部动作（默认停用）。 |
| `POST` | `/api/v1/rules/{id}/run` | `operator`（或受限 `wpk_`） | `rules-run` | 手动触发规则，支持 `source_path`、`variables`、`recipients`、`url_override`、`dry_run` 与 `Idempotency-Key`。 |
| `POST` | `/api/v1/rules/validate-cron` | `operator` | `rules-validate-cron` | 校验 5 字段 Cron 表达式与时区并返回未来 5 次运行时间。 |

### 投递记录与文件动态（7 个操作） {#deliveries-events-7-operations}

| 方法 | 路径 | 最低角色 | Operation ID | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/deliveries` | `viewer` | `deliveries-list` | 分页检索投递记录（`?status=`、`?rule_id=`、`?q=`、`?limit=`、`?offset=`）。 |
| `GET` | `/api/v1/deliveries/{id}` | `viewer`（或受限 `wpk_`） | `deliveries-get` | 查看投递详情与完整尝试时间线（已剥离宿主机快照路径）。 |
| `POST` | `/api/v1/deliveries/{id}/retry` | `operator` | `deliveries-retry` | 重新入队 `failed` 或 `canceled` 状态的投递。 |
| `POST` | `/api/v1/deliveries/{id}/cancel` | `operator` | `deliveries-cancel` | 取消 `pending` 状态的投递。 |
| `POST` | `/api/v1/deliveries/reap` | `operator` | `deliveries-reap` | 回收租约已过期的 `running` 任务。 |
| `POST` | `/api/v1/deliveries/{id}/attachments/{index}/ticket` | `operator`（或受限 `wpk_`） | `deliveries-attachment-ticket` | 签发 60 秒有效附件下载票据。 |
| `GET` | `/api/v1/events` | `viewer` | `events-list` | 列出监听到的文件系统事件（含已匹配与未匹配）。 |

### 系统设置、存储与 OIDC（14 个操作） {#settings-storage-oidc-14-operations}

| 方法 | 路径 | 最低角色 | Operation ID | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/settings/branding` | `viewer` | `settings-branding-get` | 获取全局邮件品牌配置。 |
| `PUT` | `/api/v1/settings/branding` | `operator` | `settings-branding-put` | 更新全局邮件品牌配置。 |
| `PUT` | `/api/v1/settings/auth` | `admin` | `settings-auth-put` | 在受信内网切换 `require_login`（若 `WATCHPOST_REQUIRE_AUTH=true` 则强制开启）。 |
| `PUT` | `/api/v1/settings/delivery` | `admin` | `settings-delivery-put` | 切换全局演练模式（dry-run）。 |
| `GET` | `/api/v1/settings/notifications` | `admin` | `settings-notifications-get` | 获取旁路系统状态通知设置。 |
| `PUT` | `/api/v1/settings/notifications` | `admin` | `settings-notifications-put` | 更新旁路状态通知开关与去重窗口。 |
| `GET` | `/api/v1/settings/export` | `admin` | `settings-export` | 导出可移植配置包（全部密钥自动脱敏）。 |
| `POST` | `/api/v1/settings/import` | `admin` | `settings-import` | 按名称映射导入配置包（支持 dry-run 预演）。 |
| `GET` | `/api/v1/settings/oidc-providers` | `admin` | `oidc-providers-list` | 列出已配置的 OIDC/OAuth2 登录提供商（密钥掩码）。 |
| `POST` | `/api/v1/settings/oidc-providers` | `admin` | `oidc-providers-create` | 新建 OIDC/OAuth2 提供商。 |
| `PUT` | `/api/v1/settings/oidc-providers/{id}` | `admin` | `oidc-providers-update` | 更新 OIDC 提供商（`********` 保留原加密密钥）。 |
| `DELETE` | `/api/v1/settings/oidc-providers/{id}` | `admin` | `oidc-providers-delete` | 删除 OIDC/OAuth2 提供商。 |
| `GET` | `/api/v1/storage/stats` | `admin` | `storage-stats-get` | 查看 CAS 制品库文件数、固定数、磁盘占用与配额。 |
| `POST` | `/api/v1/storage/gc` | `admin` | `storage-gc-run` | 立即触发 CAS 制品库与过期记录垃圾回收。 |

### 用户管理与系统观测（8 个操作） {#users-system-observability-8-operations}

| 方法 | 路径 | 最低角色 | Operation ID | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/users` | `admin` | `users-list` | 列出本地与 OIDC 用户列表。 |
| `POST` | `/api/v1/users` | `admin` | `users-create` | 创建用户（`viewer`、`operator` 或 `admin`）。 |
| `PUT` | `/api/v1/users/{id}` | `admin` | `users-update` | 更新用户角色、状态、资料或密码（禁止降级/停用最后一位活跃管理员）。 |
| `DELETE` | `/api/v1/users/{id}` | `admin` | `users-delete` | 删除用户（禁止自删与删除最后一位活跃管理员）。 |
| `GET` | `/api/v1/meta` | 公开（登录后返回扩展信息；受限 `wpk_` 返回 `403`） | `meta-get` | 产品版本、已注册驱动、演练标记（登录后含运行环境与监听根目录）。 |
| `GET` | `/api/v1/stats/queue` | `viewer` | `queue-stats` | 实时队列状态深度（`staged`、`pending`、`retrying`、`running`、`failed`）与积压时长。 |
| `GET` | `/api/v1/stats/analytics` | `viewer` | `analytics-stats` | 投递趋势、尝试延迟、驱动分布与文件动态分析（`?window=24h\|7d`）。 |
| `GET` | `/api/v1/audit-logs` | `admin` | `audit-logs-list` | 分页查询运维与自动化审计日志（`?entity_type=`、`?q=`、`?limit=`、`?offset=`）。 |

## 面向收件人的交付

已认证 operator 可调用 `POST /api/v1/deliveries/{id}/attachments/{index}/share` 预演（默认），或传入 `{"apply":true,"ttl_seconds":900}` 为保留的附件签发链接。规则受限密钥必须匹配当前规则，纯接入密钥无此权限。收件人打开 `GET /share/{token}` 不消耗下载次数；实际下载走 `GET /d/{token}`。
