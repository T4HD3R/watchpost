import { BulkOperations } from "@/features/operations/Controls";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Activity,
  Ban,
  Clock,
  Gauge as GaugeIcon,
  Pause,
  Play,
  RefreshCw,
  RotateCcw,
  Wrench,
} from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { api, toApiError, unwrap } from "@/api/client";
import { Gauge } from "@/components/charts/gauge";
import { Grid } from "@/components/charts/grid";
import { LiveLine } from "@/components/charts/live-line";
import { LiveLineChart, type LiveLinePoint } from "@/components/charts/live-line-chart";
import { LiveXAxis } from "@/components/charts/live-x-axis";
import { LiveYAxis } from "@/components/charts/live-y-axis";
import { ChartTooltip } from "@/components/charts/tooltip";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { EmptyPanel, TableSkeleton } from "@/components/watchpost/EmptyPanel";
import { PageHeader } from "@/components/watchpost/PageHeader";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { DeliveryStatusBadge } from "@/components/watchpost/StatusBadges";
import { useToast } from "@/components/watchpost/ToastBridge";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";
import { formatDateTime, formatNumber, formatRelativeTime } from "@/lib/format";

export function QueuePage() {
  const { t, i18n } = useTranslation();
  const { canOperate } = useAuth();
  const [errorCode, setErrorCode] = useState("");
  const [picked, setPicked] = useState<string[]>([]);
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const locale = i18n.language;

  const [pollingEnabled, setPollingEnabled] = useState(true);
  const [liveSeries, setLiveSeries] = useState<LiveLinePoint[]>(() => {
    const nowSec = Math.floor(Date.now() / 1000);
    return [
      { time: nowSec - 15, value: 0 },
      { time: nowSec - 10, value: 0 },
      { time: nowSec - 5, value: 0 },
      { time: nowSec, value: 0 },
    ];
  });
  const [lastSampledAt, setLastSampledAt] = useState(0);

  const statsQuery = useQuery({
    queryKey: ["stats", "queue"],
    queryFn: async () => unwrap(await api.GET("/api/v1/stats/queue")),
    refetchInterval: pollingEnabled ? 5_000 : false,
  });

  const stats = statsQuery.data;
  const activeDepth = (stats?.running ?? 0) + (stats?.pending ?? 0) + (stats?.retrying ?? 0);

  if (stats && statsQuery.dataUpdatedAt > 0 && statsQuery.dataUpdatedAt !== lastSampledAt) {
    setLastSampledAt(statsQuery.dataUpdatedAt);
    const sampleSec = Math.floor(statsQuery.dataUpdatedAt / 1000);
    setLiveSeries((prev) => {
      const last = prev.at(-1);
      if (last && last.time === sampleSec && last.value === activeDepth) return prev;
      return [...prev.slice(-39), { time: sampleSec, value: activeDepth }];
    });
  }

  const runningQuery = useQuery({
    queryKey: ["deliveries", "queue-running", errorCode],
    queryFn: async () =>
      unwrap(
        await api.GET("/api/v1/deliveries", {
          params: {
            query: { status: "running", error_code: errorCode || undefined, limit: 50, offset: 0 },
          },
        }),
      ),
    refetchInterval: pollingEnabled ? 5_000 : false,
  });

  const pendingQuery = useQuery({
    queryKey: ["deliveries", "queue-pending", errorCode],
    queryFn: async () =>
      unwrap(
        await api.GET("/api/v1/deliveries", {
          params: {
            query: { status: "pending", error_code: errorCode || undefined, limit: 50, offset: 0 },
          },
        }),
      ),
    refetchInterval: pollingEnabled ? 5_000 : false,
  });

  const stagedQuery = useQuery({
    queryKey: ["deliveries", "queue-staged", errorCode],
    queryFn: async () =>
      unwrap(
        await api.GET("/api/v1/deliveries", {
          params: {
            query: { status: "staged", error_code: errorCode || undefined, limit: 50, offset: 0 },
          },
        }),
      ),
    refetchInterval: pollingEnabled ? 5_000 : false,
  });

  const reapMutation = useMutation({
    mutationFn: async () => unwrap(await api.POST("/api/v1/deliveries/reap")),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: ["deliveries"] });
      void queryClient.invalidateQueries({ queryKey: ["stats", "queue"] });
      if (res.reaped > 0) {
        pushToast(t("queue.reapedCount", { count: res.reaped }), "success");
      } else {
        pushToast(t("queue.noReaped"), "info");
      }
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const retryMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(await api.POST("/api/v1/deliveries/{id}/retry", { params: { path: { id } } })),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["deliveries"] });
      void queryClient.invalidateQueries({ queryKey: ["stats", "queue"] });
      pushToast(t("deliveries.retriedToast"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const cancelMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(await api.POST("/api/v1/deliveries/{id}/cancel", { params: { path: { id } } })),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["deliveries"] });
      void queryClient.invalidateQueries({ queryKey: ["stats", "queue"] });
      pushToast(t("deliveries.canceledToast"), "info");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const activeItems = [
    ...(runningQuery.data?.items ?? []),
    ...(pendingQuery.data?.items ?? []),
    ...(stagedQuery.data?.items ?? []),
  ];
  const loading = runningQuery.isLoading || pendingQuery.isLoading || stagedQuery.isLoading;

  const terminalCount = (stats?.succeeded ?? 0) + (stats?.failed ?? 0);
  const completionPct =
    terminalCount > 0 ? Math.round(((stats?.succeeded ?? 0) * 100) / terminalCount) : null;

  const refreshAll = () => {
    void statsQuery.refetch();
    void runningQuery.refetch();
    void pendingQuery.refetch();
    void stagedQuery.refetch();
  };

  return (
    <div className="flex flex-col gap-6">
      {canOperate && (
        <BulkOperations
          key={picked.join(",")}
          ids={picked}
          code={errorCode}
          setCode={(c) => {
            setErrorCode(c);
            setPicked([]);
          }}
          clear={() => setPicked([])}
        />
      )}
      <PageHeader
        title={t("queue.title")}
        subtitle={t("queue.subtitle")}
        actions={
          <>
            <Button variant="outline" onClick={() => setPollingEnabled((v) => !v)}>
              {pollingEnabled ? <Pause aria-hidden="true" /> : <Play aria-hidden="true" />}
              <span>{pollingEnabled ? t("queue.pausePolling") : t("queue.resumePolling")}</span>
            </Button>
            <Button variant="outline" onClick={refreshAll}>
              <RefreshCw aria-hidden="true" />
              <span>{t("common.refresh")}</span>
            </Button>
            {canOperate ? (
              <Button
                variant="default"
                loading={reapMutation.isPending}
                onClick={() => reapMutation.mutate()}
              >
                <Wrench aria-hidden="true" />
                <span>{t("queue.reapExpired")}</span>
              </Button>
            ) : null}
          </>
        }
      />

      {statsQuery.isError || runningQuery.isError || pendingQuery.isError || stagedQuery.isError ? (
        <QueryErrorPanel
          error={statsQuery.error ?? runningQuery.error ?? pendingQuery.error ?? stagedQuery.error}
          onRetry={refreshAll}
          isRetrying={
            statsQuery.isFetching ||
            runningQuery.isFetching ||
            pendingQuery.isFetching ||
            stagedQuery.isFetching
          }
        />
      ) : null}

      {/* Queue State Summary */}
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
          <Badge variant={pollingEnabled ? "info" : "secondary"}>
            {pollingEnabled ? t("queue.pollingActive") : t("queue.pollingPaused")}
          </Badge>
          {stats?.next_attempt_at ? (
            <span className="wp-tabular text-muted-foreground">
              {t("queue.nextAttempt")}: {formatDateTime(stats.next_attempt_at, locale)}
            </span>
          ) : null}
        </div>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-5">
          {[
            { label: t("status.running"), val: stats?.running ?? 0, tone: "text-info-foreground" },
            { label: t("status.pending"), val: stats?.pending ?? 0, tone: "text-foreground" },
            {
              label: t("status.retrying"),
              val: stats?.retrying ?? 0,
              tone: "text-warning-foreground",
            },
            {
              label: t("status.succeeded"),
              val: stats?.succeeded ?? 0,
              tone: "text-success-foreground",
            },
            {
              label: t("status.failed"),
              val: stats?.failed ?? 0,
              tone: "text-destructive-foreground",
            },
          ].map((item) => (
            <div
              key={item.label}
              className="rounded-xl border border-border/80 bg-card px-4 py-3.5"
            >
              <p className="text-xs font-medium text-muted-foreground">{item.label}</p>
              <p className={`wp-tabular mt-1 text-2xl font-semibold ${item.tone}`}>
                {formatNumber(item.val, locale)}
              </p>
            </div>
          ))}
        </div>
      </div>

      {/* Live Queue Depth & Completion SLA */}
      <div className="grid grid-cols-1 gap-5 xl:grid-cols-12">
        <div className="flex flex-col rounded-xl border border-border/80 bg-card xl:col-span-8">
          <div className="flex items-center justify-between gap-2 px-5 pt-5 pb-1">
            <div>
              <h2 className="text-sm font-semibold text-foreground">
                {t("analytics.liveQueueTitle")}
              </h2>
              <p className="text-xs text-muted-foreground">{t("analytics.liveQueueSubtitle")}</p>
            </div>
            <span className="wp-tabular text-xs font-medium text-muted-foreground">
              {formatNumber(activeDepth, locale)} {t("queue.activeDeliveries")}
            </span>
          </div>
          <div className="px-5 pt-3 pb-5">
            <LiveLineChart
              data={liveSeries}
              value={activeDepth}
              window={60}
              paused={!pollingEnabled}
              className="h-44"
              margin={{ top: 16, right: 48, bottom: 28, left: 40 }}
            >
              <Grid horizontal numTicksRows={3} />
              <LiveLine
                dataKey="value"
                stroke="var(--chart-1)"
                fill={activeDepth > 0}
                pulse={false}
                formatValue={(v) => formatNumber(Math.round(v), locale)}
              />
              <LiveXAxis />
              <LiveYAxis
                allowDecimals={false}
                formatValue={(v) => (v < 0 ? "" : formatNumber(Math.round(v), locale))}
              />
              <ChartTooltip
                rows={(point) => [
                  {
                    color: "var(--chart-1)",
                    label: t("queue.activeDeliveries"),
                    value: formatNumber(Number(point.value ?? 0), locale),
                  },
                ]}
              />
            </LiveLineChart>
          </div>
        </div>

        <div className="flex flex-col justify-between rounded-xl border border-border/80 bg-card xl:col-span-4">
          <div className="px-5 pt-5 pb-1">
            <h2 className="text-sm font-semibold text-foreground">
              {t("analytics.slaGaugeTitle")}
            </h2>
            <p className="text-xs text-muted-foreground">{t("analytics.slaGaugeSubtitle")}</p>
          </div>
          <div className="flex flex-1 items-center justify-center px-5 pt-3 pb-5">
            {completionPct !== null ? (
              <Gauge
                value={completionPct}
                centerValue={completionPct}
                suffix="%"
                defaultLabel={t("analytics.successRate")}
                activeFill="var(--chart-1)"
                inactiveFill="var(--border)"
                totalNotches={36}
                width={210}
                height={165}
              />
            ) : (
              <div className="flex flex-col items-center gap-2 text-center">
                <div className="flex size-9 items-center justify-center rounded-lg bg-muted/60 text-muted-foreground">
                  <GaugeIcon className="size-4" aria-hidden="true" />
                </div>
                <p className="wp-tabular text-lg font-semibold text-foreground">—</p>
                <p className="text-xs text-muted-foreground">{t("dashboard.noDeliveriesYet")}</p>
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Live Queue Jobs Table */}
      <div className="overflow-hidden rounded-xl border border-border/80 bg-card">
        <div className="flex items-center gap-2 px-5 pt-4 pb-2">
          <Activity className="size-4 text-primary" aria-hidden="true" />
          <h2 className="text-sm font-semibold text-foreground">{t("queue.activeDeliveries")}</h2>
        </div>

        {loading ? (
          <TableSkeleton rows={4} cols={5} />
        ) : activeItems.length === 0 ? (
          <EmptyPanel
            icon={<Activity className="size-4" aria-hidden="true" />}
            title={t("queue.emptyTitle")}
            description={t("queue.emptyDesc")}
            className="rounded-none border-0"
          />
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                {canOperate && <TableHead>{t("ops.selection")}</TableHead>}
                <TableHead>{t("deliveries.colRuleChannel")}</TableHead>
                <TableHead>{t("deliveries.colStatus")}</TableHead>
                <TableHead>{t("queue.leaseOwner")}</TableHead>
                <TableHead className="text-end">{t("deliveries.colAttempts")}</TableHead>
                <TableHead className="text-end">{t("queue.nextAttempt")}</TableHead>
                {canOperate ? (
                  <TableHead className="text-end">{t("common.actions")}</TableHead>
                ) : null}
              </TableRow>
            </TableHeader>
            <TableBody>
              {activeItems.map((dlv) => (
                <TableRow key={dlv.id}>
                  {canOperate && (
                    <TableCell>
                      <input
                        aria-label={t("ops.select", { id: dlv.id })}
                        type="checkbox"
                        checked={picked.includes(dlv.id)}
                        onChange={(e) =>
                          setPicked((p) =>
                            e.target.checked ? [...p, dlv.id] : p.filter((id) => id !== dlv.id),
                          )
                        }
                      />
                    </TableCell>
                  )}
                  <TableCell className="whitespace-normal">
                    <Link
                      to={`/deliveries/${dlv.id}`}
                      className="font-medium text-foreground underline-offset-4 hover:text-primary hover:underline"
                    >
                      {dlv.plan?.rule_name || dlv.id}
                    </Link>
                    <p className="mt-0.5 font-mono text-xs text-muted-foreground">
                      {dlv.id} · {dlv.channel_name}
                    </p>
                  </TableCell>
                  <TableCell>
                    <DeliveryStatusBadge status={dlv.status} />
                  </TableCell>
                  <TableCell>
                    {dlv.lease_owner ? (
                      <div>
                        <code className="font-mono text-xs text-foreground">{dlv.lease_owner}</code>
                        {dlv.heartbeat_at ? (
                          <p className="mt-0.5 text-xs text-muted-foreground">
                            {t("queue.heartbeat")}: {formatRelativeTime(dlv.heartbeat_at, locale)}
                          </p>
                        ) : null}
                      </div>
                    ) : (
                      <span className="text-xs text-muted-foreground">—</span>
                    )}
                  </TableCell>
                  <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                    {dlv.attempt_count}/{dlv.max_attempts}
                  </TableCell>
                  <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                    <span className="inline-flex items-center gap-1">
                      <Clock className="size-3.5" aria-hidden="true" />
                      {formatRelativeTime(dlv.next_attempt_at, locale)}
                    </span>
                  </TableCell>
                  {canOperate ? (
                    <TableCell>
                      <div className="flex items-center justify-end gap-1.5">
                        {dlv.status === "pending" || dlv.status === "staged" ? (
                          <>
                            <Button
                              variant="outline"
                              size="xs"
                              onClick={() => retryMutation.mutate(dlv.id)}
                            >
                              <RotateCcw aria-hidden="true" />
                              <span>{t("deliveries.retryAction")}</span>
                            </Button>
                            <Button
                              variant="destructive-outline"
                              size="xs"
                              onClick={() => cancelMutation.mutate(dlv.id)}
                            >
                              <Ban aria-hidden="true" />
                              <span>{t("deliveries.cancelAction")}</span>
                            </Button>
                          </>
                        ) : null}
                      </div>
                    </TableCell>
                  ) : null}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </div>
    </div>
  );
}
