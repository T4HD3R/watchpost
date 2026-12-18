import { Search, X } from "lucide-react";
import { useRef } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { cn } from "@/lib/utils";

export interface SearchFieldProps {
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  ariaLabel?: string;
  className?: string;
  size?: "sm" | "default" | "lg";
}

export function SearchField({
  value,
  onChange,
  placeholder,
  ariaLabel,
  className,
  size = "default",
}: SearchFieldProps) {
  const { t } = useTranslation();
  const inputRef = useRef<HTMLInputElement>(null);

  return (
    <InputGroup className={cn("w-full min-w-0 max-w-full sm:w-64", className)}>
      <InputGroupInput
        ref={inputRef}
        type="search"
        size={size}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder ?? t("common.search")}
        aria-label={ariaLabel ?? placeholder ?? t("common.search")}
      />
      <InputGroupAddon align="inline-start">
        <Search aria-hidden="true" />
      </InputGroupAddon>
      {value ? (
        <InputGroupAddon align="inline-end">
          <Button
            variant="ghost"
            size="icon-xs"
            onClick={() => {
              onChange("");
              inputRef.current?.focus();
            }}
            aria-label={t("common.clearFilters")}
          >
            <X aria-hidden="true" />
          </Button>
        </InputGroupAddon>
      ) : null}
    </InputGroup>
  );
}
