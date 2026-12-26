import { BulkOperations } from "@/features/operations/Controls";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowRight, Ban, BarChart3, RefreshCw, RotateCcw, Send } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { api, toApiError, unwrap } from "@/api/client";
import { Bar } from "@/components/charts/bar";
import { BarChart } from "@/components/charts/bar-chart";
import { BarXAxis } from "@/components/charts/bar-x-axis";
import { Grid } from "@/components/charts/grid";
import { ChartTooltip } from "@/components/charts/tooltip";
import { YAxis } from "@/components/charts/y-axis";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsiblePanel } from "@/components/ui/collapsible";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { ChannelBrandIcon } from "@/components/watchpost/ChannelBrandIcon";
import { EmptyPanel, TableSkeleton } from "@/components/watchpost/EmptyPanel";
import { OptionSelect } from "@/components/watchpost/FormControls";
import { PageHeader } from "@/components/watchpost/PageHeader";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { SearchField } from "@/components/watchpost/SearchField";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import { DeliveryStatusBadge } from "@/components/watchpost/StatusBadges";
import { TablePaginationBar } from "@/components/watchpost/TablePaginationBar";
import { useToast } from "@/components/watchpost/ToastBridge";
import { useViewNavigate } from "@/components/watchpost/viewTransition";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";
import { formatDateTime, formatNumber, formatRelativeTime } from "@/lib/format";

type StatusFilter = "all" | "staged" | "pending" | "running" | "succeeded" | "failed" | "canceled";
const PAGE_SIZE = 25;

