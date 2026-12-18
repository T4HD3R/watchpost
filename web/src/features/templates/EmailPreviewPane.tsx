import {
  AlertCircle,
  AlertTriangle,
  ChevronDown,
  FlaskConical,
  Monitor,
  Smartphone,
} from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import type { Schemas } from "@/api/client";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Textarea } from "@/components/ui/textarea";
import { Toggle } from "@/components/ui/toggle";
import { ToggleGroup } from "@/components/ui/toggle-group";
import { CopyButton } from "@/components/watchpost/CopyButton";
import { FormField, OptionSelect } from "@/components/watchpost/FormControls";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import { formatBytes, formatShortTime } from "@/lib/format";
import { cn } from "@/lib/utils";
import { SAMPLE_CONTEXT_PRESETS } from "./variableCatalog";

type RenderOutput = Schemas["RenderOutput"];
type FileEvent = Schemas["FileEvent"];

export type PreviewViewport = "desktop" | "mobile";
export type PreviewOutputView = "visual" | "text" | "html";

const EMAIL_PREVIEW_STYLE_TAG = `<style data-watchpost-preview="true">
table[role="presentation"] tr > td[style*="width:36%"],
table[role="presentation"] tr > td[style*="width: 36%"],
table[role="presentation"] tr:has(> td:nth-child(2):not([align="right"])) > td:first-child {
  white-space: nowrap;
  word-break: keep-all;
}
table[role="presentation"] tr > td[style*="width:36%"] + td,
table[role="presentation"] tr > td[style*="width: 36%"] + td,
table[role="presentation"] tr:has(> td:nth-child(2):not([align="right"])) > td:nth-child(2),
table[role="presentation"] tr:has(> td[align="right"]) > td:first-child {
  overflow-wrap: anywhere;
  word-break: break-word;
}
@media (max-width: 480px) {
  body > table[role="presentation"] {
    padding: 16px 8px !important;
  }
}
</style>`;

export function enhanceEmailPreviewHtml(rawHtml: string): string {
  if (!rawHtml) return rawHtml;
  const closeHeadIdx = rawHtml.search(/<\/head>/i);
  if (closeHeadIdx !== -1) {
    return `${rawHtml.slice(0, closeHeadIdx)}${EMAIL_PREVIEW_STYLE_TAG}${rawHtml.slice(closeHeadIdx)}`;
  }
  return `${EMAIL_PREVIEW_STYLE_TAG}${rawHtml}`;
}

export interface EmailPreviewPaneProps {
  category: string;
  mode: string;
  renderOutput: RenderOutput | null;
  isCompiling: boolean;
  compileError: string | null;
  undeclaredVariables: string[];
  contextSource: "sample" | "event";
  selectedPresetId: string;
  selectedEventId: string;
  events: FileEvent[];
  varsJson: string;
  varsError: string | null;
  onChangeContextSource: (src: "sample" | "event") => void;
  onChangePresetId: (id: string) => void;
  onChangeEventId: (id: string) => void;
  onChangeVarsJson: (text: string) => void;
  onAddMissingVars?: (paths: string[]) => void;
}

