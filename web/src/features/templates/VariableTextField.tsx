import { Braces } from "lucide-react";
import {
  type ChangeEvent,
  type KeyboardEvent,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverPopup } from "@/components/ui/popover";
import { Textarea } from "@/components/ui/textarea";
import { cn } from "@/lib/utils";
import type { TemplateVariableSpec } from "./variableCatalog";

export interface VariableTextFieldProps {
  id?: string;
  ariaLabel?: string;
  value: string;
  onChange: (next: string) => void;
  variables: TemplateVariableSpec[];
  multiline?: boolean;
  rows?: number;
  placeholder?: string;
  disabled?: boolean;
  monospace?: boolean;
  className?: string;
  showInsertTrigger?: boolean;
}

interface TriggerState {
  start: number;
  end: number;
  query: string;
}

function detectOpenBraces(text: string, caret: number): TriggerState | null {
  const before = text.slice(0, caret);
  const openIdx = before.lastIndexOf("{{");
  if (openIdx === -1) return null;
  const afterOpen = before.slice(openIdx + 2);
  if (afterOpen.includes("}}") || afterOpen.includes("\n")) return null;
  return {
    start: openIdx,
    end: caret,
    query: afterOpen.trim().toLowerCase(),
  };
}

export function VariableTextField({
  id,
  ariaLabel,
  value,
  onChange,
  variables,
  multiline = false,
  rows = 4,
  placeholder,
  disabled = false,
  monospace = false,
  className,
  showInsertTrigger = true,
}: VariableTextFieldProps) {
  const { t } = useTranslation();
  const listboxId = useId();
  const wrapperRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement | HTMLTextAreaElement | null>(null);
  const pendingCaretRef = useRef<{ caret: number; expectedValue: string } | null>(null);
  const [trigger, setTrigger] = useState<TriggerState | null>(null);
  const [manualOpen, setManualOpen] = useState(false);
  const [activeIdx, setActiveIdx] = useState(0);

  const isOpen = !disabled && (trigger !== null || manualOpen);
  const query = trigger?.query ?? "";

  const matches = useMemo(() => {
    if (!query) return variables;
    return variables.filter((v) => {
      const desc = v.descriptionKey
        ? t(v.descriptionKey, { defaultValue: v.description })
        : v.description;
      return (
        v.path.toLowerCase().includes(query) ||
        desc.toLowerCase().includes(query) ||
        v.group.toLowerCase().includes(query)
      );
    });
  }, [query, t, variables]);

  const safeActiveIdx = matches.length === 0 ? 0 : Math.min(activeIdx, matches.length - 1);

  const closeMenu = () => {
    setTrigger(null);
    setManualOpen(false);
  };

  useLayoutEffect(() => {
    const pending = pendingCaretRef.current;
    if (!pending) return;
    pendingCaretRef.current = null;
    if (value !== pending.expectedValue) return;
    const el = inputRef.current;
    if (!el) return;
    el.focus();
    el.setSelectionRange(pending.caret, pending.caret);
  }, [value]);

  const insertToken = (spec: TemplateVariableSpec) => {
    const el = inputRef.current;
    const caret = el?.selectionStart ?? value.length;
    const start = trigger ? trigger.start : caret;
    let end = trigger ? trigger.end : (el?.selectionEnd ?? caret);
    // Avoid duplicating closing braces when editing inside an existing {{ ... }} span.
    if (trigger) {
      const trailing = value.slice(end);
      const closeMatch = /^[a-zA-Z0-9_.\s]*\}\}/.exec(trailing);
      if (closeMatch) {
        end += closeMatch[0].length;
      }
    }
    const next = `${value.slice(0, start)}${spec.token}${value.slice(end)}`;
    pendingCaretRef.current = { caret: start + spec.token.length, expectedValue: next };
    onChange(next);
    closeMenu();
  };

  const syncCaretTrigger = () => {
    const el = inputRef.current;
    if (!el) return;
    const caret = el.selectionStart ?? value.length;
    const found = detectOpenBraces(value, caret);
    setTrigger(found);
  };

  const handleChange = (e: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    const next = e.target.value;
    onChange(next);
    const caret = e.target.selectionStart ?? next.length;
    const found = detectOpenBraces(next, caret);
    setTrigger(found);
    if (found) {
      setManualOpen(false);
      setActiveIdx(0);
    }
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    if (!isOpen) return;
    if (e.key === "ArrowDown") {
      e.preventDefault();
      if (matches.length > 0) setActiveIdx((prev) => (prev + 1) % matches.length);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      if (matches.length > 0) setActiveIdx((prev) => (prev - 1 + matches.length) % matches.length);
    } else if (e.key === "Enter" || (e.key === "Tab" && !e.shiftKey)) {
      if (matches[safeActiveIdx]) {
        e.preventDefault();
        insertToken(matches[safeActiveIdx]);
      }
    } else if (e.key === "Escape") {
      e.preventDefault();
      closeMenu();
    }
  };

  useEffect(() => {
    if (!isOpen) return;
    const activeEl = document.getElementById(`${listboxId}-opt-${safeActiveIdx}`);
    activeEl?.scrollIntoView?.({ block: "nearest" });
  }, [isOpen, listboxId, safeActiveIdx]);

  const activeOptionId =
    isOpen && matches[safeActiveIdx] ? `${listboxId}-opt-${safeActiveIdx}` : undefined;

  return (
    <Popover
      open={isOpen}
      onOpenChange={(next) => {
        if (!next) closeMenu();
      }}
      modal={false}
    >
      <div ref={wrapperRef} className="relative">
        {multiline ? (
          <Textarea
            ref={(el) => {
              inputRef.current = el;
            }}
            id={id}
            aria-label={ariaLabel}
            // oxlint-disable-next-line jsx-a11y/prefer-tag-over-role -- caret-triggered {{ autocomplete requires ARIA combobox semantics on textarea
            role="combobox"
            aria-expanded={isOpen}
            aria-controls={isOpen ? listboxId : undefined}
            aria-activedescendant={activeOptionId}
            aria-autocomplete="list"
            rows={rows}
            disabled={disabled}
            placeholder={placeholder}
            value={value}
            onChange={handleChange}
            onKeyDown={handleKeyDown}
            onClick={syncCaretTrigger}
            onKeyUp={(e) => {
              if (["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) syncCaretTrigger();
            }}
            className={cn(
              monospace && "[&_textarea]:font-mono [&_textarea]:text-xs",
              showInsertTrigger && !disabled && "[&_textarea]:pe-9",
              "[&_textarea]:leading-relaxed [&_textarea]:resize-y",
              className,
            )}
          />
        ) : (
          <Input
            ref={(el) => {
              inputRef.current = el;
            }}
            id={id}
            type="text"
            aria-label={ariaLabel}
            // oxlint-disable-next-line jsx-a11y/prefer-tag-over-role -- caret-triggered {{ autocomplete requires ARIA combobox semantics on Input
            role="combobox"
            aria-expanded={isOpen}
            aria-controls={isOpen ? listboxId : undefined}
            aria-activedescendant={activeOptionId}
            aria-autocomplete="list"
            disabled={disabled}
            placeholder={placeholder}
            value={value}
            onChange={handleChange}
            onKeyDown={handleKeyDown}
            onClick={syncCaretTrigger}
            onKeyUp={(e) => {
              if (["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) syncCaretTrigger();
            }}
            className={cn(
              monospace && "[&_input]:font-mono [&_input]:text-xs",
              showInsertTrigger && !disabled && "[&_input]:pe-9",
              className,
            )}
          />
        )}

        {showInsertTrigger && !disabled ? (
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            onClick={() => {
              if (isOpen) {
                closeMenu();
              } else {
                setTrigger(null);
                setManualOpen(true);
                setActiveIdx(0);
                inputRef.current?.focus();
              }
            }}
            aria-label={t("templates.variables.insertTitle")}
            title={t("templates.variables.insertTitle")}
            className={cn(
              "absolute end-1 text-muted-foreground hover:text-foreground",
              multiline ? "top-1" : "top-1/2 -translate-y-1/2",
              isOpen && "bg-primary/12 text-primary hover:bg-primary/15 hover:text-primary",
            )}
          >
            <Braces className="size-3.5" strokeWidth={1.75} aria-hidden="true" />
          </Button>
        ) : null}
      </div>

      <PopoverPopup
        anchor={wrapperRef}
        side="bottom"
        align="start"
        sideOffset={4}
        initialFocus={false}
        finalFocus={false}
        className="w-(--anchor-width) min-w-64 max-w-md overflow-hidden p-0 [&_[data-slot=popover-viewport]]:p-0"
      >
        <div
          id={listboxId}
          // oxlint-disable-next-line jsx-a11y/prefer-tag-over-role -- rich variable suggestion popup cannot use native datalist
          role="listbox"
          aria-label={t("templates.variables.insertTitle")}
        >
          <div className="max-h-56 overflow-y-auto p-1 overscroll-contain">
            {matches.length === 0 ? (
              <p className="px-2.5 py-2 text-xs text-muted-foreground">
                {t("templates.variables.noMatches")}
              </p>
            ) : (
              matches.map((spec, idx) => {
                const selected = idx === safeActiveIdx;
                const desc = spec.descriptionKey
                  ? t(spec.descriptionKey, { defaultValue: spec.description })
                  : spec.description;
                return (
                  <Button
                    key={spec.path}
                    id={`${listboxId}-opt-${idx}`}
                    type="button"
                    variant="ghost"
                    size="sm"
                    tabIndex={-1}
                    // oxlint-disable-next-line jsx-a11y/prefer-tag-over-role -- listbox option inside custom variable autocomplete
                    role="option"
                    aria-selected={selected}
                    onMouseDown={(e) => {
                      e.preventDefault();
                    }}
                    onClick={() => insertToken(spec)}
                    onMouseEnter={() => setActiveIdx(idx)}
                    className={cn(
                      "h-auto w-full justify-between gap-3 rounded-md px-2.5 py-1.5 text-start font-normal text-xs sm:h-auto",
                      selected ? "bg-accent text-accent-foreground" : "text-muted-foreground",
                    )}
                  >
                    <span className="min-w-0">
                      <span className="block truncate font-mono font-medium text-foreground">
                        {spec.token}
                      </span>
                      <span className="block truncate text-[0.7rem] text-muted-foreground">
                        {desc}
                      </span>
                    </span>
                    <span className="shrink-0 rounded-md bg-muted px-1.5 py-0.5 text-[0.68rem] text-muted-foreground">
                      {t(`templates.variables.groups.${spec.group}`, {
                        defaultValue: spec.group,
                      })}
                    </span>
                  </Button>
                );
              })
            )}
          </div>
          <div className="border-t border-border bg-muted/40 px-2.5 py-1.5 text-[0.68rem] text-muted-foreground">
            {t("templates.variables.hintShortcut")}
          </div>
        </div>
      </PopoverPopup>
    </Popover>
  );
}
