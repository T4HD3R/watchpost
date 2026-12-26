export type ChannelDriver =
  | "smtp"
  | "resend"
  | "sendgrid"
  | "mailgun"
  | "http_mail"
  | "webhook"
  | "slack"
  | "discord"
  | "telegram"
  | "dingtalk"
  | "feishu"
  | "s3";

export type ChannelCategory = "email" | "webhook" | "im" | "storage";

export interface DriverFieldSpec {
  key: string;
  type: "text" | "password" | "url" | "number" | "boolean" | "select";
  required?: boolean;
  primary?: boolean;
  secret?: boolean;
  placeholder?: string;
  defaultValue?: string | number | boolean;
  options?: { value: string; label: string }[];
  when?: (config: Record<string, unknown>) => boolean;
}

export interface DriverSchema {
  driver: ChannelDriver;
  category: ChannelCategory;
  fields: DriverFieldSpec[];
}

export function isPrimaryDriverField(field: DriverFieldSpec): boolean {
  return field.primary ?? Boolean(field.required || field.type === "select");
}

export function splitDriverFields(
  schema: DriverSchema,
  config: Record<string, unknown>,
): { primaryFields: DriverFieldSpec[]; optionalFields: DriverFieldSpec[] } {
  const visibleFields = schema.fields.filter((f) => !f.when || f.when(config));
  return {
    primaryFields: visibleFields.filter(isPrimaryDriverField),
    optionalFields: visibleFields.filter((f) => !isPrimaryDriverField(f)),
  };
}

