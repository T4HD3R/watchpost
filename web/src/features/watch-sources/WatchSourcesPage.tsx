import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  Copy,
  FolderSearch,
  Pencil,
  Plus,
  Radar,
  ShieldCheck,
  Trash2,
} from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type Schemas, toApiError, unwrap } from "@/api/client";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { EmptyPanel, TableSkeleton } from "@/components/watchpost/EmptyPanel";
import { AdvancedSection, FormField, LabeledSwitch } from "@/components/watchpost/FormControls";
import { ConfirmDialog } from "@/components/watchpost/ModalDialog";
import { PageHeader } from "@/components/watchpost/PageHeader";
import { PreviewMatchPanel } from "@/components/watchpost/PreviewMatchPanel";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { SearchField } from "@/components/watchpost/SearchField";
import { SideDrawer } from "@/components/watchpost/SideDrawer";
import { useToast } from "@/components/watchpost/ToastBridge";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";

type WatchSource = Schemas["WatchSource"];

interface WatchSourceFormState {
  name: string;
  path: string;
  recursive: boolean;
  ignoreHidden: boolean;
  includeGlobs: string;
  excludeGlobs: string;
  events: string[];
  settleSeconds: number;
  enabled: boolean;
}

const EVENT_TYPES = ["created", "modified"] as const;

