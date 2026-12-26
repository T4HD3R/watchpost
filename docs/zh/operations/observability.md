---
description: "Watchpost 运维可观测性与日常维护：健康探针、8 项 Prometheus 业务指标、旁路状态告警、审计日志、CAS 存储监控及一致性备份恢复。"
---

# 监控指标与日常维护 {#observability-maintenance}

Watchpost 原生内置存活/就绪探针、独立 Prometheus 指标注册表、结构化 `slog` 日志、完整审计轨迹、CAS 存储空间监控以及简洁可靠的 SQLite 备份恢复方案。

## 健康与就绪探针 {#health-readiness-probes}

| 端点 | 鉴权 | 健康响应 | 异常响应 |
| :--- | :--- | :--- | :--- |
| `GET /healthz` | 公开 | `200 OK` — `{"status":"ok","version":"1.0.0"}` | 进程不可达 |
| `GET /readyz` | 公开 | `200 OK` — `{"status":"ready"}` | SQLite `Ping` 失败时返回 `503 Service Unavailable` |

正常的 `/healthz` 与 `/readyz` 探测请求默认不写入访问日志，避免刷屏污染日志存储。

## Prometheus 监控指标（`GET /metrics`） {#prometheus-metrics-get-metrics}

Watchpost 通过独立 Prometheus Registry（`internal/metrics/metrics.go`）暴露 Go 运行时指标、进程指标以及 **8 项核心 `watchpost_*` 业务指标**：

| 指标名称 | 类型 | 标签 | 说明 |
| :--- | :--- | :--- | :--- |
| `watchpost_deliveries_enqueued_total` | Counter | `trigger_kind`、`channel_category`、`channel_driver` | 累计入队投递总数。 |
| `watchpost_deliveries_completed_total` | Counter | `status`、`channel_category`、`channel_driver`、`dry_run` | 累计进入 `succeeded`、`failed`、`retried` 或 `canceled` 的投递数。 |
| `watchpost_delivery_duration_seconds` | Histogram | `channel_category`、`channel_driver`、`status` | 单次投递端到端耗时分布（分桶 `0.05s` 至 `60s`）。 |
| `watchpost_delivery_attempts_total` | Counter | `channel_driver`、`status`、`error_code` | 按驱动、结果与稳定错误码统计的外发尝试次数（成功为 `none`）。 |
| `watchpost_rule_auto_pauses_total` | Counter | *(无)* | 规则因连续失败触发自动暂停的总次数。 |
| `watchpost_status_notifications_total` | Counter | `event`、`channel_driver`、`result` | 旁路状态告警结果计数（`sent`、`failed`、`deduped`）。 |
| `watchpost_queue_depth` | Gauge | `state` | 实时队列状态深度（`staged`、`pending`、`retrying`、`running`、`failed`，缓存 5 秒）。 |
| `watchpost_queue_backlog_seconds` | Gauge | *(无)* | 最老一条到期 `pending` 任务的排队积压秒数。 |

### `/metrics` 抓取认证 {#authentication-for-metrics}

默认（`WATCHPOST_METRICS_PUBLIC=false`）需要非受限 Bearer 令牌（`Authorization: Bearer <token>`）；规则级或 `ingest_only` 的 `wpk_` 密钥访问 `/metrics` 一律返回 `403 Forbidden`。

Prometheus 抓取配置示例：

```yaml
scrape_configs:
  - job_name: watchpost
    metrics_path: /metrics
    static_configs:
      - targets: ["watchpost.internal:8080"]
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/secrets/watchpost_viewer_key
```

## 旁路系统状态告警 {#bypass-status-notifications}

在 **系统设置 &rarr; 通知**（或 `PUT /api/v1/settings/notifications`）中指定任意 IM、邮件或 Webhook 渠道接收系统运维告警：

- 投递终态失败（`on_delivery_failed`，默认 `true`）；
- 投递成功（`on_delivery_succeeded`，默认 `false`）；
- 规则触发自动暂停（`on_rule_auto_paused`，默认 `true`）。

旁路告警不经过主投递队列（即使队列积压也能即时发出），自动跳过刚刚故障的那个渠道，并在 `dedupe_window_seconds`（默认 `300s`）内按 `(event, rule, channel, error_code)` 去重防风暴。

## 审计日志 {#audit-logs}

所有管理与自动化关键操作（登录、失败登录、用户增删改、API 密钥签发与吊销、渠道/规则/监听源变更、手动 `/run` 与 `/ingest`、存储 GC 及配置导入导出）均持久化到 `audit_logs`，管理员可在控制台 **审计日志** 或 `GET /api/v1/audit-logs?entity_type=&q=&limit=50` 检索。

## CAS 存储监控与主动 GC {#cas-storage-monitoring-garbage-collection}

在控制台 **系统设置 &rarr; 存储** 或调用 `GET /api/v1/storage/stats` 查看制品库占用情况：

```json
{
  "blob_count": 412,
  "pinned_blob_count": 3,
  "total_disk_bytes": 1284920320,
  "pinned_disk_bytes": 18432000,
  "max_blob_disk_bytes": 10737418240,
  "signed_download_count": 29
}
```

