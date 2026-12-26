import { ProbeRule } from "@/features/operations/Controls";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, Copy, GitBranch, Pencil, Play, Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type Schemas, toApiError, unwrap } from "@/api/client";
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
import { ConfirmDialog } from "@/components/watchpost/ModalDialog";
import { PageHeader } from "@/components/watchpost/PageHeader";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { SearchField } from "@/components/watchpost/SearchField";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import { useToast } from "@/components/watchpost/ToastBridge";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";
import { formatRelativeTime } from "@/lib/format";
import { formatTimezoneLabel } from "@/lib/timezone";
import { RuleEditorModal } from "./RuleEditorModal";
import { RuleRunModal } from "./RuleRunModal";

type Rule = Schemas["Rule"];
type TriggerFilter = "all" | "file_change" | "schedule" | "manual";

export function RulesPage() {
  const { t, i18n } = useTranslation();
  const { canOperate } = useAuth();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const locale = i18n.language;

  const [triggerFilter, setTriggerFilter] = useState<TriggerFilter>("all");
  const [searchQuery, setSearchQuery] = useState("");
  const [editorOpen, setEditorOpen] = useState(false);
  const [editingRule, setEditingRule] = useState<Rule | null>(null);
  const [runTarget, setRunTarget] = useState<Rule | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Rule | null>(null);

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

  const templatesQuery = useQuery({
    queryKey: ["templates"],
    queryFn: async () => unwrap(await api.GET("/api/v1/templates")),
  });

  const duplicateMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(
        await api.POST("/api/v1/rules/{id}/duplicate", { params: { path: { id } }, body: {} }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["rules"] });
      pushToast(t("common.duplicated"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(await api.DELETE("/api/v1/rules/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["rules"] });
      setDeleteTarget(null);
      pushToast(t("common.deleted"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const allRules = useMemo(() => rulesQuery.data?.items ?? [], [rulesQuery.data?.items]);
  const filteredRules = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return allRules.filter((r) => {
      if (triggerFilter !== "all" && r.trigger_kind !== triggerFilter) return false;
      if (!q) return true;
      return (
        r.name.toLowerCase().includes(q) ||
        (r.description ?? "").toLowerCase().includes(q) ||
        (r.path_pattern ?? "").toLowerCase().includes(q) ||
        (r.cron_expression ?? "").toLowerCase().includes(q)
      );
    });
  }, [allRules, triggerFilter, searchQuery]);

  const tabOptions = useMemo(
    () => [
      { value: "all" as const, label: t("common.all"), count: allRules.length },
      {
        value: "file_change" as const,
        label: t("triggers.file_change"),
        count: allRules.filter((r) => r.trigger_kind === "file_change").length,
      },
      {
        value: "schedule" as const,
        label: t("triggers.schedule"),
        count: allRules.filter((r) => r.trigger_kind === "schedule").length,
      },
      {
        value: "manual" as const,
        label: t("ingestCurl.triggerLabel"),
        count: allRules.filter((r) => r.trigger_kind === "manual").length,
      },
    ],
    [allRules, t],
  );

  const channels = channelsQuery.data?.items ?? [];
  const watchSources = sourcesQuery.data?.items ?? [];
  const templates = templatesQuery.data?.items ?? [];
  const channelById = new Map(channels.map((c) => [c.id, c]));
  const hasFilters = triggerFilter !== "all" || searchQuery.trim() !== "";

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("rules.title")}
        subtitle={t("rules.subtitle")}
        actions={
          canOperate ? (
            <Button
              variant="default"
              onClick={() => {
                setEditingRule(null);
                setEditorOpen(true);
              }}
            >
              <Plus aria-hidden="true" />
              <span>{t("rules.create")}</span>
            </Button>
          ) : null
        }
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        <SegmentedTabs
          options={tabOptions}
          value={triggerFilter}
          onChange={setTriggerFilter}
          ariaLabel={t("rules.trigger")}
        />
        <SearchField
          value={searchQuery}
          onChange={setSearchQuery}
          placeholder={t("analytics.searchRules")}
        />
      </div>

      {rulesQuery.isLoading ? (
        <TableSkeleton rows={5} cols={5} />
      ) : rulesQuery.isError ? (
        <QueryErrorPanel
          error={rulesQuery.error}
          onRetry={() => void rulesQuery.refetch()}
          isRetrying={rulesQuery.isFetching}
        />
      ) : allRules.length === 0 ? (
        <EmptyPanel
          icon={<GitBranch className="size-4" aria-hidden="true" />}
          title={t("rules.emptyTitle")}
          description={t("rules.emptyDesc")}
          action={
            canOperate ? (
              <Button
                variant="outline"
                onClick={() => {
                  setEditingRule(null);
                  setEditorOpen(true);
                }}
              >
                <Plus aria-hidden="true" />
                <span>{t("rules.create")}</span>
              </Button>
            ) : undefined
          }
        />
      ) : filteredRules.length === 0 ? (
        <EmptyPanel
          icon={<GitBranch className="size-4" aria-hidden="true" />}
          title={t("rules.filteredEmpty")}
          description={t("rules.emptyDesc")}
          action={
            hasFilters ? (
              <Button
                variant="outline"
                onClick={() => {
                  setTriggerFilter("all");
                  setSearchQuery("");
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
                <TableHead>{t("common.name")}</TableHead>
                <TableHead>{t("rules.trigger")}</TableHead>
                <TableHead>{t("rules.fanoutSection")}</TableHead>
                <TableHead>{t("common.status")}</TableHead>
                <TableHead className="text-end">{t("rules.lastRun")}</TableHead>
                {canOperate ? (
                  <TableHead className="text-end">{t("common.actions")}</TableHead>
                ) : null}
              </TableRow>
            </TableHeader>
            <TableBody>
              {filteredRules.map((rule) => {
                const ruleActions = rule.actions ?? [];
                return (
                  <TableRow key={rule.id}>
                    <TableCell className="whitespace-normal">
                      <p className="font-medium text-foreground">{rule.name}</p>
                      {rule.description ? (
                        <p
                          className="mt-0.5 max-w-[16rem] truncate text-xs text-muted-foreground"
                          title={rule.description}
                        >
                          {rule.description}
                        </p>
                      ) : null}
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      <Badge variant="outline">
                        {rule.trigger_kind === "manual"
                          ? t("ingestCurl.triggerLabel")
                          : t(`triggers.${rule.trigger_kind}`, { defaultValue: rule.trigger_kind })}
                      </Badge>
                      {rule.path_pattern ? (
                        <p className="mt-1 font-mono text-xs text-muted-foreground">
                          {rule.path_pattern}
                        </p>
                      ) : null}
                      {rule.cron_expression ? (
                        <p className="mt-1 text-xs text-muted-foreground">
                          <code className="font-mono">{rule.cron_expression}</code> ·{" "}
                          {formatTimezoneLabel(rule.timezone, locale)}
                        </p>
                      ) : null}
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      <div className="flex max-w-[14rem] flex-wrap gap-1">
                        {ruleActions.map((act, idx) => {
                          const ch = channelById.get(act.channel_id);
                          return (
                            <Badge
                              key={act.id ?? idx}
                              variant={act.enabled ? "default" : "secondary"}
                            >
                              {ch?.name || act.name || `#${idx + 1}`}
                            </Badge>
                          );
                        })}
                      </div>
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      {rule.auto_paused_at && rule.id && canOperate && <ProbeRule id={rule.id} />}
                      {rule.auto_paused_at ? (
                        <Badge variant="warning">
                          <AlertTriangle aria-hidden="true" />
                          {t("rules.autoPausedBadge")}
                        </Badge>
                      ) : (
                        <Badge variant={rule.enabled ? "success" : "secondary"}>
                          {rule.enabled ? t("common.enabled") : t("common.disabled")}
                        </Badge>
                      )}
                      {(rule.consecutive_failures ?? 0) > 0 ? (
                        <p className="mt-1 text-xs text-destructive-foreground">
                          {t("rules.failuresCount", { count: rule.consecutive_failures ?? 0 })}
                        </p>
                      ) : null}
                    </TableCell>
                    <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                      <p>{formatRelativeTime(rule.last_run_at, locale)}</p>
                      <p className="mt-0.5">
                        {t("rules.deliveriesCount", { count: rule.total_deliveries ?? 0 })}
                      </p>
                    </TableCell>
                    {canOperate ? (
                      <TableCell>
                        <div className="flex items-center justify-end gap-1">
                          <Button
                            variant="outline"
                            size="xs"
                            onClick={() => setRunTarget(rule)}
                            aria-label={`${t("rules.runNow")} ${rule.name}`}
                          >
                            <Play aria-hidden="true" />
                            <span>{t("rules.runShort")}</span>
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            onClick={() => {
                              setEditingRule(rule);
                              setEditorOpen(true);
                            }}
                            aria-label={`${t("common.edit")} ${rule.name}`}
                          >
                            <Pencil aria-hidden="true" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            onClick={() => {
                              if (rule.id) duplicateMutation.mutate(rule.id);
                            }}
                            aria-label={`${t("common.duplicate")} ${rule.name}`}
                          >
                            <Copy aria-hidden="true" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            onClick={() => setDeleteTarget(rule)}
                            aria-label={`${t("common.delete")} ${rule.name}`}
                            className="text-destructive-foreground"
                          >
                            <Trash2 aria-hidden="true" />
                          </Button>
                        </div>
                      </TableCell>
                    ) : null}
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </div>
      )}

      <RuleEditorModal
        open={editorOpen}
        onClose={() => setEditorOpen(false)}
        editing={editingRule}
        channels={channels}
        watchSources={watchSources}
        templates={templates}
      />

      <RuleRunModal rule={runTarget} channels={channels} onClose={() => setRunTarget(null)} />

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        onConfirm={() => {
          if (deleteTarget?.id) deleteMutation.mutate(deleteTarget.id);
        }}
        title={t("rules.deleteTitle", { name: deleteTarget?.name ?? "" })}
        body={t("rules.deleteBody", { count: deleteTarget?.actions?.length ?? 0 })}
        confirmLabel={t("rules.deleteConfirm")}
        loading={deleteMutation.isPending}
      />
    </div>
  );
}
