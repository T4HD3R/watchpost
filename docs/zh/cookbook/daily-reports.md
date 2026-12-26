---
description: "区分报表未生成、渠道投递失败与队列阻塞。"
---
# 验证每日报表是否送达

区分报表未生成、渠道投递失败与队列阻塞。

## 执行前

配置明确的时区、预期文件名和截止时间。同时检查输入事件与最终投递；队列为空并不能证明报表已经生成。

## 命令

```sh
watchpost events list --limit 25 --json
watchpost deliveries list --rule "$RULE_ID" --limit 25 --json
watchpost deliveries diagnose --id "$DELIVERY_ID" --json
```

## 验证与故障处理

没有匹配事件时，先核对生成端、挂载和目录权限。渠道失败时核验凭据，先预演单条重试再批量处理。只在业务截止时间过后才触发缺报提醒。

[流式协议](../api/streaming-ingest) · [排障手册](../operations/troubleshooting)
