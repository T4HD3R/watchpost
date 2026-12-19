import {
  ArrowDown,
  ArrowUp,
  ChevronDown,
  ExternalLink,
  Paperclip,
  Plus,
  Trash2,
} from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import type { Schemas } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { ChannelBrandIcon } from "@/components/watchpost/ChannelBrandIcon";
import { FormField, LabeledSwitch, OptionSelect } from "@/components/watchpost/FormControls";
import { S3_DATE_TOKENS } from "@/features/templates/studioPresets";

type Channel = Schemas["Channel"];
type ContentTemplate = Schemas["ContentTemplate"];
type AttachmentRule = Schemas["AttachmentRule"];

export interface ActionDraft {
  localId: string;
  id?: string;
  name: string;
  enabled: boolean;
  channel_id: string;
  fallback_channel_id: string;
  template_id: string;
  /** Preserves unedited keys from existing target_config on save. */
  rawTargetConfig?: Record<string, unknown>;
  to: string;
  cc: string;
  bcc: string;
  reply_to: string;
  attach_triggered_file: boolean;
  payload_mode: string;
  url_override: string;
  format_mode: string;
  im_target: string;
  im_thread: string;
  upload_attachments: boolean;
  include_download_link: boolean;
  key_template: string;
  prefix_override: string;
  storage_class: string;
  presign_ttl_seconds: number;
  attachment_rules: AttachmentRule[];
  max_attempts: number;
  base_seconds: number;
  multiplier: number;
  max_seconds: number;
  fallback_after: number;
}

export interface RuleActionCardProps {
  action: ActionDraft;
  index: number;
  total: number;
  triggerKind?: "file_change" | "schedule" | "manual";
  channel?: Channel;
  channels: Channel[];
  templates: ContentTemplate[];
  onChange: (patch: Partial<ActionDraft>) => void;
  onMove: (delta: -1 | 1) => void;
  onRemove: () => void;
  onAddAttachment: () => void;
  onUpdateAttachment: (attIdx: number, patch: Partial<AttachmentRule>) => void;
  onRemoveAttachment: (attIdx: number) => void;
}

function previewS3Key(
  bucket: string,
  prefix: string,
  keyTemplate: string,
  sampleName = "report.pdf",
): string {
  const now = new Date();
  const yyyy = String(now.getFullYear());
  const mm = String(now.getMonth() + 1).padStart(2, "0");
  const dd = String(now.getDate()).padStart(2, "0");
  const tpl = (keyTemplate.trim() || "{YYYY}/{MM}/{file.name}")
    .replaceAll("{YYYY}", yyyy)
    .replaceAll("{MM}", mm)
    .replaceAll("{DD}", dd)
    .replaceAll("{file.name}", sampleName)
    .replaceAll("{{ file.name }}", sampleName)
    .replaceAll("{{file.name}}", sampleName);
  const cleanPrefix = prefix.trim().replace(/^\/+|\/+$/g, "");
  const cleanKey = tpl.replace(/^\/+/, "");
  const fullPath = cleanPrefix ? `${cleanPrefix}/${cleanKey}` : cleanKey;
  return `s3://${bucket || "my-bucket"}/${fullPath}`;
}

const CATEGORY_KNOWN_KEYS: Record<string, readonly string[]> = {
  email: ["to", "cc", "bcc", "reply_to", "subject_override", "attach_triggered_file"],
  webhook: ["payload_mode", "url_override", "headers", "include_download_link"],
  storage: ["key_template", "prefix_override", "presign_ttl_seconds", "storage_class"],
  im: [
    "format_mode",
    "channel",
    "chat_id",
    "thread_id",
    "thread_ts",
    "message_thread_id",
    "upload_attachments",
    "include_download_link",
  ],
};

