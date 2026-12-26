import { FirstTransfer } from "@/features/operations/Controls";
import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  BarChart3,
  CheckCircle2,
  Clock,
  FileSearch,
  FolderSearch,
  GitBranch,
  PieChart,
  RefreshCw,
  Send,
  Webhook,
  XCircle,
} from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { api, unwrap } from "@/api/client";
import { Area } from "@/components/charts/area";
import { AreaChart } from "@/components/charts/area-chart";
import { Grid } from "@/components/charts/grid";
import { Ring } from "@/components/charts/ring";
import { RingCenter } from "@/components/charts/ring-center";
import { RingChart } from "@/components/charts/ring-chart";
import { ChartTooltip } from "@/components/charts/tooltip";
import { XAxis } from "@/components/charts/x-axis";
import { YAxis } from "@/components/charts/y-axis";
import { Alert, AlertAction, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { ChannelBrandIcon } from "@/components/watchpost/ChannelBrandIcon";
import { EmptyPanel } from "@/components/watchpost/EmptyPanel";
import { PageHeader } from "@/components/watchpost/PageHeader";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import { DeliveryStatusBadge } from "@/components/watchpost/StatusBadges";
import { useAuth } from "@/features/auth/AuthContext";
import { formatBytes, formatDurationMs, formatNumber, formatRelativeTime } from "@/lib/format";

type AnalyticsWindow = "24h" | "7d";

export function DashboardPage() {
  const { t, i18n } = useTranslation();
  const { canOperate } = useAuth();
  const locale = i18n.language;

  const [windowRange, setWindowRange] = useState<AnalyticsWindow>("24h");

  const statsQuery = useQuery({
    queryKey: ["stats", "queue"],
    queryFn: async () => unwrap(await api.GET("/api/v1/stats/queue")),
    refetchInterval: 10_000,
  });

  const analyticsQuery = useQuery({
    queryKey: ["stats", "analytics", windowRange],
    queryFn: async () =>
      unwrap(
        await api.GET("/api/v1/stats/analytics", {
          params: { query: { window: windowRange } },
        }),
      ),
    refetchInterval: 15_000,
  });

  const rulesQuery = useQuery({
    queryKey: ["rules"],
    queryFn: async () => unwrap(await api.GET("/api/v1/rules")),
  });

  const channelsQuery = useQuery({
    queryKey: ["channels"],
    queryFn: async () => unwrap(await api.GET("/api/v1/channels")),
  });

  const sourcesQuery = useQuery({
    queryKey: ["watch-sources"],
    queryFn: async () => unwrap(await api.GET("/api/v1/watch-sources")),
  });

  const deliveriesQuery = useQuery({
    queryKey: ["deliveries", "recent"],
    queryFn: async () =>
      unwrap(await api.GET("/api/v1/deliveries", { params: { query: { limit: 8, offset: 0 } } })),
    refetchInterval: 10_000,
  });

  const eventsQuery = useQuery({
    queryKey: ["events", "recent"],
    queryFn: async () =>
      unwrap(await api.GET("/api/v1/events", { params: { query: { limit: 6, offset: 0 } } })),
    refetchInterval: 15_000,
  });

  const stats = statsQuery.data;
  const analytics = analyticsQuery.data;
  const rules = rulesQuery.data?.items ?? [];
  const channels = channelsQuery.data?.items ?? [];
  const sources = sourcesQuery.data?.items ?? [];
  const deliveries = deliveriesQuery.data?.items ?? [];
  const events = eventsQuery.data?.items ?? [];

  const pausedRules = rules.filter((r) => Boolean(r.auto_paused_at));
  const activeRules = rules.filter((r) => r.enabled && !r.auto_paused_at);
  const healthyChannels = channels.filter(
    (c) => Boolean(c.last_success_at) && c.consecutive_failures === 0,
  );
  const untestedChannels = channels.filter(
    (c) => !c.last_success_at && c.consecutive_failures === 0,
  );
  const degradedChannels = channels.filter((c) => c.consecutive_failures > 0);
  const enabledSources = sources.filter((s) => s.enabled);

  const needsOnboarding =
    canOperate &&
    rulesQuery.isSuccess &&
    channelsQuery.isSuccess &&
    sourcesQuery.isSuccess &&
    (rules.length === 0 || channels.length === 0);

  const deliveryChartData = useMemo(() => {
    const series = analytics?.delivery_series ?? [];
    return series.map((pt) => ({
      date: new Date(pt.timestamp),
      succeeded: pt.succeeded,
      failed: pt.failed,
      pending: pt.pending,
      total: pt.total,
    }));
  }, [analytics?.delivery_series]);

  const hasThroughputData = useMemo(
    () => deliveryChartData.some((pt) => pt.total > 0),
    [deliveryChartData],
  );

  const trackedTotal =
    (stats?.succeeded ?? 0) + (stats?.failed ?? 0) + (stats?.pending ?? 0) + (stats?.retrying ?? 0);
  const terminalTotal = (stats?.succeeded ?? 0) + (stats?.failed ?? 0);
  const successRatePct =
    terminalTotal > 0 ? Math.round(((stats?.succeeded ?? 0) * 100) / terminalTotal) : null;

  const ringData = useMemo(() => {
    const maxVal = Math.max(1, trackedTotal);
    return [
      {
        label: t("status.succeeded"),
        value: stats?.succeeded ?? 0,
        maxValue: maxVal,
        color: "var(--chart-1)",
      },
      {
        label: t("status.pending"),
        value: (stats?.pending ?? 0) + (stats?.retrying ?? 0),
        maxValue: maxVal,
        color: "var(--chart-4)",
      },
      {
        label: t("status.failed"),
        value: stats?.failed ?? 0,
        maxValue: maxVal,
        color: "var(--chart-5)",
      },
    ];
  }, [stats?.failed, stats?.pending, stats?.retrying, stats?.succeeded, t, trackedTotal]);

  const failedQuery = [
    statsQuery,
    analyticsQuery,
    rulesQuery,
    channelsQuery,
    sourcesQuery,
    deliveriesQuery,
    eventsQuery,
  ].find((query) => query.isError);
  const handleRefreshAll = () => {
    void statsQuery.refetch();
    void analyticsQuery.refetch();
    void rulesQuery.refetch();
    void channelsQuery.refetch();
    void sourcesQuery.refetch();
    void deliveriesQuery.refetch();
    void eventsQuery.refetch();
  };

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("dashboard.title")}
        subtitle={t("dashboard.subtitle")}
        actions={
          <>
            <Button variant="outline" onClick={handleRefreshAll}>
              <RefreshCw aria-hidden="true" />
              <span>{t("common.refresh")}</span>
            </Button>
            {canOperate ? (
              <Button variant="default" render={<Link to="/rules" />}>
                <GitBranch aria-hidden="true" />
                <span>{t("dashboard.createRule")}</span>
              </Button>
            ) : null}
          </>
        }
      />

      {failedQuery ? (
        <QueryErrorPanel
          error={failedQuery.error}
          onRetry={handleRefreshAll}
          isRetrying={statsQuery.isFetching || rulesQuery.isFetching || deliveriesQuery.isFetching}
        />
      ) : null}

      {pausedRules.length > 0 ? (
        <Alert variant="warning">
          <AlertTriangle aria-hidden="true" />
          <AlertTitle>{t("dashboard.autoPausedAlert", { count: pausedRules.length })}</AlertTitle>
          <AlertAction>
            <Button variant="outline" size="sm" render={<Link to="/rules" />}>
              <span>{t("dashboard.reviewRules")}</span>
              <ArrowRight aria-hidden="true" />
            </Button>
          </AlertAction>
        </Alert>
      ) : null}

      {canOperate && <FirstTransfer />}
      {needsOnboarding ? (
        <section className="rounded-xl border border-border bg-card p-5">
          <div className="mb-4">
            <h2 className="text-base font-semibold text-foreground">
              {t("dashboard.quickSetupTitle")}
            </h2>
            <p className="mt-0.5 text-sm text-muted-foreground">{t("dashboard.quickSetupDesc")}</p>
          </div>
          <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
            {[
              {
                to: "/watch-sources",
                icon: FolderSearch,
                title: t("dashboard.addWatchSource"),
                meta: t("launch.source", { count: enabledSources.length }),
              },
              {
                to: "/channels",
                icon: Webhook,
                title: t("dashboard.addChannel"),
                meta: t("launch.channel", { count: channels.length }),
              },
              {
                to: "/rules",
                icon: GitBranch,
                title: t("dashboard.createRule"),
                meta: t("launch.rule", { count: activeRules.length }),
              },
            ].map((step) => {
              const Icon = step.icon;
              return (
                <Link
                  key={step.to}
                  to={step.to}
                  className="flex items-center justify-between gap-3 rounded-lg border border-border bg-background px-4 py-3 text-sm font-medium text-foreground transition-colors hover:bg-accent/60"
                >
                  <span className="flex items-center gap-2.5 truncate">
                    <Icon className="size-4 shrink-0 text-primary" aria-hidden="true" />
                    <span className="min-w-0">
                      <span className="block truncate">{step.title}</span>
                      <span className="block text-xs font-normal text-muted-foreground">
                        {step.meta}
                      </span>
                    </span>
                  </span>
                  <ArrowRight
                    className="size-4 shrink-0 text-muted-foreground"
                    aria-hidden="true"
                  />
                </Link>
              );
            })}
          </div>
        </section>
      ) : null}

      {/* Core KPI Summary Strip */}
      <section aria-label={t("nav.operations")} className="flex flex-col gap-5">
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
          <div className="flex flex-col justify-between gap-2 rounded-xl border border-border/80 bg-card p-5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-sm font-medium text-muted-foreground">
                {t("dashboard.pendingQueue")}
              </span>
              <Clock className="size-4 text-muted-foreground" aria-hidden="true" />
            </div>
            {statsQuery.isLoading ? (
              <Skeleton className="h-8 w-16" />
            ) : (
              <p className="wp-tabular text-2xl font-semibold tracking-tight text-foreground">
                {formatNumber((stats?.pending ?? 0) + (stats?.retrying ?? 0), locale)}
              </p>
            )}
            <p className="wp-tabular text-xs text-muted-foreground">
              {stats && stats.backlog_seconds > 0
                ? t("dashboard.backlogAge", { seconds: Math.round(stats.backlog_seconds) })
                : t("dashboard.noBacklog")}
            </p>
          </div>

          <div className="flex flex-col justify-between gap-2 rounded-xl border border-border/80 bg-card p-5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-sm font-medium text-muted-foreground">
                {t("dashboard.runningNow")}
              </span>
              <Activity className="size-4 text-muted-foreground" aria-hidden="true" />
            </div>
            {statsQuery.isLoading ? (
              <Skeleton className="h-8 w-16" />
            ) : (
              <p className="wp-tabular text-2xl font-semibold tracking-tight text-foreground">
                {formatNumber(stats?.running ?? 0, locale)}
              </p>
            )}
            <p className="wp-tabular text-xs text-muted-foreground">
              {analytics?.summary && analytics.summary.avg_duration_ms > 0
                ? `${t("analytics.avgLatency")}: ${formatDurationMs(analytics.summary.avg_duration_ms, locale)}`
                : t("dashboard.retryingCount", { count: stats?.retrying ?? 0 })}
            </p>
          </div>

          <div className="flex flex-col justify-between gap-2 rounded-xl border border-border/80 bg-card p-5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-sm font-medium text-muted-foreground">
                {t("dashboard.succeededTotal")}
              </span>
              <CheckCircle2 className="size-4 text-success-foreground" aria-hidden="true" />
            </div>
            {statsQuery.isLoading ? (
              <Skeleton className="h-8 w-16" />
            ) : (
              <p className="wp-tabular text-2xl font-semibold tracking-tight text-foreground">
                {formatNumber(stats?.succeeded ?? 0, locale)}
              </p>
            )}
            <p className="wp-tabular text-xs text-muted-foreground">
              {t("dashboard.activeRules")}: {formatNumber(activeRules.length, locale)} /{" "}
              {formatNumber(rules.length, locale)}
            </p>
          </div>

          <div className="flex flex-col justify-between gap-2 rounded-xl border border-border/80 bg-card p-5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-sm font-medium text-muted-foreground">
                {t("dashboard.failedTotal")}
              </span>
              <XCircle className="size-4 text-destructive-foreground" aria-hidden="true" />
            </div>
            {statsQuery.isLoading ? (
              <Skeleton className="h-8 w-16" />
            ) : (
              <p className="wp-tabular text-2xl font-semibold tracking-tight text-foreground">
                {formatNumber(stats?.failed ?? 0, locale)}
              </p>
            )}
            <p className="wp-tabular text-xs text-muted-foreground">
              {degradedChannels.length > 0
                ? `${degradedChannels.length} ${t("status.degraded").toLowerCase()}`
                : healthyChannels.length === 0 && untestedChannels.length > 0
                  ? `${untestedChannels.length} ${t("status.untested").toLowerCase()}`
                  : `${healthyChannels.length}/${channels.length} ${t("status.healthy").toLowerCase()}`}
            </p>
          </div>
        </div>

        {/* Charts Row: Throughput AreaChart + Outcome RingChart */}
        <div className="grid grid-cols-1 gap-5 xl:grid-cols-12">
          <div className="flex flex-col rounded-xl border border-border/80 bg-card xl:col-span-8">
            <div className="flex flex-wrap items-center justify-between gap-3 px-5 pt-5 pb-1">
              <div>
                <h2 className="text-sm font-semibold text-foreground">
                  {t("analytics.throughputTitle")}
                </h2>
                <p className="text-xs text-muted-foreground">{t("analytics.throughputSubtitle")}</p>
              </div>
              <SegmentedTabs
                size="sm"
                ariaLabel={t("analytics.throughputTitle")}
                value={windowRange}
                onChange={setWindowRange}
                options={[
                  { value: "24h", label: t("analytics.window24h") },
                  { value: "7d", label: t("analytics.window7d") },
                ]}
              />
            </div>

            <div className="flex flex-1 flex-col justify-between px-5 pt-3 pb-5">
              {analyticsQuery.isLoading || hasThroughputData ? (
                <AreaChart
                  data={deliveryChartData}
                  xDataKey="date"
                  aspectRatio="3 / 1"
                  status={analyticsQuery.isLoading ? "loading" : "ready"}
                  animationDuration={500}
                  margin={{ top: 14, right: 14, bottom: 28, left: 38 }}
                >
                  <Grid horizontal numTicksRows={4} />
                  <Area
                    dataKey="succeeded"
                    fill="var(--chart-1)"
                    stroke="var(--chart-1)"
                    fillOpacity={0.22}
                    strokeWidth={2}
                  />
                  <Area
                    dataKey="failed"
                    fill="var(--chart-5)"
                    stroke="var(--chart-5)"
                    fillOpacity={0.18}
                    strokeWidth={1.75}
                  />
                  <XAxis />
                  <YAxis
                    numTicks={4}
                    formatValue={(v) =>
                      Number.isInteger(v) && v > 0 ? formatNumber(v, locale) : ""
                    }
                  />
                  <ChartTooltip
                    rows={(point) => [
                      {
                        color: "var(--chart-1)",
                        label: t("status.succeeded"),
                        value: formatNumber(Number(point.succeeded ?? 0), locale),
                      },
                      {
                        color: "var(--chart-5)",
                        label: t("status.failed"),
                        value: formatNumber(Number(point.failed ?? 0), locale),
                      },
                      {
                        color: "var(--chart-4)",
                        label: t("status.pending"),
                        value: formatNumber(Number(point.pending ?? 0), locale),
                      },
                    ]}
                  />
                </AreaChart>
              ) : (
                <div className="flex min-h-48 flex-col items-center justify-center gap-2 text-center">
                  <div className="flex size-9 items-center justify-center rounded-lg bg-muted/60 text-muted-foreground">
                    <BarChart3 className="size-4" aria-hidden="true" />
                  </div>
                  <p className="text-sm font-medium text-foreground">
                    {t("dashboard.noDeliveriesYet")}
                  </p>
                  <p className="max-w-sm text-xs text-muted-foreground">
                    {t("dashboard.noDeliveriesDesc")}
                  </p>
                </div>
              )}

              <div className="mt-4 flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                <div className="flex items-center gap-4">
                  <span className="inline-flex items-center gap-1.5">
                    <span className="size-2 rounded-full bg-chart-1" aria-hidden="true" />
                    <span>{t("status.succeeded")}</span>
                  </span>
                  <span className="inline-flex items-center gap-1.5">
                    <span className="size-2 rounded-full bg-chart-5" aria-hidden="true" />
                    <span>{t("status.failed")}</span>
                  </span>
                </div>
                {analytics?.summary && analytics.summary.p95_duration_ms > 0 ? (
                  <span className="wp-tabular text-xs">
                    {t("analytics.p95Latency")}:{" "}
                    {formatDurationMs(analytics.summary.p95_duration_ms, locale)}
                  </span>
                ) : null}
              </div>
            </div>
          </div>

          <div className="flex flex-col justify-between rounded-xl border border-border/80 bg-card xl:col-span-4">
            <div className="flex items-start justify-between gap-3 px-5 pt-5 pb-1">
              <div>
                <h2 className="text-sm font-semibold text-foreground">
                  {t("analytics.outcomeTitle")}
                </h2>
                <p className="text-xs text-muted-foreground">{t("analytics.outcomeSubtitle")}</p>
              </div>
              {successRatePct !== null ? (
                <Badge
                  variant={
                    successRatePct >= 95 ? "success" : successRatePct >= 80 ? "warning" : "error"
                  }
                  className="wp-tabular shrink-0"
                >
                  {successRatePct}%
                </Badge>
              ) : (
                <span className="wp-tabular text-xs text-muted-foreground">—</span>
              )}
            </div>

            <div className="flex flex-1 flex-col items-center justify-center px-5 pt-3 pb-5">
              {trackedTotal > 0 ? (
                <RingChart
                  data={ringData}
                  size={176}
                  strokeWidth={10}
                  ringGap={6}
                  baseInnerRadius={42}
                  animationDuration={500}
                >
                  {ringData.map((entry, idx) => (
                    <Ring key={entry.label} index={idx} />
                  ))}
                  <RingCenter defaultLabel={t("deliveries.title")}>
                    {({ data, label }) => (
                      <div className="flex flex-col items-center text-center">
                        <span className="wp-tabular text-2xl font-semibold tracking-tight text-foreground">
                          {formatNumber(data.value, locale)}
                        </span>
                        <span className="mt-0.5 text-xs text-muted-foreground">{label}</span>
                      </div>
                    )}
                  </RingCenter>
                </RingChart>
              ) : (
                <div className="flex min-h-40 flex-col items-center justify-center gap-2 text-center">
                  <div className="flex size-9 items-center justify-center rounded-lg bg-muted/60 text-muted-foreground">
                    <PieChart className="size-4" aria-hidden="true" />
                  </div>
                  <p className="text-xs text-muted-foreground">{t("dashboard.noDeliveriesYet")}</p>
                </div>
              )}

              <div className="mt-4 grid w-full grid-cols-3 gap-2 rounded-lg bg-muted/35 p-1 text-center">
                {ringData.map((entry) => (
                  <div key={entry.label} className="rounded-md px-2 py-1.5">
                    <p className="truncate text-xs text-muted-foreground">{entry.label}</p>
                    <p className="wp-tabular mt-0.5 text-sm font-semibold text-foreground">
                      {formatNumber(entry.value, locale)}
                    </p>
                  </div>
                ))}
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* Recent Deliveries & Recent Events */}
      <section className="grid grid-cols-1 gap-5 xl:grid-cols-12">
        <div className="overflow-hidden rounded-xl border border-border/80 bg-card xl:col-span-7">
          <div className="flex items-center justify-between gap-3 px-5 pt-4 pb-2">
            <h2 className="text-sm font-semibold text-foreground">
              {t("dashboard.recentDeliveries")}
            </h2>
            <Button variant="ghost" size="xs" render={<Link to="/deliveries" />}>
              <span>{t("dashboard.viewAllDeliveries")}</span>
              <ArrowRight aria-hidden="true" />
            </Button>
          </div>

          {deliveriesQuery.isLoading ? (
            <div className="flex flex-col gap-3 p-4">
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
            </div>
          ) : deliveries.length === 0 ? (
            <EmptyPanel
              icon={<Send className="size-4" aria-hidden="true" />}
              title={t("dashboard.noDeliveriesYet")}
              description={t("dashboard.noDeliveriesDesc")}
              className="rounded-none border-0"
            />
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("deliveries.colRuleChannel")}</TableHead>
                  <TableHead>{t("deliveries.colStatus")}</TableHead>
                  <TableHead className="text-end">{t("deliveries.colAttempts")}</TableHead>
                  <TableHead className="text-end">{t("deliveries.colCreated")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {deliveries.map((dlv) => (
                  <TableRow key={dlv.id}>
                    <TableCell className="whitespace-normal">
                      <Link
                        to={`/deliveries/${dlv.id}`}
                        className="block font-medium text-foreground underline-offset-4 hover:text-primary hover:underline"
                      >
                        {dlv.plan?.rule_name || dlv.id}
                      </Link>
                      <p className="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
                        <ChannelBrandIcon driver={dlv.channel_driver} size="xs" />
                        <span>
                          {dlv.channel_name} ·{" "}
                          {t(`drivers.${dlv.channel_driver}`, {
                            defaultValue: dlv.channel_driver,
                          })}
                        </span>
                      </p>
                    </TableCell>
                    <TableCell>
                      <div className="flex items-center gap-1.5">
                        <DeliveryStatusBadge status={dlv.status} />
                        {dlv.dry_run ? (
                          <Badge variant="warning">{t("deliveries.dryRunBadge")}</Badge>
                        ) : null}
                      </div>
                    </TableCell>
                    <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                      {dlv.attempt_count}/{dlv.max_attempts}
                    </TableCell>
                    <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                      {formatRelativeTime(dlv.created_at, locale)}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </div>

        <div className="overflow-hidden rounded-xl border border-border/80 bg-card xl:col-span-5">
          <div className="flex items-center justify-between gap-3 px-5 pt-4 pb-2">
            <h2 className="text-sm font-semibold text-foreground">{t("dashboard.recentEvents")}</h2>
            <Button variant="ghost" size="xs" render={<Link to="/events" />}>
              <span>{t("dashboard.viewAllEvents")}</span>
              <ArrowRight aria-hidden="true" />
            </Button>
          </div>

          {eventsQuery.isLoading ? (
            <div className="flex flex-col gap-3 p-4">
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
            </div>
          ) : events.length === 0 ? (
            <EmptyPanel
              icon={<FileSearch className="size-4" aria-hidden="true" />}
              title={t("dashboard.noEventsYet")}
              description={t("dashboard.noEventsDesc")}
              className="rounded-none border-0"
            />
          ) : (
            <div className="divide-y divide-border">
              {events.map((ev) => {
                const matchedCount = ev.matched_rule_ids?.length ?? 0;
                return (
                  <div
                    key={ev.id}
                    className="flex items-start justify-between gap-3 px-4 py-3 transition-colors hover:bg-accent/40"
                  >
                    <div className="min-w-0">
                      <p
                        className="truncate font-mono text-xs font-medium text-foreground"
                        title={ev.path}
                      >
                        <bdi>{ev.relative_path || ev.path}</bdi>
                      </p>
                      <p className="mt-1 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                        <span>
                          {t(`watchSources.eventTypes.${ev.event_type}`, {
                            defaultValue: ev.event_type,
                          })}
                        </span>
                        <span>·</span>
                        <span className="wp-tabular">{formatBytes(ev.size, locale)}</span>
                        <span>·</span>
                        <span>{formatRelativeTime(ev.created_at, locale)}</span>
                      </p>
                    </div>
                    <Badge variant={matchedCount > 0 ? "success" : "secondary"}>
                      {matchedCount > 0
                        ? t("events.deliveriesCount", { count: ev.deliveries_created })
                        : t("events.unmatched")}
                    </Badge>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
