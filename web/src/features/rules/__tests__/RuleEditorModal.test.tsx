import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Schemas } from "@/api/client";
import { AppToastProvider } from "@/components/watchpost/ToastBridge";
import type { ActionDraft } from "../RuleActionCard";
import { draftToRuleAction, RuleEditorModal } from "../RuleEditorModal";
import { RuleRunModal } from "../RuleRunModal";

type Channel = Schemas["Channel"];
type Rule = Schemas["Rule"];

const S3_CHANNEL: Channel = {
  id: "ch_s3",
  name: "Archive S3",
  category: "storage",
  driver: "s3",
  enabled: true,
  is_default: false,
  rate_limit_per_minute: 0,
  consecutive_failures: 0,
  config: { bucket: "exports-prod", prefix: "daily" },
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

const EMAIL_CHANNEL: Channel = {
  id: "ch_email",
  name: "Finance SMTP",
  category: "email",
  driver: "smtp",
  enabled: true,
  is_default: true,
  rate_limit_per_minute: 0,
  consecutive_failures: 0,
  config: {},
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={qc}>
      <AppToastProvider>{ui}</AppToastProvider>
    </QueryClientProvider>
  );
}

describe("RuleEditorModal & draftToRuleAction", () => {
  it("preserves unedited rawTargetConfig keys when saving an action", () => {
    const draft: ActionDraft = {
      localId: "act_1",
      name: "Notify",
      enabled: true,
      channel_id: EMAIL_CHANNEL.id,
      fallback_channel_id: "",
      template_id: "",
      rawTargetConfig: { custom_header: "X-Keep-Me", priority_hint: 42 },
      to: "ops@example.org",
      cc: "",
      bcc: "audit@example.org",
      reply_to: "",
      attach_triggered_file: true,
      payload_mode: "envelope",
      url_override: "",
      format_mode: "structured",
      im_target: "",
      im_thread: "",
      upload_attachments: false,
      include_download_link: true,
      key_template: "",
      prefix_override: "",
      storage_class: "",
      presign_ttl_seconds: 604800,
      attachment_rules: [],
      max_attempts: 5,
      base_seconds: 15,
      multiplier: 2,
      max_seconds: 1800,
      fallback_after: 0,
    };

    const action = draftToRuleAction(draft, 0, EMAIL_CHANNEL);
    expect(action.target_config?.custom_header).toBe("X-Keep-Me");
    expect(action.target_config?.priority_hint).toBe(42);
    expect(action.target_config?.bcc).toEqual(["audit@example.org"]);
    expect(action.target_config?.attach_triggered_file).toBe(true);
  });

  it("uses empty path_pattern default on new rules and shows Two-Stage banner when S3 + Email coexist", () => {
    const twoStageRule: Rule = {
      id: "rule_1",
      name: "Daily Export",
      enabled: true,
      trigger_kind: "schedule",
      watch_source_id: "ws_1",
      cron_expression: "0 9 * * *",
      timezone: "Asia/Shanghai",
      actions: [
        {
          id: "a1",
          position: 0,
          enabled: true,
          channel_id: S3_CHANNEL.id,
          attachment_rules: [{ pattern: "*.pdf", required: true, max_age_minutes: 60 }],
        },
        {
          id: "a2",
          position: 1,
          enabled: true,
          channel_id: EMAIL_CHANNEL.id,
          attachment_rules: [],
        },
      ],
    };

    render(
      wrap(
        <RuleEditorModal
          open
          onClose={vi.fn()}
          editing={twoStageRule}
          channels={[S3_CHANNEL, EMAIL_CHANNEL]}
          watchSources={[
            {
              id: "ws_1",
              name: "Exports",
              path: "/watch/exports",
              recursive: true,
              ignore_hidden: true,
              events: ["created", "modified"],
              include_globs: [],
              exclude_globs: [],
              settle_seconds: 5,
              enabled: true,
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
          ]}
          templates={[]}
        />,
      ),
    );

    // Two-Stage Store -> Notify banner is visible
    expect(screen.getByText(/Two-stage delivery/i)).toBeInTheDocument();
    // Schedule rule auto-expands attachment rules showing required & max_age_minutes
    expect(screen.getByText(/Fail if missing/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/Max file age/i)).toHaveValue(60);
    // Live S3 object key preview is shown
    expect(screen.getByText(/s3:\/\/exports-prod\/daily\//)).toBeInTheDocument();
  });

  it("starts new file_change rules with an empty glob filter instead of legacy regex", () => {
    render(
      wrap(
        <RuleEditorModal
          open
          onClose={vi.fn()}
          editing={null}
          channels={[EMAIL_CHANNEL]}
          watchSources={[]}
          templates={[]}
        />,
      ),
    );

    const patternInput = screen.getByLabelText(/File path filter/i);
    expect(patternInput).toHaveValue("");
  });

  it("hides Channel/Chat ID on Slack webhook channels and shows honest hint on 0-rule schedule", () => {
    const slackWebhook: Channel = {
      id: "ch_slack_wh",
      name: "Ops Slack Webhook",
      category: "im",
      driver: "slack",
      enabled: true,
      is_default: false,
      rate_limit_per_minute: 0,
      consecutive_failures: 0,
      config: { webhook_url: "https://hooks.slack.com/services/T/B/X" },
      created_at: "2026-01-01T00:00:00Z",
      updated_at: "2026-01-01T00:00:00Z",
    };

    const schedRule: Rule = {
      id: "rule_sched_0",
      name: "Empty Schedule",
      enabled: true,
      trigger_kind: "schedule",
      watch_source_id: "ws_1",
      cron_expression: "0 9 * * *",
      timezone: "UTC",
      actions: [
        {
          id: "a1",
          position: 0,
          enabled: true,
          channel_id: slackWebhook.id,
          attachment_rules: [],
        },
      ],
    };

    render(
      wrap(
        <RuleEditorModal
          open
          onClose={vi.fn()}
          editing={schedRule}
          channels={[slackWebhook]}
          watchSources={[
            {
              id: "ws_1",
              name: "Exports",
              path: "/watch/exports",
              recursive: true,
              ignore_hidden: true,
              events: ["created", "modified"],
              include_globs: [],
              exclude_globs: [],
              settle_seconds: 5,
              enabled: true,
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
          ]}
          templates={[]}
        />,
      ),
    );

    expect(screen.queryByLabelText(/Channel or chat ID/i)).not.toBeInTheDocument();
    expect(screen.getByText(/Add at least one attachment rule/i)).toBeInTheDocument();
  });

  it("blocks empty upload submission in RuleRunModal with an inline validation error", async () => {
    const user = userEvent.setup();
    const rule: Rule = {
      id: "rule_manual",
      name: "Manual Ingest",
      enabled: true,
      trigger_kind: "manual",
      actions: [{ id: "a1", position: 0, enabled: true, channel_id: EMAIL_CHANNEL.id }],
    };

    render(wrap(<RuleRunModal rule={rule} channels={[EMAIL_CHANNEL]} onClose={vi.fn()} />));

    await user.click(screen.getByRole("button", { name: /Send now/i }));
    expect(await screen.findByText(/Choose a local file to upload/i)).toBeInTheDocument();
  });

  it("exposes include_download_link switch on Webhook actions and preserves rawTargetConfig", () => {
    const webhookChannel: Channel = {
      id: "ch_wh",
      name: "Ingest Webhook",
      category: "webhook",
      driver: "webhook",
      enabled: true,
      is_default: false,
      rate_limit_per_minute: 0,
      consecutive_failures: 0,
      config: { url: "https://hooks.example.org/ingest" },
      created_at: "2026-01-01T00:00:00Z",
      updated_at: "2026-01-01T00:00:00Z",
    };

    const draft: ActionDraft = {
      localId: "act_wh",
      name: "Notify Webhook",
      enabled: true,
      channel_id: webhookChannel.id,
      fallback_channel_id: "",
      template_id: "",
      rawTargetConfig: { headers: { "X-Custom": "1" } },
      to: "",
      cc: "",
      bcc: "",
      reply_to: "",
      attach_triggered_file: true,
      payload_mode: "envelope",
      url_override: "",
      format_mode: "structured",
      im_target: "",
      im_thread: "",
      upload_attachments: false,
      include_download_link: true,
      key_template: "",
      prefix_override: "",
      storage_class: "",
      presign_ttl_seconds: 604800,
      attachment_rules: [],
      max_attempts: 5,
      base_seconds: 15,
      multiplier: 2,
      max_seconds: 1800,
      fallback_after: 0,
    };

    const saved = draftToRuleAction(draft, 0, webhookChannel);
    expect(saved.target_config?.include_download_link).toBe(true);
    expect(saved.target_config?.headers).toEqual({ "X-Custom": "1" });

    render(
      wrap(
        <RuleEditorModal
          open
          onClose={vi.fn()}
          editing={null}
          channels={[webhookChannel]}
          watchSources={[]}
          templates={[]}
        />,
      ),
    );

    const toggle = screen.getByRole("switch", { name: /Include signed download link/i });
    expect(toggle).toHaveAttribute("aria-checked", "false");
  });

  it("fills cron expression when clicking schedule quick preset buttons", async () => {
    const user = userEvent.setup();
    const schedRule: Rule = {
      id: "rule_cron_presets",
      name: "Scheduled Report",
      enabled: true,
      trigger_kind: "schedule",
      watch_source_id: "",
      cron_expression: "0 9 * * 1-5",
      timezone: "UTC",
      actions: [{ id: "a1", position: 0, enabled: true, channel_id: EMAIL_CHANNEL.id }],
    };

    render(
      wrap(
        <RuleEditorModal
          open
          onClose={vi.fn()}
          editing={schedRule}
          channels={[EMAIL_CHANNEL]}
          watchSources={[]}
          templates={[]}
        />,
      ),
    );

    const cronInput = screen.getByLabelText(/Schedule \(Cron\)/i);
    expect(cronInput).toHaveValue("0 9 * * 1-5");

    await user.click(screen.getByRole("button", { name: /^Hourly$/i }));
    expect(cronInput).toHaveValue("0 * * * *");

    await user.click(screen.getByRole("button", { name: /Monthly 1st 09:00/i }));
    expect(cronInput).toHaveValue("0 9 1 * *");
  });
});
