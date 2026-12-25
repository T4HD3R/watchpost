---
title: Watchpost 运维手册
description: 安装、验证并运维自托管文件与产物交付网关。
aside: false
---
# Watchpost

从目录、定时任务或 CI 接收文件，保留内容副本，按规则投递到指定通道。每次投递的来源、状态与重试记录都可追溯。

## 本地启动

将二进制放入 PATH，然后运行：

```sh
watchpost serve --addr 127.0.0.1:8080
```

打开 **http://127.0.0.1:8080** 创建管理员。另开终端执行 `watchpost status --json` 检查就绪状态。部署到服务器请阅读[生产部署](./operations/deployment)。

| 目标 | 入口 |
| --- | --- |
| 完成首次文件投递 | [快速开始](./guide/quickstart) · [通道列表](./channels/overview) |
| 分发 CI 产物或向客户交付 | [流式接入](./api/streaming-ingest) · [收件人链接](./guide/signed-downloads) |
| 理解重启、备份与恢复 | [架构](./guide/architecture) · [恢复手册](./operations/recovery) |
| 排查未送达的文件 | [故障排查](./operations/troubleshooting) · [指标](./operations/observability) |
| 接入运维自动化 | [HTTP API](./api/reference) · [CLI](./api/cli) · [Agent 运维](./operations/agent) |

## 给 AI 的一句话

> 读取与本机 Watchpost 二进制同版本的运维 Skill；校验配置，绑定回环地址启动，探测就绪状态，汇报结果但不要输出密钥。变更先预演，签发链接或更改凭证前必须核对授权范围。

[Agent 运维指南](./operations/agent) 区分了本地检查、在线探测与会写入状态的命令。
