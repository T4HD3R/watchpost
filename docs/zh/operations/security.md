---
description: "Watchpost 纵深防御安全模型：PathSandbox 目录沙箱、拨号级 SSRF 防护、AES-256-GCM 静态凭据加密、OIDC JWKS 验签与生产上线自检清单。"
---

# 安全模型与边界 {#security-model}

Watchpost 直接接触敏感服务器目录、外发渠道凭据与公网签名下载链接。系统在文件系统访问、出站网络、密码学存储、身份认证与生产初始化五个层面强制落实纵深防御不变量。

## 1. 文件系统沙箱（`PathSandbox`） {#_1-filesystem-sandbox-pathsandbox}

所有监听源路径、附件 Glob、磁盘预览遍历与手动 `source_path` 在触碰磁盘前都必须通过 `security.PathSandbox.Resolve`（`internal/security/sandbox.go`）：

- **规范化解析**：展开 `~`，通过 `filepath.Abs` 计算绝对路径，再经 `filepath.EvalSymlinks` 解析全部符号链接（若末级尚不存在，则回溯解析最深已存在父目录）。
- **根目录硬隔离**：任何跳出 `WATCHPOST_WATCH_ROOTS` 范围的路径一律返回 `403 Forbidden`（`ERR_PATH_OUTSIDE_SANDBOX`）。
- **无条件拒绝 `DataDir`**：`WATCHPOST_DATA_DIR`（存放 `watchpost.sqlite3`、`.master.key`、`.setup.token` 与 `blobs/`）**永远**位于硬拒绝名单中——即使运维显式设置了 `WATCHPOST_WATCH_ROOTS="*"` 也绝不可读取。
- **防 TOCTOU 竞态**：`blob.Store.PutFile` 在调用 `os.Open` 前瞬间再次执行 `PathSandbox.Resolve`。
- **路径脱敏边界**：
  - **外发 Webhook `envelope` 载荷** 采用严格白名单构造，彻底剥离宿主机绝对路径（`file.path`、`file.root`、`attachment.source_path`、`attachment.snapshot_path`）。
  - **已认证的投递详情 API**（`sanitizeDeliveryForAPI`）会清除内部 CAS `snapshot_path`，同时为授权控制台与 API 用户保留业务源路径上下文，请按需授予 `viewer` / `operator` 角色。

## 2. 拨号级防内网穿透（`SSRFPolicy`） {#_2-outbound-ssrf-guard-ssrfpolicy}

所有外发 HTTP、S3、OIDC 与 SMTP 网络连接一律通过 `security.NewSafeDialContext`（`internal/security/ssrf.go`）：

- **拨号瞬间校验真实 IP（防御 DNS 重绑定）**：在 DNS 解析之后、内核建立 TCP 连接前的 `net.Dialer.Control` 阶段直接校验实际目标 IP。
- **默认拦截网段**：回环（`127.0.0.0/8`、`::1`）、RFC1918 私网（`10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`）、IPv6 ULA（`fc00::/7`）、链路本地与云元数据（`169.254.0.0/16`、`fe80::/10`）、组播、未指定地址（`0.0.0.0`、`::`）、CGNAT（`100.64.0.0/10`）及基准测试网段（`198.18.0.0/15`）。
- **默认禁用环境代理绕过**：默认 `http.Transport.Proxy = nil`（`WATCHPOST_OUTBOUND_ALLOW_ENV_PROXY=false`），避免 `HTTP_PROXY` / `HTTPS_PROXY` 绕过拨号校验。
- **默认禁用自动重定向**：`CheckRedirect` 返回 `http.ErrUseLastResponse`，杜绝 `Authorization`、OAuth2 或 HMAC 请求头经 `3xx` 跳转泄漏。
- **精确放行内网服务**：如需访问内网 MinIO、SMTP 或 IdP，优先使用 `WATCHPOST_WEBHOOK_ALLOWED_HOSTS`（精确域名或 `*.internal.example` 通配符），而非全局打开 `WATCHPOST_WEBHOOK_ALLOW_PRIVATE=true`。

## 3. 凭据加密与脱敏（AES-256-GCM） {#_3-secret-encryption-redaction-aes-256-gcm}

所有发送渠道密钥与 OIDC `client_secret` 均采用静态加密落盘（`internal/security/crypto.go`）：

- **加密算法**：AES-256-GCM，每次加密使用独立加密随机 Nonce，存储格式为 `enc:v1:<base64>`。
- **主密钥来源**：通过 `WATCHPOST_MASTER_KEY`（32 字节 Base64 或 Hex）传入，或在首次启动时自动生成写入 `<DataDir>/.master.key`（权限 `0600`）。
- **零泄露策略**：
  - 所有 API 响应将敏感字段掩码为 `********`；
  - 冻结的 `Delivery.Plan` JSON 在落盘前通过 `security.StripSecrets` 剥离全部密钥；
  - 仅在单次外发尝试时于 `channels.Registry.ResolveForAttempt` 内存实时解密；
  - Telegram 报错持久化前自动抹除 URL 中的 `/bot<token>/` 片段；
  - 配置导出（`GET /api/v1/settings/export`）自动剔除全部密钥。

