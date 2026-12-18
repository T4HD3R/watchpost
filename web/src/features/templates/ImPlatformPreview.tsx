import type { TFunction } from "i18next";
import { ExternalLink, MessageSquare } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge, type BadgeProps } from "@/components/ui/badge";
import { CopyButton } from "@/components/watchpost/CopyButton";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import { cn } from "@/lib/utils";
import { DIALECT_NAMES, type ImPreviewDriver } from "./studioPresets";

type PreviewTab = "visual" | "dialect" | "json";

export interface ImPlatformPreviewProps {
  driver: ImPreviewDriver;
  formatMode: "structured" | "markdown" | "raw_json";
  tone: string;
  locale?: string;
  payload: unknown;
  adaptedMarkdown: string;
}

const BACKEND_LABEL_TO_KEY: Record<string, string> = {
  file: "summaryFields.file_name",
  "file name": "summaryFields.file_name",
  size: "summaryFields.file_size",
  "file size": "summaryFields.file_size",
  rule: "summaryFields.rule",
  action: "summaryFields.action",
  trigger: "summaryFields.trigger",
  event: "summaryFields.file_event",
  "file event": "summaryFields.file_event",
  path: "summaryFields.file_path",
  "sha-256": "summaryFields.file_sha256",
  modified: "summaryFields.file_mod_time",
  "modified time": "summaryFields.file_mod_time",
  "delivery id": "summaryFields.delivery_id",
  attempt: "summaryFields.attempt",
  timestamp: "summaryFields.run_at",
  attachments: "summaryFields.attachments",
  "download artifact": "summaryFields.download_url",
  "download link": "summaryFields.download_url",
};

function localizeSummaryLabel(raw: string, translate: TFunction): string {
  const cleaned = raw.trim().replace(/[:：]+$/, "");
  const key = BACKEND_LABEL_TO_KEY[cleaned.toLowerCase()];
  if (!key) return raw;
  return translate(key, { defaultValue: cleaned });
}

function localizeActionCaption(raw: string, translate: TFunction): string {
  const trimmed = raw.trim();
  if (!trimmed) return translate("command.hintOpen", { defaultValue: "Open" });
  const lower = trimmed.toLowerCase();
  if (lower === "inspect delivery") {
    return translate("studio.im.inspectDeliveryCta", { defaultValue: trimmed });
  }
  if (lower === "download artifact") {
    return translate("twoStage.downloadAttachment", { defaultValue: trimmed });
  }
  if (lower === "open") {
    return translate("command.hintOpen", { defaultValue: trimmed });
  }
  if (lower.startsWith("download ")) {
    const target = trimmed.slice("download ".length).trim();
    const verb = translate("twoStage.downloadAttachment", { defaultValue: "Download" });
    return target ? `${verb} ${target}` : verb;
  }
  return trimmed;
}

function localizeMarkdownLinks(text: string, translate: TFunction): string {
  return text.replaceAll(/\[([^\]]+)\]\((https?:\/\/[^)\s]+)\)/g, (_, rawLabel: string) =>
    localizeActionCaption(rawLabel, translate),
  );
}

function localizeStructuredLines(text: string, translate: TFunction): string {
  return text
    .split("\n")
    .map((line) => {
      // Bullet style emitted by DingTalk structured markdown: "- **Label:** Value  "
      const mdMatch = /^(\s*-\s*)\*\*([^:*]+?)[:：]?\*\*\s*(.*)$/.exec(line);
      if (mdMatch) {
        const localized = localizeSummaryLabel(mdMatch[2], translate);
        return `• ${localized}: ${mdMatch[3].trimEnd()}`;
      }
      // Bullet style emitted by Telegram HTML after tag stripping: "• Label: Value"
      const tgMatch = /^(\s*[•·-]\s*)([^:：]+?)[:：]\s*(.*)$/.exec(line);
      if (tgMatch) {
        const key = BACKEND_LABEL_TO_KEY[tgMatch[2].trim().toLowerCase()];
        if (key) {
          return `${tgMatch[1]}${translate(key, { defaultValue: tgMatch[2].trim() })}: ${tgMatch[3]}`;
        }
      }
      // Bold heading line emitted by RenderSummaryMarkdown: "**Title**"
      const headingMatch = /^\*\*([^*]+)\*\*\s*$/.exec(line);
      if (headingMatch) {
        return headingMatch[1];
      }
      return localizeMarkdownLinks(line, translate).trimEnd();
    })
    .join("\n");
}

