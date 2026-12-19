---
description: "Watchpost 生产部署指南：预编译静态二进制、多架构 Docker Compose、Linux systemd 安全加固、Caddy/Nginx 反向代理与源码构建。"
---

# 安装与生产部署 {#installation-deployment}

Watchpost 为 Linux、macOS 和 Windows（`amd64` 与 `arm64`）提供零 CGO 静态单文件二进制，并在 GitHub Container Registry（GHCR）持续发布安全加固的多架构容器镜像。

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

创建专用系统用户与工作目录：

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin watchpost
sudo mkdir -p /var/lib/watchpost/data /var/lib/watchpost/watch /etc/watchpost
sudo chown -R watchpost:watchpost /var/lib/watchpost
```

创建环境变量文件 `/etc/watchpost/watchpost.env`（建议 `chmod 0600`）：

```ini
WATCHPOST_ENVIRONMENT=production
WATCHPOST_HTTP_ADDR=127.0.0.1:8080
WATCHPOST_DATA_DIR=/var/lib/watchpost/data
WATCHPOST_WATCH_ROOTS=/var/lib/watchpost/watch
WATCHPOST_WEB_ORIGIN=https://watchpost.example.com
WATCHPOST_TRUSTED_PROXIES=127.0.0.1/32,::1/128
WATCHPOST_LOG_FORMAT=json
```

创建 `/etc/systemd/system/watchpost.service`：

```ini
[Unit]
Description=Watchpost File & Artifact Delivery Gateway
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=watchpost
Group=watchpost
EnvironmentFile=/etc/watchpost/watchpost.env
ExecStart=/usr/local/bin/watchpost serve
Restart=on-failure
RestartSec=5s
TimeoutStopSec=25s

# systemd 沙箱安全加固
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/watchpost/data
ReadOnlyPaths=/var/lib/watchpost/watch
CapabilityBoundingSet=
LockPersonality=true

[Install]
WantedBy=multi-user.target
```

启用并启动服务：

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now watchpost
sudo cat /var/lib/watchpost/data/.setup.token
```

## 反向代理配置 {#reverse-proxy-configuration}

在 Watchpost 前方终结 HTTPS TLS 时，务必配置以下两项环境变量，以确保签名下载链接、OIDC 回调和登录防爆破准确生效：

1. **`WATCHPOST_WEB_ORIGIN`**：填写公网 HTTPS 源地址（例如 `https://watchpost.example.com`）。Watchpost 用它生成 `/d/{token}` 下载链接、邮件与群聊卡片里的详情按钮，以及 OIDC `redirect_uri` 白名单。
2. **`WATCHPOST_TRUSTED_PROXIES`**：填写反向代理的 IP 或 CIDR（例如 `127.0.0.1/32,::1/128`）。只有直连来源位于该白名单内，Watchpost 才会信任 `X-Forwarded-For` / `X-Real-IP`，避免伪造头绕过登录防爆破。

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
    listen 443 ssl http2;
    server_name watchpost.example.com;

    # 不小于 WATCHPOST_MAX_INGEST_BYTES（默认 2 GiB）
    client_max_body_size 2g;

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
git clone https://github.com/T4HD3R/watchpost.git
cd watchpost

pnpm --dir web install --frozen-lockfile

# 构建内嵌 React 控制台并编译零 CGO 静态二进制 ./bin/watchpost
node scripts/build.mjs

./bin/watchpost version
```

`scripts/build.mjs` 跨平台兼容 Linux、macOS 与 Windows，支持 `--go-only`、`--ui-only`、`--version <ver>` 与 `--output <path>` 参数；Unix 环境下也可直接运行 `make build`。