function sanitizeTargetConfigForChannel(
  raw: Record<string, unknown> | undefined,
  prevChannel?: Channel,
  nextChannel?: Channel,
): Record<string, unknown> | undefined {
  if (!raw) return undefined;
  const next = { ...raw };
  const nextCat = nextChannel?.category;
  const nextDriver = nextChannel?.driver;
  const prevCat = prevChannel?.category;

  if (prevCat && nextCat && prevCat !== nextCat) {
    for (const [cat, keys] of Object.entries(CATEGORY_KNOWN_KEYS)) {
      if (cat !== nextCat) {
        for (const k of keys) delete next[k];
      }
    }
  }

  if (nextCat === "im") {
    const nextConfig = (nextChannel?.config ?? {}) as Record<string, unknown>;
    const supportsTarget =
      nextDriver === "telegram" || (nextDriver === "slack" && Boolean(nextConfig.bot_token));
    const supportsThread =
      nextDriver === "slack" || nextDriver === "telegram" || nextDriver === "discord";
    const supportsUpload = nextDriver === "discord" || nextDriver === "telegram";

    if (!supportsTarget) {
      delete next.channel;
      delete next.chat_id;
    } else if (nextDriver === "telegram") {
      delete next.channel;
    } else {
      delete next.chat_id;
    }
    if (!supportsThread) {
      delete next.thread_id;
      delete next.thread_ts;
      delete next.message_thread_id;
    }
    if (!supportsUpload) {
      delete next.upload_attachments;
    }
  }

  return Object.keys(next).length > 0 ? next : undefined;
}

