import { AlertCircle, RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toApiError } from "@/api/client";
import { Alert, AlertAction, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { translateErrorCode } from "@/i18n";
import { cn } from "@/lib/utils";

export interface QueryErrorPanelProps {
  error?: unknown;
  title?: string;
  description?: string;
  onRetry?: () => void;
  isRetrying?: boolean;
  className?: string;
}

export function QueryErrorPanel({
  error,
  title,
  description,
  onRetry,
  isRetrying = false,
  className,
}: QueryErrorPanelProps) {
  const { t } = useTranslation();

  const resolvedDescription = (() => {
    if (description) return description;
    if (error !== undefined && error !== null) {
      const apiErr = toApiError(error);
      return translateErrorCode(apiErr.code, apiErr.message, apiErr.params);
    }
    return t("errors.loadFailedDesc");
  })();

  return (
    <Alert variant="error" className={cn("my-2", className)}>
      <AlertCircle aria-hidden="true" />
      <AlertTitle>{title ?? t("errors.loadFailedTitle")}</AlertTitle>
      <AlertDescription>{resolvedDescription}</AlertDescription>
      {onRetry ? (
        <AlertAction>
          <Button variant="outline" size="sm" onClick={onRetry} disabled={isRetrying}>
            <RefreshCw className={cn(isRetrying && "animate-spin")} aria-hidden="true" />
            <span>{t("common.retry")}</span>
          </Button>
        </AlertAction>
      ) : null}
    </Alert>
  );
}