export function DeliveriesPage() {
  const { t, i18n } = useTranslation();
  const { canOperate } = useAuth();
  const [errorCode, setErrorCode] = useState("");
  const [picked, setPicked] = useState<string[]>([]);
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const viewNavigate = useViewNavigate();
  const locale = i18n.language;

  const [status, setStatus] = useState<StatusFilter>("all");
  const [ruleId, setRuleId] = useState("");
  const [searchQuery, setSearchQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [offset, setOffset] = useState(0);
  const [showChart, setShowChart] = useState(true);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedQuery(searchQuery.trim());
      setOffset(0);
    }, 250);
    return () => window.clearTimeout(timer);
  }, [searchQuery]);

  const rulesQuery = useQuery({
    queryKey: ["rules"],
    queryFn: async () => unwrap(await api.GET("/api/v1/rules")),
  });

  const analyticsQuery = useQuery({
    queryKey: ["stats", "analytics", "7d"],
    queryFn: async () =>
      unwrap(await api.GET("/api/v1/stats/analytics", { params: { query: { window: "7d" } } })),
    refetchInterval: 30_000,
  });

  const deliveriesQuery = useQuery({
    queryKey: ["deliveries", status, ruleId, debouncedQuery, offset, errorCode],
    queryFn: async () =>
      unwrap(
        await api.GET("/api/v1/deliveries", {
          params: {
            query: {
              status: status === "all" ? undefined : status,
              rule_id: ruleId || undefined,
              q: debouncedQuery || undefined,
              error_code: errorCode || undefined,
              limit: PAGE_SIZE,
              offset,
            },
          },
        }),
      ),
    refetchInterval: 10_000,
  });

  const retryMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(await api.POST("/api/v1/deliveries/{id}/retry", { params: { path: { id } } })),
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
    mutationFn: async (id: string) =>
      unwrap(await api.POST("/api/v1/deliveries/{id}/cancel", { params: { path: { id } } })),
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

  const items = useMemo(() => deliveriesQuery.data?.items ?? [], [deliveriesQuery.data?.items]);
  const total = deliveriesQuery.data?.total ?? 0;
  const rules = useMemo(() => rulesQuery.data?.items ?? [], [rulesQuery.data?.items]);

  const driverBarData = useMemo(
    () =>
      (analyticsQuery.data?.by_driver ?? []).map((entry) => ({
        name: t(`drivers.${entry.driver}`, { defaultValue: entry.driver }),
        succeeded: entry.succeeded,
        failed: entry.failed,
      })),
    [analyticsQuery.data?.by_driver, t],
  );

  const statusTabs = [
    { value: "all" as const, label: t("common.all") },
    { value: "staged" as const, label: t("status.staged") },
    { value: "pending" as const, label: t("status.pending") },
    { value: "running" as const, label: t("status.running") },
    { value: "succeeded" as const, label: t("status.succeeded") },
    { value: "failed" as const, label: t("status.failed") },
    { value: "canceled" as const, label: t("status.canceled") },
  ];

  const ruleOptions = useMemo(
    () => [
      { value: "", label: t("deliveries.allRules") },
      ...rules.map((r) => ({ value: r.id ?? "", label: r.name })),
    ],
    [rules, t],
  );

  const hasFilters = status !== "all" || ruleId !== "" || debouncedQuery !== "";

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
            setOffset(0);
          }}
          clear={() => setPicked([])}
        />
      )}
      <PageHeader
        title={t("deliveries.title")}
        subtitle={t("deliveries.subtitle")}
        actions={
          <>
            {driverBarData.length > 0 ? (
              <Button
                variant={showChart ? "secondary" : "outline"}
                onClick={() => setShowChart((v) => !v)}
              >
                <BarChart3 aria-hidden="true" />
                <span>{t("analytics.toggleAnalytics")}</span>
              </Button>
            ) : null}
            <Button variant="outline" onClick={() => void deliveriesQuery.refetch()}>
              <RefreshCw aria-hidden="true" />
              <span>{t("common.refresh")}</span>
            </Button>
          </>
        }
      />

      {/* Collapsible BarChart: Throughput by Channel Driver */}
      {driverBarData.length > 0 ? (
        <Collapsible open={showChart} onOpenChange={setShowChart}>
          <CollapsiblePanel>
            <div className="wp-grid-frame mb-1 overflow-hidden">
              <div className="flex items-center justify-between px-5 pt-5 pb-1">
                <div>
                  <h2 className="text-sm font-semibold text-foreground">
                    {t("analytics.driverBreakdownTitle")}
                  </h2>
                  <p className="text-xs text-muted-foreground">
                    {t("analytics.driverBreakdownSubtitle")}
                  </p>
                </div>
                <Badge variant="outline">{t("analytics.window7d")}</Badge>
              </div>
              <div className="px-4 pt-2 pb-5 sm:px-5">
                <BarChart
                  data={driverBarData}
                  xDataKey="name"
                  barWidth={32}
                  aspectRatio="4.4 / 1"
                  animationDuration={650}
                  margin={{ top: 14, right: 16, bottom: 32, left: 40 }}
                >
                  <Grid horizontal numTicksRows={3} />
                  <Bar dataKey="succeeded" fill="var(--chart-1)" lineCap={4} />
                  <Bar dataKey="failed" fill="var(--chart-5)" lineCap={4} />
                  <BarXAxis />
                  <YAxis
                    numTicks={3}
                    formatValue={(v) =>
                      Number.isInteger(v) && v > 0 ? formatNumber(v, locale) : ""
                    }
                  />
                  <ChartTooltip
                    showDots={false}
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
                    ]}
                  />
                </BarChart>
              </div>
            </div>
          </CollapsiblePanel>
        </Collapsible>
      ) : null}

      {/* Shoogle-inspired Faceted Filter & Search Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <SegmentedTabs
          options={statusTabs}
          value={status}
          onChange={(next) => {
            setStatus(next);
            setOffset(0);
          }}
          ariaLabel={t("deliveries.colStatus")}
        />

        <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
          <SearchField
            value={searchQuery}
            onChange={setSearchQuery}
            placeholder={t("analytics.searchDeliveries")}
            className="w-full sm:w-72"
          />
          <OptionSelect
            id="deliveries-rule-filter"
            value={ruleId}
            onValueChange={(next) => {
              setRuleId(next);
              setOffset(0);
            }}
            options={ruleOptions}
            ariaLabel={t("deliveries.filterByRule")}
            className="w-full sm:w-48"
          />
        </div>
      </div>

      {deliveriesQuery.isLoading ? (
        <TableSkeleton rows={6} cols={5} />
      ) : deliveriesQuery.isError ? (
        <QueryErrorPanel
          error={deliveriesQuery.error}
          onRetry={() => void deliveriesQuery.refetch()}
          isRetrying={deliveriesQuery.isFetching}
        />
      ) : items.length === 0 ? (
        <EmptyPanel
          icon={<Send className="size-4" aria-hidden="true" />}
          title={hasFilters ? t("deliveries.filteredEmpty") : t("deliveries.emptyTitle")}
          description={t("deliveries.emptyDesc")}
          action={
            hasFilters ? (
              <Button
                variant="outline"
                onClick={() => {
                  setStatus("all");
                  setRuleId("");
                  setSearchQuery("");
                  setOffset(0);
                }}
              >
                {t("common.clearFilters")}
              </Button>
            ) : undefined
          }
        />
      ) : (
        <div className="overflow-hidden rounded-xl border border-border bg-card">
          <Table>
            <TableHeader>
              <TableRow>
                {canOperate && <TableHead>{t("ops.selection")}</TableHead>}
                <TableHead>{t("deliveries.colId")}</TableHead>
                <TableHead>{t("deliveries.colRuleChannel")}</TableHead>
                <TableHead>{t("deliveries.colStatus")}</TableHead>
                <TableHead className="text-end">{t("deliveries.colAttempts")}</TableHead>
                <TableHead className="text-end">{t("deliveries.colCreated")}</TableHead>
                <TableHead className="text-end">{t("common.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((dlv) => (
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
                  <TableCell>
                    <Link
                      to={`/deliveries/${dlv.id}`}
                      onClick={(e) => {
                        if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0)
                          return;
                        e.preventDefault();
                        viewNavigate(`/deliveries/${dlv.id}`, "forward");
                      }}
                      className="font-mono text-xs font-medium text-primary underline-offset-4 hover:underline"
                    >
                      {dlv.id}
                    </Link>
                    <p className="mt-1 text-xs text-muted-foreground">
                      {dlv.trigger_kind === "manual"
                        ? t("ingestCurl.triggerLabel")
                        : t(`triggers.${dlv.trigger_kind}`, { defaultValue: dlv.trigger_kind })}
                    </p>
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    <p className="font-medium text-foreground">{dlv.plan?.rule_name || "—"}</p>
                    <p className="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
                      <ChannelBrandIcon driver={dlv.channel_driver} size="xs" />
                      <span>
                        {dlv.channel_name} ·{" "}
                        {t(`drivers.${dlv.channel_driver}`, { defaultValue: dlv.channel_driver })}
                      </span>
                    </p>
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <DeliveryStatusBadge status={dlv.status} />
                      {dlv.dry_run ? (
                        <Badge variant="warning">{t("deliveries.dryRunBadge")}</Badge>
                      ) : null}
                    </div>
                    {dlv.last_error_code ? (
                      <p
                        className="mt-1 max-w-xs truncate text-xs text-destructive-foreground"
                        title={dlv.last_error_message}
                      >
                        {translateErrorCode(dlv.last_error_code, dlv.last_error_message)}
                      </p>
                    ) : null}
                  </TableCell>
                  <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                    {dlv.attempt_count}/{dlv.max_attempts}
                  </TableCell>
                  <TableCell
                    className="wp-tabular text-end text-xs text-muted-foreground"
                    title={formatDateTime(dlv.created_at, locale)}
                  >
                    {formatRelativeTime(dlv.created_at, locale)}
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center justify-end gap-1.5">
                      {canOperate && (dlv.status === "failed" || dlv.status === "canceled") ? (
                        <Button
                          variant="outline"
                          size="xs"
                          loading={retryMutation.isPending}
                          onClick={() => retryMutation.mutate(dlv.id)}
                        >
                          <RotateCcw aria-hidden="true" />
                          <span>{t("deliveries.retryAction")}</span>
                        </Button>
                      ) : null}
                      {canOperate && (dlv.status === "pending" || dlv.status === "staged") ? (
                        <Button
                          variant="destructive-outline"
                          size="xs"
                          loading={cancelMutation.isPending}
                          onClick={() => cancelMutation.mutate(dlv.id)}
                        >
                          <Ban aria-hidden="true" />
                          <span>{t("deliveries.cancelAction")}</span>
                        </Button>
                      ) : null}
                      <Button
                        variant="ghost"
                        size="xs"
                        render={
                          <Link
                            to={`/deliveries/${dlv.id}`}
                            onClick={(e) => {
                              if (
                                e.metaKey ||
                                e.ctrlKey ||
                                e.shiftKey ||
                                e.altKey ||
                                e.button !== 0
                              ) {
                                return;
                              }
                              e.preventDefault();
                              viewNavigate(`/deliveries/${dlv.id}`, "forward");
                            }}
                          />
                        }
                      >
                        <span>{t("deliveries.inspectAction")}</span>
                        <ArrowRight aria-hidden="true" />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>

          <TablePaginationBar
            offset={offset}
            pageSize={PAGE_SIZE}
            count={items.length}
            total={total}
            onChangeOffset={setOffset}
          />
        </div>
      )}
    </div>
  );
}
