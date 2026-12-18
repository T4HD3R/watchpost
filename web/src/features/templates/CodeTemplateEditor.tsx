import { AlertTriangle, Bold, Braces, CheckCircle2, Code, Link2, List, Wand2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { FormField } from "@/components/watchpost/FormControls";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import type { TemplateVariableSpec } from "./variableCatalog";
import { VariableTextField } from "./VariableTextField";

export interface CodeTemplateEditorProps {
  mode: "markdown" | "html" | "raw_json" | "structured";
  markdownTpl: string;
  htmlTpl: string;
  textTpl: string;
  jsonTpl: string;
  disabled: boolean;
  variables: TemplateVariableSpec[];
  onChangeMarkdown: (val: string) => void;
  onChangeHtml: (val: string) => void;
  onChangeText: (val: string) => void;
  onChangeJson: (val: string) => void;
}

export function CodeTemplateEditor({
  mode,
  markdownTpl,
  htmlTpl,
  textTpl,
  jsonTpl,
  disabled,
  variables,
  onChangeMarkdown,
  onChangeHtml,
  onChangeText,
  onChangeJson,
}: CodeTemplateEditorProps) {
  const { t } = useTranslation();
  const [htmlPaneTab, setHtmlPaneTab] = useState<"html" | "text">("html");
  const toolbarRef = useRef<HTMLDivElement>(null);
  const [toolbarAnnouncement, setToolbarAnnouncement] = useState("");
  const [formatError, setFormatError] = useState<string | null>(null);

  // Roving tabindex fallback only when native `focusgroup` is unsupported.
  useEffect(() => {
    const bar = toolbarRef.current;
    if (!bar || "focusGroup" in HTMLElement.prototype) return;

    const getItems = () =>
      Array.from(bar.querySelectorAll<HTMLButtonElement>("button:not([hidden])"));
    const items = getItems();
    items.forEach((btn, idx) => {
      btn.tabIndex = idx === 0 ? 0 : -1;
    });

    const onFocusIn = (e: FocusEvent) => {
      const currentItems = getItems();
      if (e.target instanceof HTMLButtonElement && currentItems.includes(e.target)) {
        for (const b of currentItems) {
          b.tabIndex = b === e.target ? 0 : -1;
        }
      }
    };

    const onKeyDown = (e: KeyboardEvent) => {
      const currentItems = getItems();
      const idx = currentItems.indexOf(document.activeElement as HTMLButtonElement);
      if (idx === -1) return;
      const rtl = getComputedStyle(bar).direction === "rtl";
      let nextIdx: number | null = null;
      if (e.key === "ArrowRight")
        nextIdx = (idx + (rtl ? -1 : 1) + currentItems.length) % currentItems.length;
      else if (e.key === "ArrowLeft")
        nextIdx = (idx + (rtl ? 1 : -1) + currentItems.length) % currentItems.length;
      else if (e.key === "Home") nextIdx = 0;
      else if (e.key === "End") nextIdx = currentItems.length - 1;
      if (nextIdx !== null) {
        e.preventDefault();
        currentItems[nextIdx]?.focus();
      }
    };

    bar.addEventListener("focusin", onFocusIn);
    bar.addEventListener("keydown", onKeyDown);
    return () => {
      bar.removeEventListener("focusin", onFocusIn);
      bar.removeEventListener("keydown", onKeyDown);
    };
  }, [mode, htmlPaneTab]);

  const jsonStatus = useMemo(() => {
    if (mode !== "raw_json") return null;
    const trimmed = jsonTpl.trim();
    if (!trimmed) return { valid: false };
    const normalized = trimmed
      .replaceAll(/\{%[\s\S]*?%\}/g, "")
      .replaceAll(/"[^"]*\{\{[^}]+\}\}[^"]*"/g, '"placeholder"')
      .replaceAll(/\{\{[^}]+\}\}/g, "0");
    try {
      const parsed = JSON.parse(normalized) as unknown;
      return { valid: parsed !== null && typeof parsed === "object" };
    } catch {
      return { valid: false };
    }
  }, [jsonTpl, mode]);

  const appendSnippet = (snippet: string, label: string) => {
    if (disabled) return;
    if (mode === "markdown" || mode === "structured") {
      onChangeMarkdown(markdownTpl ? `${markdownTpl}\n${snippet}` : snippet);
    } else if (mode === "html") {
      if (htmlPaneTab === "html") {
        onChangeHtml(htmlTpl ? `${htmlTpl}\n${snippet}` : snippet);
      } else {
        onChangeText(textTpl ? `${textTpl}\n${snippet}` : snippet);
      }
    }
    setToolbarAnnouncement(label);
  };

  const formatJson = () => {
    if (disabled) return;
    try {
      const parsed = JSON.parse(jsonTpl) as unknown;
      onChangeJson(JSON.stringify(parsed, null, 2));
      setFormatError(null);
      setToolbarAnnouncement(t("templates.code.formatJson"));
    } catch {
      const msg = t("templates.code.jsonInvalid");
      setFormatError(msg);
      setToolbarAnnouncement(msg);
    }
  };

  const focusgroupAttr = { focusgroup: "toolbar wrap" } as Record<string, string>;

  return (
    <div className="wp-grid-frame flex flex-col gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border pb-3">
        <div
          ref={toolbarRef}
          role="toolbar"
          aria-label={t("templates.code.toolbarLabel")}
          className="flex flex-wrap items-center gap-1"
          {...focusgroupAttr}
        >
          {mode === "markdown" || mode === "structured" ? (
            <fieldset
              aria-label={t("templates.code.toolbarLabel")}
              className="m-0 flex items-center gap-0.5 border-0 p-0"
            >
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                disabled={disabled}
                aria-label={t("templates.code.bold")}
                title={t("templates.code.bold")}
                onClick={() => appendSnippet("**{{ rule.name }}**", t("templates.code.bold"))}
              >
                <Bold className="size-3.5" strokeWidth={1.75} aria-hidden="true" />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                disabled={disabled}
                aria-label={t("templates.code.code")}
                title={t("templates.code.code")}
                onClick={() => appendSnippet("`{{ file.name }}`", t("templates.code.code"))}
              >
                <Code className="size-3.5" strokeWidth={1.75} aria-hidden="true" />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                disabled={disabled}
                aria-label={t("templates.code.list")}
                title={t("templates.code.list")}
                onClick={() =>
                  appendSnippet(
                    "- File: {{ file.name }} ({{ file.size_human }})",
                    t("templates.code.list"),
                  )
                }
              >
                <List className="size-3.5" strokeWidth={1.75} aria-hidden="true" />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                disabled={disabled}
                aria-label={t("templates.code.link")}
                title={t("templates.code.link")}
                onClick={() =>
                  appendSnippet(
                    "[View Delivery]({{ delivery.detail_url }})",
                    t("templates.code.link"),
                  )
                }
              >
                <Link2 className="size-3.5" strokeWidth={1.75} aria-hidden="true" />
              </Button>
            </fieldset>
          ) : null}

          {mode === "raw_json" ? (
            <Button
              type="button"
              variant="ghost"
              size="xs"
              disabled={disabled}
              onClick={formatJson}
            >
              <Wand2 className="size-3.5" strokeWidth={1.75} aria-hidden="true" />
              <span>{t("templates.code.formatJson")}</span>
            </Button>
          ) : null}

          {mode !== "raw_json" ? (
            <Button
              type="button"
              variant="ghost"
              size="xs"
              disabled={disabled}
              onClick={() => appendSnippet("{{ file.name }}", t("templates.code.insertVariable"))}
            >
              <Braces className="size-3.5" strokeWidth={1.75} aria-hidden="true" />
              <span>{t("templates.code.insertVariable")}</span>
            </Button>
          ) : null}
        </div>

        {mode === "html" ? (
          <SegmentedTabs
            size="sm"
            ariaLabel={t("templates.modeLabel")}
            value={htmlPaneTab}
            onChange={setHtmlPaneTab}
            options={[
              { value: "html", label: t("templates.code.htmlTab") },
              { value: "text", label: t("templates.code.textTab") },
            ]}
          />
        ) : null}

        {mode === "raw_json" && jsonStatus ? (
          <Badge variant={jsonStatus.valid ? "success" : "warning"}>
            {jsonStatus.valid ? (
              <CheckCircle2 aria-hidden="true" />
            ) : (
              <AlertTriangle aria-hidden="true" />
            )}
            {jsonStatus.valid ? t("templates.code.jsonValid") : t("templates.code.jsonInvalid")}
          </Badge>
        ) : null}
      </div>

      <output aria-live="polite" className="visually-hidden">
        {toolbarAnnouncement}
      </output>

      {mode === "markdown" || mode === "structured" ? (
        <FormField
          id="tpl-code-markdown"
          label={
            mode === "structured"
              ? t("templates.code.structuredLabel")
              : t("templates.code.markdownLabel")
          }
        >
          <VariableTextField
            id="tpl-code-markdown"
            multiline
            rows={16}
            monospace
            disabled={disabled}
            variables={variables}
            value={markdownTpl}
            onChange={onChangeMarkdown}
            placeholder="**{{ rule.name }}** · {{ file.name }}"
            className="min-h-80"
          />
        </FormField>
      ) : null}

      {mode === "html" && htmlPaneTab === "html" ? (
        <FormField id="tpl-code-html" label={t("templates.code.htmlLabel")}>
          <VariableTextField
            id="tpl-code-html"
            multiline
            rows={16}
            monospace
            disabled={disabled}
            variables={variables}
            value={htmlTpl}
            onChange={onChangeHtml}
            placeholder="<h2>{{ rule.name }}</h2>"
            className="min-h-80"
          />
        </FormField>
      ) : null}

      {mode === "html" && htmlPaneTab === "text" ? (
        <FormField id="tpl-code-text" label={t("templates.code.textLabel")}>
          <VariableTextField
            id="tpl-code-text"
            multiline
            rows={16}
            monospace
            disabled={disabled}
            variables={variables}
            value={textTpl}
            onChange={onChangeText}
            placeholder="{{ rule.name }}: {{ file.name }}"
            className="min-h-80"
          />
        </FormField>
      ) : null}

      {mode === "raw_json" ? (
        <FormField id="tpl-code-json" label={t("templates.code.jsonLabel")} error={formatError}>
          <VariableTextField
            id="tpl-code-json"
            multiline
            rows={16}
            monospace
            disabled={disabled}
            variables={variables}
            value={jsonTpl}
            onChange={(next) => {
              if (formatError) setFormatError(null);
              onChangeJson(next);
            }}
            placeholder='{"file": "{{ file.name }}"}'
            className="min-h-80"
          />
        </FormField>
      ) : null}
    </div>
  );
}