function splitCSV(raw: string): string[] {
  return raw
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

function defaultFormState(defaultRoot: string): WatchSourceFormState {
  return {
    name: "",
    path: defaultRoot,
    recursive: true,
    ignoreHidden: true,
    includeGlobs: "",
    excludeGlobs: "",
    events: ["created", "modified"],
    settleSeconds: 5,
    enabled: true,
  };
}

export function WatchSourcesPage() {
  const { t } = useTranslation();
  const { canOperate, meta } = useAuth();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();

  const [searchQuery, setSearchQuery] = useState("");
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<WatchSource | null>(null);
  const [form, setForm] = useState<WatchSourceFormState>(() =>
    defaultFormState(meta?.watch_roots?.[0] ?? "./watch"),
  );
  const [formError, setFormError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [deleteTarget, setDeleteTarget] = useState<WatchSource | null>(null);
  const [scanningId, setScanningId] = useState<string | null>(null);

  const listQuery = useQuery({
    queryKey: ["watch-sources"],
    queryFn: async () => unwrap(await api.GET("/api/v1/watch-sources")),
  });

  const saveMutation = useMutation({
    mutationFn: async () => {
      const payload = {
        name: form.name.trim(),
        path: form.path.trim(),
        recursive: form.recursive,
        ignore_hidden: form.ignoreHidden,
        include_globs: splitCSV(form.includeGlobs),
        exclude_globs: splitCSV(form.excludeGlobs),
        events: form.events.length > 0 ? form.events : ["created", "modified"],
        settle_seconds: Math.max(0, Number(form.settleSeconds) || 0),
        enabled: form.enabled,
      };
      if (editing) {
        return unwrap(
          await api.PUT("/api/v1/watch-sources/{id}", {
            params: { path: { id: editing.id } },
            body: payload,
          }),
        );
      }
      return unwrap(await api.POST("/api/v1/watch-sources", { body: payload }));
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["watch-sources"] });
      setModalOpen(false);
      pushToast(t("common.saved"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      const msg = translateErrorCode(apiErr.code, apiErr.message, apiErr.params);
      if (apiErr.field) {
        setFieldErrors({ [apiErr.field]: msg });
      }
      setFormError(msg);
    },
  });

  const duplicateMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(
        await api.POST("/api/v1/watch-sources/{id}/duplicate", {
          params: { path: { id } },
          body: {},
        }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["watch-sources"] });
      pushToast(t("common.duplicated"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(await api.DELETE("/api/v1/watch-sources/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["watch-sources"] });
      setDeleteTarget(null);
      pushToast(t("common.deleted"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const handleScan = async (src: WatchSource) => {
    setScanningId(src.id);
    try {
      const res = unwrap(
        await api.POST("/api/v1/watch-sources/{id}/scan", {
          params: { path: { id: src.id } },
          body: { lookback_seconds: 3600 },
        }),
      );
      void queryClient.invalidateQueries({ queryKey: ["events"] });
      void queryClient.invalidateQueries({ queryKey: ["deliveries"] });
      pushToast(t("watchSources.scanCompleted", { count: res.files_scanned }), "success");
    } catch (err) {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    } finally {
      setScanningId(null);
    }
  };

  const openCreate = () => {
    setEditing(null);
    setForm(defaultFormState(meta?.watch_roots?.[0] ?? "./watch"));
    setFormError(null);
    setFieldErrors({});
    setModalOpen(true);
  };

  const openEdit = (src: WatchSource) => {
    setEditing(src);
    setForm({
      name: src.name,
      path: src.path,
      recursive: src.recursive,
      ignoreHidden: src.ignore_hidden,
      includeGlobs: (src.include_globs ?? []).join(", "),
      excludeGlobs: (src.exclude_globs ?? []).join(", "),
      events:
        src.events && src.events.length > 0
          ? src.events
              .filter((ev) => ev !== "deleted")
              .map((ev) => (ev === "create" ? "created" : ev === "write" ? "modified" : ev))
          : ["created", "modified"],
      settleSeconds: src.settle_seconds,
      enabled: src.enabled,
    });
    setFormError(null);
    setFieldErrors({});
    setModalOpen(true);
  };

  const toggleEvent = (ev: string) => {
    setForm((prev) => ({
      ...prev,
      events: prev.events.includes(ev) ? prev.events.filter((x) => x !== ev) : [...prev.events, ev],
    }));
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    setFieldErrors({});
    saveMutation.mutate();
  };

  const allSources = useMemo(() => listQuery.data?.items ?? [], [listQuery.data?.items]);
  const sources = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return allSources;
    return allSources.filter(
      (s) => s.name.toLowerCase().includes(q) || s.path.toLowerCase().includes(q),
    );
  }, [allSources, searchQuery]);

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("watchSources.title")}
        subtitle={t("watchSources.subtitle")}
        actions={
          canOperate ? (
            <Button variant="default" onClick={openCreate}>
              <Plus aria-hidden="true" />
              <span>{t("watchSources.create")}</span>
            </Button>
          ) : null
        }
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        {meta?.watch_roots && meta.watch_roots.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-card px-3.5 py-2 text-xs">
            <span className="inline-flex items-center gap-1.5 font-medium text-muted-foreground">
              <ShieldCheck className="size-3.5 text-primary" aria-hidden="true" />
              <span>{t("watchSources.allowedRoots")}:</span>
            </span>
            {meta.watch_roots.map((root) => (
              <Badge key={root} variant="outline" className="font-mono">
                {root}
              </Badge>
            ))}
          </div>
        ) : (
          <div />
        )}
        <SearchField
          value={searchQuery}
          onChange={setSearchQuery}
          placeholder={t("analytics.searchSources")}
        />
      </div>

      {listQuery.isLoading ? (
        <TableSkeleton rows={4} cols={5} />
      ) : listQuery.isError ? (
        <QueryErrorPanel
          error={listQuery.error}
          onRetry={() => void listQuery.refetch()}
          isRetrying={listQuery.isFetching}
        />
      ) : allSources.length === 0 ? (
        <EmptyPanel
          icon={<FolderSearch className="size-4" aria-hidden="true" />}
          title={t("watchSources.emptyTitle")}
          description={t("watchSources.emptyDesc")}
          action={
            canOperate ? (
              <Button variant="outline" onClick={openCreate}>
                <Plus aria-hidden="true" />
                <span>{t("watchSources.create")}</span>
              </Button>
            ) : undefined
          }
        />
      ) : sources.length === 0 ? (
        <EmptyPanel
          icon={<FolderSearch className="size-4" aria-hidden="true" />}
          title={t("common.noResults")}
          description={t("watchSources.emptyDesc")}
          action={
            <Button variant="outline" onClick={() => setSearchQuery("")}>
              {t("common.clearFilters")}
            </Button>
          }
        />
      ) : (
        <div className="overflow-hidden rounded-xl border border-border bg-card">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("common.name")}</TableHead>
                <TableHead>{t("watchSources.path")}</TableHead>
                <TableHead>{t("watchSources.colEvents")}</TableHead>
                <TableHead className="text-end">{t("watchSources.colSettle")}</TableHead>
                <TableHead>{t("common.status")}</TableHead>
                {canOperate ? (
                  <TableHead className="text-end">{t("common.actions")}</TableHead>
                ) : null}
              </TableRow>
            </TableHeader>
            <TableBody>
              {sources.map((src) => (
                <TableRow key={src.id}>
                  <TableCell className="whitespace-normal">
                    <p className="font-medium text-foreground">{src.name}</p>
                    <p className="mt-0.5 text-xs text-muted-foreground">
                      {src.recursive ? t("watchSources.recursive") : t("watchSources.topLevelOnly")}
                    </p>
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    <code
                      className="block max-w-[14rem] truncate font-mono text-xs text-foreground"
                      title={src.path}
                    >
                      <bdi>{src.path}</bdi>
                    </code>
                    {src.include_globs && src.include_globs.length > 0 ? (
                      <p className="mt-0.5 font-mono text-[11px] text-muted-foreground">
                        + {src.include_globs.join(", ")}
                      </p>
                    ) : null}
                  </TableCell>
                  <TableCell>
                    <div className="flex flex-wrap gap-1">
                      {(src.events ?? [])
                        .filter((ev) => ev !== "deleted")
                        .map((ev) => (
                          <Badge key={ev} variant="outline">
                            {t(`watchSources.eventTypes.${ev}`, { defaultValue: ev })}
                          </Badge>
                        ))}
                    </div>
                  </TableCell>
                  <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                    {src.settle_seconds}s
                  </TableCell>
                  <TableCell>
                    <Badge variant={src.enabled ? "success" : "secondary"}>
                      {src.enabled ? t("common.enabled") : t("common.disabled")}
                    </Badge>
                  </TableCell>
                  {canOperate ? (
                    <TableCell>
                      <div className="flex items-center justify-end gap-1">
                        <Button
                          variant="outline"
                          size="xs"
                          loading={scanningId === src.id}
                          onClick={() => void handleScan(src)}
                        >
                          <Radar aria-hidden="true" />
                          <span>{t("watchSources.scan")}</span>
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => openEdit(src)}
                          aria-label={`${t("common.edit")} ${src.name}`}
                        >
                          <Pencil aria-hidden="true" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => duplicateMutation.mutate(src.id)}
                          aria-label={`${t("common.duplicate")} ${src.name}`}
                        >
                          <Copy aria-hidden="true" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => setDeleteTarget(src)}
                          aria-label={`${t("common.delete")} ${src.name}`}
                          className="text-destructive-foreground"
                        >
                          <Trash2 aria-hidden="true" />
                        </Button>
                      </div>
                    </TableCell>
                  ) : null}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <SideDrawer
        open={modalOpen}
        onClose={() => setModalOpen(false)}
        title={editing ? t("watchSources.edit") : t("watchSources.create")}
        description={t("watchSources.drawerDesc")}
        size="md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setModalOpen(false)}>
              {t("common.cancel")}
            </Button>
            <Button
              type="submit"
              form="watch-source-form"
              variant="default"
              loading={saveMutation.isPending}
            >
              {editing ? t("common.save") : t("watchSources.create")}
            </Button>
          </>
        }
      >
        <form id="watch-source-form" onSubmit={handleSubmit} className="flex flex-col gap-5">
          {formError ? (
            <Alert variant="error">
              <AlertCircle aria-hidden="true" />
              <AlertTitle>{formError}</AlertTitle>
            </Alert>
          ) : null}

          <FormField id="ws-name" label={t("common.name")} error={fieldErrors.name} required>
            <Input
              id="ws-name"
              required
              aria-invalid={Boolean(fieldErrors.name) || undefined}
              placeholder={t("watchSources.namePlaceholder")}
              value={form.name}
              onChange={(e) => {
                setFieldErrors((prev) => ({ ...prev, name: "" }));
                setForm((p) => ({ ...p, name: e.target.value }));
              }}
            />
          </FormField>

          <FormField
            id="ws-path"
            label={t("watchSources.path")}
            hint={t("watchSources.pathHint")}
            error={fieldErrors.path}
            required
          >
            <Input
              id="ws-path"
              required
              aria-invalid={Boolean(fieldErrors.path) || undefined}
              className="font-mono"
              placeholder="./watch/reports"
              value={form.path}
              onChange={(e) => {
                setFieldErrors((prev) => ({ ...prev, path: "" }));
                setForm((p) => ({ ...p, path: e.target.value }));
              }}
            />
          </FormField>

          <LabeledSwitch
            id="ws-recursive"
            checked={form.recursive}
            onChange={(v) => setForm((p) => ({ ...p, recursive: v }))}
            label={t("watchSources.recursive")}
          />

          <PreviewMatchPanel
            disabled={!form.path.trim()}
            buildRequest={() => ({
              path: form.path.trim(),
              recursive: form.recursive,
              ignore_hidden: form.ignoreHidden,
              include_globs: splitCSV(form.includeGlobs),
              exclude_globs: splitCSV(form.excludeGlobs),
            })}
          />

          <AdvancedSection title={t("common.advancedOptions")}>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <FormField
                id="ws-include"
                label={t("watchSources.includeGlobs")}
                hint={t("watchSources.globsHint")}
                optionalLabel={t("common.optional")}
              >
                <Input
                  id="ws-include"
                  className="font-mono"
                  placeholder="*.csv, *.pdf"
                  value={form.includeGlobs}
                  onChange={(e) => setForm((p) => ({ ...p, includeGlobs: e.target.value }))}
                />
              </FormField>

              <FormField
                id="ws-exclude"
                label={t("watchSources.excludeGlobs")}
                hint={t("watchSources.excludeGlobsHint")}
                optionalLabel={t("common.optional")}
              >
                <Input
                  id="ws-exclude"
                  className="font-mono"
                  placeholder="*.tmp, *.part, ~*"
                  value={form.excludeGlobs}
                  onChange={(e) => setForm((p) => ({ ...p, excludeGlobs: e.target.value }))}
                />
              </FormField>
            </div>

            <fieldset className="flex flex-col gap-2">
              <legend className="text-sm font-medium text-foreground">
                {t("watchSources.events")}
              </legend>
              <div className="flex flex-wrap gap-4 pt-1">
                {EVENT_TYPES.map((ev) => (
                  <label
                    key={ev}
                    className="inline-flex cursor-pointer items-center gap-2 text-sm text-foreground"
                  >
                    <Checkbox
                      checked={form.events.includes(ev)}
                      onCheckedChange={() => toggleEvent(ev)}
                    />
                    <span>{t(`watchSources.eventTypes.${ev}`, { defaultValue: ev })}</span>
                  </label>
                ))}
              </div>
            </fieldset>

            <FormField
              id="ws-settle"
              label={t("watchSources.settleSeconds")}
              hint={t("watchSources.settleHint")}
            >
              <Input
                id="ws-settle"
                type="number"
                min={0}
                max={600}
                placeholder="5"
                value={form.settleSeconds}
                onChange={(e) =>
                  setForm((p) => ({
                    ...p,
                    settleSeconds: Number.parseInt(e.target.value, 10) || 0,
                  }))
                }
              />
            </FormField>

            <div className="flex flex-col gap-1">
              <LabeledSwitch
                id="ws-hidden"
                checked={form.ignoreHidden}
                onChange={(v) => setForm((p) => ({ ...p, ignoreHidden: v }))}
                label={t("watchSources.ignoreHidden")}
              />
              <LabeledSwitch
                id="ws-enabled"
                checked={form.enabled}
                onChange={(v) => setForm((p) => ({ ...p, enabled: v }))}
                label={t("common.enabled")}
              />
            </div>
          </AdvancedSection>
        </form>
      </SideDrawer>

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        onConfirm={() => {
          if (deleteTarget) deleteMutation.mutate(deleteTarget.id);
        }}
        title={t("watchSources.deleteTitle", { name: deleteTarget?.name ?? "" })}
        body={t("watchSources.deleteBody", { path: deleteTarget?.path ?? "" })}
        confirmLabel={t("watchSources.deleteConfirm")}
        loading={deleteMutation.isPending}
      />
    </div>
  );
}
