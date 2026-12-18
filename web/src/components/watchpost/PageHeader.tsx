import { ArrowLeft } from "lucide-react";
import { type ReactNode, useEffect } from "react";
import { Link } from "react-router";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

export interface PageHeaderProps {
  title: string;
  subtitle?: string;
  backTo?: string;
  backLabel?: string;
  actions?: ReactNode;
  className?: string;
}

export function PageHeader({
  title,
  subtitle,
  backTo,
  backLabel,
  actions,
  className,
}: PageHeaderProps) {
  useEffect(() => {
    document.title = `${title} · Watchpost`;
  }, [title]);

  return (
    <header
      className={cn(
        "flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between sm:gap-6",
        className,
      )}
    >
      <div className="min-w-0">
        {backTo && backLabel ? (
          <div className="mb-1.5">
            <Button
              variant="ghost"
              size="xs"
              className="-ms-2 text-muted-foreground hover:text-foreground"
              render={<Link to={backTo} />}
            >
              <ArrowLeft aria-hidden="true" />
              <span>{backLabel}</span>
            </Button>
          </div>
        ) : null}
        <h1 className="text-2xl font-semibold leading-tight tracking-tight text-foreground sm:text-[26px]">
          {title}
        </h1>
        {subtitle ? (
          <p className="mt-1 max-w-2xl text-sm leading-relaxed text-muted-foreground">{subtitle}</p>
        ) : null}
      </div>
      {actions ? (
        <div className="flex flex-wrap items-center gap-2 sm:shrink-0">{actions}</div>
      ) : null}
    </header>
  );
}