function asRecord(v: unknown): Record<string, unknown> | null {
  return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
}

function asArray(v: unknown): unknown[] {
  return Array.isArray(v) ? v : [];
}

function asString(v: unknown): string {
  return typeof v === "string" ? v : "";
}

function SlackCardPreview({ payload, translate }: { payload: unknown; translate: TFunction }) {
  const obj = asRecord(payload);
  const blocks = asArray(obj?.blocks);

  return (
    <div className="rounded-xl border border-border bg-card p-4">
      <div className="mb-2.5 flex items-center gap-2">
        <span className="flex size-7 items-center justify-center rounded-md bg-primary text-xs font-bold text-primary-foreground">
          W
        </span>
        <div className="flex items-baseline gap-2">
          <span className="text-sm font-semibold text-foreground">Watchpost</span>
          <Badge variant="secondary" size="sm">
            APP
          </Badge>
        </div>
      </div>

      {blocks.length === 0 ? (
        <p className="whitespace-pre-wrap text-sm leading-relaxed text-foreground">
          {asString(obj?.text) || "—"}
        </p>
      ) : (
        <div className="flex flex-col gap-3 ps-9">
          {blocks.map((rawBlock, idx) => {
            const blk = asRecord(rawBlock);
            if (!blk) return null;
            if (blk.type === "header") {
              const text = asString(asRecord(blk.text)?.text);
              return (
                <h3 key={idx} className="text-base font-semibold text-foreground">
                  {text}
                </h3>
              );
            }
            if (blk.type === "section") {
              const fields = asArray(blk.fields);
              const text = asString(asRecord(blk.text)?.text);
              return (
                <div key={idx} className="flex flex-col gap-2">
                  {text ? (
                    <p className="whitespace-pre-wrap text-sm leading-relaxed text-muted-foreground">
                      {text}
                    </p>
                  ) : null}
                  {fields.length > 0 ? (
                    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                      {fields.map((f, fIdx) => {
                        const fText = asString(asRecord(f)?.text);
                        const [first, ...rest] = fText.split("\n");
                        const label = localizeSummaryLabel(
                          first?.replaceAll("*", "") ?? "",
                          translate,
                        );
                        return (
                          <div key={fIdx} className="rounded-lg bg-muted/55 px-2.5 py-2 text-xs">
                            <p className="font-semibold text-foreground">{label}</p>
                            <p className="mt-0.5 break-all font-mono text-muted-foreground">
                              {rest.join("\n")}
                            </p>
                          </div>
                        );
                      })}
                    </div>
                  ) : null}
                </div>
              );
            }
            if (blk.type === "actions") {
              const els = asArray(blk.elements);
              return (
                <div key={idx} className="flex flex-wrap gap-2">
                  {els.map((el, eIdx) => {
                    const label = localizeActionCaption(
                      asString(asRecord(asRecord(el)?.text)?.text),
                      translate,
                    );
                    return (
                      <span
                        key={eIdx}
                        className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-card px-3 py-1.5 text-xs font-medium text-foreground"
                      >
                        <span>{label}</span>
                        <ExternalLink className="size-3 text-muted-foreground" aria-hidden="true" />
                      </span>
                    );
                  })}
                </div>
              );
            }
            if (blk.type === "context") {
              const els = asArray(blk.elements);
              return (
                <p key={idx} className="text-xs text-muted-foreground">
                  {els.map((el) => asString(asRecord(el)?.text).replaceAll("_", "")).join(" · ")}
                </p>
              );
            }
            return null;
          })}
        </div>
      )}
    </div>
  );
}

