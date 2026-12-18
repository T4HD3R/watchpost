import { useQuery } from "@tanstack/react-query";
import { ScrollText } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, unwrap } from "@/api/client";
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
import { OptionSelect } from "@/components/watchpost/FormControls";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { SearchField } from "@/components/watchpost/SearchField";
import { TablePaginationBar } from "@/components/watchpost/TablePaginationBar";
import { formatDateTime } from "@/lib/format";

const PAGE_SIZE = 25;

export function AuditLogsSection() {
  const { t, i18n } = useTranslation();
  const locale = i18n.language;

  const [entityType, setEntityType] = useState("");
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

  const logsQuery = useQuery({
    queryKey: ["audit-logs", entityType, debouncedQuery, offset],
    queryFn: async () =>
      unwrap(
        await api.GET("/api/v1/audit-logs", {
          params: {
            query: {
              entity_type: entityType || undefined,
              q: debouncedQuery || undefined,
              limit: PAGE_SIZE,
              offset,
            },
          },
        }),
      ),
  });

  const items = logsQuery.data?.items ?? [];
  const total = logsQuery.data?.total ?? 0;
  const hasFilters = entityType !== "" || debouncedQuery !== "";

  const formatAuditAction = (raw: string) => {
    const clean = raw.includes(".") ? raw.split(".").pop() || raw : raw;
    return t(`auditLogs.actions.${clean}`, { defaultValue: raw });
  };

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-foreground">{t("auditLogs.title")}</h2>
          <p className="text-sm text-muted-foreground">{t("auditLogs.subtitle")}</p>
        </div>
        <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
          <SearchField
            value={searchQuery}
            onChange={setSearchQuery}
            placeholder={t("auditLogs.searchPlaceholder")}
            className="w-full sm:w-64"
          />
          <OptionSelect
            id="audit-entity-filter"
            value={entityType}
            onValueChange={(next) => {
              setEntityType(next);
              setOffset(0);
            }}
            ariaLabel={t("auditLogs.colResource")}
            className="w-full sm:w-44"
            options={[
              { value: "", label: t("auditLogs.allTypes") },
              { value: "rule", label: t("nav.rules") },
              { value: "watch_source", label: t("nav.watchSources") },
              { value: "channel", label: t("nav.channels") },
              { value: "template", label: t("nav.templates") },
              { value: "api_key", label: t("apiKeys.tabLabel") },
              { value: "settings", label: t("nav.settings") },
              { value: "user", label: t("nav.users") },
            ]}
          />
        </div>
      </div>

      {logsQuery.isLoading ? (
        <TableSkeleton rows={6} cols={5} />
      ) : logsQuery.isError ? (
        <QueryErrorPanel
          error={logsQuery.error}
          onRetry={() => void logsQuery.refetch()}
          isRetrying={logsQuery.isFetching}
        />
      ) : items.length === 0 ? (
        <EmptyPanel
          icon={<ScrollText className="size-4" aria-hidden="true" />}
          title={hasFilters ? t("common.noMatchingResults") : t("auditLogs.emptyTitle")}
          description={t("auditLogs.emptyDesc")}
          action={
            hasFilters ? (
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  setEntityType("");
                  setSearchQuery("");
                  setDebouncedQuery("");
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
                <TableHead>{t("auditLogs.colTime")}</TableHead>
                <TableHead>{t("auditLogs.colActor")}</TableHead>
                <TableHead>{t("auditLogs.colAction")}</TableHead>
                <TableHead>{t("auditLogs.colResource")}</TableHead>
                <TableHead>{t("auditLogs.colDetail")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((log) => (
                <TableRow key={log.id}>
                  <TableCell className="wp-tabular text-xs text-muted-foreground">
                    {formatDateTime(log.created_at, locale)}
                  </TableCell>
                  <TableCell className="text-sm font-medium text-foreground">
                    {log.actor || "system"}
                  </TableCell>
                  <TableCell>
                    <Badge variant="outline">{formatAuditAction(log.action)}</Badge>
                  </TableCell>
                  <TableCell className="text-xs text-muted-foreground">
                    <span>
                      {t(`auditLogs.entities.${log.entity_type}`, {
                        defaultValue: log.entity_type,
                      })}
                    </span>
                    {log.entity_id ? (
                      <code className="ms-1.5 font-mono text-[11px]">{log.entity_id}</code>
                    ) : null}
                  </TableCell>
                  <TableCell className="max-w-xs truncate font-mono text-xs text-muted-foreground">
                    {log.detail && Object.keys(log.detail).length > 0
                      ? JSON.stringify(log.detail)
                      : "—"}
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
