# 离线备份与恢复

先停止所有写入进程，包括旧版本服务与外部 SQLite 工具。目标须位于源目录之外且尚不存在。备份预演只盘点文件和大小；恢复预演逐文件校验内容，两者均不创建目标。

```sh
watchpost backup  --from "$DATA"   --to "$BUNDLE" --dry-run --json
watchpost backup  --from "$DATA"   --to "$BUNDLE" --apply   --json
watchpost restore --from "$BUNDLE" --to "$NEW"    --dry-run --json
watchpost restore --from "$BUNDLE" --to "$NEW"    --apply   --json
```

备份包括 SQLite 及已有 WAL/journal、保留的 blobs、uploads、snapshots 和磁盘上的密钥或初始化令牌。不包含配置文件、环境注入的主密钥、监听目录、外部 S3 对象、TLS 证书与日志，须另行安全保管。清单用于发现损坏，不提供签名或加密。备份权限与生产凭证同级。

恢复从不覆盖已有目标；拒绝使用未完成的目录。先隔离外网，离线执行 `watchpost check --data-dir "$NEW" --json`，再在另一回环端口启动并验证就绪与已知文件。决定如何处理队列后才允许出站，避免重复投递。回滚使用上一版本二进制及升级前匹配的数据副本。
