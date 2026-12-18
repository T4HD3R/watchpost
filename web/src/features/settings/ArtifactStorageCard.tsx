import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { HardDrive, Trash2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { api, toApiError, unwrap } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Meter, MeterIndicator, MeterTrack } from "@/components/ui/meter";
import { Skeleton } from "@/components/ui/skeleton";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { useToast } from "@/components/watchpost/ToastBridge";
import { translateErrorCode } from "@/i18n";
import { formatBytes, formatNumber } from "@/lib/format";

export function ArtifactStorageCard() {
  const { t, i18n } = useTranslation();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const locale = i18n.language;

  const statsQuery = useQuery({
    queryKey: ["storage", "stats"],
    queryFn: async () => unwrap(await api.GET("/api/v1/storage/stats")),
  });

  const gcMutation = useMutation({
    mutationFn: async () => unwrap(await api.POST("/api/v1/storage/gc")),
    onSuccess: (res) => {
      queryClient.setQueryData(["storage", "stats"], res.stats);
      const removed =
        (res.report.evicted_blobs ?? 0) +
        (res.report.swept_orphan_files ?? 0) +
        (res.report.swept_legacy_snapshots ?? 0) +
        (res.report.swept_temp_files ?? 0);
      if (removed === 0 && (res.report.reclaimed_bytes ?? 0) === 0) {
        pushToast(t("storage.gcNothing"), "info");
      } else {
        pushToast(
          t("storage.gcSuccess", {
            count: removed,
            bytes: formatBytes(res.report.reclaimed_bytes ?? 0, locale),
          }),
          "success",
        );
      }
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  if (statsQuery.isLoading) {
    return <Skeleton className="h-44 w-full rounded-xl" />;
  }

  if (statsQuery.isError) {
    return (
      <QueryErrorPanel
        error={statsQuery.error}
        onRetry={() => void statsQuery.refetch()}
        isRetrying={statsQuery.isFetching}
      />
    );
  }

  const stats = statsQuery.data;
  const usedBytes = stats?.total_disk_bytes ?? 0;
  const maxBytes = stats?.max_blob_disk_bytes ?? 0;
  const pct = maxBytes > 0 ? Math.min(100, Math.round((usedBytes / maxBytes) * 100)) : 0;

  return (
    <section className="wp-grid-frame flex flex-col gap-4 p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-2 text-base font-semibold text-foreground">
            <HardDrive className="size-4 text-primary" aria-hidden="true" />
            <span>{t("storage.title")}</span>
          </h2>
          <p className="mt-0.5 text-xs text-muted-foreground">{t("storage.subtitle")}</p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          loading={gcMutation.isPending}
          onClick={() => gcMutation.mutate()}
        >
          <Trash2 aria-hidden="true" />
          <span>{gcMutation.isPending ? t("storage.gcRunning") : t("storage.runGc")}</span>
        </Button>
      </div>

      <dl className="grid grid-cols-1 gap-4 text-sm sm:grid-cols-3">
        <div>
          <dt className="text-xs font-medium text-muted-foreground">{t("storage.blobCount")}</dt>
          <dd className="wp-tabular mt-1 text-base font-semibold text-foreground">
            {formatNumber(stats?.blob_count ?? 0, locale)}
          </dd>
        </div>
        <div>
          <dt className="text-xs font-medium text-muted-foreground">{t("storage.diskUsage")}</dt>
          <dd className="wp-tabular mt-1 text-base font-semibold text-foreground">
            {formatBytes(usedBytes, locale)}
          </dd>
        </div>
        <div>
          <dt className="text-xs font-medium text-muted-foreground">{t("storage.quotaLabel")}</dt>
          <dd className="wp-tabular mt-1 text-base font-semibold text-foreground">
            {maxBytes > 0 ? formatBytes(maxBytes, locale) : t("storage.unlimited")}
          </dd>
        </div>
      </dl>

      {maxBytes > 0 ? (
        <div className="flex flex-col gap-1.5">
          <Meter value={pct} min={0} max={100} aria-label={t("storage.diskUsage")}>
            <MeterTrack className="rounded-full bg-muted">
              <MeterIndicator className="rounded-full" />
            </MeterTrack>
          </Meter>
          <p className="wp-tabular text-end text-xs text-muted-foreground">{pct}%</p>
        </div>
      ) : null}
    </section>
  );
}
