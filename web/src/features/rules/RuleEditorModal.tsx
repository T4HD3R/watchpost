import { useMutation, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, CalendarClock, ChevronDown, Info, Plus, Terminal } from "lucide-react";
import { type FormEvent, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type Schemas, toApiError, unwrap } from "@/api/client";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { CopyButton } from "@/components/watchpost/CopyButton";
import {
  AdvancedSection,
  FormField,
  LabeledSwitch,
  OptionSelect,
} from "@/components/watchpost/FormControls";
import { PreviewMatchPanel } from "@/components/watchpost/PreviewMatchPanel";
import { SideDrawer } from "@/components/watchpost/SideDrawer";
import { TimezoneSelect } from "@/components/watchpost/TimezoneSelect";
import { useToast } from "@/components/watchpost/ToastBridge";
import { translateErrorCode } from "@/i18n";
import { formatDateTime } from "@/lib/format";
import { getBrowserTimezone } from "@/lib/timezone";
import { type ActionDraft, RuleActionCard } from "./RuleActionCard";

type Rule = Schemas["Rule"];
type RuleAction = Schemas["RuleAction"];
type Channel = Schemas["Channel"];
type WatchSource = Schemas["WatchSource"];
type ContentTemplate = Schemas["ContentTemplate"];
type AttachmentRule = Schemas["AttachmentRule"];