export const DRIVER_SCHEMAS: Record<ChannelDriver, DriverSchema> = {
  smtp: {
    driver: "smtp",
    category: "email",
    fields: [
      { key: "host", type: "text", required: true, primary: true, placeholder: "smtp.example.org" },
      { key: "port", type: "number", primary: true, defaultValue: 587, placeholder: "587" },
      { key: "username", type: "text", primary: true, placeholder: "relay@example.org" },
      { key: "password", type: "password", primary: true, secret: true },
      { key: "from_address", type: "text", primary: true, placeholder: "watchpost@example.org" },
      { key: "from_name", type: "text", placeholder: "Watchpost" },
      { key: "starttls", type: "boolean", primary: true, defaultValue: true },
      { key: "use_ssl", type: "boolean", primary: true, defaultValue: false },
      { key: "timeout_seconds", type: "number", defaultValue: 30 },
    ],
  },
  resend: {
    driver: "resend",
    category: "email",
    fields: [
      { key: "api_key", type: "password", required: true, secret: true, placeholder: "re_..." },
      { key: "from_address", type: "text", primary: true, placeholder: "alerts@example.org" },
      { key: "from_name", type: "text", placeholder: "Watchpost" },
      { key: "endpoint", type: "url", placeholder: "https://api.resend.com/emails" },
      { key: "timeout_seconds", type: "number", defaultValue: 30 },
    ],
  },
  sendgrid: {
    driver: "sendgrid",
    category: "email",
    fields: [
      { key: "api_key", type: "password", required: true, secret: true, placeholder: "SG...." },
      { key: "from_address", type: "text", primary: true, placeholder: "alerts@example.org" },
      { key: "from_name", type: "text", placeholder: "Watchpost" },
      { key: "endpoint", type: "url", placeholder: "https://api.sendgrid.com/v3/mail/send" },
      { key: "timeout_seconds", type: "number", defaultValue: 30 },
    ],
  },
  mailgun: {
    driver: "mailgun",
    category: "email",
    fields: [
      { key: "domain", type: "text", required: true, placeholder: "mg.example.org" },
      { key: "api_key", type: "password", required: true, secret: true },
      { key: "from_address", type: "text", primary: true, placeholder: "watchpost@mg.example.org" },
      { key: "from_name", type: "text", placeholder: "Watchpost" },
      { key: "endpoint", type: "url", placeholder: "https://api.mailgun.net" },
      { key: "timeout_seconds", type: "number", defaultValue: 30 },
    ],
  },
  http_mail: {
    driver: "http_mail",
    category: "email",
    fields: [
      {
        key: "endpoint",
        type: "url",
        required: true,
        placeholder: "https://mail-gateway.example.org/send",
      },
      { key: "api_key", type: "password", primary: true, secret: true },
      { key: "from_address", type: "text", primary: true, placeholder: "watchpost@example.org" },
      { key: "auth_header_name", type: "text", placeholder: "X-API-Key" },
      { key: "auth_header_value", type: "password", secret: true },
      { key: "from_name", type: "text", placeholder: "Watchpost" },
      { key: "timeout_seconds", type: "number", defaultValue: 30 },
    ],
  },
  webhook: {
    driver: "webhook",
    category: "webhook",
    fields: [
      {
        key: "url",
        type: "password",
        secret: true,
        required: true,
        placeholder: "https://hooks.example.org/ingest",
      },
      {
        key: "method",
        type: "select",
        defaultValue: "POST",
        options: [
          { value: "POST", label: "POST" },
          { value: "PUT", label: "PUT" },
          { value: "PATCH", label: "PATCH" },
        ],
      },
      {
        key: "auth_type",
        type: "select",
        defaultValue: "none",
        options: [
          { value: "none", label: "channels.authTypes.none" },
          { value: "bearer", label: "channels.authTypes.bearer" },
          { value: "basic", label: "channels.authTypes.basic" },
          { value: "header", label: "channels.authTypes.header" },
          { value: "hmac", label: "channels.authTypes.hmac" },
          { value: "oauth2", label: "channels.authTypes.oauth2" },
        ],
      },
      {
        key: "bearer_token",
        type: "password",
        primary: true,
        secret: true,
        when: (cfg) => cfg.auth_type === "bearer",
      },
      {
        key: "basic_username",
        type: "text",
        primary: true,
        when: (cfg) => cfg.auth_type === "basic",
      },
      {
        key: "basic_password",
        type: "password",
        primary: true,
        secret: true,
        when: (cfg) => cfg.auth_type === "basic",
      },
      {
        key: "header_name",
        type: "text",
        primary: true,
        placeholder: "X-Webhook-Token",
        when: (cfg) => cfg.auth_type === "header",
      },
      {
        key: "header_value",
        type: "password",
        primary: true,
        secret: true,
        when: (cfg) => cfg.auth_type === "header",
      },
      {
        key: "hmac_secret",
        type: "password",
        primary: true,
        secret: true,
        when: (cfg) => cfg.auth_type === "hmac",
      },
      {
        key: "oauth2_token_url",
        type: "url",
        required: true,
        placeholder: "https://auth.example.org/oauth/token",
        when: (cfg) => cfg.auth_type === "oauth2",
      },
      {
        key: "oauth2_client_id",
        type: "text",
        required: true,
        when: (cfg) => cfg.auth_type === "oauth2",
      },
      {
        key: "oauth2_client_secret",
        type: "password",
        primary: true,
        secret: true,
        when: (cfg) => cfg.auth_type === "oauth2",
      },
      {
        key: "oauth2_scopes",
        type: "text",
        placeholder: "deliveries:write",
        when: (cfg) => cfg.auth_type === "oauth2",
      },
      { key: "timeout_seconds", type: "number", defaultValue: 30 },
    ],
  },
  slack: {
    driver: "slack",
    category: "im",
    fields: [
      {
        key: "webhook_url",
        type: "password",
        primary: true,
        secret: true,
        placeholder: "https://hooks.slack.com/services/...",
      },
      { key: "bot_token", type: "password", primary: true, secret: true, placeholder: "xoxb-..." },
      { key: "default_channel", type: "text", placeholder: "C01234567" },
      { key: "timeout_seconds", type: "number", defaultValue: 15 },
    ],
  },
  discord: {
    driver: "discord",
    category: "im",
    fields: [
      {
        key: "webhook_url",
        type: "password",
        required: true,
        secret: true,
        placeholder: "https://discord.com/api/webhooks/...",
      },
      { key: "username", type: "text", placeholder: "Watchpost" },
      { key: "timeout_seconds", type: "number", defaultValue: 20 },
    ],
  },
  telegram: {
    driver: "telegram",
    category: "im",
    fields: [
      {
        key: "bot_token",
        type: "password",
        required: true,
        secret: true,
        placeholder: "123456:ABC-DEF...",
      },
      { key: "default_chat_id", type: "text", primary: true, placeholder: "-1001234567890" },
      {
        key: "parse_mode",
        type: "select",
        primary: false,
        defaultValue: "HTML",
        options: [
          { value: "HTML", label: "HTML" },
          { value: "MarkdownV2", label: "MarkdownV2" },
        ],
      },
      { key: "disable_notification", type: "boolean", defaultValue: false },
      { key: "api_base_url", type: "url", placeholder: "https://api.telegram.org" },
      { key: "timeout_seconds", type: "number", defaultValue: 20 },
    ],
  },
  dingtalk: {
    driver: "dingtalk",
    category: "im",
    fields: [
      {
        key: "webhook_url",
        type: "password",
        required: true,
        secret: true,
        placeholder: "https://oapi.dingtalk.com/robot/send?access_token=...",
      },
      { key: "secret", type: "password", primary: true, secret: true, placeholder: "SEC..." },
      { key: "timeout_seconds", type: "number", defaultValue: 15 },
    ],
  },
  feishu: {
    driver: "feishu",
    category: "im",
    fields: [
      {
        key: "webhook_url",
        type: "password",
        required: true,
        secret: true,
        placeholder: "https://open.feishu.cn/open-apis/bot/v2/hook/...",
      },
      { key: "secret", type: "password", primary: true, secret: true },
      { key: "timeout_seconds", type: "number", defaultValue: 15 },
    ],
  },
  s3: {
    driver: "s3",
    category: "storage",
    fields: [
      { key: "bucket", type: "text", required: true, placeholder: "artifacts-archive" },
      { key: "region", type: "text", required: true, placeholder: "channels.regionPlaceholder" },
      { key: "endpoint", type: "url", primary: true, placeholder: "https://s3.example.org" },
      { key: "access_key_id", type: "text", required: true },
      { key: "secret_access_key", type: "password", required: true, secret: true },
      { key: "session_token", type: "password", secret: true },
      { key: "prefix", type: "text", placeholder: "watchpost/" },
      { key: "storage_class", type: "text", placeholder: "STANDARD" },
      { key: "acl", type: "text", placeholder: "private" },
      { key: "force_path_style", type: "boolean", defaultValue: false },
      { key: "timeout_seconds", type: "number", defaultValue: 60 },
    ],
  },
};

export const DRIVER_LIST: ChannelDriver[] = [
  "smtp",
  "resend",
  "sendgrid",
  "mailgun",
  "http_mail",
  "webhook",
  "slack",
  "discord",
  "telegram",
  "dingtalk",
  "feishu",
  "s3",
];

export function defaultConfigForDriver(driver: ChannelDriver): Record<string, unknown> {
  const schema = DRIVER_SCHEMAS[driver];
  const cfg: Record<string, unknown> = {};
  for (const field of schema.fields) {
    if (field.defaultValue !== undefined) {
      cfg[field.key] = field.defaultValue;
    }
  }
  return cfg;
}
