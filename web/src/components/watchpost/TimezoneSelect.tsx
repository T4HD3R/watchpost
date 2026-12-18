import { Globe } from "lucide-react";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import {
  Combobox,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
  ComboboxPopup,
} from "@/components/ui/combobox";
import { formatTimezoneLabel, isValidTimezone, TIMEZONE_OPTIONS } from "@/lib/timezone";

interface TimezoneItem {
  value: string;
  label: string;
  searchText: string;
}

export interface TimezoneSelectProps {
  id?: string;
  value: string;
  onChange: (ianaTimezone: string) => void;
  disabled?: boolean;
  placeholder?: string;
  ariaLabel?: string;
  size?: "sm" | "default" | "lg";
  className?: string;
}

export function TimezoneSelect({
  id,
  value,
  onChange,
  disabled = false,
  placeholder,
  ariaLabel,
  size = "default",
  className,
}: TimezoneSelectProps) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language;
  const normalizedValue = value.trim() || "UTC";

  const items = useMemo<TimezoneItem[]>(() => {
    const base: TimezoneItem[] = TIMEZONE_OPTIONS.map((opt) => {
      const label = formatTimezoneLabel(opt.value, locale);
      return {
        value: opt.value,
        label,
        searchText: `${label} ${opt.searchTerms}`.toLowerCase(),
      };
    });

    if (
      normalizedValue &&
      !base.some((item) => item.value === normalizedValue) &&
      isValidTimezone(normalizedValue)
    ) {
      const label = formatTimezoneLabel(normalizedValue, locale);
      base.unshift({
        value: normalizedValue,
        label,
        searchText: `${label} ${normalizedValue}`.toLowerCase(),
      });
    }

    return base;
  }, [locale, normalizedValue]);

  const selectedItem = useMemo(
    () => items.find((item) => item.value === normalizedValue) ?? items[0] ?? null,
    [items, normalizedValue],
  );

  return (
    <Combobox<TimezoneItem>
      items={items}
      value={selectedItem}
      disabled={disabled}
      itemToStringLabel={(item) => item.label}
      itemToStringValue={(item) => item.value}
      isItemEqualToValue={(a, b) => a.value === b.value}
      filter={(item, query) => {
        const q = query.trim().toLowerCase();
        if (!q) return true;
        return item.searchText.includes(q);
      }}
      onValueChange={(next) => {
        if (next) {
          onChange(next.value);
        }
      }}
    >
      <ComboboxInput
        id={id}
        size={size}
        className={className}
        aria-label={ariaLabel ?? t("timezones.label")}
        placeholder={placeholder ?? t("timezones.searchPlaceholder")}
        startAddon={<Globe aria-hidden="true" />}
      />
      <ComboboxPopup>
        <ComboboxEmpty>{t("timezones.noMatches")}</ComboboxEmpty>
        <ComboboxList>
          {(item: TimezoneItem) => (
            <ComboboxItem key={item.value} value={item}>
              {item.label}
            </ComboboxItem>
          )}
        </ComboboxList>
      </ComboboxPopup>
    </Combobox>
  );
}
