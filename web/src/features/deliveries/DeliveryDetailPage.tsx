import { Diagnosis } from "@/features/operations/Controls";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  Ban,
  CheckCircle2,
  ChevronDown,
  Download,
  FileText,
  Paperclip,
  RotateCcw,
  Send,
  Terminal,
  XCircle,
} from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useParams } from "react-router";
import { api, toApiError, unwrap } from "@/api/client";
import { Bar } from "@/components/charts/bar";
import { BarChart } from "@/components/charts/bar-chart";
import { BarXAxis } from "@/components/charts/bar-x-axis";
import { Grid } from "@/components/charts/grid";
import { ChartTooltip } from "@/components/charts/tooltip";
import { YAxis } from "@/components/charts/y-axis";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsList, TabsPanel, TabsTab } from "@/components/ui/tabs";
import { CopyButton } from "@/components/watchpost/CopyButton";
import { EmptyPanel } from "@/components/watchpost/EmptyPanel";
import { PageHeader } from "@/components/watchpost/PageHeader";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { DeliveryStatusBadge } from "@/components/watchpost/StatusBadges";
import { useToast } from "@/components/watchpost/ToastBridge";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";
import { formatBytes, formatDateTime, formatDurationMs } from "@/lib/format";

import { RecipientLink } from "./RecipientLink";

