---
description: "Watchpost 常见故障排查手册：沙箱拦截、内网 SSRF 放行、生产初始化令牌、OIDC 回调失败、大附件降级、NFS/SMB 监听、SQLite 锁与状态卡滞诊断。"
---

# 故障排查手册 {#troubleshooting-runbook}

快速定位与修复 Watchpost 运维中最常见的 9 类问题。

## 1. `ERR_PATH_OUTSIDE_SANDBOX`（`403 Forbidden`） {#_1-err-path-outside-sandbox-403-forbidden}

**现象**：新建监听目录、预览磁盘匹配或手动触发规则时报错 `path "..." is outside configured watch roots` 或 `path "..." is inside a protected Watchpost data directory`。

**原因与修复**：

- 所填路径不在 `WATCHPOST_WATCH_ROOTS` 白名单内（本地默认 `./watch`，Docker 默认 `/watch`）。请将该目录加入 `WATCHPOST_WATCH_ROOTS=/dir1,/dir2` 并重启。
- 监听目录内存在指向白名单外部的符号链接。`PathSandbox` 会先展开所有符号链接再做包含性校验——请挂载真实目标目录或将文件放入监听根目录内。
- 目标路径落入 `WATCHPOST_DATA_DIR`。即使设置 `WATCHPOST_WATCH_ROOTS="*"`，数据目录也永远被硬拦截——切勿将业务待监听文件放在 `DataDir` 下。

---

## 2. 内网 Webhook、SMTP、MinIO 或 OIDC 触发 `ERR_SSRF_BLOCKED` {#_2-err-ssrf-blocked-on-internal-webhooks-smtp-minio-or-oidc}

**现象**：外发投递或渠道测试报错 `outbound connection to non-public IP ... is blocked by SSRF policy`。

**原因**：Watchpost 默认在拨号瞬间拦截回环（`127.0.0.1`）、RFC1918 内网（`10.x`、`172.16.x`、`192.168.x`）、链路本地（`169.254.x`）与 CGNAT（`100.64.x`）地址。

**推荐修复（最小权限白名单）**：仅放行你信任的内网域名：

```bash
WATCHPOST_WEBHOOK_ALLOWED_HOSTS=minio.example.internal,smtp.example.internal,*.svc.example.internal
```

**替代方案（仅限隔离受信内网）**：设置 `WATCHPOST_WEBHOOK_ALLOW_PRIVATE=true`。

若企业出网依赖 HTTP 代理，请注意环境变量代理默认被禁用，需显式开启 `WATCHPOST_OUTBOUND_ALLOW_ENV_PROXY=true`。

---

## 3. 生产环境访问 `/setup` 要求填写 Setup Token {#_3-production-setup-demands-a-setup-token}

**现象**：全新 Docker 或生产部署访问 `/setup` 时要求输入必填的 **Setup Token**（`valid setup token is required to complete initial setup`）。

**原因**：只要处于 `WATCHPOST_ENVIRONMENT=production` 模式（即便前方挂了本机反代），Watchpost 都会强制校验一次性初始化令牌，防止公网新实例被他人抢先注册管理员。

**修复**：读取自动生成的 `<DataDir>/.setup.token`：

```bash
# Docker Compose
docker compose exec watchpost cat /data/.setup.token

# 宿主机 / systemd
sudo cat /var/lib/watchpost/data/.setup.token
```

也可提前通过 `WATCHPOST_SETUP_TOKEN` 指定固定初始化口令，或直接运行 `watchpost user create` 无头创建管理员。

---

## 4. OIDC 报 `redirect_uri origin is not allowed` 或登录失败 {#_4-oidc-redirect-uri-origin-is-not-allowed-or-login-failure}

**现象**：点击 OIDC 登录报 `redirect_uri origin is not allowed`，或回调报 `OIDC id_token signature verification failed` / `no Watchpost account matches this OIDC identity`。

**修复要点**：

- **源地址不一致**：将 `WATCHPOST_WEB_ORIGIN` 设为与浏览器访问完全一致的 `协议 + 域名 + 非默认端口`（如 `https://watchpost.example.com`），并在 IdP 注册 `https://watchpost.example.com/auth/oidc/callback/<slug>`（可在控制台 OIDC 配置面板一键复制）。
- **内网 IdP 被 SSRF 拦截**：若 Keycloak / Authentik / Dex 部署在内网 IP，将其主机名加入 `WATCHPOST_WEBHOOK_ALLOWED_HOSTS`，放行 discovery、token 与 JWKS 拉取。
- **已有本地账号未自动关联**：Watchpost 仅在验签后的 `id_token` 中明确包含 `"email_verified": true` 时才按邮箱关联已有本地用户。请在 IdP 中确认该用户邮箱已认证。
- **全新 OIDC 用户无本地账号**：在 OIDC 提供商配置中开启 `auto_create_users: true` 以启用首次登录自动建号（该项用于创建新账号，不会绕过已有账号的 `email_verified` 校验）。
- **签名算法不支持**：JWKS 验签器支持 `RS256` 与 `ES256`（`P-256`）并严格拒绝 `alg: none`，请确认 IdP 使用二者之一签发 ID Token。

