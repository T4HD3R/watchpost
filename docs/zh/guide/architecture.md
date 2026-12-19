---
description: "深入解析 Watchpost 底层架构：纯 Go SQLite WAL 读写分离、入队级 SHA-256 CAS 保险库、原子队列状态机、两阶段存储到通知编排与 O(1) 流式传输。"
---

# 系统架构与数据流 {#architecture-data-flow}

Watchpost 将所有核心子系统——HTTP API、内嵌 Web 控制台、目录监听器、Cron 调度器、投递 Worker 池与后台维护任务——整合在单一 Go 进程中，底层仅依赖一个嵌入式 SQLite 数据库和磁盘内容寻址存储（CAS）制品保险库。

## 端到端数据流水线 {#end-to-end-pipeline}

```mermaid
flowchart TB
    subgraph Ingest["1. 三种接入源"]
        WS["目录监听<br/>fsnotify + 落盘防抖 + 水位持久化"]
        CR["定时采集<br/>5 字段时区 Cron + 时效校验"]
        API["HTTP 流式推送<br/>POST /api/v1/rules/{id}/ingest"]
    end

    subgraph Plan["2. 入队与快照（O(1) 恒定内存）"]
        SB["PathSandbox.Resolve<br/>符号链接规范化 + DataDir 硬拒绝"]
        CAS["CAS 制品保险库<br/>&lt;DataDir&gt;/blobs/&lt;sha[:2]&gt;/&lt;sha&gt; (0600)"]
        PL["Queue Planner<br/>冻结投递计划 · 划分阶段<br/>签发 /d/{token} · 固定 delivery_blobs"]
    end

    subgraph Queue["3. SQLite WAL 持久队列"]
        DB["deliveries · delivery_blobs<br/>signed_downloads · delivery_attempts"]
        WRK["Worker 执行池<br/>原子认领 · 租约续期 · 指数退避"]
    end

    subgraph Dispatch["4. 两阶段外发（SSRFPolicy 护航）"]
        S1["阶段 1：对象存储（S3）<br/>&le; 32 MiB 单次 PUT · &gt; 32 MiB 分片上传<br/>生成 SigV4 预签名 GET 链接"]
        S2["阶段 2：消息通知<br/>邮件 (5) · IM (5) · Webhook (1)<br/>自动注入 download_url"]
    end

    WS --> SB
    CR --> SB
    SB --> CAS
    API -->|"PutReader (64 KiB 缓冲)"| CAS
    CAS --> PL
    PL --> DB
    DB --> WRK
    WRK --> S1
    S1 -->|"原子释放 staged 依赖任务"| WRK
    WRK --> S2
```

## 核心子系统设计 {#subsystems}

### 1. 纯 Go SQLite（`WAL`）与物理读写池分离 {#_1-pure-go-sqlite-wal-with-split-pools}

Watchpost 采用 `modernc.org/sqlite`（纯 Go，`CGO_ENABLED=0`），并在 `internal/store/db.go` 中维护物理隔离的双连接池：

- **写连接池**：`MaxOpenConns(1)` — 进程内优雅串行化所有写事务，彻底杜绝 `SQLITE_BUSY` 锁竞争风暴。
- **读连接池**：`MaxOpenConns(WATCHPOST_SQLITE_READ_CONNS)`（默认 `4`，只读模式 `mode=ro`）— 高并发服务控制台查询、指标抓取与下载令牌校验，不阻塞写队列。
- **强制 PRAGMA**：`journal_mode(WAL)`、`busy_timeout(15000)`、`foreign_keys(1)`、`synchronous(NORMAL)` 与 `temp_store(MEMORY)`。
- **自动迁移与统一时钟**：数据库 Schema 变更通过 `goose/v3` 内嵌并在启动时自动执行；全部时间戳通过注入的 `Clock` 统一以 UTC `RFC3339Nano` 格式落盘。

### 2. 入队即锁定的 CAS 制品保险库 {#_2-enqueue-time-cas-blob-vault}