export function DeliveryDetailPage() {
  const { id } = useParams();
  const { t, i18n } = useTranslation();
  const { canOperate } = useAuth();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const locale = i18n.language;

  const [expandedAttemptReq, setExpandedAttemptReq] = useState<Record<string, boolean>>({});
  const [expandedAttemptRes, setExpandedAttemptRes] = useState<Record<string, boolean>>({});
  const [downloadingIdx, setDownloadingIdx] = useState<number | null>(null);

  const detailQuery = useQuery({
    queryKey: ["deliveries", "detail", id],
    enabled: Boolean(id),
    queryFn: async () =>
      unwrap(await api.GET("/api/v1/deliveries/{id}", { params: { path: { id: id ?? "" } } })),
    refetchInterval: (q) => {
      const st = q.state.data?.delivery?.status;
      return st === "pending" || st === "running" || st === "staged" ? 4000 : false;
    },
  });

  const retryMutation = useMutation({
    mutationFn: async () =>
      unwrap(
        await api.POST("/api/v1/deliveries/{id}/retry", { params: { path: { id: id ?? "" } } }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["deliveries"] });
      void queryClient.invalidateQueries({ queryKey: ["stats"] });
      pushToast(t("deliveries.retried"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const cancelMutation = useMutation({
    mutationFn: async () =>
      unwrap(
        await api.POST("/api/v1/deliveries/{id}/cancel", { params: { path: { id: id ?? "" } } }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["deliveries"] });
      void queryClient.invalidateQueries({ queryKey: ["stats"] });
      pushToast(t("deliveries.canceled"), "info");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const attemptBarData = useMemo(() => {
    const list = detailQuery.data?.attempts ?? [];
    return list.map((att) => ({
      name: `#${att.attempt_number}`,
      succeededMs: att.status === "succeeded" ? att.duration_ms : 0,
      failedMs: att.status === "succeeded" ? 0 : att.duration_ms,
      status: att.status,
      duration: att.duration_ms,
    }));
  }, [detailQuery.data?.attempts]);

  if (detailQuery.isLoading) {
    return (
      <div className="flex flex-col gap-6">
        <Skeleton className="h-14 w-80" />
        <Skeleton className="h-36 w-full rounded-xl" />
        <Skeleton className="h-64 w-full rounded-xl" />
      </div>
    );
  }

  if (detailQuery.isError) {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader
          title={t("deliveries.detailTitle", { id: id ?? "" })}
          backTo="/deliveries"
          backLabel={t("deliveries.backToList")}
        />
        <QueryErrorPanel
          error={detailQuery.error}
          onRetry={() => void detailQuery.refetch()}
          isRetrying={detailQuery.isFetching}
        />
      </div>
    );
  }

  if (!detailQuery.data) {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader
          title={t("deliveries.detailTitle", { id: id ?? "" })}
          backTo="/deliveries"
          backLabel={t("deliveries.backToList")}
        />
        <EmptyPanel
          icon={<Send className="size-4" aria-hidden="true" />}
          title={t("deliveries.notFound")}
          description={t("errors.ERR_NOT_FOUND")}
        />
      </div>
    );
  }

  const { delivery, attempts } = detailQuery.data;
  const plan = delivery.plan;
  const attachments = delivery.attachments ?? [];
  const hasPayload = Boolean(delivery.rendered_subject || delivery.rendered_body);

  const handleDownloadAttachment = async (index: number, filename: string) => {
    setDownloadingIdx(index);
    try {
      const res = unwrap(
        await api.POST("/api/v1/deliveries/{id}/attachments/{index}/ticket", {
          params: { path: { id: delivery.id, index } },
        }),
      );
      const a = document.createElement("a");
      a.href = res.download_url;
      a.download = filename || `attachment-${index}`;
      a.rel = "noreferrer";
      document.body.appendChild(a);
      a.click();
      a.remove();
    } catch (err) {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    } finally {
      setDownloadingIdx(null);
    }
  };

  return (
    <div className="flex flex-col gap-6">
      {(delivery.status === "failed" || delivery.last_error_code) && <Diagnosis id={delivery.id} />}
      <PageHeader
        title={plan?.rule_name || delivery.id}
        subtitle={`${delivery.channel_name} · ${t(`drivers.${delivery.channel_driver}`, { defaultValue: delivery.channel_driver })}`}
        backTo="/deliveries"
        backLabel={t("deliveries.backToList")}
        actions={
          <>
            <CopyButton value={delivery.id} label={delivery.id} />
            {canOperate && (delivery.status === "failed" || delivery.status === "canceled") ? (
              <Button
                variant="default"
                loading={retryMutation.isPending}
                onClick={() => retryMutation.mutate()}
              >
                <RotateCcw aria-hidden="true" />
                <span>{t("deliveries.retryAction")}</span>
              </Button>
            ) : null}
            {canOperate && (delivery.status === "pending" || delivery.status === "staged") ? (
              <Button
                variant="destructive-outline"
                loading={cancelMutation.isPending}
                onClick={() => cancelMutation.mutate()}
              >
                <Ban aria-hidden="true" />
                <span>{t("deliveries.cancelAction")}</span>
              </Button>
            ) : null}
          </>
        }
      />

      {/* Frozen Plan Metadata */}
      <section className="rounded-xl border border-border/80 bg-card p-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <DeliveryStatusBadge status={delivery.status} />
            {delivery.pipeline_group_id && delivery.stage === 1 ? (
              <Badge variant="info">{t("twoStage.stage1Badge")}</Badge>
            ) : delivery.pipeline_group_id && delivery.stage === 2 ? (
              <Badge variant="secondary">{t("twoStage.stage2Badge")}</Badge>
            ) : null}
            {delivery.dry_run ? (
              <Badge variant="warning">{t("deliveries.dryRunBadge")}</Badge>
            ) : null}
            <Badge variant="outline">
              {delivery.trigger_kind === "manual"
                ? t("ingestCurl.triggerLabel")
                : t(`triggers.${delivery.trigger_kind}`, { defaultValue: delivery.trigger_kind })}
            </Badge>
          </div>
          <span className="wp-tabular text-xs text-muted-foreground">
            {t("deliveries.colAttempts")}: {delivery.attempt_count}/{delivery.max_attempts}
          </span>
        </div>

        <dl className="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <div>
            <dt className="text-xs font-medium text-muted-foreground">
              {t("deliveries.colCreated")}
            </dt>
            <dd className="wp-tabular mt-1 text-sm font-medium text-foreground">
              {formatDateTime(delivery.created_at, locale)}
            </dd>
          </div>
          <div>
            <dt className="text-xs font-medium text-muted-foreground">{t("common.updated")}</dt>
            <dd className="wp-tabular mt-1 text-sm font-medium text-foreground">
              {formatDateTime(delivery.updated_at, locale)}
            </dd>
          </div>
          <div>
            <dt className="text-xs font-medium text-muted-foreground">
              {t("deliveries.externalId")}
            </dt>
            <dd
              className="mt-1 truncate font-mono text-xs font-medium text-foreground"
              title={delivery.external_id}
            >
              {delivery.external_id || "—"}
            </dd>
          </div>
          <div>
            <dt className="text-xs font-medium text-muted-foreground">{t("rules.actionName")}</dt>
            <dd className="mt-1 text-sm font-medium text-foreground">{plan?.action_name || "—"}</dd>
          </div>
        </dl>

        {delivery.last_error_code
          ? (() => {
              const translated = translateErrorCode(
                delivery.last_error_code,
                delivery.last_error_message,
              );
              const rawMsg = delivery.last_error_message?.trim() ?? "";
              const showRawDetail = rawMsg.length > 0 && !translated.includes(rawMsg);
              return (
                <div className="mt-4">
                  <Alert variant="error">
                    <AlertCircle aria-hidden="true" />
                    <AlertTitle>{translated}</AlertTitle>
                    {showRawDetail ? (
                      <AlertDescription className="text-xs">{rawMsg}</AlertDescription>
                    ) : null}
                  </Alert>
                </div>
              );
            })()
          : null}
      </section>

      {/* Tabbed Inspection Workspace: Rendered Payload / Attachments / Triggering File */}
      <section className="wp-grid-frame overflow-hidden">
        <Tabs defaultValue={hasPayload ? "rendered" : plan?.file ? "file" : "attachments"}>
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-5 pt-2">
            <TabsList variant="underline">
              <TabsTab value="rendered">{t("analytics.payloadTabRendered")}</TabsTab>
              <TabsTab value="attachments">
                <span>{t("analytics.payloadTabAttachments")}</span>
                <Badge variant="outline" size="sm" className="wp-tabular ms-1">
                  {attachments.length}
                </Badge>
              </TabsTab>
              <TabsTab value="file">{t("analytics.payloadTabFile")}</TabsTab>
            </TabsList>
          </div>

          <TabsPanel value="rendered" className="p-5">
            {!hasPayload ? (
              <p className="text-sm text-muted-foreground">{t("common.none")}</p>
            ) : (
              <div className="flex flex-col gap-3">
                {delivery.rendered_subject ? (
                  <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-muted/45 px-3.5 py-2.5">
                    <p className="min-w-0 truncate text-sm font-medium text-foreground">
                      {delivery.rendered_subject}
                    </p>
                    <CopyButton value={delivery.rendered_subject} size="xs" variant="ghost" />
                  </div>
                ) : null}
                {delivery.rendered_body ? (
                  <div className="relative">
                    <div className="absolute end-2.5 top-2.5 z-10">
                      <CopyButton value={delivery.rendered_body} size="xs" variant="outline" />
                    </div>
                    <pre className="max-h-80 overflow-auto rounded-lg border border-border bg-background p-4 pe-24 font-mono text-xs leading-relaxed text-foreground">
                      {delivery.rendered_body}
                    </pre>
                  </div>
                ) : null}
              </div>
            )}
          </TabsPanel>

          <TabsPanel value="attachments" className="p-5">
            {attachments.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("common.none")}</p>
            ) : (
              <ul className="divide-y divide-border rounded-lg border border-border">
                {attachments.map((att, idx) => (
                  <li
                    key={`${att.source_path}-${idx}`}
                    className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-xs"
                  >
                    <div className="flex min-w-0 items-center gap-2.5">
                      <Paperclip className="size-3.5 shrink-0 text-primary" aria-hidden="true" />
                      <div className="min-w-0">
                        <p className="truncate font-mono font-medium text-foreground">
                          <bdi>{att.delivered_name}</bdi>
                        </p>
                        {att.source_name !== att.delivered_name ? (
                          <p className="truncate font-mono text-[11px] text-muted-foreground">
                            ← <bdi>{att.source_name}</bdi>
                          </p>
                        ) : null}
                      </div>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge variant="outline" className="wp-tabular shrink-0">
                        {formatBytes(att.size, locale)}
                      </Badge>
                      {att.download_url ? (
                        <CopyButton
                          value={att.download_url}
                          label={t("twoStage.copyLink")}
                          size="xs"
                          variant="outline"
                        />
                      ) : null}
                      {att.blob_sha256 ? (
                        <Button
                          type="button"
                          variant="outline"
                          size="xs"
                          loading={downloadingIdx === idx}
                          disabled={downloadingIdx !== null}
                          onClick={() => void handleDownloadAttachment(idx, att.delivered_name)}
                        >
                          <Download aria-hidden="true" />
                          <span>{t("twoStage.downloadAttachment")}</span>
                        </Button>
                      ) : null}
                    </div>
                    {canOperate && att.blob_sha256 && (
                      <RecipientLink
                        key={delivery.id + ":" + idx}
                        delivery={delivery.id}
                        index={idx}
                      />
                    )}
                  </li>
                ))}
              </ul>
            )}
          </TabsPanel>

          <TabsPanel value="file" className="p-5">
            {!plan?.file ? (
              <p className="text-sm text-muted-foreground">{t("common.none")}</p>
            ) : (
              <dl className="grid grid-cols-1 gap-4 text-xs sm:grid-cols-3">
                <div className="rounded-lg border border-border bg-muted/30 p-3.5 sm:col-span-2">
                  <dt className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
                    <FileText className="size-3.5 text-primary" aria-hidden="true" />
                    <span>{t("events.colFile")}</span>
                  </dt>
                  <dd className="mt-2 break-all font-mono text-foreground">
                    <bdi>{plan.file.relative_path || plan.file.path}</bdi>
                  </dd>
                </div>
                <div className="rounded-lg border border-border bg-muted/30 p-3.5">
                  <dt className="text-xs font-medium text-muted-foreground">
                    {t("events.colSize")}
                  </dt>
                  <dd className="wp-tabular mt-2 text-base font-semibold text-foreground">
                    {formatBytes(plan.file.size, locale)}
                  </dd>
                </div>
                {plan.file.sha256 ? (
                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-muted/30 p-3.5 sm:col-span-3">
                    <div className="min-w-0">
                      <dt className="text-xs font-medium text-muted-foreground">SHA-256</dt>
                      <dd className="mt-1 break-all font-mono text-foreground">
                        {plan.file.sha256}
                      </dd>
                    </div>
                    <CopyButton value={plan.file.sha256} size="xs" />
                  </div>
                ) : null}
              </dl>
            )}
          </TabsPanel>
        </Tabs>
      </section>

      {/* Attempt Latency BarChart (when attempts exist) */}
      {attemptBarData.length > 0 ? (
        <section className="wp-grid-frame overflow-hidden">
          <div className="px-5 pt-5 pb-1">
            <h2 className="text-sm font-semibold text-foreground">
              {t("analytics.attemptLatencyTitle")}
            </h2>
            <p className="text-xs text-muted-foreground">{t("analytics.attemptLatencySubtitle")}</p>
          </div>
          <div className="px-4 pt-2 pb-5 sm:px-5">
            <BarChart
              data={attemptBarData}
              xDataKey="name"
              stacked
              barWidth={36}
              aspectRatio="5 / 1"
              animationDuration={600}
              margin={{ top: 14, right: 16, bottom: 30, left: 48 }}
            >
              <Grid horizontal numTicksRows={3} />
              <Bar dataKey="succeededMs" fill="var(--chart-1)" lineCap={4} />
              <Bar dataKey="failedMs" fill="var(--chart-5)" lineCap={4} />
              <BarXAxis />
              <YAxis numTicks={3} formatValue={(v) => (v > 0 ? `${Math.round(v)}ms` : "")} />
              <ChartTooltip
                showDots={false}
                rows={(point) => [
                  {
                    color: point.status === "succeeded" ? "var(--chart-1)" : "var(--chart-5)",
                    label: String(point.name ?? ""),
                    value: formatDurationMs(Number(point.duration ?? 0), locale),
                  },
                ]}
              />
            </BarChart>
          </div>
        </section>
      ) : null}

      {/* Chronological Attempt Audit Timeline with vertical rail & collapsible inspectors */}
      <section className="wp-grid-frame overflow-hidden">
        <div className="px-5 pt-5 pb-1">
          <h2 className="text-sm font-semibold text-foreground">
            {t("deliveries.attemptTimeline")}
          </h2>
        </div>

        <div className="p-5 pt-3">
          {!attempts || attempts.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t("deliveries.noAttempts")}</p>
          ) : (
            <ol className="relative ms-2.5 flex flex-col gap-5 border-s border-border ps-6">
              {attempts.map((att) => {
                const ok = att.status === "succeeded";
                const reqOpen = Boolean(expandedAttemptReq[att.id]);
                const resOpen = Boolean(expandedAttemptRes[att.id]);
                const respJson =
                  att.response_summary && Object.keys(att.response_summary).length > 0
                    ? JSON.stringify(att.response_summary, null, 2)
                    : "";

                return (
                  <li key={att.id} className="relative">
                    <span
                      aria-hidden="true"
                      className={`absolute -start-[31px] top-1.5 flex size-4 items-center justify-center rounded-full border-2 border-card ${
                        ok ? "bg-success" : "bg-destructive"
                      }`}
                    />
                    <div className="rounded-xl border border-border bg-background/60 p-4">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge variant={ok ? "success" : "error"}>
                            {ok ? (
                              <CheckCircle2 aria-hidden="true" />
                            ) : (
                              <XCircle aria-hidden="true" />
                            )}
                            {t("deliveries.attemptNumber", { n: att.attempt_number })}
                          </Badge>
                          <span className="text-sm font-medium text-foreground">
                            {att.channel_name}
                          </span>
                          <span className="text-xs text-muted-foreground">
                            (
                            {t(`drivers.${att.channel_driver}`, {
                              defaultValue: att.channel_driver,
                            })}
                            )
                          </span>
                          {!ok ? (
                            <Badge variant={att.retryable ? "warning" : "error"}>
                              {att.retryable
                                ? t("deliveries.retryable")
                                : t("deliveries.permanent")}
                            </Badge>
                          ) : null}
                        </div>
                        <div className="wp-tabular flex items-center gap-3 text-xs text-muted-foreground">
                          <Badge variant="outline" size="sm">
                            {formatDurationMs(att.duration_ms, locale)}
                          </Badge>
                          <span>{formatDateTime(att.started_at, locale)}</span>
                        </div>
                      </div>

                      {att.error_code
                        ? (() => {
                            const translated = translateErrorCode(
                              att.error_code,
                              att.error_message,
                            );
                            const rawMsg = att.error_message?.trim() ?? "";
                            const showRawDetail = rawMsg.length > 0 && !translated.includes(rawMsg);
                            return (
                              <p className="mt-3 rounded-lg border border-destructive/25 bg-destructive/6 px-3 py-2 text-xs text-destructive-foreground">
                                <span className="font-semibold">{translated}</span>
                                {showRawDetail ? (
                                  <span className="ms-2 opacity-85">({rawMsg})</span>
                                ) : null}
                              </p>
                            );
                          })()
                        : null}

                      {att.request_preview || respJson ? (
                        <div className="mt-3 flex flex-col gap-2 border-t border-border/70 pt-3">
                          {att.request_preview ? (
                            <Collapsible
                              open={reqOpen}
                              onOpenChange={(next) =>
                                setExpandedAttemptReq((prev) => ({ ...prev, [att.id]: next }))
                              }
                            >
                              <div className="flex items-center justify-between gap-2">
                                <CollapsibleTrigger
                                  render={
                                    <Button
                                      variant="ghost"
                                      size="xs"
                                      className="text-xs text-muted-foreground"
                                    />
                                  }
                                >
                                  <Terminal className="size-3.5" aria-hidden="true" />
                                  <span>{t("deliveries.requestPreview")}</span>
                                  <ChevronDown
                                    className={`size-3.5 transition-transform duration-150 ${reqOpen ? "rotate-180" : ""}`}
                                    aria-hidden="true"
                                  />
                                </CollapsibleTrigger>
                                {reqOpen ? (
                                  <CopyButton
                                    value={att.request_preview}
                                    size="xs"
                                    variant="ghost"
                                  />
                                ) : null}
                              </div>
                              <CollapsiblePanel>
                                <pre className="mt-2 max-h-56 overflow-auto rounded-lg border border-border bg-card p-3 font-mono text-xs text-foreground">
                                  {att.request_preview}
                                </pre>
                              </CollapsiblePanel>
                            </Collapsible>
                          ) : null}

                          {respJson ? (
                            <Collapsible
                              open={resOpen}
                              onOpenChange={(next) =>
                                setExpandedAttemptRes((prev) => ({ ...prev, [att.id]: next }))
                              }
                            >
                              <div className="flex items-center justify-between gap-2">
                                <CollapsibleTrigger
                                  render={
                                    <Button
                                      variant="ghost"
                                      size="xs"
                                      className="text-xs text-muted-foreground"
                                    />
                                  }
                                >
                                  <Terminal className="size-3.5" aria-hidden="true" />
                                  <span>{t("deliveries.responseSummary")}</span>
                                  <ChevronDown
                                    className={`size-3.5 transition-transform duration-150 ${resOpen ? "rotate-180" : ""}`}
                                    aria-hidden="true"
                                  />
                                </CollapsibleTrigger>
                                {resOpen ? (
                                  <CopyButton value={respJson} size="xs" variant="ghost" />
                                ) : null}
                              </div>
                              <CollapsiblePanel>
                                <pre className="mt-2 max-h-56 overflow-auto rounded-lg border border-border bg-card p-3 font-mono text-xs text-foreground">
                                  {respJson}
                                </pre>
                              </CollapsiblePanel>
                            </Collapsible>
                          ) : null}
                        </div>
                      ) : null}
                    </div>
                  </li>
                );
              })}
            </ol>
          )}
        </div>
      </section>
    </div>
  );
}
