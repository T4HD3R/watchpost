import { useQuery } from "@tanstack/react-query";
import { FileSearch, RefreshCw } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, unwrap } from "@/api/client";
import { Bar } from "@/components/charts/bar";
import { BarChart } from "@/components/charts/bar-chart";
import { BarXAxis } from "@/components/charts/bar-x-axis";
import { Grid } from "@/components/charts/grid";
import { ChartTooltip } from "@/components/charts/tooltip";
import { YAxis } from "@/components/charts/y-axis";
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
import { SearchField } from "@/components/watchpost/SearchField";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import { TablePaginationBar } from "@/components/watchpost/TablePaginationBar";
import { formatBytes, formatDateTime, formatNumber, formatRelativeTime } from "@/lib/format";

type EventMode = "all" | "unmatched";
const PAGE_SIZE = 30;

export function EventsPage() {
  const { t, i18n } = useTranslation();
  const locale = i18n.language;

  const [mode, setMode] = useState<EventMode>("all");
  const [searchQuery, setSearchQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [offset, setOffset] = useState(0);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedQuery(searchQuery.trim());
      setOffset(0);
    }, 250);
    return () => window.clearTimeout(timer);
  }, [searchQuery]);

  const analyticsQuery = useQuery({
    queryKey: ["stats", "analytics", "24h"],
    queryFn: async () =>
      unwrap(await api.GET("/api/v1/stats/analytics", { params: { query: { window: "24h" } } })),
    refetchInterval: 20_000,
  });

  const eventsQuery = useQuery({
    queryKey: ["events", mode, debouncedQuery, offset],
    queryFn: async () =>
      unwrap(
        await api.GET("/api/v1/events", {
          params: {
            query: {
              only_unmatched: mode === "unmatched",
              q: debouncedQuery || undefined,
              limit: PAGE_SIZE,
              offset,
            },
          },
        }),
      ),
    refetchInterval: 15_000,
  });

  const items = useMemo(() => eventsQuery.data?.items ?? [], [eventsQuery.data?.items]);
  const total = eventsQuery.data?.total ?? 0;

  // Build compact 24h event match-vs-noise stacked BarChart series.
  const eventChartData = useMemo(() => {
    const series = analyticsQuery.data?.event_series ?? [];
    return series.map((pt) => {
      const dt = new Date(pt.timestamp);
      const label = `${String(dt.getHours()).padStart(2, "0")}:00`;
      return {
        name: label,
        matched: pt.matched,
        unmatched: pt.unmatched,
      };
    });
  }, [analyticsQuery.data?.event_series]);

  const hasEventSignal = (analyticsQuery.data?.summary?.total_events ?? 0) > 0;
  const hasFilters = mode === "unmatched" || debouncedQuery !== "";

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("events.title")}
        subtitle={t("events.subtitle")}
        actions={
          <Button
            variant="outline"
            onClick={() => {
              void eventsQuery.refetch();
              void analyticsQuery.refetch();
            }}
          >
            <RefreshCw aria-hidden="true" />
            <span>{t("common.refresh")}</span>
          </Button>
        }
      />

      {/* Stacked BarChart: Matched vs Unmatched Event Signal Ratio */}
      {hasEventSignal ? (
        <div className="wp-grid-frame overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-2 px-5 pt-5 pb-1">
            <div>
              <h2 className="text-sm font-semibold text-foreground">
                {t("analytics.eventsSignalTitle")}
              </h2>
              <p className="text-xs text-muted-foreground">{t("analytics.eventsSignalSubtitle")}</p>
            </div>
            <div className="flex items-center gap-3 text-xs text-muted-foreground">
              <span className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-full bg-chart-2" aria-hidden="true" />
                <span>
                  {t("analytics.matchedLabel")} (
                  {formatNumber(analyticsQuery.data?.summary.matched_events ?? 0, locale)})
                </span>
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-full bg-chart-4" aria-hidden="true" />
                <span>
                  {t("analytics.unmatchedLabel")} (
                  {formatNumber(analyticsQuery.data?.summary.unmatched_events ?? 0, locale)})
                </span>
              </span>
            </div>
          </div>
          <div className="px-4 pt-2 pb-5 sm:px-5">
            <BarChart
              data={eventChartData}
              xDataKey="name"
              stacked
              aspectRatio="4.8 / 1"
              animationDuration={650}
              margin={{ top: 12, right: 16, bottom: 28, left: 40 }}
            >
              <Grid horizontal numTicksRows={3} />
              <Bar dataKey="matched" fill="var(--chart-2)" lineCap={3} />
              <Bar dataKey="unmatched" fill="var(--chart-4)" lineCap={3} />
              <BarXAxis />
              <YAxis
                numTicks={3}
                formatValue={(v) => (Number.isInteger(v) && v > 0 ? formatNumber(v, locale) : "")}
              />
              <ChartTooltip
                showDots={false}
                rows={(point) => [
                  {
                    color: "var(--chart-2)",
                    label: t("analytics.matchedLabel"),
                    value: formatNumber(Number(point.matched ?? 0), locale),
                  },
                  {
                    color: "var(--chart-4)",
                    label: t("analytics.unmatchedLabel"),
                    value: formatNumber(Number(point.unmatched ?? 0), locale),
                  },
                ]}
              />
            </BarChart>
          </div>
        </div>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <SegmentedTabs
          options={[
            { value: "all" as const, label: t("events.allEvents") },
            { value: "unmatched" as const, label: t("events.unmatchedOnly") },
          ]}
          value={mode}
          onChange={(next) => {
            setMode(next);
            setOffset(0);
          }}
          ariaLabel={t("events.title")}
        />
        <SearchField
          value={searchQuery}
          onChange={setSearchQuery}
          placeholder={t("analytics.searchEvents")}
        />
      </div>

      {eventsQuery.isLoading ? (
        <TableSkeleton rows={6} cols={5} />
      ) : eventsQuery.isError ? (
        <QueryErrorPanel
          error={eventsQuery.error}
          onRetry={() => void eventsQuery.refetch()}
          isRetrying={eventsQuery.isFetching}
        />
      ) : items.length === 0 ? (
        <EmptyPanel
          icon={<FileSearch className="size-4" aria-hidden="true" />}
          title={hasFilters ? t("events.filteredEmpty") : t("events.emptyTitle")}
          description={t("events.emptyDesc")}
          action={
            hasFilters ? (
              <Button
                variant="outline"
                onClick={() => {
                  setMode("all");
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
                <TableHead>{t("events.colFile")}</TableHead>
                <TableHead>{t("events.colEvent")}</TableHead>
                <TableHead className="text-end">{t("events.colSize")}</TableHead>
                <TableHead>{t("events.colMatches")}</TableHead>
                <TableHead className="text-end">{t("events.colDeliveries")}</TableHead>
                <TableHead className="text-end">{t("events.colTime")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((ev) => {
                const matchedCount = ev.matched_rule_ids?.length ?? 0;
                return (
                  <TableRow key={ev.id}>
                    <TableCell className="whitespace-normal">
                      <p
                        className="max-w-md truncate font-mono text-xs font-medium text-foreground"
                        title={ev.path}
                      >
                        <bdi>{ev.relative_path || ev.path}</bdi>
                      </p>
                      {ev.sha256 ? (
                        <p className="mt-0.5 font-mono text-[11px] text-muted-foreground">
                          sha256: {ev.sha256.slice(0, 14)}…
                        </p>
                      ) : null}
                    </TableCell>
                    <TableCell>
                      <Badge variant="outline">
                        {t(`watchSources.eventTypes.${ev.event_type}`, {
                          defaultValue: ev.event_type,
                        })}
                      </Badge>
                    </TableCell>
                    <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                      {formatBytes(ev.size, locale)}
                    </TableCell>
                    <TableCell>
                      {matchedCount > 0 ? (
                        <Badge variant="success" className="wp-tabular">
                          {matchedCount}
                        </Badge>
                      ) : (
                        <Badge variant="secondary">{t("events.unmatched")}</Badge>
                      )}
                    </TableCell>
                    <TableCell className="wp-tabular text-end text-xs text-foreground">
                      {ev.deliveries_created}
                    </TableCell>
                    <TableCell
                      className="wp-tabular text-end text-xs text-muted-foreground"
                      title={formatDateTime(ev.created_at, locale)}
                    >
                      {formatRelativeTime(ev.created_at, locale)}
                    </TableCell>
                  </TableRow>
                );
              })}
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
