---
description: "Watchpost 模板引擎与变量参考：沙箱化 Pongo2 变量上下文、邮件可视化积木与 Markdown/HTML 模板、5 平台 IM 统一格式工作台、S3 对象路径模板与 Webhook JSON 模板。"
---

# 消息模板与变量 {#templates-variables}

Watchpost 内置沙箱化 [Pongo2](https://github.com/flosch/pongo2)（类 Jinja2/Django 语法）模板引擎（`internal/composer`），结合 Goldmark GFM Markdown 渲染器及多平台 IM 方言适配器，让你一次编写、多端原生呈现。

## 沙箱安全保障 {#sandbox-guarantees}

模板执行受到严格隔离，杜绝服务端模板注入（SSTI）与内存滥用：

- **禁止文件系统加载**：通过 `denyLoader` 彻底阻断模板读取磁盘文件。
- **禁用危险标签**：编译期即拦截 `include`、`extends`、`ssi`、`import`、`from`、`macro` 与 `lorem`。
- **512 KiB 渲染输出上限**：超出 512 KiB 立即以 `ERR_TEMPLATE_SYNTAX` 中止。
- **URL 与颜色白名单校验**：按钮与 Logo 链接仅允许 `http://`、`https://`（按钮额外允许 `mailto:`）；品牌主题色仅接受 3 位或 6 位 `#hex` 色值。
- **未声明变量实时检测**：预览接口（`POST /api/v1/templates/preview`）会返回 `undeclared_variables` 列表，保存前即可揪出 `{{ file.nam }}` 这类拼写错误。

## 标准模板变量上下文 {#verified-template-variable-context}

所有模板模式均接收 `composer.BuildContext`（`internal/composer/composer.go`）构建的完整变量上下文：

| 变量 | 类型 | 说明 |
| :--- | :--- | :--- |
| `{{ file.name }}` | string | 触发或推送的文件名（例如 `report.pdf`）。 |
| `{{ file.stem }}` | string | 不含扩展名的文件名（例如 `report`）。 |
| `{{ file.ext }}` | string | 含点号的扩展名（例如 `.pdf`）。 |
| `{{ file.relative_path }}` | string | 相对于监听源根目录的 `/` 规范化路径。 |
| `{{ file.path }}` | string | 解析后的路径（目录监听/手动触发有值；HTTP 推送为空）。 |
| `{{ file.size }}` | int64 | 精确字节数。 |
| `{{ file.size_human }}` | string | 人类可读大小（例如 `14.2 MiB`）。 |
| `{{ file.sha256 }}` | string | 十六进制 SHA-256 摘要。 |
| `{{ file.mod_time }}` | string | 按规则时区格式化的修改时间（`2006-01-02 15:04:05 MST`）。 |
| `{{ file.event }}` | string | 触发来源：`created`、`modified`、`manual` 或 `ingest`。 |
| `{{ rule.id }}` | string | 规则 ID。 |
| `{{ rule.name }}` | string | 规则显示名称。 |
| `{{ action.id }}` | string | 动作 ID。 |
| `{{ action.name }}` | string | 动作显示名称。 |
| `{{ delivery.id }}` | string | 投递记录 ID。 |
| `{{ delivery.attempt }}` | int | 当前尝试次数（从 1 开始）。 |
| `{{ delivery.trigger_kind }}` | string | `file_change`、`schedule` 或 `manual`。 |
| `{{ delivery.run_at }}` | string | UTC RFC3339 执行时间。 |
| `{{ delivery.run_at_display }}` | string | 按规则时区格式化的执行时间（`2006-01-02 15:04:05 MST`）。 |
| `{{ delivery.detail_url }}` | string | 配置 `WATCHPOST_WEB_ORIGIN` 后生成的控制台详情链接 `<WATCHPOST_WEB_ORIGIN>/deliveries/<id>`。 |
| `{{ download_url }}` | string | 首个可用的 S3 预签名或内置 `/d/{token}` 下载链接。 |
| `{{ attachments }}` | list | 附件对象列表，包含 `source_name`、`delivered_name`、`size`、`size_human`、`sha256`、`blob_sha256`、`content_type` 与 `download_url`。 |
| `{{ vars.<key> }}` | any | 规则预设 `variables` 与 `/ingest`、`/run` 运行时变量合并后的自定义键值。 |
| `{{ brand.product_name }}` | string | 全局品牌名称（默认 `Watchpost`）。 |
| `{{ brand.logo_url }}` | string | 全局品牌 Logo URL。 |
| `{{ brand.accent_color }}` | string | 全局品牌主题色（默认 `#18181b`）。 |
| `{{ brand.footer_text }}` | string | 全局邮件页脚文案（默认 `Delivered by Watchpost`）。 |

::: tip 遍历多个附件
可在 Markdown、HTML 或 JSON 模板中直接使用 Pongo2 循环语法：

```jinja
{% for att in attachments %}
- **{{ att.delivered_name }}** ({{ att.size_human }}){% if att.download_url %} — [立即下载]({{ att.download_url }}){% endif %}
{% endfor %}
```
:::

## 邮件模板编排模式 {#email-composer-modes}

邮件模板（`category: "email"`）支持三种模式，搭配全局 **品牌设置**（`GET/PUT /api/v1/settings/branding`）与版本历史一键回滚（`GET /api/v1/templates/{id}/revisions`、`POST /api/v1/templates/{id}/rollback`）：

### 1. 可视化积木（`mode: "blocks"`） {#_1-visual-blocks-mode-blocks}

自动输出响应式 600px HTML 邮件卡片与清爽纯文本备选版本，内置 `clean`、`technical`（等宽元数据风格）和 `branded`（顶部品牌色条）三种主题。支持积木类型：

- `header`：`badge`、`title`、`subtitle`
- `markdown`：GFM Markdown 正文 `content`
- `key_value`：`{ label, value }` 属性键值对列表
- `attachments`：`title`（自动列出附件名、大小与下载链接）
- `callout`：`content` + 语义色调 `tone`（`info` | `success` | `warning` | `danger`）
- `button`：`label`、`url`
- `divider`：分隔线
- `footer`：页脚说明 `text`

### 2. Markdown（`mode: "markdown"`） {#_2-markdown-mode-markdown}

在 `markdown_tpl` 中编写支持 Pongo2 变量的 GFM Markdown。Watchpost 自动将其渲染进 600px 精美邮件容器，同时以原始 Markdown 文本作为 `text/plain` 备选正文。

### 3. 自定义 HTML（`mode: "html"`） {#_3-custom-html-mode-html}

在 `html_tpl` 中编写完全自定义 HTML（默认开启 Pongo2 HTML 自动转义），并可在 `text_tpl` 中补充纯文本版本。

::: info 内置开箱模板
首次启动时 Watchpost 会自动预置 3 套内置模板：`file-delivery`（邮件积木）、`scheduled-report`（邮件积木）与 `im-summary-default`（IM 结构化卡片）。内置模板受删除保护，可直接编辑并保留版本历史，也可一键复制（`POST /api/v1/templates/{id}/duplicate`）为独立自定义模板。
:::

## 即时通讯（IM）格式模式 {#instant-messaging-formatting-modes}

5 大 IM 驱动（`slack`、`feishu`、`dingtalk`、`discord`、`telegram`）统一支持以下三种 `format_mode`（可在动作 `target_config` 或模板 `mode` 中设置）：

1. **`structured`（默认推荐）**：将渠道无关的 `StructuredSummary` 编译为各平台原生卡片：
   - **Slack**：Block Kit `header`、`section` 字段（自动按每组 10 字段分页防超限）、`actions` 按钮与 `context`。
   - **飞书（Feishu）**：交互卡片，标题按语义状态着色（`blue` / `green` / `orange` / `red`），搭配 `lark_md` 字段与主操作下载按钮。
   - **钉钉（DingTalk）**：含下载或详情链接时自动输出 `actionCard`（单按钮或多按钮列表），否则输出 `markdown`。
   - **Discord**：带语义色边框的 Rich Embed、内联字段与可点击下载链接。
   - **Telegram**：安全转义 HTML 消息 + `inline_keyboard` 内联跳转按钮。
   - 自由勾选并排序 `summary_fields`（支持 `rule`、`action`、`trigger`、`file_name`、`file_path`、`file_size`、`file_event`、`file_sha256`、`file_mod_time`、`attachments`、`download_url`、`delivery_id`、`attempt`、`run_at`）、设置 `tone` 与卡片标签语言 `locale`（`en` | `zh-CN`）。
2. **`markdown`**：自动把标准 GFM Markdown 翻译为目标平台方言（`DialectSlackMrkdwn`、`DialectFeishu`、`DialectDingTalk`、`DialectTelegramHTML`、`DialectTelegramMDV2` 或 Discord 的 `DialectStandard`），同时完整保护行内代码与围栏代码块不被破坏。
3. **`raw_json`**：渲染 Pongo2 JSON 模板（`json_tpl` 或 `target_config.raw_json_template`），校验输出为合法 JSON 对象后直发平台接口。

在控制台 **消息模板工作台（Format Studio）**（`POST /api/v1/composer/preview`）中，无需发出真实消息即可一键预览 5 大 IM 平台、Webhook 与 S3 路径的最终输出。

## S3 对象路径模板 {#s3-object-key-templates}

S3 动作通过 `target_config.key_template`（默认 `{{ attachment.delivered_name }}` 或 `{{ file.name }}`）结合渠道 `prefix` / 动作 `prefix_override` 生成对象 Key。

除了标准 Pongo2 变量与 `{{ attachment.* }}`（`source_name`、`delivered_name`、`size`、`size_human`、`sha256`、`content_type`）之外，还支持单花括号快捷写法：

- 日期简写（按规则时区）：`{YYYY}`、`{YY}`、`{MM}`、`{DD}`、`{HH}`、`{mm}`、`{ss}`、`{YYYYMMDD}`、`{YYYY-MM-DD}`
- 文件简写：`{file.name}`、`{filename}`、`{file.stem}`、`{file.ext}`

示例：

```text
reports/{YYYY}/{MM}/{DD}/{{ vars.env | default:"prod" }}/{file.stem}-{YYYYMMDD}{file.ext}
```

Watchpost 会自动规范化反斜杠、折叠重复斜杠并拦截任何 `..` 路径穿越段。

## Webhook JSON 模板 {#webhook-json-templates}

Webhook 在 `json_template` 模式下使用 Pongo2 渲染 `json_tpl`（或 `target_config.payload_template`），并在发送前校验 JSON 语法合法性。完整信封格式与验签说明见 [Webhook 渠道文档](/zh/channels/webhook)。
