---
description: "在每个独立节点预演期望状态，拒绝过期计划。"
---
# 多实例声明式同步

在每个独立节点预演期望状态，拒绝过期计划。

## 执行前

每个实例使用各自的域名、SQLite 数据目录和加密密钥，禁止多个副本共享数据目录。固定清单版本并确认范围；省略资源不触发删除。

## 命令

```sh
watchpost export -o before.yaml
watchpost diff -f desired.yaml --json
watchpost apply -f desired.yaml --plan-hash "$REVIEWED_PLAN_HASH" --apply --json
watchpost diff -f desired.yaml --json
```

## 验证与故障处理

服务端配置版本变更会使计划失效，即使文件未改也应重新预演。不要跨环境复用哈希。回滚时从 before.yaml 重新预演，再检查就绪与一条获准的受控投递。

[流式协议](../api/streaming-ingest) · [排障手册](../operations/troubleshooting)