可随时通过 `POST /api/v1/storage/gc` 立即执行一次垃圾回收（返回 `pruned_db_rows`、`evicted_blobs`、`reclaimed_bytes`、`swept_temp_files`、`swept_orphan_files` 与 `swept_legacy_snapshots`）。

## 备份与恢复 {#backup-restore}

由于 Watchpost 的全部状态都集中在 `<DataDir>`，一次**完整的容灾备份**需保持以下三部分一致：

1. **SQLite 数据库**（`<DataDir>/watchpost.sqlite3`）：WAL 模式下**切勿**在服务写入时裸拷贝 `.sqlite3` 文件（否则会丢失 `-wal` 事务日志）。
2. **加密主密钥**（`<DataDir>/.master.key` 或你的 `WATCHPOST_MASTER_KEY`）：解密渠道与 OIDC 密钥必需。
3. **CAS 制品保险库**（`<DataDir>/blobs/`）：完整恢复必需。所有排队中的投递（尤其是没有源目录副本的 HTTP `/ingest` 推送）、有效期内的 `/d/{token}` 链接以及历史附件下载都依赖 `blobs/`。

::: warning 跨主机恢复时请保持相同的 `WATCHPOST_DATA_DIR` 路径
在途与保留附件记录中保存了 `<DataDir>/blobs/` 下的快照路径。恢复到新机器或容器时，请保持与原先一致的 `WATCHPOST_DATA_DIR` 路径（例如 Docker 内统一使用 `/data`，systemd 统一使用 `/var/lib/watchpost/data`），确保排队任务无缝衔接。
:::

### 一致性全量备份（推荐） {#consistent-full-backup-recommended}

短暂停止服务（或对 `<DataDir>` 所在卷执行 ZFS / LVM / EBS 原子快照），保证 SQLite 与 `blobs/` 处于同一时间点：

```bash
# 冷备份：100% 保证 SQLite 与 CAS 保险库一致性
systemctl stop watchpost
tar -czf "/backups/watchpost-full-$(date +%Y%m%d).tar.gz" -C /var/lib/watchpost data
systemctl start watchpost
```

### 在线仅备份配置与数据库（不含在途大文件附件） {#online-config-database-only-backup-no-in-flight-attachment-guarantee}

若只需备份配置、规则与投递历史记录（可接受丢失未完成的入队附件与有效下载链接），可在不中断服务的情况下使用 SQLite 在线备份命令：

```bash
# WAL 模式下可在线安全执行（仅备份 DB 与主密钥）
sqlite3 /var/lib/watchpost/data/watchpost.sqlite3 \
  ".backup '/backups/watchpost-$(date +%Y%m%d).sqlite3'"
cp -p /var/lib/watchpost/data/.master.key /backups/watchpost.master.key
```

### 恢复步骤 {#restore-procedure}

1. 停止 Watchpost（`systemctl stop watchpost` 或 `docker compose stop`）。
2. 停服后删除目标目录残留的旧 `-wal` 与 `-shm` 文件。
3. 将 `watchpost.sqlite3`、`.master.key`（权限 `0600`）与 `blobs/` 恢复至原 `WATCHPOST_DATA_DIR` 路径并校正属主（Docker 环境为 `10001:10001`）。如来自原子卷快照，一并恢复同快照内的 `watchpost.sqlite3-wal`（严禁混用不同时间点的主库与 WAL；`-shm` 会在重启后自动重建）。
4. 运行 `watchpost check --data-dir ...` 验证配置与数据库，无误后启动服务。

### 跨环境可移植配置导入 / 导出 {#portable-configuration-export-import}

若只需迁移规则、渠道、模板与监听源而无需迁移原始数据库文件，使用 `GET /api/v1/settings/export` 与 `POST /api/v1/settings/import`（支持 `dry_run: true` 预演及按名称自动映射；导出时密钥自动脱敏，导入后在目标环境补填即可）。

## 流式传输压力

`watchpost_transfers_active` 记录当前占用的流式传输名额；`watchpost_transfers_rejected_total` 记录因饱和被拒绝的次数。429 时遵守 Retry-After，排查慢存储和出站带宽后再调高并发。

## 传输压力与告警

使用独立凭据抓取受保护指标端点。在 Prometheus 的 rule_files 中载入同版本规则文件，由 Alertmanager 路由产生的告警。活跃水位统计已接纳的传输，不等于所有网络连接；繁忙响应包含重试指引。

```yaml
groups:
  - name: watchpost-delivery
    rules:
      - alert: WatchpostUnreachable
        expr: up{job="watchpost"} == 0
        for: 5m
        labels: { severity: warning }
        annotations: { summary: "Watchpost scrape failed; verify readiness and scrape credentials." }
      - alert: WatchpostTransferPressure
        expr: increase(watchpost_transfers_rejected_total[5m]) > 0
        for: 5m
        labels: { severity: warning }
        annotations: { summary: "Transfer slots are busy; inspect active transfers and client retry behavior." }
      - alert: WatchpostRuleAutoPaused
        expr: increase(watchpost_rule_auto_pauses_total[10m]) > 0
        labels: { severity: warning }
        annotations: { summary: "A rule paused following failures; diagnose a failed delivery before probing." }
```