::: warning 务必同步备份主密钥（`.master.key`）
如果将 `watchpost.sqlite3` 迁移恢复到新主机但未恢复 `<DataDir>/.master.key`（或未提供相同 `WATCHPOST_MASTER_KEY`），原有加密的渠道与 OIDC 密钥将无法解密，需要重新填写。
:::

## 4. 身份认证、OIDC 与登录防爆破 {#_4-authentication-oidc-login-lockout}

### 本地密码与会话 {#local-passwords-sessions}
- 本地密码要求至少 8 位，使用 bcrypt 哈希存储（`internal/security/password.go`）。
- 会话令牌（`wps_...`）与 API 密钥（`wpk_...`）仅落盘 SHA-256 哈希。签名下载索引（`signed_downloads.token_hash`）同样仅存哈希，但完整下载 URL（`.../d/wpd_...`）会保存在 `deliveries.attachments_json` 与渲染正文里，请将 `watchpost.sqlite3` 及其备份视为包含有效下载链接的敏感数据妥善保管。
- **登录防爆破锁定**：按 `(lowercase_username, client_ip)` 计数（有界内存上限 `4096` 条），连续失败达 `WATCHPOST_LOGIN_MAX_FAILURES`（默认 `5`）次后锁定 `WATCHPOST_LOGIN_LOCKOUT`（默认 `15m`），返回 `429 Too Many Requests`（`ERR_RATE_LIMITED`）。
- **反代后真实 IP 解析**：仅当直连来源命中 `WATCHPOST_TRUSTED_PROXIES` 时，才会信任 `X-Forwarded-For`（自右向左跳过受信跳点）与 `X-Real-IP`。

### OIDC / OAuth2 安全加固（`internal/auth/oidc.go`） {#oidc-oauth2-hardening-internal-auth-oidc-go}
- **PKCE S256 + HMAC 签名状态**：每次登录生成 32 字节 PKCE 校验码（`S256`）、随机 `nonce` 与一次性 HMAC-SHA256 签名 `state`（10 分钟有效）。
- **源地址锁定的 `redirect_uri`**：严格校验回调源必须匹配 `WATCHPOST_WEB_ORIGIN` 或显式 `WATCHPOST_CORS_ORIGINS`。
- **强制 JWKS 密码学验签**：拒绝空算法与 `alg: none`；通过受 `SSRFPolicy` 保护的客户端拉取 `jwks_uri`，对 `RS256` / `ES256`（`P-256`）签名及 `exp`（30 秒时钟容差）、`iss`、`aud`、`nonce` 执行完整校验。
- **安全账号关联**：绝不允许 `userinfo` 覆盖已验证 `id_token` 的关键安全声明；仅在 `email_verified == true` 时按邮箱关联已有本地账号。
- **域名与自动建号控制**：支持按提供商配置 `allowed_domains`、`auto_create_users`（JIT 自动建号）与 `default_role`。

## 5. 生产上线安全自检清单 {#_5-production-bootstrap-checklist}

在将 Watchpost 暴露给团队或 CI/CD 前，建议逐项核对：

- [ ] 设置 `WATCHPOST_ENVIRONMENT=production`（强制 `/setup` 校验 `.setup.token` 并禁止全局 dry-run）。
- [ ] 如需防止管理员误关登录鉴权，设置 `WATCHPOST_REQUIRE_AUTH=true`。
- [ ] 配置准确的 `WATCHPOST_WEB_ORIGIN=https://watchpost.example.com`，保证 `/d/{token}` 链接与 OIDC 回调可用。
- [ ] 按实际反代网段配置 `WATCHPOST_TRUSTED_PROXIES`，避免所有用户的登录限流都算在 `127.0.0.1` 头上。
- [ ] 保持 `WATCHPOST_METRICS_PUBLIC=false`，除非 `/metrics` 仅暴露于内部监控抓取网络。
- [ ] 在 Docker / systemd 中以只读（`:ro`）挂载监听目录，并将 `WATCHPOST_WATCH_ROOTS` 收缩到最小范围。
- [ ] 为每条 CI/CD 流水线签发独立的 `wpk_` 密钥（勾选 `ingest_only: true` **且**明确限定 `allowed_rule_ids`），切勿共享全局 `WATCHPOST_API_TOKEN`。
- [ ] 将 `<DataDir>/.master.key`（或密钥管理系统中的 `WATCHPOST_MASTER_KEY`）与 SQLite 备份同步保存。

私密上报安全漏洞请参阅 [SECURITY.md](https://github.com/T4HD3R/watchpost/blob/main/SECURITY.md)。
