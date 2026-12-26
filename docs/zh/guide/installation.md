---
description: "Watchpost 生产部署指南：预编译静态二进制、多架构 Docker Compose、Linux systemd 安全加固、Caddy/Nginx 反向代理与源码构建。"
---

# 安装与生产部署 {#installation-deployment}

Watchpost 为 Linux、macOS 和 Windows（`amd64` 与 `arm64`）提供零 CGO 静态单文件二进制，并在 GitHub Container Registry（GHCR）持续发布安全加固的多架构容器镜像。

> **版本说明：** 下列发布包示例用于已发布版本。本页的受控分享、GitOps 与三档 MCP 针对当前 `develop`，请用本页的源码构建步骤验证，不要假定旧镜像包含这些功能。

## 方式一：下载预编译二进制 {#option-1-prebuilt-release-binaries}

每个发布标签（`v*`）均通过 GoReleaser 自动打包并附带 SHA-256 校验文件（`checksums.txt`）：

- **Linux**：`amd64`、`arm64`（`.tar.gz`）
- **macOS**：`amd64`、`arm64`（`.tar.gz`）
- **Windows**：`amd64`、`arm64`（`.zip`）

前往 [GitHub Releases](https://github.com/T4HD3R/watchpost/releases) 下载，校验哈希后安装到 `PATH`：

```bash
# 以 Linux amd64 为例（将 VERSION 替换为目标版本号，例如 1.0.0）
VERSION=1.0.0
curl -fsSLO "https://github.com/T4HD3R/watchpost/releases/download/v${VERSION}/watchpost_${VERSION}_linux_amd64.tar.gz"
curl -fsSLO "https://github.com/T4HD3R/watchpost/releases/download/v${VERSION}/checksums.txt"

sha256sum --ignore-missing -c checksums.txt
tar -xzf "watchpost_${VERSION}_linux_amd64.tar.gz" watchpost
sudo install -m 0755 watchpost /usr/local/bin/watchpost

watchpost version
```

启动服务前可先执行一次自检，验证目录沙箱权限与嵌入式 SQLite 初始化（如使用 systemd 生产部署，请先按 [方式三](#option-3-linux-systemd-service) 创建 `/var/lib/watchpost/{data,watch}`）：

```bash
mkdir -p ./data ./watch
watchpost check --data-dir ./data --watch-root ./watch
```

## 方式二：Docker 与 GHCR 多架构镜像 {#option-2-docker-ghcr-multi-arch-image}

官方多架构镜像（`linux/amd64`、`linux/arm64`，附带构建溯源证明）地址：

```text
ghcr.io/t4hd3r/watchpost:latest
ghcr.io/t4hd3r/watchpost:1.0.0
```

`deploy/Dockerfile` 内置运行时默认策略：

- 基础镜像：`alpine:3.24`（包含 `ca-certificates` 与 `tzdata`）
- 非特权运行用户：UID/GID `10001:10001`（`watchpost`）
- 默认环境变量：`WATCHPOST_ENVIRONMENT=production`、`WATCHPOST_HTTP_ADDR=0.0.0.0:8080`、`WATCHPOST_DATA_DIR=/data`、`WATCHPOST_WATCH_ROOTS=/watch`
- 内置 `HEALTHCHECK`，自动探测 `http://127.0.0.1:8080/healthz`

### 生产级 Docker Compose {#production-docker-compose}

参考仓库内的 `deploy/docker-compose.yml` 保存如下配置：

```yaml
services:
  watchpost:
    image: ghcr.io/t4hd3r/watchpost:1.0.0
    container_name: watchpost
    restart: unless-stopped
    read_only: true
    tmpfs:
      - /tmp
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - watchpost_data:/data
      - ./watch:/watch:ro
    environment:
      WATCHPOST_ENVIRONMENT: production
      WATCHPOST_HTTP_ADDR: 0.0.0.0:8080
      WATCHPOST_DATA_DIR: /data
      WATCHPOST_WATCH_ROOTS: /watch
      WATCHPOST_WEB_ORIGIN: https://watchpost.example.com
      WATCHPOST_TRUSTED_PROXIES: 127.0.0.1/32,172.16.0.0/12
      WATCHPOST_DEFAULT_TIMEZONE: Asia/Shanghai
      WATCHPOST_LOG_LEVEL: info
      WATCHPOST_LOG_FORMAT: json
      WATCHPOST_MAX_BLOB_DISK_BYTES: "10737418240"
      WATCHPOST_MAX_INGEST_BYTES: "2147483648"
      WATCHPOST_SIGNED_DOWNLOAD_TTL: 168h
      WATCHPOST_STORAGE_RETENTION_DAYS: "30"

volumes:
  watchpost_data:
```

启动服务并获取一次性初始化令牌：

```bash
mkdir -p ./watch
docker compose up -d
docker compose exec watchpost cat /data/.setup.token
```

::: warning 宿主机挂载目录权限说明
由于容器以非 root 用户 UID/GID `10001:10001` 运行，请确保只读挂载的 `./watch` 目录对 UID `10001` 可读（如 `0755` / `0644`）。若改用宿主机目录绑定 `/data`（而非 Docker 命名卷），请先执行 `chown -R 10001:10001 ./data`。
:::

## 方式三：Linux systemd 服务 {#option-3-linux-systemd-service}

使用与二进制同一版本的服务文件；它会报告就绪、重载与退出状态，由 systemd 监测进程健康。

```sh
sudo install -m 0755 bin/watchpost /usr/local/bin/watchpost
sudo install -m 0644 deploy/watchpost.service /etc/systemd/system/watchpost.service
sudo install -d -m 0755 /etc/watchpost
sudoedit /etc/watchpost/environment
sudo systemctl daemon-reload
sudo systemctl enable --now watchpost
systemctl status watchpost --no-pager
```

在环境文件中设置公开 HTTPS 地址；不要把引导凭据写进服务文件。

```ini
WATCHPOST_WEB_ORIGIN=https://files.example.org
```

## 反向代理配置 {#reverse-proxy-configuration}

在 Watchpost 前方终结 HTTPS TLS 时，务必配置以下两项环境变量，以确保签名下载链接、OIDC 回调和登录防爆破准确生效：

1. **`WATCHPOST_WEB_ORIGIN`**：填写公网 HTTPS 源地址（例如 `https://watchpost.example.com`）。Watchpost 用它生成 `/d/{token}` 下载链接、邮件与群聊卡片里的详情按钮，以及 OIDC `redirect_uri` 白名单。
2. **`WATCHPOST_TRUSTED_PROXIES`**：填写反向代理的 IP 或 CIDR（例如 `127.0.0.1/32,::1/128`）。只有直连来源位于该白名单内，Watchpost 才会信任 `X-Forwarded-For` / `X-Real-IP`，避免伪造头绕过登录防爆破。

Nginx 示例放在 `http` 配置上下文中。将域名替换为自己的域名；`tls/fullchain.pem` 和 `tls/privkey.pem` 指向已签发的证书链和私钥，路径相对于 Nginx 配置目录。2 GiB 文件加上 multipart 边界可能超过 2 GiB，故反代上限为 2049 MiB，Watchpost 仍执行自己的文件上限。修改后先运行 `nginx -t`。

::: code-group

```txt [Caddy]
watchpost.example.com {
    reverse_proxy 127.0.0.1:8080 {
        # 流式透传大文件上传与断点续传下载，禁止代理整包缓存
        flush_interval -1
    }
}
```

```nginx [Nginx]
server {
    listen 443 ssl;
    ssl_certificate tls/fullchain.pem;
    ssl_certificate_key tls/privkey.pem;
    server_name watchpost.example.com;

    # 不小于 WATCHPOST_MAX_INGEST_BYTES（默认 2 GiB）
    client_max_body_size 2049m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;

        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # 保障 HTTP 流式推送与 Range 下载的恒定低内存转发
        proxy_request_buffering off;
        proxy_buffering off;
        proxy_read_timeout 300s;
        proxy_send_timeout 300s;
    }
}
```

:::

::: tip 流式代理关键项
在 Nginx 中开启 `proxy_request_buffering off` 与 `proxy_buffering off`（或在 Caddy 中设置 `flush_interval -1`），可确保 GB 级 `POST /api/v1/rules/{id}/ingest` 上传和 `GET /d/{token}` 下载直接穿透流式转发，不会撑爆反代节点的磁盘或内存。
:::

## 方式四：从源码构建 {#option-4-build-from-source}

环境要求：

- **Go 1.27+**
- **Node.js 24+** 与 **pnpm 12+**

```bash
git clone --branch develop --single-branch https://github.com/T4HD3R/watchpost.git
cd watchpost

pnpm --dir web install --frozen-lockfile

# 构建内嵌 React 控制台并编译零 CGO 静态二进制 ./bin/watchpost
node scripts/build.mjs

./bin/watchpost version
```

`scripts/build.mjs` 跨平台兼容 Linux、macOS 与 Windows，支持 `--go-only`、`--ui-only`、`--version <ver>` 与 `--output <path>` 参数；Unix 环境下也可直接运行 `make build`。


## 升级须知

原生二进制默认改为 **127.0.0.1:8080**。跨机器代理须显式监听受保护的内网接口；Compose 宿主端口默认绑定回环，容器内部仍监听所有接口。未知 YAML 字段、错误类型、越界配置会在启动前拒绝，请先运行 `watchpost config validate --json`。保留既有 API 和下载地址，此版本有 5–7 号 Goose 增量迁移，用于分享、续传、配置版本。升级前停机并验证离线备份，只启动一个新进程，再检查就绪。需要降级时，把升级前的完整备份恢复到新目录，不要在升级后的在线数据库上直接运行旧二进制。

Unix SIGHUP 只重载文件中的 `log_level`；同时更改其他字段会拒绝整次重载。环境变量不会随信号更新。常规停机发 SIGTERM，不要强杀。升级前先做[恢复演练](../operations/recovery)。

<DeployConfigBuilder />
