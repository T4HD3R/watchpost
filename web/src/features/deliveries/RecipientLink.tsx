import { useMutation } from "@tanstack/react-query";
import { Link2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { api, toApiError, unwrap } from "@/api/client";
import { Button } from "@/components/ui/button";
import { CopyButton } from "@/components/watchpost/CopyButton";
import { translateErrorCode } from "@/i18n";
import { formatDateTime } from "@/lib/format";

export function RecipientLink({ delivery, index }: { delivery: string; index: number }) {
  const { t, i18n } = useTranslation();
  const issue = useMutation({
    mutationFn: async (apply: boolean) =>
      unwrap(
        await api.POST("/api/v1/deliveries/{id}/attachments/{index}/share", {
          params: { path: { id: delivery, index } },
          body: { apply, ttl_seconds: 900 },
        }),
      ),
    retry: false,
  });
  const error = issue.error ? toApiError(issue.error) : null;
  const link = issue.data?.share_url
    ? new URL(issue.data.share_url, window.location.origin).href
    : "";
  return (
    <div className="flex basis-full flex-wrap items-center gap-2 border-t border-border pt-2">
      {link ? (
        <>
          <a className="underline underline-offset-4" href={link} target="_blank" rel="noreferrer">
            {t("recipient.open")}
          </a>
          <CopyButton value={link} label={t("recipient.copy")} size="xs" />
          <span className="text-muted-foreground" role="status">
            {t("recipient.expiry", { time: formatDateTime(issue.data?.expires_at, i18n.language) })}
          </span>
        </>
      ) : (
        <>
          {issue.data && (
            <span className="basis-full text-muted-foreground" role="status">
              {t("recipient.warning")}
            </span>
          )}
          <Button
            size="xs"
            variant={issue.data ? "default" : "outline"}
            disabled={issue.isPending}
            onClick={() => issue.mutate(Boolean(issue.data))}
          >
            <Link2 aria-hidden="true" />
            {t(issue.data ? "recipient.create" : "recipient.preview")}
          </Button>
          {issue.data && (
            <Button variant="ghost" size="xs" onClick={() => issue.reset()}>
              {t("common.cancel")}
            </Button>
          )}
        </>
      )}
      {error && (
        <span role="alert">{translateErrorCode(error.code, error.message, error.params)}</span>
      )}
    </div>
  );
}
