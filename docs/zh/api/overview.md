---
description: "Watchpost OpenAPI 3.1 API 认证体系、规则级 wpk_ 密钥、RBAC 角色权限、结构化错误码与 Idempotency-Key 幂等重放机制。"
---

# API 概览与认证 {#api-overview-authentication}

Watchpost 基于 `huma/v2` 提供强类型 **OpenAPI 3.1** JSON API，并搭配专用的二进制流式推送、签名下载、健康探针与 Prometheus 指标端点。

在 `WATCHPOST_DOCS_ENABLED=true`（默认开启）时，每个运行中的实例均在 `/docs` 提供交互式 API 文档，在 `/openapi.json` 提供实时契约文件。

## 三种认证方式 {#authentication-methods}

所有受保护接口均通过 `Authorization: Bearer <token>` 认证（`internal/auth/service.go`），支持三类凭据：

### 1. 用户会话令牌（`wps_...`） {#_1-user-session-bearer-tokens-wps}

由以下接口签发：

- `POST /api/v1/auth/setup`（初始管理员创建）
- `POST /api/v1/auth/login`（本地用户名密码登录）
- `POST /api/v1/auth/oidc/{slug}/callback`（OIDC PKCE 单点登录）

会话令牌以 `wps_` 为前缀，仅将 SHA-256 哈希存入 SQLite `user_sessions`，有效期由 `WATCHPOST_SESSION_TTL`（默认 `72h`）控制，可通过 `POST /api/v1/auth/logout` 立即吊销。

### 2. 数据库托管规则级 API 密钥（`wpk_...`）——自动化集成推荐 {#_2-database-managed-scoped-api-keys-wpk-—-recommended-for-automation}

由管理员在控制台 **系统设置 &rarr; API 密钥** 或 `POST /api/v1/api-keys` 创建（明文 `wpk_...` 仅在创建瞬间展示一次，落盘仅保存 SHA-256 哈希）：

```json
{
  "name": "github-actions-release",
  "role": "operator",
  "ingest_only": true,
  "allowed_rule_ids": ["rul_01J..."],
  "expires_at": "2027-01-01T00:00:00Z"
}
```

**严格作用域隔离（`internal/api/server.go`）**：

- 当 `ingest_only: true` 或 `allowed_rule_ids` 非空时，该密钥**仅允许调用**：
  - `POST /api/v1/rules/{id}/ingest`
  - `POST /api/v1/rules/{id}/run`
  - `GET /api/v1/deliveries/{id}`（及对应规则投递的附件下载与票据签发）
- 使用受限或只写推送密钥访问任意管理接口、`/api/v1/meta` 或 `/metrics` 一律返回 **`403 Forbidden`**。

### 3. 静态管理员令牌（`WATCHPOST_API_TOKEN`） {#_3-static-admin-api-token-watchpost-api-token}

可选环境变量，通过恒定时间比对授予完整 `admin` 权限。对于 CI/CD 与外部自动化系统，强烈建议优先使用数据库托管的 `wpk_` 密钥，以便按规则隔离权限、设置过期时间、追踪最后使用时间并随时热吊销。

## 角色权限控制（RBAC） {#role-based-access-control-rbac}

Watchpost 通过统一鉴权中间件（`auth.RequiredRole`）执行三级角色隔离：

| 角色 | 权限范围 |
| :--- | :--- |
| **`viewer`** | 只读访问监听源、渠道、模板、规则、发送记录、文件动态及队列/统计图表；更新个人资料（`PUT /api/v1/auth/me`）；运行只读预览（模板预览、工作台预览、磁盘匹配预览）。 |
| **`operator`** | 包含 `viewer` 全部权限，并可增删改与复制监听源、渠道、模板、规则；执行渠道连通测试与目录扫描；触发 `/run` 与 `/ingest`；取消/重试/回收投递；修改全局邮件品牌配置。 |
| **`admin`** | 完整系统管理权限，包括 `/users`、`/api-keys`、`/audit-logs`、`/storage/stats`、`/storage/gc`、认证/投递/通知设置、OIDC 提供商管理及配置导入导出。 |

::: info 初始化前默认封闭策略
在首位管理员账号创建前（`CountUsers == 0`），Watchpost 保持认证**默认关闭保护**——匿名访问受保护的 `/api/v1/*` 路由一律返回 `401 Unauthorized`，绝不回退授予管理员权限。
:::

## 结构化错误响应格式 {#structured-error-schema}

