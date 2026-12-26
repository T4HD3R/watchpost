# 错误码参考

按稳定的 code 分支处理，不要解析本地化 message。

<ErrorCodeExplorer />


| 错误码 | 操作提示 |
| --- | --- |
| `ERR_ATTACHMENT_EXPIRED` | 匹配到的文件修改时间过早，超出了时效要求。 |
| `ERR_ATTACHMENT_MISSING` | 未找到必需的附件文件。 |
| `ERR_ATTACHMENT_TOO_LARGE` | 附件体积超出系统允许的上限。 |
| `ERR_CHANNEL_CONFIG` | 渠道配置不完整或格式无效。 |
| `ERR_CHANNEL_DISABLED` | 目标渠道处于停用状态，请先启用后再重试。 |
| `ERR_CHANNEL_NOT_FOUND` | 指定的渠道已不存在。 |
| `ERR_CONFLICT` | 存在冲突记录，或该操作被安全规则拦截。 |
| `ERR_DELIVERY_PERMANENT` | 目标服务拒绝了本次发送请求。 |
| `ERR_DELIVERY_TRANSIENT` | 目标服务暂时不可用，系统可稍后重试。 |
| `ERR_FORBIDDEN` | 当前角色无权执行此操作。 |
| `ERR_INTERNAL` | 请求未能完成，请检查服务端日志后重试。 |
| `ERR_NOT_FOUND` | 未找到目标记录，请刷新列表后重试。 |
| `ERR_OIDC_FAILED` | 身份提供商校验失败，请检查 OIDC 配置后重试。 |
| `ERR_PATH_OUTSIDE_SANDBOX` | 路径超出服务端配置的允许监听根目录范围。 |
| `ERR_RATE_LIMITED` | 尝试过于频繁，请稍候再试。 |
| `ERR_SSRF_BLOCKED` | 出于安全限制，不允许访问内网或受保护地址。 |
| `ERR_STAGE_DEPENDENCY_FAILED` | 由于前置存储上传未成功，已自动跳过本次通知。 |
| `ERR_TEMPLATE_SYNTAX` | 模板语法编译失败。 |
| `ERR_TRANSFER_BUSY` | 传输名额已满，请按服务器建议的等待时间重试。 |
| `ERR_UNAUTHORIZED` | 会话已过期或凭据无效，请重新登录。 |
| `ERR_VALIDATION` | 请检查高亮字段并修正无效输入。 |
