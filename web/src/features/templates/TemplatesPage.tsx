import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Copy, LayoutTemplate, Pencil, Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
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
import { useViewNavigate } from "@/components/watchpost/viewTransition";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";
import { formatRelativeTime } from "@/lib/format";

type ContentTemplate = Schemas["ContentTemplate"];
type CategoryFilter = "all" | "email" | "im" | "webhook";

export function TemplatesPage() {
  const { t, i18n } = useTranslation();
  const { canOperate } = useAuth();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const viewNavigate = useViewNavigate();
  const locale = i18n.language;

  const [categoryFilter, setCategoryFilter] = useState<CategoryFilter>("all");
  const [searchQuery, setSearchQuery] = useState("");
  const [deleteTarget, setDeleteTarget] = useState<ContentTemplate | null>(null);

  const templatesQuery = useQuery({
    queryKey: ["templates"],
    queryFn: async () => unwrap(await api.GET("/api/v1/templates")),
  });

  const duplicateMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(
        await api.POST("/api/v1/templates/{id}/duplicate", {
          params: { path: { id } },
          body: {},
        }),
      ),
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: ["templates"] });
      pushToast(t("templates.duplicatedToast"), "success");
      if (created.id) {
        viewNavigate(`/templates/${created.id}`, "forward");
      }
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(await api.DELETE("/api/v1/templates/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["templates"] });
      setDeleteTarget(null);
      pushToast(t("templates.deletedToast"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const allTemplates = useMemo(
    () => templatesQuery.data?.items ?? [],
    [templatesQuery.data?.items],
  );

  const filteredTemplates = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return allTemplates.filter((tpl) => {
      if (categoryFilter !== "all" && tpl.category !== categoryFilter) return false;
      if (!q) return true;
      return (
        tpl.name.toLowerCase().includes(q) ||
        tpl.key.toLowerCase().includes(q) ||
        tpl.mode.toLowerCase().includes(q)
      );
    });
  }, [allTemplates, categoryFilter, searchQuery]);

  const tabOptions = useMemo(
    () => [
      { value: "all" as const, label: t("common.all"), count: allTemplates.length },
      {
        value: "email" as const,
        label: t("categories.email"),
        count: allTemplates.filter((x) => x.category === "email").length,
      },
      {
        value: "im" as const,
        label: t("categories.im"),
        count: allTemplates.filter((x) => x.category === "im").length,
      },
      {
        value: "webhook" as const,
        label: t("categories.webhook"),
        count: allTemplates.filter((x) => x.category === "webhook").length,
      },
    ],
    [allTemplates, t],
  );

  const createPath =
    categoryFilter !== "all" ? `/templates/new?category=${categoryFilter}` : "/templates/new";

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("templates.title")}
        subtitle={t("templates.subtitle")}
        actions={
          canOperate ? (
            <Button onClick={() => viewNavigate(createPath, "forward")}>
              <Plus aria-hidden="true" />
              <span>{t("templates.create")}</span>
            </Button>
          ) : undefined
        }
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        <SegmentedTabs
          options={tabOptions}
          value={categoryFilter}
          onChange={setCategoryFilter}
          ariaLabel={t("templates.colCategory")}
        />

        <SearchField
          value={searchQuery}
          onChange={setSearchQuery}
          placeholder={t("common.search")}
          ariaLabel={t("common.search")}
          className="w-full sm:w-64"
        />
      </div>

      {templatesQuery.isLoading ? (
        <TableSkeleton rows={5} cols={6} />
      ) : templatesQuery.isError ? (
        <QueryErrorPanel
          error={templatesQuery.error}
          onRetry={() => void templatesQuery.refetch()}
          isRetrying={templatesQuery.isFetching}
        />
      ) : allTemplates.length === 0 ? (
        <EmptyPanel
          icon={<LayoutTemplate className="size-4" aria-hidden="true" />}
          title={t("templates.emptyTitle")}
          description={t("templates.emptyDesc")}
          action={
            canOperate ? (
              <Button variant="outline" onClick={() => viewNavigate(createPath, "forward")}>
                <Plus aria-hidden="true" />
                <span>{t("templates.create")}</span>
              </Button>
            ) : undefined
          }
        />
      ) : filteredTemplates.length === 0 ? (
        <EmptyPanel
          icon={<LayoutTemplate className="size-4" aria-hidden="true" />}
          title={t("templates.filteredEmpty")}
          description={t("templates.emptyDesc")}
          action={
            <Button
              variant="outline"
              onClick={() => {
                setCategoryFilter("all");
                setSearchQuery("");
              }}
            >
              {t("common.clearFilters")}
            </Button>
          }
        />
      ) : (
        <div className="overflow-hidden rounded-xl border border-border bg-card">
          <Table aria-label={t("templates.title")}>
            <TableHeader>
              <TableRow>
                <TableHead>{t("templates.colTemplate")}</TableHead>
                <TableHead>{t("templates.colCategory")}</TableHead>
                <TableHead>{t("templates.colMode")}</TableHead>
                <TableHead>{t("templates.colRevision")}</TableHead>
                <TableHead className="text-end">{t("templates.colUpdated")}</TableHead>
                <TableHead className="text-end">{t("common.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {filteredTemplates.map((tpl) => (
                <TableRow key={tpl.id ?? tpl.key}>
                  <TableCell className="whitespace-normal">
                    <div className="flex flex-wrap items-center gap-2">
                      <Link
                        to={`/templates/${tpl.id}`}
                        onClick={(e) => {
                          if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0)
                            return;
                          e.preventDefault();
                          viewNavigate(`/templates/${tpl.id}`, "forward");
                        }}
                        className="font-medium text-foreground transition-colors hover:text-primary"
                      >
                        {tpl.name}
                      </Link>
                      {tpl.is_builtin ? (
                        <Badge variant="outline" size="sm">
                          {t("templates.builtinBadge")}
                        </Badge>
                      ) : null}
                    </div>
                    <p className="mt-0.5 font-mono text-xs text-muted-foreground">{tpl.key}</p>
                  </TableCell>
                  <TableCell>
                    <Badge variant={tpl.category === "email" ? "default" : "info"}>
                      {t(`categories.${tpl.category}`, { defaultValue: tpl.category })}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge variant="secondary">
                        {t(`templates.modes.${tpl.mode}`, { defaultValue: tpl.mode })}
                      </Badge>
                      {tpl.category === "email" && tpl.theme ? (
                        <span className="text-xs text-muted-foreground">
                          {t(`templates.themes.${tpl.theme}`, { defaultValue: tpl.theme })}
                        </span>
                      ) : null}
                    </div>
                  </TableCell>
                  <TableCell>
                    <Badge variant="outline" className="wp-tabular">
                      {t("templates.versionBadge", { version: tpl.version ?? 1 })}
                    </Badge>
                  </TableCell>
                  <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                    {formatRelativeTime(tpl.updated_at, locale)}
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center justify-end gap-1">
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => viewNavigate(`/templates/${tpl.id}`, "forward")}
                      >
                        <Pencil aria-hidden="true" />
                        <span>{t("templates.openComposer")}</span>
                      </Button>
                      {canOperate && tpl.id ? (
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          disabled={duplicateMutation.isPending}
                          onClick={() => duplicateMutation.mutate(tpl.id ?? "")}
                          aria-label={`${t("common.duplicate")} ${tpl.name}`}
                        >
                          <Copy aria-hidden="true" />
                        </Button>
                      ) : null}
                      {canOperate && !tpl.is_builtin ? (
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => setDeleteTarget(tpl)}
                          aria-label={`${t("common.delete")} ${tpl.name}`}
                          className="text-destructive-foreground hover:text-destructive-foreground"
                        >
                          <Trash2 aria-hidden="true" />
                        </Button>
                      ) : null}
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        onConfirm={() => {
          if (deleteTarget?.id) deleteMutation.mutate(deleteTarget.id);
        }}
        title={t("templates.deleteTitle", { name: deleteTarget?.name ?? "" })}
        body={t("templates.deleteBody")}
        confirmLabel={t("templates.deleteConfirm")}
        loading={deleteMutation.isPending}
      />
    </div>
  );
}
