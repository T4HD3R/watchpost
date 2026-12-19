---
description: "详解 Watchpost 的三种文件接入方式：目录监听（防抖与水位持久化）、定时采集（新鲜度与重命名）以及 HTTP 流式推送与手动触发。"
---

# 三种接入模式 {#ingest-modes}

Watchpost 提供三种互补的文件与制品接入方式。无论从哪种方式进入，都会汇入同一套不可变制品保险库、规则引擎、模板渲染器与 12 种发送渠道。

## 1. 目录监听（`file_change`） {#_1-watch-folders-file-change}

目录监听实时监控位于 `WATCHPOST_WATCH_ROOTS` 沙箱白名单内的一个或多个目录，在文件新建或更新落盘后自动触发规则。

### 监听机制亮点 {#how-watching-works}

- **原生系统事件 + 轮询自动降级**：由 `WATCHPOST_WATCHER_BACKEND`（`auto`、`native` 或 `polling`）控制。`auto` 模式下优先使用 `fsnotify`（inotify / FSEvents / ReadDirectoryChangesW），在 NFS/SMB 等不支持系统通知的挂载盘上自动切换为轮询模式。
- **落盘静默防抖**：大文件边写边存或通过 SFTP 传输时，绝不会在写到一半时误触发。Watchpost 每秒检测待处理文件的大小与 `mtime`，直到两者在 `settle_seconds`（每个监听源可独立配置，默认 `WATCHPOST_WATCHER_SETTLE_SECONDS=5` 秒）内不再变化才放行。
- **有界后台哈希池**：文件稳定后由 2 个后台 Worker（队列上限 128）计算 SHA-256，防止瞬间海量文件 I/O 拖垮控制台或投递队列。
- **SQLite 持久化水位（`watch_file_states`）**：每个已处理文件的 `(rel_path, size, mtime_unix_ns, sha256)` 与 `last_reconciled_at` 在规则规划成功后才提交落盘：
  - 新建监听源首次扫描时，历史已有文件（`mtime < created_at`）会静默记录为基线，绝不历史刷屏；
  - 即使停机数小时或数天，重启及周期性对账（`WATCHPOST_WATCHER_RECONCILE_INTERVAL`，默认 `60s`）会自动补齐期间新增或修改的所有文件，且绝不重复发送；
  - 源目录中被删除的文件会在对账期间自动从水位表清理。
- **按需立即扫描**：运维人员可随时在控制台或调用 `POST /api/v1/watch-sources/{id}/scan` 立即触发一次回溯扫描（窗口为 `WATCHPOST_WATCHER_RECONCILE_LOOKBACK`，默认 `5m`）。

### 路径与文件名匹配语法 {#watch-source-rule-pattern-matching}

监听源通过 `include_globs`、`exclude_globs`、`events`（`created`、`modified`）、`recursive` 与 `ignore_hidden` 做粗筛；绑定该监听源的规则再通过 `path_pattern` 精准匹配。

支持的匹配语法（`internal/watcher/matching.go`）：

