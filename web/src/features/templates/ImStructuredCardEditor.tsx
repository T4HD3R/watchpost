import { ArrowDown, ArrowUp, RotateCcw } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { FormField, OptionSelect } from "@/components/watchpost/FormControls";
import {
  ALL_SUMMARY_FIELD_KEYS,
  DEFAULT_SUMMARY_FIELDS,
  normalizeSummaryFields,
} from "./studioPresets";

export interface ImStructuredCardEditorProps {
  tone: string;
  summaryFields: string[];
  disabled?: boolean;
  onChangeTone: (tone: string) => void;
  onChangeSummaryFields: (fields: string[]) => void;
}

export function ImStructuredCardEditor({
  tone,
  summaryFields,
  disabled = false,
  onChangeTone,
  onChangeSummaryFields,
}: ImStructuredCardEditorProps) {
  const { t } = useTranslation();
  const activeFields = normalizeSummaryFields(summaryFields);

  // Order checked fields first in their configured sequence, then remaining unchecked fields.
  const orderedKeys: string[] = [
    ...activeFields.filter((k) => (ALL_SUMMARY_FIELD_KEYS as readonly string[]).includes(k)),
    ...ALL_SUMMARY_FIELD_KEYS.filter((k) => !activeFields.includes(k)),
  ];

  const toggleField = (key: string, checked: boolean) => {
    if (checked) {
      if (!activeFields.includes(key)) {
        onChangeSummaryFields([...activeFields, key]);
      }
    } else {
      onChangeSummaryFields(activeFields.filter((k) => k !== key));
    }
  };

  const moveField = (key: string, delta: -1 | 1) => {
    const idx = activeFields.indexOf(key);
    if (idx === -1) return;
    const target = idx + delta;
    if (target < 0 || target >= activeFields.length) return;
    const next = [...activeFields];
    const [item] = next.splice(idx, 1);
    next.splice(target, 0, item);
    onChangeSummaryFields(next);
  };

  return (
    <div className="wp-grid-frame flex flex-col gap-4 p-4">
      <FormField id="im-card-tone" label={t("studio.im.toneLabel")}>
        <OptionSelect
          id="im-card-tone"
          disabled={disabled}
          value={tone || "info"}
          onValueChange={onChangeTone}
          options={[
            { value: "info", label: t("templates.blocks.fields.toneInfo") },
            { value: "success", label: t("templates.blocks.fields.toneSuccess") },
            { value: "warning", label: t("templates.blocks.fields.toneWarning") },
            { value: "danger", label: t("templates.blocks.fields.toneDanger") },
          ]}
        />
      </FormField>

      <div className="flex flex-col gap-2">
        <div className="flex items-center justify-between gap-2">
          <div>
            <p className="text-sm font-medium text-foreground">
              {t("studio.im.summaryFieldsLabel")}
            </p>
            <p className="text-xs text-muted-foreground">{t("studio.im.summaryFieldsHint")}</p>
          </div>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            disabled={disabled}
            onClick={() => onChangeSummaryFields([...DEFAULT_SUMMARY_FIELDS])}
          >
            <RotateCcw aria-hidden="true" />
            <span>{t("studio.im.resetDefaults")}</span>
          </Button>
        </div>

        <ul className="divide-y divide-border rounded-lg border border-border bg-background">
          {orderedKeys.map((key) => {
            const checked = activeFields.includes(key);
            const activeIdx = activeFields.indexOf(key);
            const label = t(`summaryFields.${key}`, { defaultValue: key });
            return (
              <li key={key} className="flex items-center justify-between gap-2 px-3 py-2 text-sm">
                <label className="flex flex-1 cursor-pointer items-center gap-2.5">
                  <Checkbox
                    disabled={disabled}
                    checked={checked}
                    onCheckedChange={(v) => toggleField(key, Boolean(v))}
                  />
                  <span
                    className={checked ? "font-medium text-foreground" : "text-muted-foreground"}
                  >
                    {label}
                  </span>
                </label>

                {checked ? (
                  <div className="flex items-center gap-0.5">
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-xs"
                      disabled={disabled || activeIdx <= 0}
                      onClick={() => moveField(key, -1)}
                      aria-label={t("studio.im.moveFieldUp", { field: label })}
                    >
                      <ArrowUp aria-hidden="true" />
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-xs"
                      disabled={
                        disabled || activeIdx === -1 || activeIdx >= activeFields.length - 1
                      }
                      onClick={() => moveField(key, 1)}
                      aria-label={t("studio.im.moveFieldDown", { field: label })}
                    >
                      <ArrowDown aria-hidden="true" />
                    </Button>
                  </div>
                ) : null}
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}
