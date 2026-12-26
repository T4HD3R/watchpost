import { Check, Copy } from "lucide-react";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button, type ButtonProps } from "@/components/ui/button";
import { anchoredToastManager } from "@/components/ui/toast";
import { cn } from "@/lib/utils";

export interface CopyButtonProps {
  value: string;
  label?: string;
  size?: ButtonProps["size"];
  variant?: ButtonProps["variant"];
  className?: string;
}

export function CopyButton({
  value,
  label,
  size = "sm",
  variant = "outline",
  className,
}: CopyButtonProps) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  const [manual, setManual] = useState(false);
  const reducedMotion = useReducedMotion();
  const btnRef = useRef<HTMLButtonElement>(null);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setManual(false);
      setCopied(true);
      if (btnRef.current) {
        anchoredToastManager.add({
          title: t("common.copied"),
          timeout: 1500,
          data: { tooltipStyle: true },
          positionerProps: { anchor: btnRef.current, sideOffset: 6 },
        });
      }
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      setManual(true);
    }
  };

  return (
    <>
      <Button
        ref={btnRef}
        variant={variant}
        size={size}
        onClick={() => void handleCopy()}
        aria-label={copied ? t("common.copied") : (label ?? t("common.copy"))}
        className={cn("text-xs", className)}
      >
        <span
          className="relative inline-flex size-3.5 items-center justify-center"
          aria-hidden="true"
        >
          <AnimatePresence mode="wait" initial={false}>
            {copied ? (
              <motion.span
                key="check"
                initial={
                  reducedMotion ? { opacity: 0 } : { opacity: 0, scale: 0.4, filter: "blur(3px)" }
                }
                animate={
                  reducedMotion ? { opacity: 1 } : { opacity: 1, scale: 1, filter: "blur(0px)" }
                }
                exit={
                  reducedMotion ? { opacity: 0 } : { opacity: 0, scale: 0.4, filter: "blur(3px)" }
                }
                transition={{ type: "spring", duration: 0.25, bounce: 0 }}
                className="inline-flex text-success-foreground"
              >
                <Check className="size-3.5" strokeWidth={2} />
              </motion.span>
            ) : (
              <motion.span
                key="copy"
                initial={
                  reducedMotion ? { opacity: 0 } : { opacity: 0, scale: 0.4, filter: "blur(3px)" }
                }
                animate={
                  reducedMotion ? { opacity: 1 } : { opacity: 1, scale: 1, filter: "blur(0px)" }
                }
                exit={
                  reducedMotion ? { opacity: 0 } : { opacity: 0, scale: 0.4, filter: "blur(3px)" }
                }
                transition={{ type: "spring", duration: 0.25, bounce: 0 }}
                className="inline-flex"
              >
                <Copy className="size-3.5" strokeWidth={1.75} />
              </motion.span>
            )}
          </AnimatePresence>
        </span>
        <span className="max-w-44 truncate">
          {copied ? t("common.copied") : (label ?? t("common.copy"))}
        </span>
      </Button>
      {manual && (
        <label className="grid max-w-full gap-1 text-xs text-muted-foreground" aria-live="polite">
          {t("common.copyManually")}
          <input
            className="min-w-0 rounded border border-border bg-background px-2 py-1 font-mono text-foreground"
            readOnly
            value={value}
            onFocus={(e) => e.currentTarget.select()}
          />
        </label>
      )}
    </>
  );
}
