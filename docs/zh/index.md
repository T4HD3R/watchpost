---
layout: home
title: Watchpost — 开源自托管文件与报表自动投递网关
titleTemplate: false
description: "单文件、零外部依赖的开源自托管文件与制品自动投递网关。支持目录监听、定时报表采集与 CI/CD 推送，自动分发到邮件、飞书、钉钉、Slack、Discord、Telegram、S3 与 Webhook。"

hero:
  name: Watchpost
  text: 单文件搞定全渠道文件与报表投递。
  tagline: 告别脆弱的 Cron 脚本与邮件胶水代码。自动从目录、定时任务或 CI/CD 捕获文件，可靠地把文件或限时下载链接送达邮件、飞书、钉钉、Slack、Discord、Telegram、S3 与 Webhook。
  actions:
    - theme: brand
      text: 快速了解
      link: /zh/guide/what-is-watchpost
    - theme: alt
      text: 60 秒快速上手
      link: /zh/guide/quickstart
    - theme: alt
      text: 查看 12 种渠道
      link: /zh/channels/overview
---

<div class="wp-home-section wp-home-section-tight">
  <div class="wp-stats-strip">
    <div class="wp-stat-card">
      <div class="wp-stat-value">60 秒上线</div>
      <div class="wp-stat-label">单个静态二进制自带 Web 控制台，零外部数据库或消息队列依赖</div>
    </div>
    <div class="wp-stat-card">
      <div class="wp-stat-value">12 种渠道</div>
      <div class="wp-stat-label">邮件、飞书、钉钉、Slack、Discord、Telegram、S3 存储与 Webhook</div>
    </div>
    <div class="wp-stat-card">
      <div class="wp-stat-value">3 种触发</div>
      <div class="wp-stat-label">目录实时监听、时区定时采集，或 CI/CD 一行 curl 流式推送</div>
    </div>
    <div class="wp-stat-card">
      <div class="wp-stat-value">流式 I/O</div>
      <div class="wp-stat-label">GB 级大文件全链路磁盘直传，小内存机器也能稳定运行不 OOM</div>
    </div>
  </div>
</div>

<ScenarioWorkbench />

<div class="wp-home-section">
  <div class="wp-section-eyebrow">内置 Web 控制台</div>
  <h2 class="wp-section-title">开箱即用的可视化控制面，而不是又一堆散落的配置文件</h2>
  <p class="wp-section-lead">
    在浏览器里直接编排规则、实时预览磁盘匹配文件、一套模板同时预览 5 大 IM 平台原生卡片、在线测试渠道连通性，并随时回溯每一次投递记录。
  </p>
  <ConsoleShowcase />
</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">为什么选择 Watchpost</div>
  <h2 class="wp-section-title">把脆弱胶水脚本踩过的坑，一次彻底填平</h2>
  <p class="wp-section-lead">
    无数研发与运维团队都在维护一堆 <code>cron</code>、<code>mailx</code> 和临时上传脚本。Watchpost 用一个可观测、默认加固的轻量网关将它们彻底取代。
  </p>

  <div class="wp-compare-grid">
    <div class="wp-compare-card wp-compare-card-before">
      <span class="wp-compare-badge">改造前 · 胶水脚本</span>
      <h3>脆弱的 Cron 与 Shell 拼接</h3>
      <ul class="wp-compare-list">
        <li>报表还没写完就被脚本发出去，收到一堆损坏的半成品文件</li>
        <li>今天任务没产出文件，脚本静默把昨天的旧报表又发了一遍</li>
        <li>30 MB PDF 或构建包直接被 SMTP 邮箱拒收退信</li>
        <li>大文件上传导致内存飙升，半夜把容器跑出 OOM</li>
        <li>邮箱密码与 Webhook 密钥散落在 Crontab 和脚本历史里</li>
      </ul>
    </div>
    <div class="wp-compare-card wp-compare-card-after">
      <span class="wp-compare-badge">改造后 · Watchpost</span>
      <h3>可靠、可审计的产品级投递</h3>
      <ul class="wp-compare-list">
        <li>自动等待文件落盘稳定、校验新鲜度，缺文件时明确报错告警</li>
        <li>入队瞬间锁定不可变副本，源目录定时清理绝不影响重试</li>
        <li>超限大文件自动上传 S3/R2 或生成内置安全下载链接，彻底告别退信</li>
        <li>多 GB 归档全链路低内存直传，低配 VPS 也能稳稳承载</li>
        <li>目录沙箱、防内网穿透、凭据加密落盘与全量投递审计开箱即得</li>
      </ul>
    </div>
  </div>

  <ProductFeatures />
