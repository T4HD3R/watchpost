# Production deployment

**One process per data directory.** There is no Redis or external database. Keep SQLite, keys and blobs on durable local storage; putting several replicas behind one volume does not add availability.

::: code-group
```sh [Binary — already installed]
WATCHPOST_ENVIRONMENT=production watchpost serve --addr 127.0.0.1:8080
```
```sh [Docker — checkout root]
mkdir -p deploy/watch
docker compose -f deploy/docker-compose.yml up -d --build
docker compose -f deploy/docker-compose.yml exec watchpost cat /data/.setup.token
```
```sh [systemd — checkout root]
sudo install -m 0755 bin/watchpost /usr/local/bin/watchpost
sudo install -m 0644 deploy/watchpost.service /etc/systemd/system/watchpost.service
sudo systemctl daemon-reload && sudo systemctl enable --now watchpost
sudo systemctl status watchpost --no-pager
```
```sh [TLS proxy — with Caddy installed]
export WATCHPOST_SITE=files.example.org
caddy validate --config deploy/Caddyfile --adapter caddyfile
caddy run --config deploy/Caddyfile --adapter caddyfile
```
:::

For automatic HTTPS, provide a real DNS name and access to ports 80/443. Set `WATCHPOST_WEB_ORIGIN=https://files.example.org` in the **gateway** environment before issuing externally usable links. Do not expose its internal port. For Docker on another host explicitly set the port mapping and firewall. Never paste a setup token into a shared ticket or agent context.

**Prove the installation:** `watchpost status --json` must report both live and ready; open the dashboard, create a channel and rule, then send a small known file. A successful health check does not confirm the external provider delivered anything. For S3-compatible vaults, validate both the endpoint used for upload and whether recipients can resolve the signed hostname.

## Upgrade from the previous release

The native bind default is now **127.0.0.1:8080**. Explicitly configure a private interface when a separate proxy/container must connect. The Compose example publishes to loopback; the container itself still listens on all interfaces. Review unknown YAML fields, malformed environment overrides and invalid limits offline with `watchpost config validate --json` before replacing the binary. Existing download and API routes remain in place. No database schema migration is introduced by these operations tools.

Unix SIGHUP reloads only `log_level` from the configured file. A simultaneous restart-only change rejects the entire reload; process environment does not change on SIGHUP. Send SIGTERM to drain; do not use SIGKILL for routine restarts. See [recovery](./recovery) before upgrades.
