---
description: "将已验证的一致性数据库备份直接投递，不引入新的常驻服务。"
---
# 推送数据库备份

将已验证的一致性数据库备份直接投递，不引入新的常驻服务。

## 执行前

使用数据库原生备份工具得到一致性导出，不要直接读取正在写入的数据目录或其中的密钥。HTTP 接收成功不代表备份可恢复。

## 命令

```sh
watchpost push backup.dump --name ledger.dump --rule "$RULE_ID" --dry-run --json
watchpost push backup.dump --name ledger.dump --rule "$RULE_ID" --json
```

## 验证与故障处理

保留投递 ID，在隔离环境执行恢复。新备份通过恢复验证后再淘汰上一份；任务失败时不要清理本地备份。

[流式协议](../api/streaming-ingest) · [排障手册](../operations/troubleshooting)
