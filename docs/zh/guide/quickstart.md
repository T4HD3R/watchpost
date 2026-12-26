---
description: "一分钟内从零启动 Watchpost，完成管理员初始化、目录监听、渠道连通测试与首次文件自动投递。"
---

# 30 秒启动本地服务 {#_60-second-quickstart}

本指南带你在一分钟内跑通 Watchpost 的首次端到端文件投递。

已有二进制时，只需 `watchpost serve`，打开 http://127.0.0.1:8080 ；另开终端执行 `watchpost status --json`。完成首次投递另需配置目的地。[systemd、Docker 与 TLS 反代](./installation)。

## 第一步：启动 Watchpost {#step-1-start-watchpost}

选择单个原生二进制文件或 Docker Compose 任意一种方式启动。

::: code-group

```bash [单文件二进制（本地开发）]
mkdir -p ./watch ./data

# 使用 GitHub Releases 预编译二进制（已放入 PATH）：
watchpost serve \
  --watch-root ./watch \
  --data-dir ./data \
  --addr 127.0.0.1:8080

# 如通过源码构建（`node scripts/build.mjs`），运行 `./bin/watchpost serve ...`
```

```bash [Docker Compose（生产安全加固）]
git clone --branch develop --single-branch https://github.com/T4HD3R/watchpost.git
cd watchpost/deploy
mkdir -p watch
docker compose up -d

# 生产模式下首次访问 /setup 需提供一次性初始化令牌：
docker compose exec watchpost cat /data/.setup.token
```

```bash [Docker（官方 GHCR 预构建镜像）]
mkdir -p ./watch
docker run -d --name watchpost \
  -p 127.0.0.1:8080:8080 \
  -v watchpost_data:/data \
  -v "$(pwd)/watch:/watch:ro" \
  -e WATCHPOST_ENVIRONMENT=production \
  ghcr.io/t4hd3r/watchpost:latest

# 读取生成的一次性初始化令牌：
docker exec watchpost cat /data/.setup.token
# 注意：如果将宿主机目录直接挂载到 /data（而非使用命名卷），
# 请先确保 UID/GID 10001:10001 对该目录具有写权限（如 `chown 10001:10001 ./data`）。
```

:::

::: tip 生产环境初始化令牌（Setup Token）
当 `WATCHPOST_ENVIRONMENT=production`（`deploy/Dockerfile` 与 `deploy/docker-compose.yml` 的默认配置）时，Watchpost 在创建首位管理员前会自动在 `<DataDir>/.setup.token`（权限 `0600`）生成一次性 `wpb_...` 引导令牌，即使通过本机反向代理访问也必须校验。在 `development` 模式下未显式设置 `WATCHPOST_SETUP_TOKEN` 时，`/setup` 无需令牌。
:::

## 第二步：创建初始管理员账号 {#step-2-create-the-initial-administrator}

1. 在浏览器打开 `http://127.0.0.1:8080`（或你的反代公网地址）。
2. 未初始化的实例会自动跳转至 `/setup`。
3. 设置管理员用户名与密码（至少 8 位）。如运行在 `production` 模式，请粘贴 `.setup.token` 中的一次性令牌。
4. 初始化完成后，Watchpost 会自动删除 `.setup.token` 并签发会话令牌（`wps_...`）自动登录。

::: details 更喜欢通过命令行静默初始化？
也可以在打开浏览器前直接通过 CLI 创建初始管理员账号：

```bash
watchpost user create \
  --username admin \
  --password 'change-me-now' \
  --email admin@example.com \
  --role admin \
  --data-dir ./data
```
:::

## 第三步：添加监听目录（Watch Source） {#step-3-add-a-watch-source}

1. 进入 **监听目录（Watch Sources）** 并点击 **新建监听目录**。
2. 将名称设为 `每日报表`，路径填为 `./watch`（Docker 容器内为 `/watch`）。
3. 保持启用 **递归子目录** 与 **忽略隐藏文件**。
4. 在 **包含通配符（Include Globs）** 中填写 `*.pdf, *.csv`（留空则匹配所有文件）。
5. 点击内置的 **实时磁盘匹配预览** 确认 Watchpost 能正确识别沙箱目录内的文件，随后点击 **保存**。

## 第四步：配置发送渠道并测试连通性 {#step-4-configure-a-channel-test-connectivity}

1. 进入 **发送渠道（Channels）** 并点击 **添加渠道**。
2. 从 12 种驱动中任选其一——快速本地联调推荐：
   - **Webhook**：指向测试接收端（本地开发如需访问内网/本机地址，可启用 `WATCHPOST_WEBHOOK_ALLOW_PRIVATE=true`）；
   - **Slack / 飞书 / 钉钉 / Discord / Telegram** 机器人 Webhook；
   - **SMTP / Resend / SendGrid / Mailgun** 邮件渠道。
3. 点击 **测试渠道（Test Channel）** 执行真实连通性检测（HTTP 邮件驱动建议填入 `test_recipient` 接收真实测试邮件）。

## 第五步：创建投递规则 {#step-5-create-a-delivery-rule}

1. 进入 **规则（Rules）** 并点击 **新建规则**。
2. 触发方式选择 **`file_change`** 并绑定刚才创建的 `每日报表` 监听目录。
3. 可按需配置 **路径匹配模式（Path Pattern）** 进一步筛选（例如 `reports/{YYYY}/{MM}/*.pdf` 或 `*.csv`）。
4. 添加一个或多个 **投递动作（Actions）**：
   - 选择渠道与内容模板（Watchpost 默认预置 3 套内置模板：`file-delivery`、`scheduled-report` 与 `im-summary-default`）；
   - 在同一规则里同时加入 **S3 存储动作** 与 **邮件 / IM 动作**，即可自动开启 [两阶段「先存后发」流水线](/zh/guide/architecture#_4-two-stage-store-notify-pipeline)，自动注入限时下载链接。
5. 保存并启用规则。

## 第六步：触发并验证首次投递 {#step-6-trigger-verify-your-first-delivery}

向监听目录放入一个测试文件：

```bash
echo "hello,watchpost" > ./watch/summary.csv
```

等待落盘静默防抖窗口结束（`WATCHPOST_WATCHER_SETTLE_SECONDS`，默认 `5` 秒）：

1. Watchpost 计算文件 SHA-256，将其锁定至 `./data/blobs/<sha256[:2]>/<sha256>` 并记录一条 **文件动态（File Event）**。
2. 投递任务原子入队并由 Worker 池认领执行。
3. 在控制台打开 **发送记录（Deliveries）**，即可查看渲染后的标题与正文、附件 SHA-256、签名下载链接及完整的尝试时间线。

## 接下来推荐阅读 {#what-next}

- 通过一行 `curl` 从 GitHub Actions 或 GitLab CI 推送构建产物：[HTTP 流式推送指南](/zh/api/streaming-ingest)。
- 了解防抖、新鲜度校验与日期占位符：[三种接入模式](/zh/guide/ingest-modes)。
- 生产环境配置反向代理、`WATCHPOST_WEB_ORIGIN` 与 `WATCHPOST_TRUSTED_PROXIES`：[安装与生产部署](/zh/guide/installation)。