所有 API 错误均遵循 Huma `APIError` 契约，返回 `Content-Type: application/problem+json`：

```json
{
  "status": 400,
  "title": "ERR_VALIDATION",
  "code": "ERR_VALIDATION",
  "detail": "SMTP host is required",
  "params": {
    "field": "host"
  },
  "errors": [
    {
      "location": "body.host",
      "message": "SMTP host is required"
    }
  ]
}
```

### 稳定错误码一览（`internal/domain/errors.go`） {#stable-error-codes-internal-domain-errors-go}

| 错误码 | 常见 HTTP 状态 | 重试语义 |
| :--- | :--- | :--- |
| `ERR_VALIDATION` | `400` | 永久错误 — 修正请求参数或配置项。 |
| `ERR_UNAUTHORIZED` | `401` | 永久错误 — 缺少、无效或已过期的令牌 / 初始化令牌。 |
| `ERR_FORBIDDEN` | `403` | 永久错误 — 角色权限不足或 API 密钥越权访问。 |
| `ERR_PATH_OUTSIDE_SANDBOX` | `403` | 永久错误 — 目标路径超出 `WATCHPOST_WATCH_ROOTS` 或落入 `DataDir`。 |
| `ERR_NOT_FOUND` | `404` / `410` | 永久错误 — 资源不存在，或下载链接已过期/用尽次数。 |
| `ERR_CONFLICT` | `409` | 永久错误 — 名称/Key 冲突、规则已禁用或自动暂停、实例已初始化。 |
| `ERR_RATE_LIMITED` | `429` | 触发登录防爆破锁定，等待 `params.retry_after_seconds` 秒后重试。 |
| `ERR_SSRF_BLOCKED` | `400` | 永久错误 — 外发目标解析到受拦截的非公网 IP。 |
| `ERR_ATTACHMENT_MISSING` | `400` | 永久错误 — 必填附件未匹配到文件或 Blob 缺失。 |
| `ERR_ATTACHMENT_TOO_LARGE` | `400` | 永久错误 — 体积超出 `max_ingest_bytes`、`max_webhook_bytes` 或未开启降级的 `max_attachment_bytes`。 |
| `ERR_ATTACHMENT_EXPIRED` | `400` | 永久错误 — 匹配到的文件均早于 `max_age_minutes` 时效要求。 |
| `ERR_CHANNEL_DISABLED` / `ERR_CHANNEL_CONFIG` / `ERR_CHANNEL_NOT_FOUND` | `400` | 永久错误 — 渠道处于禁用状态或配置错误。 |
| `ERR_TEMPLATE_SYNTAX` | `400` | 永久错误 — Pongo2 语法错误、非法 JSON 输出或渲染结果超出 `512 KiB`。 |
| `ERR_STAGE_DEPENDENCY_FAILED` | `400` | 永久错误 — 阶段 1 S3 上传失败或被取消。 |
| `ERR_DELIVERY_TRANSIENT` | `503` | **可重试** — 临时网络波动、429 限流或上游 5xx，自动进入指数退避队列。 |
| `ERR_DELIVERY_PERMANENT` | `400` | 永久错误 — 上游 4xx 拒收，不重试。 |
| `ERR_OIDC_FAILED` | `502` / `401` | 上游 IdP 发现、换取令牌或 JWKS 验签失败。 |
| `ERR_INTERNAL` | `500` | 非预期内部错误（结合响应头 `X-Request-Id` 排查日志）。 |

## 幂等重试保障（`Idempotency-Key`） {#idempotency-idempotency-key}

`POST /api/v1/rules/{id}/ingest` 与 `POST /api/v1/rules/{id}/run` 均原生支持幂等重放：

- **`POST /api/v1/rules/{id}/ingest`**：支持 `Idempotency-Key` 请求头、`?idempotency_key=` 查询参数或 `idempotency_key` 表单字段。
- **`POST /api/v1/rules/{id}/run`**：支持 `Idempotency-Key` 请求头或 JSON 请求体字段 `idempotency_key`（忽略查询参数）。
- Watchpost 按 `<rule_id>:<action_id>:idem:<key>` 生成唯一动作幂等键；网络超时重试同一键时不会重复入队，而是返回 `200 OK`、`"deliveries_created": 0`、`"idempotent_replay": true` 与已有 `deliveries` 列表。
- 所有响应均回传 `X-Request-Id` 便于日志链路关联。
