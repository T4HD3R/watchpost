import { AlertCircle, ChevronRight } from "lucide-react";
import { type ReactNode, useMemo, useState } from "react";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import {
  Select,
  SelectItem,
  SelectPopup,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { cn } from "@/lib/utils";

export interface FormFieldProps {
  id: string;
  label: string;
  hint?: string;
  error?: string | null;
  required?: boolean;
  optionalLabel?: string;
  children: ReactNode;
  className?: string;
}

export function FormField({
  id,
  label,
  hint,
  error,
  required,
  optionalLabel,
  children,
  className,
}: FormFieldProps) {
  return (
    <Field invalid={Boolean(error)} className={cn("w-full gap-1.5", className)}>
      <div className="flex w-full items-baseline justify-between gap-2">
        <FieldLabel htmlFor={id}>
          {label}
          {required ? (
            <span className="text-destructive-foreground" aria-hidden="true">
              *
            </span>
          ) : null}
        </FieldLabel>
        {!required && optionalLabel ? (
          <span className="text-xs text-muted-foreground">{optionalLabel}</span>
        ) : null}
      </div>
      {hint ? <FieldDescription id={`${id}-hint`}>{hint}</FieldDescription> : null}
      <div className="w-full">{children}</div>
      {error ? (
        <p
          id={`${id}-error`}
          role="alert"
          className="flex items-start gap-1.5 text-xs font-medium text-destructive-foreground"
        >
          <AlertCircle className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
          <span>{error}</span>
        </p>
      ) : null}
    </Field>
  );
}

export interface LabeledSwitchProps {
  id: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  description?: string;
  disabled?: boolean;
  className?: string;
}

export function LabeledSwitch({
  id,
  checked,
  onChange,
  label,
  description,
  disabled,
  className,
}: LabeledSwitchProps) {
  return (
    <label
      htmlFor={id}
      className={cn(
        "flex items-start justify-between gap-4 rounded-lg py-1.5",
        disabled ? "cursor-not-allowed opacity-64" : "cursor-pointer",
        className,
      )}
    >
      <span className="flex flex-col gap-0.5">
        <span className="text-sm font-medium text-foreground">{label}</span>
        {description ? (
          <span className="text-xs leading-relaxed text-muted-foreground">{description}</span>
        ) : null}
      </span>
      <Switch
        id={id}
        checked={checked}
        disabled={disabled}
        onCheckedChange={(next) => onChange(Boolean(next))}
      />
    </label>
  );
}

export interface SelectOption {
  value: string;
  label: string;
  disabled?: boolean;
}

const EMPTY_SENTINEL = "__wp_empty__";

export interface OptionSelectProps {
  id?: string;
  value: string;
  onValueChange: (value: string) => void;
  options: SelectOption[];
  placeholder?: string;
  disabled?: boolean;
  size?: "sm" | "default" | "lg";
  className?: string;
  ariaLabel?: string;
}

export function OptionSelect({
  id,
  value,
  onValueChange,
  options,
  placeholder,
  disabled,
  size = "default",
  className,
  ariaLabel,
}: OptionSelectProps) {
  const internalValue = value === "" ? EMPTY_SENTINEL : value;

  const { normalizedOptions, itemsRecord } = useMemo(() => {
    const normalized = options.map((o) => ({
      ...o,
      internalValue: o.value === "" ? EMPTY_SENTINEL : o.value,
    }));
    const record: Record<string, string> = {};
    for (const o of normalized) {
      record[o.internalValue] = o.label;
    }
    if (value !== "" && !(internalValue in record)) {
      record[internalValue] = value;
    }
    return { normalizedOptions: normalized, itemsRecord: record };
  }, [options, value, internalValue]);

  return (
    <Select
      items={itemsRecord}
      value={internalValue}
      disabled={disabled}
      onValueChange={(next) => {
        if (next === null) return;
        onValueChange(next === EMPTY_SENTINEL ? "" : String(next));
      }}
    >
      <SelectTrigger id={id} size={size} className={className} aria-label={ariaLabel}>
        <SelectValue placeholder={placeholder} />
      </SelectTrigger>
      <SelectPopup>
        {normalizedOptions.map((opt) => (
          <SelectItem key={opt.internalValue} value={opt.internalValue} disabled={opt.disabled}>
            {opt.label}
          </SelectItem>
        ))}
      </SelectPopup>
    </Select>
  );
}

export interface AdvancedSectionProps {
  title: string;
  summary?: string;
  defaultOpen?: boolean;
  children: ReactNode;
  className?: string;
}

export function AdvancedSection({
  title,
  summary,
  defaultOpen = false,
  children,
  className,
}: AdvancedSectionProps) {
  const [open, setOpen] = useState(defaultOpen);

  return (
    <Collapsible
      open={open}
      onOpenChange={setOpen}
      className={cn("rounded-lg bg-muted/35", className)}
    >
      <CollapsibleTrigger className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-3.5 py-2.5 text-left text-sm font-medium text-muted-foreground transition-colors hover:text-foreground">
        <span className="flex items-center gap-2">
          <ChevronRight
            className={cn("size-4 shrink-0 transition-transform duration-150", open && "rotate-90")}
            aria-hidden="true"
          />
          <span>{title}</span>
        </span>
        {summary && !open ? (
          <span className="truncate text-xs font-normal text-muted-foreground/80">{summary}</span>
        ) : null}
      </CollapsibleTrigger>
      <CollapsiblePanel>
        <div className="flex flex-col gap-4 px-3.5 pb-4 pt-1">{children}</div>
      </CollapsiblePanel>
    </Collapsible>
  );
}