</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">生态集成</div>
  <h2 class="wp-section-title">一次触发，同步送达邮箱、群聊、对象存储与业务系统</h2>
  <p class="wp-section-lead">
    在一条规则里即可组合存储与通知动作：先把大文件稳妥传至 AWS S3 / Cloudflare R2 / MinIO，再自动把 <code>download_url</code> 注入邮件、飞书、钉钉、Slack、Discord、Telegram 卡片或 Webhook 信封（未配 S3 时亦可按渠道或动作启用内置 <code>/d/{token}</code> 下载链接）。
  </p>
  <IntegrationEcosystem />
</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">快速开始</div>
  <h2 class="wp-section-title">60 秒部署并跑通第一条投递</h2>
  <p class="wp-section-lead">
    支持官方多架构 Docker 镜像或单个预编译二进制文件。Web 控制台、目录监听器、定时调度器、下载保险库与投递引擎在单一进程内一键启动。
  </p>

::: code-group

```bash [Docker (GHCR)]
mkdir -p ./watch
docker run -d --name watchpost \
  -p 8080:8080 \
  -v watchpost_data:/data \
  -v "$(pwd)/watch:/watch:ro" \
  -e WATCHPOST_ENVIRONMENT=production \
  -e WATCHPOST_WEB_ORIGIN=https://watchpost.example.com \
  ghcr.io/t4hd3r/watchpost:latest

# 查看生产模式一次性初始化令牌（用于 /setup）
docker exec watchpost cat /data/.setup.token
```

```bash [单文件二进制]
# 从 GitHub Releases 下载对应平台压缩包，或通过 `node scripts/build.mjs` 从源码构建
mkdir -p ./watch ./data
watchpost serve \
  --watch-root ./watch \
  --data-dir ./data \
  --addr 127.0.0.1:8080
```

```bash [CI/CD 推送 (curl)]
curl -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Idempotency-Key: release-2026-12-19-v1" \
  -F "file=@./dist/daily-report.pdf" \
  -F 'variables={"env":"production","release":"v1.0.0"}'
```

:::

</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">工作流程</div>
  <h2 class="wp-section-title">一次捕获，先存后发，全渠道扇出</h2>
  <p class="wp-section-lead">
    任何接入的文件都会在内置保险库锁定唯一副本，进入带重试与备用渠道的持久队列，并按需自动编排「对象存储 / 签发链接 &rarr; 通知外发」。想了解底层工程设计？请参阅 <a href="./guide/architecture">系统架构与数据流</a>。
  </p>

```mermaid
flowchart LR
    subgraph Ingest["1 · 自动捕获"]
        W["目录监听<br/>落盘防抖与停机补齐"]
        S["定时采集<br/>时区 Cron 与时效校验"]
        A["CI/CD HTTP 推送<br/>单次最高直传 2 GiB"]
    end

    subgraph Core["2 · 锁定与排队"]
        V["文件保险库<br/>去重不可变副本"]
        Q["持久化队列<br/>指数重试与备用渠道"]
    end

    subgraph Stage1["3 · 存储 / 签发链接（可选）"]
        S3["S3 / R2 / MinIO / B2<br/>自动分片上传与预签名链接"]
        DL["内置下载保险库<br/>限时且支持断点续传"]
    end

    subgraph Stage2["4 · 多端投递通知"]
        EM["邮件（5 种）<br/>SMTP · Resend · SendGrid<br/>Mailgun · HTTP Mail"]
        IM["团队群聊（5 种）<br/>Slack · 飞书 · 钉钉<br/>Discord · Telegram"]
        WH["Webhook<br/>JSON · 原始文件流<br/>Multipart + HMAC"]
    end

    W --> V
    S --> V
    A --> V
    V --> Q
    Q --> S3
    Q --> DL
    S3 -->|"自动注入 download_url"| Stage2
    DL -->|"自动注入 download_url"| Stage2
```

  <div class="wp-cta-banner">
    <div class="wp-cta-copy">
      <h2>准备好让脆弱的分发脚本退休了吗？</h2>
      <p>一分钟内通过 Docker 或单二进制启动 Watchpost —— Apache-2.0 开源、完全自托管、为生产可靠交付而生。</p>
    </div>
    <div class="wp-cta-actions">
      <a class="wp-cta-btn wp-cta-btn-brand" href="./guide/quickstart">60 秒快速上手</a>
      <a class="wp-cta-btn wp-cta-btn-alt" href="https://github.com/T4HD3R/watchpost" target="_blank" rel="noreferrer">访问 GitHub 仓库</a>
    </div>
  </div>
</div>