如果队列里只记录源目录的文件路径，源文件在重试期间一旦被轮转、截断或删除，投递就会直接失败或发错数据。Watchpost 在**入队瞬间**即把所有匹配或上传的制品流式落盘到 `<DataDir>/blobs/<sha256[:2]>/<sha256>`（`0600` 权限）：

1. 内容经 64 KiB 缓冲区写入 `<DataDir>/blobs/tmp/tmp_*`，同时通过 `io.MultiWriter` 实时计算 SHA-256 摘要。
2. 写入完成后原子重命名至内容寻址分片路径。若相同 SHA-256 已存在，则直接丢弃临时文件，天然实现零额外开销去重。
3. 一份制品扇出 5 个渠道并重试 5 次，磁盘上始终只占 **1 份物理副本**。
4. 本地文件读取（`blob.PutFile`）在 `os.Open` 前会再次调用 `PathSandbox.Resolve`，防范符号链接 TOCTOU 竞态替换攻击。

### 3. 原子队列状态机与 Worker 租约 {#_3-atomic-queue-state-machine-worker-leases}

每条投递记录都严格遵循显式 SQL 状态守卫转换：

```mermaid
stateDiagram-v2
    [*] --> staged : 阶段 2 等待阶段 1 S3 完成
    [*] --> pending : 立即可执行
    staged --> pending : 阶段 1 成功（已注入下载链接）
    staged --> failed : 阶段 1 终态失败 (ERR_STAGE_DEPENDENCY_FAILED)
    staged --> canceled : 阶段 1 被取消 (ERR_STAGE_DEPENDENCY_FAILED)
    pending --> running : 原子 ClaimNextBatch（获取租约）
    running --> succeeded : 驱动执行成功 (CompleteDelivery)
    running --> pending : 可重试错误且未达上限 (ScheduleRetry)
    running --> pending : 租约过期回收 (ReapExpiredLeases)
    running --> failed : 永久性错误或重试耗尽
    pending --> canceled : 人工取消或规则自动暂停
    failed --> pending : 人工手动重试
    canceled --> pending : 人工手动重试
```

关键可靠性保障：

- **租约与心跳续期**：Worker 每次批量认领最多 `WATCHPOST_QUEUE_BATCH_SIZE`（默认 `16`）条到期任务，租约时长 `WATCHPOST_QUEUE_LEASE_DURATION`（默认 `120s`），每 `WATCHPOST_QUEUE_HEARTBEAT_INTERVAL`（默认 `20s`）续租一次。若续租失败，Worker 立刻取消执行上下文，防止脑裂重复发送。
- **崩溃自愈**：启动瞬间及每次心跳周期都会运行 `ReapExpiredLeases`，把失联 Worker 遗留的任务退回 `pending`。收到 `SIGINT` / `SIGTERM` 时优雅排空在途任务（最长等待 20s）或立即释放租约。
- **不含密钥的冻结计划**：`Delivery.Plan` 在入队时冻结规则元数据、目标配置、模板版本、附件规则与变量，**绝不保存渠道凭据**；密钥仅在单次发送尝试时由 `channels.Registry.ResolveForAttempt` 实时 AES-256-GCM 内存解密。
- **指数退避与备用渠道切换**：可重试失败按 `base_seconds * multiplier^(attempt-1)` 退避（上限 `max_seconds` 并叠加随机抖动；默认 `base_seconds=15`、`multiplier=2.0`、`max_seconds=1800`、`jitter=0.25`、`max_attempts=5`）。当动作配置了 `fallback_channel_id` 与 `retry_policy.fallback_after` 时，超过阈值的重试自动切往备用渠道。
- **规则自动暂停与旁路告警**：开启 `auto_pause_enabled` 的规则若连续终态失败达到 `auto_pause_threshold`，系统会自动禁用该规则、取消剩余排队任务，并通过旁路通知通道（`internal/notify`）直发状态告警而不重新入队。

### 4. 两阶段「先存后发（`Store -> Notify`）」流水线 {#_4-two-stage-store-notify-pipeline}

当同一条规则同时包含**对象存储动作**（`s3`）与**通知动作**（`email`、`im`、`webhook`）时，`queue.Planner` 自动拆分为两阶段：

