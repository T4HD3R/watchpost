export type StudioDriver =
  | "slack"
  | "discord"
  | "telegram"
  | "dingtalk"
  | "feishu"
  | "webhook"
  | "s3";

export type ImPreviewDriver = "slack" | "feishu" | "dingtalk" | "discord" | "telegram";

export const IM_DRIVERS: ImPreviewDriver[] = ["slack", "feishu", "dingtalk", "discord", "telegram"];

export function isImDriver(driver: StudioDriver): driver is ImPreviewDriver {
  return (IM_DRIVERS as string[]).includes(driver);
}

export const ALL_SUMMARY_FIELD_KEYS = [
  "file_name",
  "file_size",
  "rule",
  "trigger",
  "file_event",
  "file_sha256",
  "file_mod_time",
  "delivery_id",
  "attachments",
  "download_url",
] as const;

export const DEFAULT_SUMMARY_FIELDS: string[] = [
  "file_name",
  "file_size",
  "rule",
  "file_event",
  "attachments",
  "download_url",
];

const LEGACY_SUMMARY_FIELD_ALIASES: Record<string, string> = {
  file: "file_name",
  size: "file_size",
  event: "file_event",
  sha256: "file_sha256",
  mod_time: "file_mod_time",
};

export function normalizeSummaryFields(fields: readonly string[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const raw of fields) {
    const canonical = LEGACY_SUMMARY_FIELD_ALIASES[raw] ?? raw;
    if (canonical && !seen.has(canonical)) {
      seen.add(canonical);
      out.push(canonical);
    }
  }
  return out;
}

export const S3_DATE_TOKENS: { token: string; example: string }[] = [
  { token: "{YYYY}", example: "2026" },
  { token: "{MM}", example: "11" },
  { token: "{DD}", example: "23" },
  { token: "{file.name}", example: "report.pdf" },
];

export const DEFAULT_IM_MARKDOWN = `# {{ rule.name }}

**{{ file.name }}** (\`{{ file.size_human }}\`)

- {{ file.relative_path }}
- {{ file.event }}
- {{ vars.environment }}`;

export const DEFAULT_IM_RAW_JSON: Record<ImPreviewDriver, string> = {
  slack: JSON.stringify(
    {
      text: "[{{ rule.name }}] {{ file.name }}",
      blocks: [
        {
          type: "section",
          text: {
            type: "mrkdwn",
            text: "*{{ rule.name }}*\n`{{ file.name }}` ({{ file.size_human }})",
          },
        },
      ],
    },
    null,
    2,
  ),
  discord: JSON.stringify(
    {
      content: "**{{ file.name }}** — **{{ rule.name }}**",
      embeds: [
        {
          title: "{{ file.name }}",
          description: "{{ file.size_human }} · {{ delivery.id }}",
          color: 1597542,
        },
      ],
    },
    null,
    2,
  ),
  telegram: JSON.stringify(
    {
      parse_mode: "HTML",
      text: "<b>{{ rule.name }}</b>\n<code>{{ file.name }}</code> ({{ file.size_human }})",
    },
    null,
    2,
  ),
  dingtalk: JSON.stringify(
    {
      msgtype: "markdown",
      markdown: {
        title: "{{ rule.name }}",
        text: "### {{ rule.name }}\n- `{{ file.name }}`  \n- {{ file.size_human }}",
      },
    },
    null,
    2,
  ),
  feishu: JSON.stringify(
    {
      msg_type: "interactive",
      card: {
        header: {
          title: { tag: "plain_text", content: "{{ rule.name }}" },
          template: "blue",
        },
        elements: [
          {
            tag: "markdown",
            content: "**{{ file.name }}** ({{ file.size_human }})",
          },
        ],
      },
    },
    null,
    2,
  ),
};

export const DEFAULT_WEBHOOK_JSON = JSON.stringify(
  {
    event: "artifact.dispatched",
    delivery_id: "{{ delivery.id }}",
    rule: "{{ rule.name }}",
    file: {
      name: "{{ file.name }}",
      relative_path: "{{ file.relative_path }}",
      size_bytes: "{{ file.size }}",
      sha256: "{{ file.sha256 }}",
    },
    download_url: "{{ download_url }}",
    environment: "{{ vars.environment }}",
  },
  null,
  2,
);

export const DEFAULT_S3_KEY_TEMPLATE = "{YYYY}/{MM}/{file.name}";

export const DIALECT_NAMES: Record<ImPreviewDriver, string> = {
  slack: "Slack mrkdwn",
  discord: "Discord Markdown",
  telegram: "Telegram HTML",
  dingtalk: "DingTalk Markdown",
  feishu: "Feishu lark_md",
};