---

## 5. 邮件附件过大（`ERR_ATTACHMENT_TOO_LARGE`）或 `/d/{token}` 链接无法点击 {#_5-email-attachment-too-large-err-attachment-too-large-or-broken-d-token-links}

**现象 A**：邮件报错 `email attachments (...) exceed limit (...) and no download link is available`。
- **修复**：检查该邮件规则动作是否显式把 `include_download_link` 设为了 `false`。移除该覆盖项（或在同规则增加阶段 1 `s3` 动作），超过 `25 MiB` 的附件就会自动降级为安全下载链接卡片。

**现象 B**：收件人看到的链接是相对路径 `/d/wpd_...`，而不是完整的 `https://...`。
- **修复**：配置 `WATCHPOST_WEB_ORIGIN=https://watchpost.example.com` 并重启 Watchpost。

**现象 C**：访问 `/d/{token}` 返回 `410 Gone`。
- **修复**：链接已超过 `WATCHPOST_SIGNED_DOWNLOAD_TTL`（默认 `168h`）、已达 `max_downloads` 次数上限，或因 `WATCHPOST_MAX_BLOB_DISK_BYTES` 偏小导致底层文件被 GC 提前淘汰。请调大磁盘配额或搭配 S3 存储渠道。

---

## 6. 监听目录收不到新文件事件（NFS / SMB / Docker 挂载） {#_6-watch-folder-not-detecting-files-nfs-smb-docker-bind-mounts}

**现象**：向 NFS / CIFS / SMB 网络共享盘或部分 Docker Desktop 挂载卷写入文件后，`file_change` 未立即触发。

**原因**：网络文件系统通常不会向客户端转发操作系统级 `inotify` 事件。

**修复**：

1. 切换为轮询模式：`WATCHPOST_WATCHER_BACKEND=polling`，并按需调短对账间隔 `WATCHPOST_WATCHER_RECONCILE_INTERVAL=15s`（默认 `60s`）。
2. 确认容器内 UID `10001` 对挂载目录与文件拥有读权限。
3. 在控制台用 **实时磁盘匹配预览** 检查文件是否被 `ignore_hidden: true`、`include_globs`、`exclude_globs` 或规则 `path_pattern` 过滤。
4. 注意：在创建监听源**之前**就已存在的旧文件（`mtime < created_at`）首次扫描时会静默建基线而不触发推送。

---

## 7. SQLite 锁超时 / `database is locked`（`SQLITE_BUSY`） {#_7-sqlite-lock-database-is-locked-sqlite-busy}

**现象**：高峰期接口响应变慢或日志出现 `database is locked`。

**原因与修复**：

- **严禁启动两个 Watchpost 进程共用同一个 `watchpost.sqlite3`**，且**严禁将 `WATCHPOST_DATA_DIR` 放在 NFS / SMB 网络盘上**（SQLite WAL 共享内存锁必须运行在本地 POSIX / NTFS 文件系统）。
- 检查数据盘剩余空间与磁盘 IOPS 是否健康。
- 高并发查询控制台时，可适当调大 `WATCHPOST_SQLITE_BUSY_TIMEOUT_MS`（默认 `15000`）与 `WATCHPOST_SQLITE_READ_CONNS`（默认 `4`），或适度降低 `WATCHPOST_QUEUE_CONCURRENCY`。

---

## 8. Webhook 遇 `3xx` 重定向直接失败 {#_8-webhook-returns-3xx-redirect-failure}

**现象**：Webhook 终态报错 `webhook received HTTP 301/302/307 redirect; redirects are disabled to prevent credential leakage`。

**修复**：将 Webhook 渠道的 `url`（或 `url_override`）直接修改为最终规范目标地址（例如将 `http://` 改为 `https://`，或补齐/去掉末尾斜杠）。

---

## 9. 投递长时间停留在 `staged` 或 `running` {#_9-deliveries-stuck-in-staged-or-running}

- **停留在 `staged`**：该任务是等待阶段 1 `s3` 上传完成的阶段 2 通知（`depends_on_id`）。请检查对应的阶段 1 任务——上传成功后阶段 2 自动释放；阶段 1 失败或取消时阶段 2 会级联转为 `failed` / `canceled`（错误码 `ERR_STAGE_DEPENDENCY_FAILED`）。
- **停留在 `running`**：Worker 可能正在流式传输 GB 级大文件（心跳续租中属正常现象）。若进程曾异常崩溃，系统会在 `WATCHPOST_QUEUE_LEASE_DURATION`（默认 `120s`）后自动回收租约，也可调用 `POST /api/v1/deliveries/reap` 立即手动回收。