export function EmailPreviewPane({
  category,
  mode,
  renderOutput,
  isCompiling,
  compileError,
  undeclaredVariables,
  contextSource,
  selectedPresetId,
  selectedEventId,
  events,
  varsJson,
  varsError,
  onChangeContextSource,
  onChangePresetId,
  onChangeEventId,
  onChangeVarsJson,
  onAddMissingVars,
}: EmailPreviewPaneProps) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language;
  const [viewport, setViewport] = useState<PreviewViewport>("desktop");
  const [outputView, setOutputView] = useState<PreviewOutputView>("visual");
  const [contextOpen, setContextOpen] = useState(false);

  const statusLabel = compileError
    ? t("templates.preview.error")
    : isCompiling
      ? t("templates.preview.compiling")
      : t("templates.preview.synced");

  const isHtmlCapable = category === "email" && mode !== "raw_json";
  const effectiveView: PreviewOutputView = isHtmlCapable ? outputView : "text";
  const missingCustomVars = undeclaredVariables.filter((v) => v.startsWith("vars."));
  const rawHtml = renderOutput?.html ?? "";
  const visualPreviewHtml = useMemo(
    () => (rawHtml ? enhanceEmailPreviewHtml(rawHtml) : ""),
    [rawHtml],
  );

  const presetOptions = useMemo(
    () =>
      SAMPLE_CONTEXT_PRESETS.map((p) => ({
        value: p.id,
        label: t(p.labelKey, { defaultValue: p.label }),
      })),
    [t],
  );

  const eventOptions = useMemo(
    () =>
      events.map((ev) => ({
        value: ev.id,
        label: `${ev.relative_path || ev.path} (${formatBytes(ev.size, locale)} · ${formatShortTime(ev.created_at, locale)})`,
      })),
    [events, locale],
  );

  return (
    <section
      aria-label={t("templates.preview.title")}
      className="wp-grid-frame flex flex-col overflow-hidden"
    >
      {/* Preview Header Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-muted/35 px-4 py-2.5">
        <div className="flex items-center gap-2">
          <h2 className="text-xs font-semibold text-foreground">{t("templates.preview.title")}</h2>
          <Badge variant={compileError ? "error" : isCompiling ? "info" : "success"}>
            <span key={statusLabel} className="t-text-swap-in">
              {statusLabel}
            </span>
          </Badge>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {isHtmlCapable && effectiveView === "visual" ? (
            <ToggleGroup
              variant="outline"
              value={[viewport]}
              onValueChange={(values) => {
                const next = values[0];
                if (next === "desktop" || next === "mobile") setViewport(next);
              }}
              aria-label={t("templates.preview.viewportLabel")}
            >
              <Toggle
                value="desktop"
                size="sm"
                aria-label={t("templates.preview.desktop")}
                title={t("templates.preview.desktop")}
              >
                <Monitor aria-hidden="true" />
                <span className="hidden xl:inline">{t("templates.preview.desktop")}</span>
              </Toggle>
              <Toggle
                value="mobile"
                size="sm"
                aria-label={t("templates.preview.mobile")}
                title={t("templates.preview.mobile")}
              >
                <Smartphone aria-hidden="true" />
                <span className="hidden xl:inline">{t("templates.preview.mobile")}</span>
              </Toggle>
            </ToggleGroup>
          ) : null}

          {isHtmlCapable ? (
            <SegmentedTabs
              size="sm"
              ariaLabel={t("templates.preview.outputViewLabel")}
              value={outputView}
              onChange={setOutputView}
              options={[
                { value: "visual", label: t("templates.preview.viewVisual") },
                { value: "text", label: t("templates.preview.viewText") },
                { value: "html", label: t("templates.preview.viewHtml") },
              ]}
            />
          ) : null}
        </div>
      </div>

      {/* Undeclared variable banner */}
      {undeclaredVariables.length > 0 ? (
        <output aria-live="polite" className="border-b border-warning/30 bg-warning/8 px-4 py-2.5">
          <div className="flex flex-col gap-2 text-xs">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="inline-flex items-center gap-1.5 font-semibold text-warning-foreground">
                <AlertTriangle
                  className="size-3.5 shrink-0"
                  strokeWidth={1.75}
                  aria-hidden="true"
                />
                <span>
                  {undeclaredVariables.length === 1
                    ? t("templates.warnings.undeclaredTitle", { count: 1 })
                    : t("templates.warnings.undeclaredTitlePlural", {
                        count: undeclaredVariables.length,
                      })}
                </span>
              </span>
              {missingCustomVars.length > 0 && onAddMissingVars ? (
                <Button
                  variant="outline"
                  size="xs"
                  onClick={() => onAddMissingVars(missingCustomVars)}
                >
                  {t("templates.warnings.addMissingVars")}
                </Button>
              ) : null}
            </div>
            <p className="leading-relaxed text-muted-foreground">
              {t("templates.warnings.undeclaredDesc")}
            </p>
            <div className="flex flex-wrap gap-1.5">
              {undeclaredVariables.map((v) => (
                <code
                  key={v}
                  className="rounded-md border border-warning/35 bg-card px-1.5 py-0.5 font-mono text-[0.7rem] text-warning-foreground"
                >
                  {`{{ ${v} }}`}
                </code>
              ))}
            </div>
          </div>
        </output>
      ) : null}

      {/* Compile error alert */}
      {compileError ? (
        <div className="border-b border-border p-3">
          <Alert variant="error" className="text-xs">
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{t("templates.warnings.syntaxError")}</AlertTitle>
            <AlertDescription className="break-words font-mono text-xs">
              {compileError}
            </AlertDescription>
          </Alert>
        </div>
      ) : null}

      {/* Subject preview strip */}
      <div className="flex items-center justify-between gap-3 border-b border-border bg-card px-4 py-2.5 text-xs">
        <div className="flex min-w-0 items-baseline gap-2">
          <span className="shrink-0 font-medium text-muted-foreground">
            {t("templates.preview.subjectPrefix")}:
          </span>
          <span
            className="truncate font-medium text-foreground"
            title={renderOutput?.subject || ""}
          >
            {renderOutput?.subject || "-"}
          </span>
        </div>
        {renderOutput ? (
          <CopyButton
            value={
              effectiveView === "html"
                ? renderOutput.html
                : mode === "raw_json"
                  ? renderOutput.json || renderOutput.text
                  : renderOutput.text
            }
          />
        ) : null}
      </div>

      {/* Main preview surface */}
      <div className="flex-1 bg-muted/25 p-4">
        {effectiveView === "visual" && renderOutput?.html ? (
          <div
            className={cn(
              "wp-preview-frame overflow-hidden rounded-xl border border-border bg-[#f4f4f5] shadow-xs",
              viewport === "mobile" ? "max-w-[375px]" : "max-w-[640px]",
            )}
          >
            <iframe
              sandbox=""
              referrerPolicy="no-referrer"
              title={t("templates.preview.iframeTitle")}
              srcDoc={visualPreviewHtml}
              className="block h-[540px] w-full border-0 bg-white"
            />
          </div>
        ) : effectiveView === "html" ? (
          <pre className="max-h-[540px] overflow-auto rounded-lg border border-border bg-card p-3.5 font-mono text-xs leading-relaxed text-foreground">
            {renderOutput?.html || "-"}
          </pre>
        ) : (
          <pre className="max-h-[540px] overflow-auto rounded-lg border border-border bg-card p-3.5 font-mono text-xs leading-relaxed whitespace-pre-wrap text-foreground">
            {mode === "raw_json"
              ? renderOutput?.json || renderOutput?.text || "-"
              : renderOutput?.text || "-"}
          </pre>
        )}
      </div>

      {/* Collapsible Sample / Real FileContext & Variables lab */}
      <Collapsible
        open={contextOpen}
        onOpenChange={setContextOpen}
        className="border-t border-border bg-card"
      >
        <CollapsibleTrigger className="flex w-full cursor-pointer items-center justify-between gap-2 px-4 py-2.5 text-xs font-medium text-muted-foreground transition-colors hover:bg-accent/50 hover:text-foreground">
          <span className="inline-flex items-center gap-2">
            <FlaskConical className="size-3.5 text-primary" strokeWidth={1.75} aria-hidden="true" />
            <span>{t("templates.preview.contextTitle")}</span>
            <Badge variant="secondary" size="sm">
              {contextSource === "event"
                ? t("templates.preview.sourceEvent")
                : t("templates.preview.sourceSample")}
            </Badge>
          </span>
          <ChevronDown
            data-open={contextOpen ? "true" : "false"}
            className="t-acc-chevron size-4 text-muted-foreground"
            strokeWidth={1.75}
            aria-hidden="true"
          />
        </CollapsibleTrigger>

        <CollapsiblePanel>
          <div className="flex flex-col gap-3 border-t border-border bg-muted/20 px-4 py-3.5">
            <SegmentedTabs
              size="sm"
              ariaLabel={t("templates.preview.contextTitle")}
              value={contextSource}
              onChange={onChangeContextSource}
              options={[
                { value: "sample", label: t("templates.preview.sourceSample") },
                {
                  value: "event",
                  label: t("templates.preview.sourceEvent"),
                  count: events.length,
                },
              ]}
            />

            {contextSource === "sample" ? (
              <FormField id="preview-sample-preset" label={t("templates.preview.presetLabel")}>
                <OptionSelect
                  id="preview-sample-preset"
                  value={selectedPresetId}
                  onValueChange={onChangePresetId}
                  options={presetOptions}
                />
              </FormField>
            ) : events.length === 0 ? (
              <p className="text-xs leading-relaxed text-muted-foreground">
                {t("templates.preview.noEventsHint")}
              </p>
            ) : (
              <FormField id="preview-real-event" label={t("templates.preview.eventLabel")}>
                <OptionSelect
                  id="preview-real-event"
                  value={selectedEventId}
                  onValueChange={onChangeEventId}
                  options={eventOptions}
                />
              </FormField>
            )}

            <FormField
              id="preview-test-vars"
              label={t("templates.preview.variablesLabel")}
              hint={t("templates.preview.variablesHint")}
              error={varsError}
            >
              <Textarea
                id="preview-test-vars"
                rows={4}
                placeholder='{"team": "Finance"}'
                aria-invalid={Boolean(varsError) || undefined}
                className="min-h-20 font-mono text-xs"
                value={varsJson}
                onChange={(e) => onChangeVarsJson(e.target.value)}
              />
            </FormField>
          </div>
        </CollapsiblePanel>
      </Collapsible>
    </section>
  );
}
