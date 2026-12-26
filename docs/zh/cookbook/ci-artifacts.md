---
description: "使用单规则凭据投递构建物，并在中断后续传同一个普通文件。"
---
# 分发大型 CI 制品

使用单规则凭据投递构建物，并在中断后续传同一个普通文件。

## 执行前

CI 中固定已核验版本的二进制。将 WATCHPOST_URL 和绑定发布规则的 ingest-only WATCHPOST_CLIENT_TOKEN 放入 CI 密钥库。不要上传整个构建工作目录。

## 命令

```sh
watchpost push ./dist/release.tar --rule "$RULE_ID" --dry-run --json
watchpost push ./dist/release.tar --rule "$RULE_ID" --json
# 仅在中断后执行，使用刚才报告的会话 ID
watchpost push ./dist/release.tar --rule "$RULE_ID" --resume "$UPLOAD_ID" --json
```

## 验证与故障处理

超过 16 MiB 时，CLI 声明长度和 SHA-256，分块发送并核对持久化偏移。文件变更、会话过期、哈希不符时应重新创建会话。下游失败应诊断投递，而不是重复上传。

[流式协议](../api/streaming-ingest) · [排障手册](../operations/troubleshooting)
