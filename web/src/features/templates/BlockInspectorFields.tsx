import { Plus, Trash2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { FormField, OptionSelect } from "@/components/watchpost/FormControls";
import { type ContentBlock, extractKvRows, readStrProp } from "./blockModel";
import type { TemplateVariableSpec } from "./variableCatalog";
import { VariableTextField } from "./VariableTextField";

export interface BlockInspectorFieldsProps {
  block: ContentBlock;
  disabled: boolean;
  variables: TemplateVariableSpec[];
  onChangeProps: (nextProps: Record<string, unknown>) => void;
}

export function BlockInspectorFields({
  block,
  disabled,
  variables,
  onChangeProps,
}: BlockInspectorFieldsProps) {
  const { t } = useTranslation();
  const props = block.props ?? {};

  const setProp = (key: string, val: unknown) => {
    onChangeProps({ ...props, [key]: val });
  };

  switch (block.type) {
    case "header":
      return (
        <div className="grid grid-cols-1 gap-3 @[440px]:grid-cols-2">
          <FormField id={`${block.id}-badge`} label={t("templates.blocks.fields.badge")}>
            <VariableTextField
              id={`${block.id}-badge`}
              disabled={disabled}
              variables={variables}
              placeholder={t("templates.blocks.placeholders.badge")}
              value={readStrProp(props, "badge")}
              onChange={(v) => setProp("badge", v)}
            />
          </FormField>
          <FormField id={`${block.id}-title`} label={t("templates.blocks.fields.title")} required>
            <VariableTextField
              id={`${block.id}-title`}
              disabled={disabled}
              variables={variables}
              placeholder="{{ rule.name }}"
              value={readStrProp(props, "title")}
              onChange={(v) => setProp("title", v)}
            />
          </FormField>
          <FormField
            id={`${block.id}-subtitle`}
            label={t("templates.blocks.fields.subtitle")}
            className="@[440px]:col-span-2"
          >
            <VariableTextField
              id={`${block.id}-subtitle`}
              disabled={disabled}
              variables={variables}
              placeholder={t("templates.blocks.placeholders.subtitle")}
              value={readStrProp(props, "subtitle")}
              onChange={(v) => setProp("subtitle", v)}
            />
          </FormField>
        </div>
      );

    case "markdown":
      return (
        <FormField id={`${block.id}-content`} label={t("templates.blocks.fields.content")}>
          <VariableTextField
            id={`${block.id}-content`}
            multiline
            rows={4}
            monospace
            disabled={disabled}
            variables={variables}
            placeholder={t("templates.blocks.placeholders.markdown")}
            value={readStrProp(props, "content")}
            onChange={(v) => setProp("content", v)}
          />
        </FormField>
      );

    case "key_value": {
      const rows = extractKvRows(props);
      const updateRow = (idx: number, patch: { label?: string; value?: string }) => {
        const nextRows = rows.map((row, i) => (i === idx ? { ...row, ...patch } : row));
        setProp("items", nextRows);
      };
      const addRow = () => {
        setProp("items", [
          ...rows,
          { label: t("templates.blocks.placeholders.newField"), value: "{{ file.name }}" },
        ]);
      };
      const removeRow = (idx: number) => {
        setProp(
          "items",
          rows.filter((_, i) => i !== idx),
        );
      };

      return (
        <div className="flex flex-col gap-2.5">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-medium text-muted-foreground">
              {t("templates.blocks.fields.kvRows")} ({rows.length})
            </span>
            {!disabled ? (
              <Button variant="outline" size="sm" onClick={addRow}>
                <Plus aria-hidden="true" />
                <span>{t("templates.blocks.fields.addRow")}</span>
              </Button>
            ) : null}
          </div>

          <div className="flex flex-col gap-2">
            {rows.map((row, idx) => (
              <div
                key={`${block.id}-kv-${idx}`}
                className="grid grid-cols-1 gap-2 rounded-lg border border-border bg-muted/30 p-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_auto] sm:items-center"
              >
                <VariableTextField
                  ariaLabel={`${t("templates.blocks.fields.kvLabel")} ${idx + 1}`}
                  disabled={disabled}
                  variables={variables}
                  showInsertTrigger={false}
                  placeholder={t("templates.blocks.fields.kvLabel")}
                  value={row.label}
                  onChange={(v) => updateRow(idx, { label: v })}
                />
                <VariableTextField
                  ariaLabel={`${t("templates.blocks.fields.kvValue")} ${idx + 1}`}
                  disabled={disabled}
                  variables={variables}
                  monospace
                  placeholder="{{ file.size_human }}"
                  value={row.value}
                  onChange={(v) => updateRow(idx, { value: v })}
                />
                {!disabled ? (
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => removeRow(idx)}
                    aria-label={t("templates.blocks.fields.removeRow")}
                    className="text-destructive-foreground hover:text-destructive-foreground"
                  >
                    <Trash2 aria-hidden="true" />
                  </Button>
                ) : null}
              </div>
            ))}
          </div>
        </div>
      );
    }

    case "attachments":
      return (
        <div className="flex flex-col gap-2">
          <FormField
            id={`${block.id}-att-title`}
            label={t("templates.blocks.fields.attachmentsTitle")}
          >
            <VariableTextField
              id={`${block.id}-att-title`}
              disabled={disabled}
              variables={variables}
              placeholder={t("templates.blocks.placeholders.attachmentsTitle")}
              value={readStrProp(props, "title")}
              onChange={(v) => setProp("title", v)}
            />
          </FormField>
          <p className="text-xs leading-relaxed text-muted-foreground">
            {t("templates.blocks.fields.attachmentsAutoHint")}
          </p>
        </div>
      );

    case "callout":
      return (
        <div className="flex flex-col gap-3">
          <FormField id={`${block.id}-tone`} label={t("templates.blocks.fields.tone")}>
            <OptionSelect
              id={`${block.id}-tone`}
              disabled={disabled}
              value={readStrProp(props, "tone") || "info"}
              onValueChange={(v) => setProp("tone", v)}
              options={[
                { value: "info", label: t("templates.blocks.fields.toneInfo") },
                { value: "success", label: t("templates.blocks.fields.toneSuccess") },
                { value: "warning", label: t("templates.blocks.fields.toneWarning") },
                { value: "danger", label: t("templates.blocks.fields.toneDanger") },
              ]}
            />
          </FormField>
          <FormField id={`${block.id}-callout`} label={t("templates.blocks.fields.calloutContent")}>
            <VariableTextField
              id={`${block.id}-callout`}
              multiline
              rows={3}
              disabled={disabled}
              placeholder={t("templates.blocks.placeholders.callout")}
              variables={variables}
              value={readStrProp(props, "content")}
              onChange={(v) => setProp("content", v)}
            />
          </FormField>
        </div>
      );

    case "button":
      return (
        <div className="grid grid-cols-1 gap-3 @[440px]:grid-cols-2">
          <FormField id={`${block.id}-btn-label`} label={t("templates.blocks.fields.buttonLabel")}>
            <VariableTextField
              id={`${block.id}-btn-label`}
              disabled={disabled}
              variables={variables}
              placeholder={t("templates.blocks.placeholders.buttonLabel")}
              value={readStrProp(props, "label")}
              onChange={(v) => setProp("label", v)}
            />
          </FormField>
          <FormField id={`${block.id}-btn-url`} label={t("templates.blocks.fields.buttonUrl")}>
            <VariableTextField
              id={`${block.id}-btn-url`}
              disabled={disabled}
              variables={variables}
              monospace
              placeholder="{{ delivery.detail_url }}"
              value={readStrProp(props, "url")}
              onChange={(v) => setProp("url", v)}
            />
          </FormField>
        </div>
      );

    case "divider":
      return (
        <p className="text-xs leading-relaxed text-muted-foreground">
          {t("templates.blocks.fields.dividerHint")}
        </p>
      );

    case "footer":
      return (
        <FormField id={`${block.id}-footer`} label={t("templates.blocks.fields.footerText")}>
          <VariableTextField
            id={`${block.id}-footer`}
            multiline
            rows={2}
            disabled={disabled}
            variables={variables}
            placeholder={t("templates.blocks.placeholders.footerText")}
            value={readStrProp(props, "text")}
            onChange={(v) => setProp("text", v)}
          />
        </FormField>
      );

    default:
      return (
        <pre className="overflow-auto rounded-lg border border-border bg-muted/30 p-2.5 font-mono text-xs text-muted-foreground">
          {JSON.stringify(props, null, 2)}
        </pre>
      );
  }
}
