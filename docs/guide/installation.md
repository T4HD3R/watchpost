---
description: "Production deployment guide for Watchpost: prebuilt static binaries, hardened GHCR Docker Compose, Linux systemd sandboxing, Caddy/Nginx streaming proxies, and building from source."
---

# Installation & Deployment

Watchpost ships as a zero-CGO single binary for Linux, macOS, and Windows (`amd64` and `arm64`) and as a hardened, multi-architecture container image on GitHub Container Registry.

> **Choose the right revision:** Tagged downloads below are release examples. To test managed shares, GitOps and MCP profiles documented for `develop`, build this branch from source; do not assume an older image contains these features.

## Option 1: Prebuilt Release Binaries

Every tagged release (`v*`) publishes archives via GoReleaser with SHA-256 checksums (`checksums.txt`):

- **Linux**: `amd64`, `arm64` (`.tar.gz`)
- **macOS**: `amd64`, `arm64` (`.tar.gz`)
- **Windows**: `amd64`, `arm64` (`.zip`)

Download from [GitHub Releases](https://github.com/T4HD3R/watchpost/releases), verify the checksum, and place the `watchpost` binary in your `PATH`:

```bash
# Example for Linux amd64 (replace VERSION with the target release tag, e.g. 1.0.0)
VERSION=1.0.0
curl -fsSLO "https://github.com/T4HD3R/watchpost/releases/download/v${VERSION}/watchpost_${VERSION}_linux_amd64.tar.gz"
curl -fsSLO "https://github.com/T4HD3R/watchpost/releases/download/v${VERSION}/checksums.txt"

sha256sum --ignore-missing -c checksums.txt
tar -xzf "watchpost_${VERSION}_linux_amd64.tar.gz" watchpost
sudo install -m 0755 watchpost /usr/local/bin/watchpost

watchpost version
```

Validate your local working directories and SQLite setup before starting the server (for production systemd installations, create `/var/lib/watchpost/{data,watch}` first as shown in [Option 3](#option-3-linux-systemd-service)):

```bash
mkdir -p ./data ./watch
watchpost check --data-dir ./data --watch-root ./watch
```

## Option 2: Docker & GHCR Multi-Arch Image

Official multi-arch images (`linux/amd64`, `linux/arm64`) with build provenance attestations are published at:

```text
ghcr.io/t4hd3r/watchpost:latest
ghcr.io/t4hd3r/watchpost:1.0.0
```

Container runtime defaults from `deploy/Dockerfile`:

- Base image: `alpine:3.24` with `ca-certificates` and `tzdata`
- Unprivileged user: UID/GID `10001:10001` (`watchpost`)
- Default environment: `WATCHPOST_ENVIRONMENT=production`, `WATCHPOST_HTTP_ADDR=0.0.0.0:8080`, `WATCHPOST_DATA_DIR=/data`, `WATCHPOST_WATCH_ROOTS=/watch`
- Built-in `HEALTHCHECK` against `http://127.0.0.1:8080/healthz`

### Production Docker Compose

Save the following `docker-compose.yml` (modeled on `deploy/docker-compose.yml`):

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
      WATCHPOST_DEFAULT_TIMEZONE: UTC
      WATCHPOST_LOG_LEVEL: info
      WATCHPOST_LOG_FORMAT: json
      WATCHPOST_MAX_BLOB_DISK_BYTES: "10737418240"
      WATCHPOST_MAX_INGEST_BYTES: "2147483648"
      WATCHPOST_SIGNED_DOWNLOAD_TTL: 168h
      WATCHPOST_STORAGE_RETENTION_DAYS: "30"

volumes:
  watchpost_data:
```

Start the stack and read the one-time bootstrap setup token:

```bash
mkdir -p ./watch
docker compose up -d
docker compose exec watchpost cat /data/.setup.token
```

::: warning Host Directory Permissions
Because the container runs as UID/GID `10001:10001`, ensure any bind-mounted `./watch` directory is readable by UID `10001` (or world-readable `0755` / `0644`). If you bind-mount `/data` instead of using a named volume, `chown -R 10001:10001 ./data` first.
:::

## Option 3: Linux systemd Service

Use the unit shipped with this binary. It reports readiness, reload and shutdown state and enables the systemd watchdog.

```sh
sudo install -m 0755 bin/watchpost /usr/local/bin/watchpost
sudo install -m 0644 deploy/watchpost.service /etc/systemd/system/watchpost.service
sudo install -d -m 0755 /etc/watchpost
sudoedit /etc/watchpost/environment
sudo systemctl daemon-reload
sudo systemctl enable --now watchpost
systemctl status watchpost --no-pager
```

Set the public HTTPS origin in the environment file. Do not put bootstrap credentials in the service unit.

```ini
WATCHPOST_WEB_ORIGIN=https://files.example.org
```

## Reverse Proxy Configuration

When terminating TLS in front of Watchpost, configure two settings so signed downloads, OIDC callbacks, and login lockout work accurately:

1. **`WATCHPOST_WEB_ORIGIN`**: Set to your public HTTPS origin (for example `https://watchpost.example.com`). Watchpost uses this origin to build `/d/{token}` download URLs, delivery inspection links in emails/IM cards, and the OIDC `redirect_uri` allowlist.
2. **`WATCHPOST_TRUSTED_PROXIES`**: Set to the reverse proxy's IP or CIDR (for example `127.0.0.1/32,::1/128`). Watchpost only trusts `X-Forwarded-For` / `X-Real-IP` when the direct peer IP belongs to this list, ensuring login brute-force lockouts track real client IPs without trusting spoofed headers.

Put the Nginx server block inside the `http` context. Replace the hostname and supply the issued certificate chain and private key at `tls/fullchain.pem` and `tls/privkey.pem`, relative to the Nginx configuration directory. A 2 GiB file plus multipart framing exceeds 2 GiB: the proxy allows 2049 MiB while Watchpost enforces the actual ingest limit. Run `nginx -t` before reloading.

::: code-group

```txt [Caddy]
watchpost.example.com {
    reverse_proxy 127.0.0.1:8080 {
        # Stream large artifact uploads & downloads without buffering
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

    # Match or exceed WATCHPOST_MAX_INGEST_BYTES (default 2 GiB)
    client_max_body_size 2049m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;

        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # Essential for O(1) streaming HTTP ingest & Range downloads
        proxy_request_buffering off;
        proxy_buffering off;
        proxy_read_timeout 300s;
        proxy_send_timeout 300s;
    }
}
```

:::

::: tip Streaming Proxy Settings
Setting `proxy_request_buffering off` and `proxy_buffering off` in Nginx (or `flush_interval -1` in Caddy) ensures large `POST /api/v1/rules/{id}/ingest` uploads and `GET /d/{token}` downloads stream straight through without exhausting proxy disk or RAM.
:::

## Option 4: Build From Source

Prerequisites:

- **Go 1.27+**
- **Node.js 24+** and **pnpm 12+**

```bash
git clone --branch develop --single-branch https://github.com/T4HD3R/watchpost.git
cd watchpost

pnpm --dir web install --frozen-lockfile

# Builds the embedded React console and compiles a CGO_ENABLED=0 binary at ./bin/watchpost
node scripts/build.mjs

./bin/watchpost version
```

`scripts/build.mjs` works identically on Linux, macOS, and Windows and supports `--go-only`, `--ui-only`, `--version <ver>`, and `--output <path>`. On Unix systems, `make build` is also available.


## Upgrade from the previous release

The native bind default is now **127.0.0.1:8080**. Explicitly configure a private interface when a separate proxy/container must connect. The Compose example publishes to loopback; the container itself still listens on all interfaces. Review unknown YAML fields, malformed environment overrides and invalid limits offline with `watchpost config validate --json` before replacing the binary. Existing download and API routes remain in place. This development revision adds Goose migrations 5–7 for shares, resumable sessions and configuration revisions. Stop the old process, verify an offline backup, start one new binary, and check readiness. For a binary downgrade restore the pre-upgrade backup into a fresh directory; do not run an older binary against an upgraded live database.

Unix SIGHUP reloads only `log_level` from the configured file. A simultaneous restart-only change rejects the entire reload; process environment does not change on SIGHUP. Send SIGTERM to drain; do not use SIGKILL for routine restarts. See [recovery](../operations/recovery) before upgrades.

<DeployConfigBuilder />
