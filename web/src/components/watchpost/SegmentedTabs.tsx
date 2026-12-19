import type { ReactNode } from "react";
import {
  SegmentedControl,
  SegmentedControlItem,
  type SegmentedControlSize,
} from "@/components/ui/segmented-control";
import { cn } from "@/lib/utils";

export interface TabOption<T extends string> {
  value: T;
  label: string;
  icon?: ReactNode;
  count?: number;
}

export interface SegmentedTabsProps<T extends string> {
  options: TabOption<T>[];
  value: T;
  onChange: (value: T) => void;
  ariaLabel: string;
  size?: SegmentedControlSize;
  className?: string;
}

export function SegmentedTabs<T extends string>({
  options,
  value,
  onChange,
  ariaLabel,
  size = "default",
  className,
}: SegmentedTabsProps<T>) {
  return (
    <div className={cn("max-w-full overflow-x-auto", className)}>
      <SegmentedControl
        render={<fieldset />}
        aria-label={ariaLabel}
        size={size}
        className="m-0 border-0"
      >
        {options.map((opt) => {
          const active = opt.value === value;
          return (
            <SegmentedControlItem
              key={opt.value}
              aria-pressed={active}
              data-checked={active ? "" : undefined}
              onClick={() => {
                if (!active) onChange(opt.value);
              }}
            >
              {opt.icon ? (
                <span className="inline-flex shrink-0 items-center">{opt.icon}</span>
              ) : null}
              <span>{opt.label}</span>
              {opt.count !== undefined ? (
                <span className="wp-tabular text-xs font-normal text-muted-foreground">
                  {opt.count}
                </span>
              ) : null}
            </SegmentedControlItem>
          );
        })}
      </SegmentedControl>
    </div>
  );
}