| 语法类型 | 示例 | 匹配行为 |
| :--- | :--- | :--- |
| 通配全部 | `""`、`*`、`**`、`**/*` | 匹配监听源下的全部文件。 |
| 统一 Glob | `reports/**/daily-*.pdf`、`*.csv` | 支持 `*`（单层）、`?`（单字符）、`**`（跨目录）。不含 `/` 的模式仅匹配文件名；自动统一 Windows `\` 分隔符为 `/`。 |
| 日期占位符 | `exports/{YYYY}/{MM}/report_{date-1:%Y%m%d}.csv` | 匹配前先按规则 IANA 时区（或 `WATCHPOST_DEFAULT_TIMEZONE`）展开日期。 |
| 显式正则 | `regex:^invoices/202[0-9]-\d{2}/.*\.pdf$` | 以 `regex:` 为前缀，针对 `/` 规范化的相对路径执行标准 Go RE2 正则。 |
| 兼容正则 | `^sales_.*\.xlsx$` | 以 `^` 开头、`$` 结尾或含 `.*`、`\.`、`\d`、`\w`、`\s` 的模式无需前缀亦自动按正则解析。 |

### 支持的日期占位符 {#supported-date-placeholders}

以下日期占位符在监听源 Glob、规则 `path_pattern`、附件规则 `pattern` 与 `rename_replace` 中通用：

| 占位符 | 含义 | 示例（`2026-03-15 09:05:02`） |
| :--- | :--- | :--- |
| `{YYYY}` / `{YY}` | 4 位 / 2 位年份 | `2026` / `26` |
| `{MM}` / `{DD}` | 2 位月份 / 日期 | `03` / `15` |
| `{HH}` / `{mm}` / `{ss}` | 24 小时制时 / 分 / 秒 | `09` / `05` / `02` |
| `{date}` | ISO 日期（`%Y-%m-%d`） | `2026-03-15` |
| `{date-1}`、`{date+2}` | 偏移 N 天（`%Y-%m-%d`） | `2026-03-14`、`2026-03-17` |
| `{date:%Y%m%d}` | 自定义 strftime 格式（支持 `%Y`、`%y`、`%m`、`%d`、`%H`、`%M`、`%S`） | `20260315` |
| `{date-1:%Y-%m-%d}` | 日期偏移 + 自定义格式 | `2026-03-14` |

### 实时磁盘匹配预览 {#live-disk-match-preview}

保存监听源或规则前，可直接在控制台点击预览（或调用 `POST /api/v1/watch-sources/preview-match`）。预览在 `PathSandbox` 内扫描最多 500 个条目、返回最新的 50 条匹配文件、实时校验 `max_age_minutes` 新鲜度并展示重命名后的 `delivered_name`，全程不产生任何真实投递。

---

## 2. 定时采集（`schedule`） {#_2-scheduled-collection-schedule}

定时规则使用标准 5 字段 Cron 表达式（`分 时 日 月 周`，亦支持 `@daily`、`@hourly` 等简写），按规则配置的 IANA `timezone`（默认回退 `WATCHPOST_DEFAULT_TIMEZONE`）精准触发。

### 停机安全的 Cron 调度 {#downtime-safe-cron-execution}

- 调度器每 15 秒轮询一次到期窗口（`internal/scheduler/cron.go`）。
- 若服务长时间停机后恢复，Watchpost **最多只补发最近漏掉的那 1 个时间槽**，绝不会把过去几天的几十次过期定时任务一次性重放刷屏。
- 每个时间槽生成确定性幂等键（`<rule_id>:<action_id>:cron:YYYYMMDDTHHMM`），杜绝重复入队。
- 可通过控制台或 `POST /api/v1/rules/validate-cron` 校验表达式并预览未来 5 次触发时间。

### 附件采集规则：新鲜度、必填校验与无损重命名 {#attachment-rules-freshness-required-non-destructive-rename}

定时规则绑定一个 `watch_source_id`，并在每个动作下配置一条或多条 `attachment_rules`：

```json
{
  "pattern": "exports/daily_summary_{date:%Y%m%d}*.pdf",
  "rename_pattern": "^daily_summary_(\\d{8})\\.pdf$",
  "rename_replace": "Executive-Summary-{1}.pdf",
  "required": true,
  "latest_only": true,
  "max_age_minutes": 180
}
```

| 字段 | 用途说明 |
| :--- | :--- |
| `pattern` | 相对于规则监听源目录的 Glob（支持 `**`），也可填 `PathSandbox` 内的绝对路径。支持日期占位符；在 `file_change` 规则中还支持 `{file}`、`{name}`、`{stem}`。 |
| `required` | 设为 `true` 时，若未找到满足条件的文件则直接以 `ERR_ATTACHMENT_MISSING`（或 `ERR_ATTACHMENT_EXPIRED`）明确报错，绝不静默发送空消息。 |
| `max_age_minutes` | 过滤掉修改时间早于 N 分钟的陈旧文件，防止误把昨天的报表当成今天的发出。 |
| `latest_only` | 按最新 `mtime` 降序排序（相同时按文件名降序，确保 `20260315` 排在 `20260314` 前面），仅保留最新的 1 个文件。 |
| `rename_pattern` / `rename_replace` | 基于 Go RE2 正则对发出的附件名做无损映射（绝不修改磁盘原文件）。支持 `{1}`、`{2}`、`{named_group}`、`{stem}`、`{ext}`、`{name}` 与日期占位符，并自动剥离路径分隔符。 |

::: tip 入队期日期冻结
`attachment_rules` 中的日期占位符在入队瞬间按规则时区展开并冻结。即使某次投递跨过午夜才重试成功，依然严格使用触发当下锁定的文件快照。
:::

---

## 3. HTTP 流式推送与手动触发 {#_3-http-streaming-ingest-manual-trigger}

对于没有共享磁盘的 CI/CD 流水线、ETL 作业或外部业务系统，Watchpost 提供两个 API 触发入口：

### HTTP 流式推送（`POST /api/v1/rules/{id}/ingest`） {#http-streaming-ingest-post-api-v1-rules-id-ingest}

- 支持 `multipart/form-data`（一个或多个 `file` / `files` 文件字段，以及可选 `variables`、`recipients`、`url_override`、`dry_run`、`idempotency_key` 表单字段）或原始二进制 `application/octet-stream`（配合 `X-Filename` 请求头或 `?filename=` 查询参数）。
- 通过 `http.MaxBytesReader` 以 64 KiB 缓冲区直接流式落盘到 CAS 保险库，单次大小上限为 `WATCHPOST_MAX_INGEST_BYTES`（默认 `2 GiB`）。
- 对已禁用或自动暂停的规则返回 `409 Conflict`，对误传 `application/json` 的请求返回 `400 Bad Request`。
- 支持 `Idempotency-Key` 请求头（重复推送返回 `idempotent_replay: true` 与原有投递记录），并支持最小权限规则级 `wpk_...` 密钥（`ingest_only: true`、`allowed_rule_ids`）。
- 动作里的 `rename_pattern` / `rename_replace` 会自动作用于上传文件名。若只想发纯文字通知而不附加上传文件本体，请将 `target_config.attach_triggered_file` 设为 `false` **且**保持该动作的 `attachment_rules` 为空。

完整的 `curl`、GitHub Actions、GitLab CI、Python 与 Go 示例请参阅 [HTTP 流式推送指南](/zh/api/streaming-ingest)。

### 手动触发规则（`POST /api/v1/rules/{id}/run`） {#manual-rule-run-post-api-v1-rules-id-run}

在控制台或通过 API 按需手动触发任意规则（`manual`、`schedule` 或 `file_change`），并支持以下运行时覆盖参数：

- `source_path`：可选的本地文件路径（需通过 `PathSandbox` 校验），用于填充 `file.*` 上下文；
- `recipients`：临时覆盖本次邮件的 `to` 收件人列表；
- `url_override`：临时覆盖本次 Webhook 目标地址；
- `variables`：合并附加自定义键值对到 `vars.*`；
- `dry_run`：仅运行模板渲染与驱动校验，不发起真实外网请求；
- `idempotency_key`（请求体字段或 `Idempotency-Key` 请求头）：安全防止重复点击或重试造成重复投递。