function splitCSV(raw: string): string[] {
  return raw
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

function joinCSV(val: unknown): string {
  if (Array.isArray(val)) return val.map(String).join(", ");
  if (typeof val === "string") return val;
  return "";
}

const CRON_PRESETS = [
  { id: "hourly", expression: "0 * * * *", labelKey: "rules.cronPresets.hourly" },
  { id: "daily9", expression: "0 9 * * *", labelKey: "rules.cronPresets.daily9" },
  { id: "weekdays9", expression: "0 9 * * 1-5", labelKey: "rules.cronPresets.weekdays9" },
  { id: "monthly1", expression: "0 9 1 * *", labelKey: "rules.cronPresets.monthly1" },
] as const;

function emptyAction(defaultChannelId: string, idx: number, defaultChannel?: Channel): ActionDraft {
  return {
    localId: `act_${Date.now()}_${idx}_${Math.random().toString(36).slice(2, 6)}`,
    name: "",
    enabled: true,
    channel_id: defaultChannelId,
    fallback_channel_id: "",
    template_id: "",
    rawTargetConfig: undefined,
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
    include_download_link: defaultChannel?.category !== "webhook",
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
}

function actionToDraft(act: RuleAction, idx: number, channel?: Channel): ActionDraft {
  const tc = (act.target_config ?? {}) as Record<string, unknown>;
  const rp = act.retry_policy;
  const hasTpl = Boolean(act.template_id);
  const includeDownloadLink =
    channel?.category === "webhook"
      ? Boolean(tc.include_download_link)
      : tc.include_download_link !== false;
  return {
    localId: act.id || `act_${idx}_${Math.random().toString(36).slice(2, 6)}`,
    id: act.id,
    name: act.name ?? "",
    enabled: act.enabled ?? true,
    channel_id: act.channel_id,
    fallback_channel_id: act.fallback_channel_id ?? "",
    template_id: act.template_id ?? "",
    rawTargetConfig: Object.keys(tc).length > 0 ? { ...tc } : undefined,
    to: joinCSV(tc.to),
    cc: joinCSV(tc.cc),
    bcc: joinCSV(tc.bcc),
    reply_to: String(tc.reply_to ?? ""),
    attach_triggered_file: tc.attach_triggered_file !== false,
    payload_mode: String(tc.payload_mode ?? (hasTpl ? "from_template" : "envelope")),
    url_override: String(tc.url_override ?? ""),
    format_mode: String(tc.format_mode ?? (hasTpl ? "from_template" : "structured")),
    im_target: String(tc.channel ?? tc.chat_id ?? ""),
    im_thread: String(tc.thread_id ?? tc.thread_ts ?? tc.message_thread_id ?? ""),
    upload_attachments: Boolean(tc.upload_attachments),
    include_download_link: includeDownloadLink,
    key_template: String(tc.key_template ?? ""),
    prefix_override: String(tc.prefix_override ?? ""),
    storage_class: String(tc.storage_class ?? ""),
    presign_ttl_seconds: Number(tc.presign_ttl_seconds) || 604800,
    attachment_rules: act.attachment_rules ? [...act.attachment_rules] : [],
    max_attempts: rp?.max_attempts ?? 5,
    base_seconds: rp?.base_seconds ?? 15,
    multiplier: rp?.multiplier ?? 2,
    max_seconds: rp?.max_seconds ?? 1800,
    fallback_after: rp?.fallback_after ?? 0,
  };
}

export function draftToRuleAction(
  draft: ActionDraft,
  position: number,
  channel?: Channel,
): RuleAction {
  const tc: Record<string, unknown> = { ...(draft.rawTargetConfig ?? {}) };
  const category = channel?.category;
  const driver = channel?.driver;

  if (category === "email") {
    const to = splitCSV(draft.to);
    const cc = splitCSV(draft.cc);
    const bcc = splitCSV(draft.bcc);
    if (to.length > 0) tc.to = to;
    else delete tc.to;
    if (cc.length > 0) tc.cc = cc;
    else delete tc.cc;
    if (bcc.length > 0) tc.bcc = bcc;
    else delete tc.bcc;
    if (draft.reply_to.trim()) tc.reply_to = draft.reply_to.trim();
    else delete tc.reply_to;
    tc.attach_triggered_file = draft.attach_triggered_file;
  } else if (category === "webhook") {
    if (draft.payload_mode) tc.payload_mode = draft.payload_mode;
    if (draft.url_override.trim()) tc.url_override = draft.url_override.trim();
    else delete tc.url_override;
    tc.include_download_link = draft.include_download_link;
  } else if (category === "im") {
    if (draft.format_mode) tc.format_mode = draft.format_mode;
    if (driver === "telegram" || (driver === "slack" && Boolean(channel?.config?.bot_token))) {
      if (draft.im_target.trim()) {
        if (driver === "telegram") {
          tc.chat_id = draft.im_target.trim();
          delete tc.channel;
        } else {
          tc.channel = draft.im_target.trim();
          delete tc.chat_id;
        }
      } else {
        delete tc.chat_id;
        delete tc.channel;
      }
    } else {
      delete tc.chat_id;
      delete tc.channel;
    }
    if (driver === "slack" || driver === "telegram" || driver === "discord") {
      if (draft.im_thread.trim()) {
        if (driver === "slack") tc.thread_ts = draft.im_thread.trim();
        else if (driver === "telegram") tc.message_thread_id = Number(draft.im_thread.trim()) || 0;
        else tc.thread_id = draft.im_thread.trim();
      } else {
        delete tc.thread_ts;
        delete tc.message_thread_id;
        delete tc.thread_id;
      }
    } else {
      delete tc.thread_ts;
      delete tc.message_thread_id;
      delete tc.thread_id;
    }
    if (driver === "discord" || driver === "telegram") {
      tc.upload_attachments = draft.upload_attachments;
    } else {
      delete tc.upload_attachments;
    }
    tc.include_download_link = draft.include_download_link;
  } else if (category === "storage") {
    if (draft.key_template.trim()) tc.key_template = draft.key_template.trim();
    else delete tc.key_template;
    if (draft.prefix_override.trim()) tc.prefix_override = draft.prefix_override.trim();
    else delete tc.prefix_override;
    if (draft.storage_class.trim()) tc.storage_class = draft.storage_class.trim();
    else delete tc.storage_class;
    tc.presign_ttl_seconds = draft.presign_ttl_seconds || 604800;
  }

  return {
    id: draft.id,
    position,
    name: draft.name.trim() || undefined,
    enabled: draft.enabled,
    channel_id: draft.channel_id,
    fallback_channel_id: draft.fallback_channel_id || undefined,
    template_id: category === "storage" ? undefined : draft.template_id || undefined,
    target_config: Object.keys(tc).length > 0 ? tc : undefined,
    attachment_rules: draft.attachment_rules.filter((ar) => ar.pattern.trim() !== ""),
    retry_policy: {
      max_attempts: Math.max(1, draft.max_attempts || 5),
      base_seconds: Math.max(1, draft.base_seconds || 15),
      multiplier: Math.max(1, draft.multiplier || 2),
      max_seconds: Math.max(10, draft.max_seconds || 1800),
      fallback_after: Math.max(0, draft.fallback_after || 0),
    },
  };
}

export interface RuleEditorModalProps {
  open: boolean;
  onClose: () => void;
  editing: Rule | null;
  channels: Channel[];
  watchSources: WatchSource[];
  templates: ContentTemplate[];
}

export function RuleEditorModal(props: RuleEditorModalProps) {
  if (!props.open) return null;
  return <RuleEditorModalInner key={props.editing?.id ?? "new-rule"} {...props} />;
}

function RuleEditorModalInner({
  onClose,
  editing,
  channels,
  watchSources,
  templates,
}: RuleEditorModalProps) {
  const { t, i18n } = useTranslation();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const locale = i18n.language;

  const [name, setName] = useState(() => editing?.name ?? "");
  const [description, setDescription] = useState(() => editing?.description ?? "");
  const [enabled, setEnabled] = useState(() => editing?.enabled ?? true);
  const [triggerKind, setTriggerKind] = useState<"file_change" | "schedule" | "manual">(
    () => (editing?.trigger_kind as "file_change" | "schedule" | "manual") || "file_change",
  );
  const [watchSourceId, setWatchSourceId] = useState(
    () => editing?.watch_source_id ?? watchSources[0]?.id ?? "",
  );
  const [pathPattern, setPathPattern] = useState(() => editing?.path_pattern ?? "");
  const [cronExpression, setCronExpression] = useState(
    () => editing?.cron_expression || "0 9 * * 1-5",
  );
  const [timezone, setTimezone] = useState(() => editing?.timezone || getBrowserTimezone());
  const [priority, setPriority] = useState(() => editing?.priority ?? 0);
  const [autoPauseEnabled, setAutoPauseEnabled] = useState(
    () => editing?.auto_pause_enabled ?? true,
  );
  const [autoPauseThreshold, setAutoPauseThreshold] = useState(
    () => editing?.auto_pause_threshold ?? 5,
  );
  const [variablesText, setVariablesText] = useState(() =>
    editing?.variables && Object.keys(editing.variables).length > 0
      ? JSON.stringify(editing.variables, null, 2)
      : "{}",
  );
  const [actions, setActions] = useState<ActionDraft[]>(() =>
    editing?.actions && editing.actions.length > 0
      ? editing.actions.map((a, i) =>
          actionToDraft(
            a,
            i,
            channels.find((c) => c.id === a.channel_id),
          ),
        )
      : [emptyAction(channels[0]?.id ?? "", 0, channels[0])],
  );
  const [cronPreview, setCronPreview] = useState<string[] | null>(null);
  const [cronError, setCronError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const errorRef = useRef<HTMLDivElement>(null);

  const clearFieldError = (field: string) => {
    setFieldErrors((prev) => {
      if (!(field in prev)) return prev;
      const next = { ...prev };
      delete next[field];
      return next;
    });
  };

  const reportFormError = (msg: string) => {
    setFormError(msg);
    requestAnimationFrame(() => {
      errorRef.current?.scrollIntoView({ block: "nearest", behavior: "smooth" });
    });
  };

  const channelById = new Map(channels.map((c) => [c.id, c]));

  const hasStorageAction = actions.some(
    (a) => a.enabled && channelById.get(a.channel_id)?.category === "storage",
  );
  const hasNotifyAction = actions.some((a) => {
    const cat = channelById.get(a.channel_id)?.category;
    return a.enabled && (cat === "email" || cat === "im" || cat === "webhook");
  });
  const isTwoStagePipeline = hasStorageAction && hasNotifyAction;
  const [curlOpen, setCurlOpen] = useState(false);

  const ingestUrl =
    typeof window !== "undefined" && editing?.id
      ? `${window.location.origin}/api/v1/rules/${editing.id}/ingest`
      : editing?.id
        ? `/api/v1/rules/${editing.id}/ingest`
        : "";
  const ingestCurlCmd = ingestUrl
    ? `curl -X POST "${ingestUrl}" \\\n  -H "Authorization: Bearer <API_KEY>" \\\n  -F "file=@./report.pdf"`
    : "";

  const validateCron = async () => {
    setCronError(null);
    setCronPreview(null);
    try {
      const res = unwrap(
        await api.POST("/api/v1/rules/validate-cron", {
          body: { cron_expression: cronExpression.trim(), timezone: timezone.trim() || "UTC" },
        }),
      );
      setCronPreview(res.next_runs ?? []);
    } catch (err) {
      const apiErr = toApiError(err);
      setCronError(translateErrorCode(apiErr.code, apiErr.message, apiErr.params));
    }
  };

  const saveMutation = useMutation({
    mutationFn: async () => {
      let parsedVars: Record<string, unknown> | undefined;
      const trimmedVars = variablesText.trim();
      if (trimmedVars && trimmedVars !== "{}") {
        try {
          const obj = JSON.parse(trimmedVars) as unknown;
          if (!obj || typeof obj !== "object" || Array.isArray(obj)) {
            throw new Error(t("rules.invalidJson"));
          }
          parsedVars = obj as Record<string, unknown>;
        } catch {
          throw new Error(t("rules.invalidJson"));
        }
      }

      const validActions = actions.filter((a) => a.channel_id);
      if (validActions.length === 0) {
        throw new Error(t("rules.actionRequiredError"));
      }

      const payload: Rule = {
        name: name.trim(),
        description: description.trim() || undefined,
        enabled,
        trigger_kind: triggerKind,
        watch_source_id:
          (triggerKind === "file_change" || triggerKind === "schedule") && watchSourceId
            ? watchSourceId
            : undefined,
        path_pattern: triggerKind === "file_change" ? pathPattern.trim() || undefined : undefined,
        cron_expression: triggerKind === "schedule" ? cronExpression.trim() : undefined,
        timezone: timezone.trim() || "UTC",
        priority: Number(priority) || 0,
        auto_pause_enabled: autoPauseEnabled,
        auto_pause_threshold: Math.max(1, Number(autoPauseThreshold) || 5),
        variables: parsedVars,
        actions: validActions.map((a, idx) =>
          draftToRuleAction(a, idx, channelById.get(a.channel_id)),
        ),
      };

      if (editing?.id) {
        return unwrap(
          await api.PUT("/api/v1/rules/{id}", {
            params: { path: { id: editing.id } },
            body: payload,
          }),
        );
      }
      return unwrap(await api.POST("/api/v1/rules", { body: payload }));
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["rules"] });
      onClose();
      pushToast(t("common.saved"), "success");
    },
    onError: (err) => {
      if (err instanceof Error && !("code" in err)) {
        reportFormError(err.message);
        return;
      }
      const apiErr = toApiError(err);
      const msg = translateErrorCode(apiErr.code, apiErr.message, apiErr.params);
      if (apiErr.field) {
        setFieldErrors({ [apiErr.field]: msg });
      }
      reportFormError(msg);
    },
  });

  const updateAction = (idx: number, patch: Partial<ActionDraft>) => {
    setActions((prev) => prev.map((a, i) => (i === idx ? { ...a, ...patch } : a)));
  };

  const moveAction = (idx: number, delta: -1 | 1) => {
    setActions((prev) => {
      const target = idx + delta;
      if (target < 0 || target >= prev.length) return prev;
      const copy = [...prev];
      const [item] = copy.splice(idx, 1);
      copy.splice(target, 0, item);
      return copy;
    });
  };

  const addAttachmentRule = (actionIdx: number) => {
    setActions((prev) =>
      prev.map((a, i) =>
        i === actionIdx
          ? {
              ...a,
              attachment_rules: [
                ...a.attachment_rules,
                { pattern: "*.csv", required: false, latest_only: false, max_age_minutes: 0 },
              ],
            }
          : a,
      ),
    );
  };

  const updateAttachmentRule = (
    actionIdx: number,
    attIdx: number,
    patch: Partial<AttachmentRule>,
  ) => {
    setActions((prev) =>
      prev.map((a, i) =>
        i === actionIdx
          ? {
              ...a,
              attachment_rules: a.attachment_rules.map((ar, j) =>
                j === attIdx ? { ...ar, ...patch } : ar,
              ),
            }
          : a,
      ),
    );
  };

  const removeAttachmentRule = (actionIdx: number, attIdx: number) => {
    setActions((prev) =>
      prev.map((a, i) =>
        i === actionIdx
          ? {
              ...a,
              attachment_rules: a.attachment_rules.filter((_, j) => j !== attIdx),
            }
          : a,
      ),
    );
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    setFieldErrors({});
    saveMutation.mutate();
  };

  return (
    <SideDrawer
      open
      onClose={onClose}
      title={editing ? t("rules.edit") : t("rules.create")}
      description={t("rules.drawerDesc")}
      size="xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button
            type="submit"
            form="rule-editor-form"
            variant="default"
            loading={saveMutation.isPending}
          >
            {editing ? t("common.save") : t("rules.create")}
          </Button>
        </>
      }
    >
      <form id="rule-editor-form" onSubmit={handleSubmit} className="flex flex-col gap-6">
        {formError ? (
          <div ref={errorRef}>
            <Alert variant="error">
              <AlertCircle aria-hidden="true" />
              <AlertTitle>{formError}</AlertTitle>
            </Alert>
          </div>
        ) : null}

        <section className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <FormField id="rule-name" label={t("common.name")} error={fieldErrors.name} required>
            <Input
              id="rule-name"
              required
              aria-invalid={Boolean(fieldErrors.name) || undefined}
              placeholder={t("rules.namePlaceholder")}
              value={name}
              onChange={(e) => {
                clearFieldError("name");
                setName(e.target.value);
              }}
            />
          </FormField>

          <FormField id="rule-trigger" label={t("rules.trigger")} required>
            <OptionSelect
              id="rule-trigger"
              value={triggerKind}
              onValueChange={(val) => setTriggerKind(val as "file_change" | "schedule" | "manual")}
              options={[
                { value: "file_change", label: t("triggers.file_change") },
                { value: "schedule", label: t("triggers.schedule") },
                { value: "manual", label: t("ingestCurl.triggerLabel") },
              ]}
            />
          </FormField>

          {triggerKind === "file_change" || triggerKind === "schedule" ? (
            <FormField id="rule-ws" label={t("rules.watchSource")}>
              <OptionSelect
                id="rule-ws"
                value={watchSourceId}
                onValueChange={setWatchSourceId}
                options={[
                  { value: "", label: t("rules.selectWatchSource") },
                  ...watchSources.map((ws) => ({
                    value: ws.id,
                    label: `${ws.name} (${ws.path})`,
                  })),
                ]}
              />
            </FormField>
          ) : null}

          {triggerKind === "file_change" ? (
            <FormField
              id="rule-pattern"
              label={t("rules.pathPattern")}
              hint={t("rules.pathPatternHint")}
              error={fieldErrors.path_pattern}
            >
              <Input
                id="rule-pattern"
                className="font-mono"
                aria-invalid={Boolean(fieldErrors.path_pattern) || undefined}
                placeholder="*.pdf"
                value={pathPattern}
                onChange={(e) => {
                  clearFieldError("path_pattern");
                  setPathPattern(e.target.value);
                }}
              />
            </FormField>
          ) : null}

          {triggerKind === "schedule" ? (
            <>
              <FormField
                id="rule-cron"
                label={t("rules.cronExpression")}
                hint={t("rules.cronHint")}
                error={fieldErrors.cron_expression}
                required
              >
                <div className="flex gap-2">
                  <Input
                    id="rule-cron"
                    required
                    className="font-mono"
                    aria-invalid={Boolean(fieldErrors.cron_expression) || undefined}
                    placeholder="0 9 * * 1-5"
                    value={cronExpression}
                    onChange={(e) => {
                      clearFieldError("cron_expression");
                      setCronExpression(e.target.value);
                    }}
                  />
                  <Button type="button" variant="outline" onClick={() => void validateCron()}>
                    <CalendarClock aria-hidden="true" />
                    <span>{t("rules.validateCron")}</span>
                  </Button>
                </div>
              </FormField>
              <FormField id="rule-tz" label={t("rules.timezone")}>
                <TimezoneSelect id="rule-tz" value={timezone} onChange={setTimezone} />
              </FormField>
              <div className="flex flex-wrap items-center gap-1.5 sm:col-span-2">
                <span className="me-1 text-xs font-medium text-muted-foreground">
                  {t("rules.cronPresetsLabel")}:
                </span>
                {CRON_PRESETS.map((preset) => {
                  const active = cronExpression.trim() === preset.expression;
                  return (
                    <Button
                      key={preset.id}
                      type="button"
                      variant={active ? "secondary" : "outline"}
                      size="xs"
                      aria-pressed={active}
                      title={preset.expression}
                      className={active ? "border-primary/50 text-foreground" : undefined}
                      onClick={() => {
                        clearFieldError("cron_expression");
                        setCronError(null);
                        setCronPreview(null);
                        setCronExpression(preset.expression);
                      }}
                    >
                      {t(preset.labelKey)}
                    </Button>
                  );
                })}
              </div>
              {cronError ? (
                <p className="text-xs font-medium text-destructive-foreground sm:col-span-2">
                  {cronError}
                </p>
              ) : null}
              {cronPreview && cronPreview.length > 0 ? (
                <div className="rounded-lg bg-muted/50 px-3.5 py-2.5 text-xs sm:col-span-2">
                  <p className="font-medium text-foreground">{t("rules.upcomingRuns")}</p>
                  <ul className="wp-tabular mt-1.5 flex flex-wrap gap-2 text-muted-foreground">
                    {cronPreview.map((ts) => (
                      <li
                        key={ts}
                        className="rounded border border-border bg-card px-2 py-0.5 text-xs"
                      >
                        {formatDateTime(ts, locale)}
                      </li>
                    ))}
                  </ul>
                </div>
              ) : null}
            </>
          ) : null}

          {(triggerKind === "file_change" || triggerKind === "schedule") && watchSourceId ? (
            <div className="sm:col-span-2">
              {triggerKind === "schedule" &&
              actions.every((a) => a.attachment_rules.every((ar) => !ar.pattern.trim())) ? (
                <p className="rounded-lg border border-border bg-muted/25 px-3 py-2 text-xs text-muted-foreground">
                  {t("rules.schedulePreviewHint")}
                </p>
              ) : (
                <PreviewMatchPanel
                  buildRequest={() => ({
                    watch_source_id: watchSourceId,
                    path_pattern:
                      triggerKind === "file_change" ? pathPattern.trim() || undefined : undefined,
                    timezone: timezone.trim() || "UTC",
                    attachment_rules: actions
                      .flatMap((a) => a.attachment_rules)
                      .filter((ar) => ar.pattern.trim() !== ""),
                  })}
                />
              )}
            </div>
          ) : null}

          {triggerKind === "manual" && ingestCurlCmd ? (
            <Collapsible
              open={curlOpen}
              onOpenChange={setCurlOpen}
              className="rounded-lg border border-border bg-muted/25 px-3 py-2 sm:col-span-2"
            >
              <CollapsibleTrigger
                render={
                  <Button
                    type="button"
                    variant="ghost"
                    size="xs"
                    className="w-full justify-between text-xs font-medium text-foreground"
                  />
                }
              >
                <span className="inline-flex items-center gap-1.5">
                  <Terminal className="size-3.5 text-primary" aria-hidden="true" />
                  <span>{t("ingestCurl.title")}</span>
                </span>
                <ChevronDown
                  className={`size-3.5 transition-transform duration-150 ${curlOpen ? "rotate-180" : ""}`}
                  aria-hidden="true"
                />
              </CollapsibleTrigger>
              <CollapsiblePanel>
                <div className="mt-2.5 flex flex-col gap-2">
                  <p className="text-xs text-muted-foreground">{t("ingestCurl.description")}</p>
                  <div className="relative">
                    <div className="absolute end-2 top-2">
                      <CopyButton
                        value={ingestCurlCmd}
                        label={t("ingestCurl.copyCommand")}
                        size="xs"
                        variant="outline"
                      />
                    </div>
                    <pre className="overflow-x-auto rounded-lg border border-border bg-background p-3 pe-28 font-mono text-xs leading-relaxed text-foreground">
                      {ingestCurlCmd}
                    </pre>
                  </div>
                  <p className="text-xs text-muted-foreground">{t("ingestCurl.hint")}</p>
                </div>
              </CollapsiblePanel>
            </Collapsible>
          ) : null}
        </section>

        <section className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="text-sm font-semibold text-foreground">
                {t("rules.fanoutSection")} ({actions.length})
              </h3>
              <p className="text-xs text-muted-foreground">{t("rules.fanoutDesc")}</p>
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() =>
                setActions((prev) => [
                  ...prev,
                  emptyAction(channels[0]?.id ?? "", prev.length, channels[0]),
                ])
              }
            >
              <Plus aria-hidden="true" />
              <span>{t("rules.addAction")}</span>
            </Button>
          </div>

          {isTwoStagePipeline ? (
            <Alert variant="info">
              <Info aria-hidden="true" />
              <AlertTitle>{t("twoStage.banner")}</AlertTitle>
            </Alert>
          ) : null}

          <div className="flex flex-col gap-4">
            {actions.map((act, idx) => (
              <RuleActionCard
                key={act.localId}
                action={act}
                index={idx}
                total={actions.length}
                triggerKind={triggerKind}
                channel={channelById.get(act.channel_id)}
                channels={channels}
                templates={templates}
                onChange={(patch) => updateAction(idx, patch)}
                onMove={(delta) => moveAction(idx, delta)}
                onRemove={() => setActions((prev) => prev.filter((_, i) => i !== idx))}
                onAddAttachment={() => addAttachmentRule(idx)}
                onUpdateAttachment={(attIdx, patch) => updateAttachmentRule(idx, attIdx, patch)}
                onRemoveAttachment={(attIdx) => removeAttachmentRule(idx, attIdx)}
              />
            ))}
          </div>
        </section>

        <AdvancedSection title={t("common.advancedOptions")}>
          <FormField
            id="rule-desc"
            label={t("common.description")}
            optionalLabel={t("common.optional")}
          >
            <Input
              id="rule-desc"
              placeholder={t("rules.descPlaceholder")}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />
          </FormField>

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <FormField
              id="rule-priority"
              label={t("rules.priority")}
              hint={t("rules.priorityHint")}
            >
              <Input
                id="rule-priority"
                type="number"
                placeholder="0"
                value={priority}
                onChange={(e) => setPriority(Number.parseInt(e.target.value, 10) || 0)}
              />
            </FormField>

            <FormField id="rule-ap-threshold" label={t("rules.autoPauseThreshold")}>
              <Input
                id="rule-ap-threshold"
                type="number"
                min={1}
                max={100}
                placeholder="5"
                disabled={!autoPauseEnabled}
                value={autoPauseThreshold}
                onChange={(e) => setAutoPauseThreshold(Number.parseInt(e.target.value, 10) || 5)}
              />
            </FormField>
          </div>

          <div className="flex flex-col gap-1">
            <LabeledSwitch
              id="rule-auto-pause"
              checked={autoPauseEnabled}
              onChange={setAutoPauseEnabled}
              label={t("rules.autoPauseEnabled")}
            />
            <LabeledSwitch
              id="rule-enabled"
              checked={enabled}
              onChange={setEnabled}
              label={t("common.enabled")}
            />
          </div>

          <FormField
            id="rule-vars"
            label={t("rules.variables")}
            hint={t("rules.variablesHint")}
            optionalLabel={t("common.optional")}
          >
            <Textarea
              id="rule-vars"
              className="font-mono text-xs"
              placeholder='{"team": "Finance", "env": "production"}'
              value={variablesText}
              onChange={(e) => setVariablesText(e.target.value)}
            />
          </FormField>
        </AdvancedSection>
      </form>
    </SideDrawer>
  );
}
