# 声明式 GitOps

管理端把 `watch_sources`、`channels`、`templates`、`rules` 在同一个 SQLite 事务中写入。规则和渠道以名称对应，模板使用稳定 `key`。不删除未出现在清单中的资源。现有数据先离线备份。

```yaml
apiVersion: watchpost.dev/v1
watch_sources:
  - name: reports
    path: /srv/reports
    recursive: false
    enabled: false
```

先创建并授权该目录为 watch_root。使用管理员凭据执行 `watchpost diff -f desired.yaml --json`，核对每个资源的 create/update 与当前 revision。批准后用 `watchpost apply -f desired.yaml --apply --plan-hash "$HASH" --json`。409 表示配置已变化；重新读取、预演，不要只重发原哈希。

对驱动声明的秘密字段使用 `${ENV:WATCHPOST_GITOPS_SECRET_NAME}`。这些引用只能指向实例显式配置、具有该前缀的服务进程环境变量。不要把真实凭据提交到仓库。GitOps 不能用任意环境变量访问数据库主密钥或进程令牌。

`watchpost export -o before.yaml` 拒绝覆盖已有文件。用独立目录保存版本化备份。回滚配置时把之前导出的清单重新预演并应用；不要将此导出替代 SQLite、CAS 和密钥的完整冷备份。

Webhook 的完整端点（`config.url`）也必须引用专用环境变量；带令牌的 URL 可能把秘密藏在路径或查询参数。旧数据库中的端点仍然可用，但以前生成的备份不会自动脱敏。升级后重新录入并轮换旧端点；认证信息只放在驱动指定的秘密字段，不要放在规则变量、`url_override` 或静态请求头中。
