import { AlertTriangle, Ban, CheckCircle2, Clock, Loader2, XCircle } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Badge, type BadgeProps } from "@/components/ui/badge";

export type WatchpostTone = "neutral" | "accent" | "success" | "warning" | "danger" | "info";

function toneToVariant(tone: WatchpostTone): BadgeProps["variant"] {
  switch (tone) {
    case "accent":
      return "default";
    case "success":
      return "success";
    case "warning":
      return "warning";
    case "danger":
      return "error";
    case "info":
      return "info";
    default:
      return "secondary";
  }
}

export function ToneBadge({
  tone = "neutral",
  icon,
  children,
  className,
  size = "default",
}: {
  tone?: WatchpostTone;
  icon?: ReactNode;
  children: ReactNode;
  className?: string;
  size?: BadgeProps["size"];
}) {
  return (
    <Badge variant={toneToVariant(tone)} size={size} className={className}>
      {icon ? (
        <span className="inline-flex shrink-0 items-center" aria-hidden="true">
          {icon}
        </span>
      ) : null}
      {children}
    </Badge>
  );
}

export function DeliveryStatusBadge({ status }: { status: string }) {
  const { t } = useTranslation();
  switch (status) {
    case "succeeded":
      return (
        <Badge variant="success">
          <CheckCircle2 aria-hidden="true" />
          {t("status.succeeded")}
        </Badge>
      );
    case "running":
      return (
        <Badge variant="info">
          <Loader2 className="motion-safe:animate-spin" aria-hidden="true" />
          {t("status.running")}
        </Badge>
      );
    case "failed":
      return (
        <Badge variant="error">
          <XCircle aria-hidden="true" />
          {t("status.failed")}
        </Badge>
      );
    case "canceled":
      return (
        <Badge variant="secondary">
          <Ban aria-hidden="true" />
          {t("status.canceled")}
        </Badge>
      );
    case "staged":
      return (
        <Badge variant="secondary">
          <Clock aria-hidden="true" />
          {t("status.staged")}
        </Badge>
      );
    default:
      return (
        <Badge variant="warning">
          <Clock aria-hidden="true" />
          {t("status.pending")}
        </Badge>
      );
  }
}

export function HealthBadge({
  consecutiveFailures,
  lastSuccessAt,
}: {
  consecutiveFailures: number;
  lastSuccessAt?: string | null;
}) {
  const { t } = useTranslation();
  if (consecutiveFailures > 0) {
    return (
      <Badge variant="error">
        <AlertTriangle aria-hidden="true" />
        {t("channels.failures", { count: consecutiveFailures })}
      </Badge>
    );
  }
  if (lastSuccessAt) {
    return (
      <Badge variant="success">
        <CheckCircle2 aria-hidden="true" />
        {t("status.healthy")}
      </Badge>
    );
  }
  return <Badge variant="secondary">{t("status.untested")}</Badge>;
}

export function RoleBadge({ role }: { role: string }) {
  const { t } = useTranslation();
  const variant: BadgeProps["variant"] =
    role === "admin" ? "default" : role === "operator" ? "info" : "secondary";
  return <Badge variant={variant}>{t(`roles.${role}`, { defaultValue: role })}</Badge>;
}