1. **阶段 1（存储）**：以 `status = pending`、`stage = 1` 入队。
2. **阶段 2（通知）**：以 `status = staged`、`stage = 2`、`depends_on_id = <stage1_id>` 入队，共享同一 `pipeline_group_id`。
3. 阶段 1 上传完成后，Watchpost 将生成的 S3 预签名 GET 链接（或 `public_base_url` 链接）原子写入所有依赖它的阶段 2 附件记录，同时将状态翻转为 `pending` 并立刻唤醒 Worker 池。
4. 若阶段 1 终态失败，依赖的阶段 2 任务级联标记为 `failed`；若阶段 1 被取消，则级联标记为 `canceled`（均记录 `ERR_STAGE_DEPENDENCY_FAILED`），杜绝向下游发送死链。

### 5. 声明式固定（Declarative Pinning）垃圾回收 {#_5-declarative-pin-based-garbage-collection}

为了避免传统可变引用计数在崩溃后漂移导致误删或泄漏，Watchpost 通过 SQL 声明式实时判定 Blob 存活性（`internal/store/blobs.go`）：

- 只要 `delivery_blobs` 中存在任何指向处于 `staged`、`pending` 或 `running` 状态任务的关联行，该 Blob 即处于**固定（Pinned）**保护态，绝不被回收。
- GC 在启动后异步运行、后台每小时定期触发，也可随时通过 `POST /api/v1/storage/gc` 手动触发。
- 每轮 GC 按顺序执行 4 个确定性步骤：
  1. **清理过期数据库记录**：删除超过 `WATCHPOST_STORAGE_RETENTION_DAYS`（默认 `30` 天）的历史投递、文件动态、过期会话、过期签名下载与审计日志。
  2. **回收过期未固定 Blob**：删除早于保留期且无有效（未过期）`signed_downloads` 引用的 Blob。
  3. **执行磁盘配额上限**：针对超过 5 分钟上传宽限期的未固定 Blob，执行 `WATCHPOST_MAX_BLOB_DISK_BYTES`（默认 `10 GiB`）配额回收，优先淘汰无有效下载链接的文件，其次按 `last_accessed` 从旧到新淘汰。
  4. **清扫孤儿文件**：清理 `blobs/tmp/` 下超过 15 分钟的残留临时文件、`blobs/<shard>/` 下未入库的孤儿文件及历史遗留临时目录。

### 6. `O(1)` 恒定流式内存不变量（单 Worker `<= 16 MiB`） {#_6-o-1-streaming-invariant-16-mib-per-worker}

全链路所有文件处理均采用有界流式 I/O，严禁 `os.ReadFile` 或将整文件缓存在 `bytes.Buffer` 中：

| 链路环节 | 流式实现机制 | 缓冲区大小 |
| :--- | :--- | :--- |
| 本地文件 / HTTP 推送 &rarr; CAS | `blob.PutFile` / `blob.PutReader` 配合 `io.MultiWriter` | 64 KiB |
| S3 上传（`<= 32 MiB`） | `io.NewSectionReader` 单次 PUT | 64 KiB 哈希流 |
| S3 上传（`> 32 MiB`） | Multipart 分片上传（`16 MiB` 分片，超过 160 GiB 自动放缩以不超过 10,000 片上限），双遍 `io.SectionReader` | 64 KiB 哈希流 |
| 邮件（`smtp`、`mailgun`、`resend`、`sendgrid`、`http_mail`） | `go-mail` 文件流式附件 / `io.Pipe` 流式 Multipart 与 Base64 JSON 编码器 | 64 KiB |
| 即时通讯（`discord`、`telegram`） | `io.Pipe` 流式 `multipart/form-data`（`sendDocument` 与 `sendMediaGroup`） | 64 KiB |
| Webhook（`raw_file`、`multipart`） | 直接流式 `*os.File` 或 `io.Pipe` Multipart（仅在 HMAC / OAuth2 需预签名或重试时暂存 `blobs/tmp/` 磁盘） | 64 KiB |
| 签名下载（`/d/{token}`） | 基于只读 `*os.File` 的 `http.ServeContent` 原生支持 HTTP Range 断点续传 | 操作系统内核流式发送 |