export function RuleActionCard({
  action,
  index,
  total,
  triggerKind = "file_change",
  channel,
  channels,
  templates,
  onChange,
  onMove,
  onRemove,
  onAddAttachment,
  onUpdateAttachment,
  onRemoveAttachment,
}: RuleActionCardProps) {
  const { t } = useTranslation();
  const [advancedOpenOverride, setAdvancedOpenOverride] = useState<boolean | null>(null);
  const advancedOpen =
    advancedOpenOverride ?? (triggerKind === "schedule" || action.attachment_rules.length > 0);

  const category = channel?.category;
  const driver = channel?.driver;
  const channelConfig = (channel?.config ?? {}) as Record<string, unknown>;

  const filteredTemplates = templates.filter((tpl) =>
    category ? tpl.category === category : true,
  );

  const supportsImUpload = driver === "discord" || driver === "telegram";
  const supportsImTarget =
    driver === "telegram" || (driver === "slack" && Boolean(channelConfig.bot_token));
  const supportsImThread = driver === "slack" || driver === "telegram" || driver === "discord";

  const s3Config = channelConfig;
  const s3Bucket = typeof s3Config.bucket === "string" ? s3Config.bucket : "";
  const s3DefaultPrefix = typeof s3Config.prefix === "string" ? s3Config.prefix : "";
  const effectivePrefix = action.prefix_override.trim() || s3DefaultPrefix;

  const handleTemplateChange = (val: string) => {
    const patch: Partial<ActionDraft> = { template_id: val };
    if (val) {
      if (category === "im") {
        patch.format_mode = "from_template";
      } else if (category === "webhook") {
        patch.payload_mode = "from_template";
      }
    }
    onChange(patch);
  };

  const insertS3Chip = (token: string) => {
    const current = action.key_template;
    const sep = current && !current.endsWith("/") && !current.endsWith("-") ? "/" : "";
    onChange({ key_template: `${current}${sep}${token}` });
  };

  return (
    <div className="rounded-xl border border-border bg-muted/25 p-4">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Badge variant="default" className="wp-tabular">
            #{index + 1}
          </Badge>
          {driver ? (
            <ChannelBrandIcon
              driver={driver}
              endpoint={
                typeof channelConfig.endpoint === "string" ? channelConfig.endpoint : undefined
              }
              size="xs"
              framed
            />
          ) : null}
          <span className="text-sm font-medium text-foreground">
            {action.name || channel?.name || t("rules.selectChannel")}
          </span>
        </div>
        <div className="flex items-center gap-1">
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            disabled={index === 0}
            onClick={() => onMove(-1)}
            aria-label={t("rules.moveActionUp")}
          >
            <ArrowUp aria-hidden="true" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            disabled={index === total - 1}
            onClick={() => onMove(1)}
            aria-label={t("rules.moveActionDown")}
          >
            <ArrowDown aria-hidden="true" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            disabled={total <= 1}
            onClick={onRemove}
            aria-label={t("rules.removeAction")}
            className="text-destructive-foreground"
          >
            <Trash2 aria-hidden="true" />
          </Button>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <FormField id={`act-name-${index}`} label={t("rules.actionName")}>
          <Input
            id={`act-name-${index}`}
            placeholder={`${t("rules.actionName")} ${index + 1}`}
            value={action.name}
            onChange={(e) => onChange({ name: e.target.value })}
          />
        </FormField>

        <FormField id={`act-ch-${index}`} label={t("rules.channel")} required>
          <OptionSelect
            id={`act-ch-${index}`}
            value={action.channel_id}
            onValueChange={(val) => {
              const nextCh = channels.find((c) => c.id === val);
              const nextCat = nextCh?.category;
              const nextDrv = nextCh?.driver;
              const nextCfg = (nextCh?.config ?? {}) as Record<string, unknown>;
              const keepTpl =
                nextCat &&
                nextCat !== "storage" &&
                templates.some((tpl) => tpl.id === action.template_id && tpl.category === nextCat);
              const nextSupportsTarget =
                nextCat === "im" &&
                (nextDrv === "telegram" || (nextDrv === "slack" && Boolean(nextCfg.bot_token)));
              const nextSupportsThread =
                nextCat === "im" &&
                (nextDrv === "slack" || nextDrv === "telegram" || nextDrv === "discord");
              const nextSupportsUpload =
                nextCat === "im" && (nextDrv === "discord" || nextDrv === "telegram");
              onChange({
                channel_id: val,
                template_id: keepTpl ? action.template_id : "",
                rawTargetConfig: sanitizeTargetConfigForChannel(
                  action.rawTargetConfig,
                  channel,
                  nextCh,
                ),
                ...(category !== nextCat && nextCat === "webhook"
                  ? { include_download_link: false }
                  : category !== nextCat && nextCat === "im"
                    ? { include_download_link: true }
                    : {}),
                ...(nextSupportsTarget ? {} : { im_target: "" }),
                ...(nextSupportsThread ? {} : { im_thread: "" }),
                ...(nextSupportsUpload ? {} : { upload_attachments: false }),
              });
            }}
            options={[
              { value: "", label: t("rules.selectChannel") },
              ...channels.map((c) => ({
                value: c.id,
                label: `${c.name} (${t(`drivers.${c.driver}`, { defaultValue: c.driver })})`,
              })),
            ]}
          />
        </FormField>

        <FormField id={`act-fb-${index}`} label={t("rules.fallbackChannel")}>
          <OptionSelect
            id={`act-fb-${index}`}
            value={action.fallback_channel_id}
            onValueChange={(val) => onChange({ fallback_channel_id: val })}
            options={[
              { value: "", label: t("rules.noFallback") },
              ...channels
                .filter((c) => c.id !== action.channel_id)
                .map((c) => ({ value: c.id, label: c.name })),
            ]}
          />
        </FormField>

        {category !== "storage" ? (
          <FormField id={`act-tpl-${index}`} label={t("rules.template")}>
            <OptionSelect
              id={`act-tpl-${index}`}
              value={action.template_id}
              onValueChange={handleTemplateChange}
              options={[
                { value: "", label: t("rules.defaultTemplate") },
                ...filteredTemplates.map((tpl) => ({
                  value: tpl.id ?? "",
                  label: `${tpl.name} (${tpl.key})`,
                })),
              ]}
            />
            <div className="mt-1.5 flex flex-wrap items-center gap-3 text-xs">
              <a
                href={action.template_id ? `/templates/${action.template_id}` : "/templates"}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 font-medium text-primary underline-offset-2 hover:underline"
              >
                <span>{t("rules.manageTemplates")}</span>
                <ExternalLink className="size-3" aria-hidden="true" />
              </a>
            </div>
          </FormField>
        ) : null}

        {category === "email" ? (
          <>
            <div className="sm:col-span-2">
              <LabeledSwitch
                id={`act-email-attach-${index}`}
                checked={action.attach_triggered_file}
                onChange={(v) => onChange({ attach_triggered_file: v })}
                label={t("rules.attachTriggeredFile")}
                description={t("rules.attachTriggeredFileHint")}
              />
            </div>
            <FormField
              id={`act-to-${index}`}
              label={t("rules.recipientsTo")}
              hint={t("rules.recipientsHint")}
              className="sm:col-span-2"
            >
              <Input
                id={`act-to-${index}`}
                placeholder="finance@example.org, ops@example.org"
                value={action.to}
                onChange={(e) => onChange({ to: e.target.value })}
              />
            </FormField>
            <FormField id={`act-cc-${index}`} label={t("rules.recipientsCc")}>
              <Input
                id={`act-cc-${index}`}
                placeholder="audit@example.org"
                value={action.cc}
                onChange={(e) => onChange({ cc: e.target.value })}
              />
            </FormField>
            <FormField id={`act-bcc-${index}`} label={t("rules.recipientsBcc")}>
              <Input
                id={`act-bcc-${index}`}
                placeholder="archive@example.org"
                value={action.bcc}
                onChange={(e) => onChange({ bcc: e.target.value })}
              />
            </FormField>
            <FormField
              id={`act-reply-${index}`}
              label={t("rules.replyTo")}
              className="sm:col-span-2"
            >
              <Input
                id={`act-reply-${index}`}
                type="email"
                placeholder="noreply@example.org"
                value={action.reply_to}
                onChange={(e) => onChange({ reply_to: e.target.value })}
              />
            </FormField>
          </>
        ) : null}

        {category === "webhook" ? (
          <>
            <FormField id={`act-pm-${index}`} label={t("rules.payloadMode")}>
              <OptionSelect
                id={`act-pm-${index}`}
                value={action.payload_mode}
                onValueChange={(val) => onChange({ payload_mode: val })}
                options={[
                  ...(action.template_id
                    ? [{ value: "from_template", label: t("rules.fromTemplate") }]
                    : []),
                  { value: "envelope", label: t("rules.payloadModes.envelope") },
                  { value: "json_template", label: t("rules.payloadModes.json_template") },
                  { value: "raw_file", label: t("rules.payloadModes.raw_file") },
                  { value: "multipart", label: t("rules.payloadModes.multipart") },
                ]}
              />
            </FormField>
            <FormField id={`act-url-${index}`} label={t("rules.urlOverride")}>
              <Input
                id={`act-url-${index}`}
                type="url"
                placeholder="https://hooks.example.org/custom"
                value={action.url_override}
                onChange={(e) => onChange({ url_override: e.target.value })}
              />
            </FormField>
            <div className="sm:col-span-2">
              <LabeledSwitch
                id={`act-wh-dl-${index}`}
                checked={action.include_download_link}
                onChange={(v) => onChange({ include_download_link: v })}
                label={t("rules.webhookIncludeDownloadLink")}
                description={t("rules.webhookIncludeDownloadLinkHint")}
              />
            </div>
          </>
        ) : null}

        {category === "im" ? (
          <>
            <FormField id={`act-fm-${index}`} label={t("rules.formatMode")}>
              <OptionSelect
                id={`act-fm-${index}`}
                value={action.format_mode}
                onValueChange={(val) => onChange({ format_mode: val })}
                options={[
                  ...(action.template_id
                    ? [{ value: "from_template", label: t("rules.fromTemplate") }]
                    : []),
                  { value: "structured", label: t("studio.im.modeStructured") },
                  { value: "markdown", label: t("studio.im.modeMarkdown") },
                  { value: "raw_json", label: t("studio.im.modeRawJson") },
                ]}
              />
            </FormField>

            {supportsImTarget ? (
              <FormField id={`act-im-target-${index}`} label={t("rules.imChannel")}>
                <Input
                  id={`act-im-target-${index}`}
                  placeholder="C01234567 / -100123456"
                  value={action.im_target}
                  onChange={(e) => onChange({ im_target: e.target.value })}
                />
              </FormField>
            ) : null}

            {supportsImThread ? (
              <FormField id={`act-im-thread-${index}`} label={t("rules.imThread")}>
                <Input
                  id={`act-im-thread-${index}`}
                  placeholder="1700000000.000100"
                  value={action.im_thread}
                  onChange={(e) => onChange({ im_thread: e.target.value })}
                />
              </FormField>
            ) : null}

            <div className="flex flex-col gap-2 sm:col-span-2">
              {supportsImUpload ? (
                <LabeledSwitch
                  id={`act-im-upload-${index}`}
                  checked={action.upload_attachments}
                  onChange={(v) => onChange({ upload_attachments: v })}
                  label={t("rules.uploadAttachments")}
                />
              ) : null}
              <LabeledSwitch
                id={`act-im-dl-${index}`}
                checked={action.include_download_link}
                onChange={(v) => onChange({ include_download_link: v })}
                label={t("rules.includeDownloadLink")}
              />
            </div>
          </>
        ) : null}

        {category === "storage" ? (
          <>
            <FormField
              id={`act-s3-key-${index}`}
              label={t("rules.s3KeyTemplate")}
              className="sm:col-span-2"
            >
              <Input
                id={`act-s3-key-${index}`}
                className="font-mono"
                placeholder="{YYYY}/{MM}/{file.name}"
                value={action.key_template}
                onChange={(e) => onChange({ key_template: e.target.value })}
              />
              <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
                {S3_DATE_TOKENS.map((chip) => (
                  <Button
                    key={chip.token}
                    type="button"
                    variant="outline"
                    size="xs"
                    className="h-6 font-mono text-[11px]"
                    onClick={() => insertS3Chip(chip.token)}
                  >
                    {chip.token}
                  </Button>
                ))}
              </div>
              <p className="mt-1.5 text-xs text-muted-foreground">
                <span>{t("rules.s3KeyPreview")}: </span>
                <code className="font-mono text-foreground">
                  {previewS3Key(s3Bucket, effectivePrefix, action.key_template)}
                </code>
              </p>
            </FormField>

            <FormField id={`act-s3-prefix-${index}`} label={t("rules.s3PrefixOverride")}>
              <Input
                id={`act-s3-prefix-${index}`}
                className="font-mono"
                placeholder="archive/"
                value={action.prefix_override}
                onChange={(e) => onChange({ prefix_override: e.target.value })}
              />
            </FormField>

            <FormField id={`act-s3-ttl-${index}`} label={t("rules.s3PresignTtl")}>
              <OptionSelect
                id={`act-s3-ttl-${index}`}
                value={String(action.presign_ttl_seconds || 604800)}
                onValueChange={(val) => onChange({ presign_ttl_seconds: Number(val) || 604800 })}
                options={[
                  { value: "3600", label: t("rules.s3PresignTtlOptions.3600") },
                  { value: "86400", label: t("rules.s3PresignTtlOptions.86400") },
                  { value: "604800", label: t("rules.s3PresignTtlOptions.604800") },
                  { value: "2592000", label: t("rules.s3PresignTtlOptions.2592000") },
                ]}
              />
            </FormField>

            <FormField
              id={`act-s3-class-${index}`}
              label={t("rules.s3StorageClass")}
              className="sm:col-span-2"
            >
              <Input
                id={`act-s3-class-${index}`}
                className="font-mono"
                placeholder="STANDARD / STANDARD_IA / GLACIER"
                value={action.storage_class}
                onChange={(e) => onChange({ storage_class: e.target.value })}
              />
            </FormField>
          </>
        ) : null}
      </div>

      <Collapsible
        open={advancedOpen}
        onOpenChange={setAdvancedOpenOverride}
        className="mt-3 rounded-lg bg-muted/30 px-2 py-1"
      >
        <CollapsibleTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              size="xs"
              className="w-full justify-between text-xs text-muted-foreground"
            />
          }
        >
          <span className="wp-tabular">
            {t("rules.attachmentsSection")} ({action.attachment_rules.length}) ·{" "}
            {t("rules.retrySection")} ({action.max_attempts}×)
          </span>
          <ChevronDown
            className={`size-3.5 transition-transform duration-150 ${advancedOpen ? "rotate-180" : ""}`}
            aria-hidden="true"
          />
        </CollapsibleTrigger>
        <CollapsiblePanel>
          <div className="mt-3 flex flex-col gap-4">
            <div className="flex flex-col gap-2">
              <div className="flex items-center justify-between">
                <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                  <Paperclip className="size-3.5" aria-hidden="true" />
                  {t("rules.attachmentsSection")}
                </span>
                <Button type="button" variant="outline" size="xs" onClick={onAddAttachment}>
                  <Plus aria-hidden="true" />
                  <span>{t("rules.addAttachment")}</span>
                </Button>
              </div>
              {action.attachment_rules.map((ar, arIdx) => (
                <div
                  key={arIdx}
                  className="flex flex-col gap-2 rounded-lg border border-border bg-card p-2.5"
                >
                  <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                    <Input
                      aria-label={t("rules.attachmentPattern")}
                      placeholder="*.pdf"
                      className="font-mono text-xs"
                      value={ar.pattern}
                      onChange={(e) => onUpdateAttachment(arIdx, { pattern: e.target.value })}
                    />
                    <Input
                      aria-label={t("rules.renamePattern")}
                      placeholder={t("rules.renamePattern")}
                      className="font-mono text-xs"
                      value={ar.rename_pattern ?? ""}
                      onChange={(e) =>
                        onUpdateAttachment(arIdx, { rename_pattern: e.target.value })
                      }
                    />
                    <Input
                      aria-label={t("rules.renameReplace")}
                      placeholder={t("rules.renameReplace")}
                      className="font-mono text-xs"
                      value={ar.rename_replace ?? ""}
                      onChange={(e) =>
                        onUpdateAttachment(arIdx, { rename_replace: e.target.value })
                      }
                    />
                  </div>
                  <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
                    <div className="flex flex-wrap items-center gap-4">
                      <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-foreground">
                        <Checkbox
                          checked={Boolean(ar.latest_only)}
                          onCheckedChange={(checked) =>
                            onUpdateAttachment(arIdx, { latest_only: Boolean(checked) })
                          }
                        />
                        <span>{t("rules.latestOnly")}</span>
                      </label>
                      <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-foreground">
                        <Checkbox
                          checked={Boolean(ar.required)}
                          onCheckedChange={(checked) =>
                            onUpdateAttachment(arIdx, { required: Boolean(checked) })
                          }
                        />
                        <span>{t("rules.requiredFile")}</span>
                      </label>
                      <label className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
                        <span>{t("rules.maxAgeMinutes")}</span>
                        <Input
                          type="number"
                          min={0}
                          aria-label={t("rules.maxAgeMinutes")}
                          className="h-7 w-20 text-xs"
                          value={ar.max_age_minutes ?? 0}
                          onChange={(e) =>
                            onUpdateAttachment(arIdx, {
                              max_age_minutes: Math.max(
                                0,
                                Number.parseInt(e.target.value, 10) || 0,
                              ),
                            })
                          }
                        />
                      </label>
                    </div>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-xs"
                      onClick={() => onRemoveAttachment(arIdx)}
                      aria-label={t("common.delete")}
                      className="text-destructive-foreground"
                    >
                      <Trash2 aria-hidden="true" />
                    </Button>
                  </div>
                </div>
              ))}
            </div>

            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <FormField id={`act-maxatt-${index}`} label={t("rules.maxAttempts")}>
                <Input
                  id={`act-maxatt-${index}`}
                  type="number"
                  min={1}
                  max={20}
                  placeholder="5"
                  value={action.max_attempts}
                  onChange={(e) => onChange({ max_attempts: Number(e.target.value) || 5 })}
                />
              </FormField>
              <FormField id={`act-base-${index}`} label={t("rules.baseSeconds")}>
                <Input
                  id={`act-base-${index}`}
                  type="number"
                  min={1}
                  placeholder="15"
                  value={action.base_seconds}
                  onChange={(e) => onChange({ base_seconds: Number(e.target.value) || 15 })}
                />
              </FormField>
              <FormField id={`act-mult-${index}`} label={t("rules.multiplier")}>
                <Input
                  id={`act-mult-${index}`}
                  type="number"
                  step="0.5"
                  min={1}
                  placeholder="2"
                  value={action.multiplier}
                  onChange={(e) => onChange({ multiplier: Number(e.target.value) || 2 })}
                />
              </FormField>
              <FormField id={`act-fbafter-${index}`} label={t("rules.fallbackAfter")}>
                <Input
                  id={`act-fbafter-${index}`}
                  type="number"
                  min={0}
                  placeholder="0"
                  value={action.fallback_after}
                  onChange={(e) => onChange({ fallback_after: Number(e.target.value) || 0 })}
                />
              </FormField>
            </div>
          </div>
        </CollapsiblePanel>
      </Collapsible>
    </div>
  );
}
