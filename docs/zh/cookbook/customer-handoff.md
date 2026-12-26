---
description: "限制保留文件的访问，并在不记录分享地址的前提下验证撤销。"
---
# 面向客户的受控交付

限制保留文件的访问，并在不记录分享地址的前提下验证撤销。

## 执行前

设置公开 HTTPS web_origin。通过已批准的密钥管理器提供口令，并通过独立渠道传递。链接只能限制后续请求，不能收回已下载的文件。

## 命令

```sh
watchpost quick-share statement.pdf --ttl 24h --max-downloads 1 --password-env SHARE_PASSWORD
watchpost shares list --status active --json
watchpost shares revoke --id "$SHARE_ID" --dry-run --json
watchpost shares revoke --id "$SHARE_ID" --apply --json
```

## 验证与故障处理

用收件人页面验证：未解锁时不应看到文件名或内容。过期、撤销、次数耗尽是不同状态。哈希校验确认内容一致，不会加密收件人下载后的文件。

[流式协议](../api/streaming-ingest) · [排障手册](../operations/troubleshooting)
