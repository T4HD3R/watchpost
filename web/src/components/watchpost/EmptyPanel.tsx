import type { ReactNode } from "react";
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";

export interface EmptyPanelProps {
  icon?: ReactNode;
  title: string;
  description: string;
  action?: ReactNode;
  className?: string;
}

export function EmptyPanel({ icon, title, description, action, className }: EmptyPanelProps) {
  return (
    <div className={cn("rounded-xl border border-border bg-card", className)}>
      <Empty className="py-12 md:py-14">
        <EmptyHeader>
          {icon ? (
            <EmptyMedia className="mb-3">
              <span className="flex size-10 items-center justify-center rounded-lg border border-border bg-muted/50 text-muted-foreground">
                {icon}
              </span>
            </EmptyMedia>
          ) : null}
          <EmptyTitle className="text-base font-medium tracking-tight">{title}</EmptyTitle>
          <EmptyDescription className="max-w-md text-sm">{description}</EmptyDescription>
        </EmptyHeader>
        {action ? <EmptyContent>{action}</EmptyContent> : null}
      </Empty>
    </div>
  );
}

export function TableSkeleton({ rows = 5, cols = 5 }: { rows?: number; cols?: number }) {
  return (
    <div className="rounded-xl border border-border bg-card p-4" aria-busy="true">
      <div className="flex flex-col gap-3">
        <div
          className="grid gap-4 border-b border-border pb-3"
          style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}
        >
          {Array.from({ length: cols }).map((_, colIdx) => (
            <Skeleton key={`head-${colIdx}`} className="h-3.5 w-20" />
          ))}
        </div>
        {Array.from({ length: rows }).map((_, rowIdx) => (
          <div
            key={rowIdx}
            className="grid gap-4 py-1"
            style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}
          >
            {Array.from({ length: cols }).map((__, colIdx) => (
              <Skeleton key={colIdx} className="h-5 w-full" />
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}