function DiscordEmbedPreview({
  payload,
  tone,
  translate,
}: {
  payload: unknown;
  tone: string;
  translate: TFunction;
}) {
  const obj = asRecord(payload);
  const embeds = asArray(obj?.embeds);
  const embed = asRecord(embeds[0]);
  const content = asString(obj?.content);

  const toneVariant: BadgeProps["variant"] =
    tone === "success"
      ? "success"
      : tone === "warning"
        ? "warning"
        : tone === "danger"
          ? "error"
          : "info";

  return (
    <div className="rounded-xl border border-border bg-card p-4">
      <div className="mb-2.5 flex items-center gap-2">
        <span className="flex size-7 items-center justify-center rounded-full bg-primary text-xs font-bold text-primary-foreground">
          W
        </span>
        <span className="text-sm font-semibold text-foreground">Watchpost</span>
        <Badge variant={toneVariant} size="sm">
          WEBHOOK
        </Badge>
      </div>

      {content ? (
        <p className="mb-2.5 whitespace-pre-wrap text-sm leading-relaxed text-foreground">
          {content}
        </p>
      ) : null}

      {embed ? (
        <div className="rounded-lg border border-border bg-muted/40 p-3.5">
          <div className="flex items-center gap-2">
            <span
              className={cn(
                "size-2.5 shrink-0 rounded-full",
                tone === "success"
                  ? "bg-success"
                  : tone === "warning"
                    ? "bg-warning"
                    : tone === "danger"
                      ? "bg-destructive"
                      : "bg-info",
              )}
              aria-hidden="true"
            />
            <h3 className="text-sm font-semibold text-primary">{asString(embed.title)}</h3>
          </div>
          {asString(embed.description) ? (
            <p className="mt-1.5 whitespace-pre-wrap text-xs leading-relaxed text-muted-foreground">
              {asString(embed.description)}
            </p>
          ) : null}
          {asArray(embed.fields).length > 0 ? (
            <div className="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2">
              {asArray(embed.fields).map((rawField, idx) => {
                const f = asRecord(rawField);
                if (!f) return null;
                const rawName = asString(f.name);
                const rawVal = asString(f.value);
                const localizedName = localizeSummaryLabel(rawName, translate);
                const displayVal = localizeMarkdownLinks(rawVal, translate);
                return (
                  <div key={idx} className={cn(f.inline ? "" : "sm:col-span-2", "text-xs")}>
                    <p className="font-semibold text-foreground">{localizedName}</p>
                    <p className="mt-0.5 whitespace-pre-wrap break-all font-mono text-muted-foreground">
                      {displayVal}
                    </p>
                  </div>
                );
              })}
            </div>
          ) : null}
          {asString(asRecord(embed.footer)?.text) ? (
            <p className="mt-3 border-t border-border pt-2 text-[0.7rem] text-muted-foreground">
              {asString(asRecord(embed.footer)?.text)}
            </p>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

function TelegramBubblePreview({ payload, translate }: { payload: unknown; translate: TFunction }) {
  const obj = asRecord(payload);
  const text = asString(obj?.text);
  const parseMode = asString(obj?.parse_mode);
  const rows = asArray(asRecord(obj?.reply_markup)?.inline_keyboard);

  // Strip simple Telegram HTML tags cleanly for visual card display without raw HTML injection.
  const stripped = text
    .replaceAll(/<\/?(b|strong|i|em|code|pre|s)>/gi, "")
    .replaceAll(/<a href="([^"]+)">([^<]+)<\/a>/gi, "$2 ($1)")
    .replaceAll("&#34;", '"')
    .replaceAll("&#39;", "'")
    .replaceAll("&quot;", '"')
    .replaceAll("&lt;", "<")
    .replaceAll("&gt;", ">")
    .replaceAll("&amp;", "&");
  const displayLines = localizeStructuredLines(stripped, translate);

  return (
    <div className="flex flex-col gap-2">
      <div className="max-w-lg rounded-xl border border-border bg-card p-4">
        <div className="mb-2 flex items-center justify-between gap-2">
          <span className="text-xs font-semibold text-primary">Watchpost Bot</span>
          {parseMode ? (
            <Badge variant="secondary" size="sm">
              {parseMode}
            </Badge>
          ) : null}
        </div>
        <pre className="whitespace-pre-wrap font-sans text-sm leading-relaxed text-foreground">
          {displayLines || "—"}
        </pre>
      </div>
      {rows.length > 0 ? (
        <div className="flex max-w-lg flex-col gap-1.5">
          {rows.map((row, rIdx) => (
            <div key={rIdx} className="flex gap-1.5">
              {asArray(row).map((btn, bIdx) => (
                <span
                  key={bIdx}
                  className="inline-flex flex-1 items-center justify-center gap-1.5 rounded-lg border border-border bg-muted/50 px-3 py-2 text-xs font-medium text-primary"
                >
                  <span>{localizeActionCaption(asString(asRecord(btn)?.text), translate)}</span>
                  <ExternalLink className="size-3" aria-hidden="true" />
                </span>
              ))}
            </div>
          ))}
        </div>
      ) : null}
    </div>
  );
}

function DingTalkCardPreview({ payload, translate }: { payload: unknown; translate: TFunction }) {
  const obj = asRecord(payload);
  const card = asRecord(obj?.actionCard) ?? asRecord(obj?.markdown);
  const title = asString(card?.title) || "Watchpost";
  const text = localizeStructuredLines(asString(card?.text), translate);
  const singleTitle = asString(card?.singleTitle);
  const multiButtons = asArray(card?.btns)
    .map((rawBtn) => asString(asRecord(rawBtn)?.title))
    .filter(Boolean);
  const actionButtons = multiButtons.length > 0 ? multiButtons : singleTitle ? [singleTitle] : [];

  return (
    <div className="max-w-lg overflow-hidden rounded-xl border border-border bg-card">
      <div className="border-b border-border bg-muted/45 px-4 py-2.5">
        <h3 className="text-sm font-semibold text-foreground">{title}</h3>
      </div>
      <div className="px-4 py-3.5">
        <pre className="whitespace-pre-wrap font-sans text-xs leading-relaxed text-muted-foreground">
          {text || "—"}
        </pre>
      </div>
      {actionButtons.length > 0 ? (
        <div className="divide-y divide-border border-t border-border">
          {actionButtons.map((btnTitle, idx) => (
            <div
              key={`${btnTitle}-${idx}`}
              className="flex items-center justify-between px-4 py-2.5 text-xs font-medium text-primary"
            >
              <span>{localizeActionCaption(btnTitle, translate)}</span>
              <ExternalLink className="size-3.5 shrink-0" aria-hidden="true" />
            </div>
          ))}
        </div>
      ) : null}
    </div>
  );
}

function FeishuCardPreview({ payload, translate }: { payload: unknown; translate: TFunction }) {
  const obj = asRecord(payload);
  const card = asRecord(obj?.card);
  const header = asRecord(card?.header);
  const headerTitle = asString(asRecord(header?.title)?.content) || "Watchpost";
  const templateTone = asString(header?.template);
  const elements = asArray(card?.elements);

  const headerToneClass =
    templateTone === "green"
      ? "bg-success/10 text-success-foreground border-success/25"
      : templateTone === "orange"
        ? "bg-warning/10 text-warning-foreground border-warning/25"
        : templateTone === "red"
          ? "bg-destructive/10 text-destructive-foreground border-destructive/25"
          : "bg-info/10 text-info-foreground border-info/25";

  return (
    <div className="max-w-lg overflow-hidden rounded-xl border border-border bg-card">
      <div className={cn("border-b px-4 py-2.5 text-sm font-semibold", headerToneClass)}>
        {headerTitle}
      </div>
      <div className="flex flex-col gap-3 p-4">
        {elements.map((rawEl, idx) => {
          const el = asRecord(rawEl);
          if (!el) return null;
          if (el.tag === "markdown") {
            return (
              <pre
                key={idx}
                className="whitespace-pre-wrap font-sans text-xs leading-relaxed text-foreground"
              >
                {asString(el.content)}
              </pre>
            );
          }
          if (el.tag === "div") {
            const fields = asArray(el.fields);
            return (
              <div key={idx} className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {fields.map((rawField, fIdx) => {
                  const fieldObj = asRecord(rawField);
                  const content = asString(asRecord(fieldObj?.text)?.content);
                  const [first, ...rest] = content.split("\n");
                  const label = localizeSummaryLabel(first?.replaceAll("**", "") ?? "", translate);
                  return (
                    <div
                      key={fIdx}
                      className={cn(
                        "rounded-lg bg-muted/50 px-2.5 py-2 text-xs",
                        fieldObj?.is_short === false && "sm:col-span-2",
                      )}
                    >
                      <p className="font-semibold text-foreground">{label}</p>
                      <p className="mt-0.5 break-all font-mono text-muted-foreground">
                        {rest.join("\n")}
                      </p>
                    </div>
                  );
                })}
              </div>
            );
          }
          if (el.tag === "action") {
            const actions = asArray(el.actions);
            return (
              <div key={idx} className="flex flex-wrap gap-2">
                {actions.map((a, aIdx) => (
                  <span
                    key={aIdx}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground"
                  >
                    <span>
                      {localizeActionCaption(
                        asString(asRecord(asRecord(a)?.text)?.content),
                        translate,
                      )}
                    </span>
                    <ExternalLink className="size-3" aria-hidden="true" />
                  </span>
                ))}
              </div>
            );
          }
          if (el.tag === "note") {
            const noteEls = asArray(el.elements);
            return (
              <p
                key={idx}
                className="border-t border-border pt-2 text-[0.7rem] text-muted-foreground"
              >
                {noteEls.map((n) => asString(asRecord(n)?.content)).join(" · ")}
              </p>
            );
          }
          return null;
        })}
      </div>
    </div>
  );
}

export function ImPlatformPreview({
  driver,
  formatMode,
  tone,
  locale,
  payload,
  adaptedMarkdown,
}: ImPlatformPreviewProps) {
  const { t, i18n } = useTranslation();
  const translate = locale ? i18n.getFixedT(locale) : t;
  const [tab, setTab] = useState<PreviewTab>("visual");
  const formattedJson = payload ? JSON.stringify(payload, null, 2) : "{}";

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <SegmentedTabs
          size="sm"
          ariaLabel={t("studio.im.visualCardTab")}
          value={tab}
          onChange={setTab}
          options={[
            { value: "visual", label: t("studio.im.visualCardTab") },
            { value: "dialect", label: t("studio.im.dialectTab") },
            { value: "json", label: t("studio.im.wireJsonTab") },
          ]}
        />
        <CopyButton value={tab === "dialect" ? adaptedMarkdown : formattedJson} />
      </div>

      {formatMode === "markdown" && DIALECT_NAMES[driver] ? (
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          <MessageSquare className="size-3.5 text-primary" strokeWidth={1.75} aria-hidden="true" />
          <span>
            {t("studio.im.dialectLabel")}:{" "}
            <strong className="font-medium text-foreground">{DIALECT_NAMES[driver]}</strong>
          </span>
        </div>
      ) : null}

      {tab === "visual" ? (
        driver === "slack" ? (
          <SlackCardPreview payload={payload} translate={translate} />
        ) : driver === "discord" ? (
          <DiscordEmbedPreview payload={payload} tone={tone} translate={translate} />
        ) : driver === "telegram" ? (
          <TelegramBubblePreview payload={payload} translate={translate} />
        ) : driver === "dingtalk" ? (
          <DingTalkCardPreview payload={payload} translate={translate} />
        ) : (
          <FeishuCardPreview payload={payload} translate={translate} />
        )
      ) : tab === "dialect" ? (
        <pre className="max-h-[460px] overflow-auto rounded-lg border border-border bg-card p-3.5 font-mono text-xs leading-relaxed whitespace-pre-wrap text-foreground">
          {adaptedMarkdown || "—"}
        </pre>
      ) : (
        <pre className="max-h-[460px] overflow-auto rounded-lg border border-border bg-card p-3.5 font-mono text-xs leading-relaxed text-foreground">
          {formattedJson}
        </pre>
      )}
    </div>
  );
}
