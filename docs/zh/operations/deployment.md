# 生产部署

**一个数据目录只运行一个实例。** SQLite、密钥和文件副本使用本机持久化磁盘；不要用多个共享卷实例冒充高可用。

::: code-group
```sh [已安装二进制]
WATCHPOST_ENVIRONMENT=production watchpost serve --addr 127.0.0.1:8080
```
```sh [Docker · 仓库根目录]
mkdir -p deploy/watch
docker compose -f deploy/docker-compose.yml up -d --build
docker compose -f deploy/docker-compose.yml exec watchpost cat /data/.setup.token
```
```sh [systemd · 仓库根目录]
sudo install -m 0755 bin/watchpost /usr/local/bin/watchpost
sudo install -m 0644 deploy/watchpost.service /etc/systemd/system/watchpost.service
sudo systemctl daemon-reload && sudo systemctl enable --now watchpost
sudo systemctl status watchpost --no-pager
```
```sh [TLS 反代 · 已安装 Caddy]
export WATCHPOST_SITE=files.example.org
caddy validate --config deploy/Caddyfile --adapter caddyfile
caddy run --config deploy/Caddyfile --adapter caddyfile
```
:::

自动 HTTPS 需要真实 DNS 和可用的 80/443 端口。签发对外链接前，在 Watchpost 进程配置 `WATCHPOST_WEB_ORIGIN=https://files.example.org`。不要对外发布内部端口，也不要把初始化令牌贴到工单或代理对话里。

`watchpost status --json` 必须同时显示存活和就绪；随后配置一个通道和规则并投递已知小文件。健康探针不能替代真实收件。使用 S3 时要分别验证上传端点和收件人能否访问预签名 URL 中的主机名。

## 升级须知

原生二进制默认改为 **127.0.0.1:8080**。跨机器代理须显式监听受保护的内网接口；Compose 宿主端口默认绑定回环，容器内部仍监听所有接口。未知 YAML 字段、错误类型、越界配置会在启动前拒绝，请先运行 `watchpost config validate --json`。保留既有 API 和下载地址，运维工具不引入 SQLite Schema 迁移。

Unix SIGHUP 只重载文件中的 `log_level`；同时更改其他字段会拒绝整次重载。环境变量不会随信号更新。常规停机发 SIGTERM，不要强杀。升级前先做[恢复演练](./recovery)。
