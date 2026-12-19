import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, Copy, Pencil, PlugZap, Plus, Star, Trash2, Webhook } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type Schemas, toApiError, unwrap } from "@/api/client";
import { Gauge } from "@/components/charts/gauge";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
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
import {
  AdvancedSection,
  FormField,
  LabeledSwitch,
  OptionSelect,
} from "@/components/watchpost/FormControls";
import { ConfirmDialog, ModalDialog } from "@/components/watchpost/ModalDialog";
import { PageHeader } from "@/components/watchpost/PageHeader";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { SearchField } from "@/components/watchpost/SearchField";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import { SideDrawer } from "@/components/watchpost/SideDrawer";
import { HealthBadge } from "@/components/watchpost/StatusBadges";
import { useToast } from "@/components/watchpost/ToastBridge";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";
import { formatRelativeTime } from "@/lib/format";
import {
  type ChannelDriver,
  DRIVER_LIST,
  DRIVER_SCHEMAS,
  type DriverFieldSpec,
  defaultConfigForDriver,
  splitDriverFields,
} from "./channelSchemas";

type Channel = Schemas["Channel"];
type CategoryFilter = "all" | "email" | "webhook" | "im" | "storage";

export interface ChannelHealthSummary {
  total: number;
  healthy: number;
  untested: number;
  failing: number;
  healthyRatio: number;
}

export function summarizeChannelHealth(
  channels: readonly Pick<Channel, "consecutive_failures" | "last_success_at">[],
): ChannelHealthSummary {
  let healthy = 0;
  let untested = 0;
  let failing = 0;
  for (const ch of channels) {
    if (ch.consecutive_failures > 0) {
      failing += 1;
    } else if (ch.last_success_at) {
      healthy += 1;
    } else {
      untested += 1;
    }
  }
  const total = channels.length;
  const healthyRatio = total > 0 ? Math.round((healthy * 100) / total) : 0;
  return { total, healthy, untested, failing, healthyRatio };
}

export function ChannelsPage() {
  const { t, i18n } = useTranslation();
  const { canOperate } = useAuth();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const locale = i18n.language;

  const [category, setCategory] = useState<CategoryFilter>("all");
  const [searchQuery, setSearchQuery] = useState("");
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<Channel | null>(null);
  const [name, setName] = useState("");
  const [driver, setDriver] = useState<ChannelDriver>("smtp");
  const [enabled, setEnabled] = useState(true);
  const [isDefault, setIsDefault] = useState(false);
  const [rateLimit, setRateLimit] = useState(0);
  const [config, setConfig] = useState<Record<string, unknown>>(() =>
    defaultConfigForDriver("smtp"),
  );
  const [formError, setFormError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [deleteTarget, setDeleteTarget] = useState<Channel | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);
  const [emailTestTarget, setEmailTestTarget] = useState<Channel | null>(null);
  const [testRecipient, setTestRecipient] = useState("");

  const channelsQuery = useQuery({
    queryKey: ["channels"],
    queryFn: async () => unwrap(await api.GET("/api/v1/channels")),
  });

  const allChannels = useMemo(() => channelsQuery.data?.items ?? [], [channelsQuery.data?.items]);
  const filteredChannels = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return allChannels.filter((c) => {
      if (category !== "all" && c.category !== category) return false;
      if (!q) return true;
      return (
        c.name.toLowerCase().includes(q) ||
        c.driver.toLowerCase().includes(q) ||
        c.category.toLowerCase().includes(q) ||
        c.id.toLowerCase().includes(q)
      );
    });
  }, [allChannels, category, searchQuery]);

  const healthSummary = useMemo(() => summarizeChannelHealth(allChannels), [allChannels]);

  const tabOptions = useMemo(
    () => [
      { value: "all" as const, label: t("common.all"), count: allChannels.length },
      {
        value: "email" as const,
        label: t("categories.email"),
        count: allChannels.filter((c) => c.category === "email").length,
      },
      {
        value: "webhook" as const,
        label: t("categories.webhook"),
        count: allChannels.filter((c) => c.category === "webhook").length,
      },
      {
        value: "im" as const,
        label: t("categories.im"),
        count: allChannels.filter((c) => c.category === "im").length,
      },
      {
        value: "storage" as const,
        label: t("categories.storage"),
        count: allChannels.filter((c) => c.category === "storage").length,
      },
    ],
    [allChannels, t],
  );

  const saveMutation = useMutation({
    mutationFn: async () => {
      const schema = DRIVER_SCHEMAS[driver];
      const cleanedConfig: Record<string, unknown> = {};
      for (const field of schema.fields) {
        if (field.when && !field.when(config)) continue;
        const val = config[field.key];
        if (val === undefined || val === "") continue;
        cleanedConfig[field.key] = field.type === "number" ? Number(val) : val;
      }

      if (editing) {
        return unwrap(
          await api.PUT("/api/v1/channels/{id}", {
            params: { path: { id: editing.id } },
            body: {
              name: name.trim(),
              enabled,
              is_default: isDefault,
              config: cleanedConfig,
              rate_limit_per_minute: Math.max(0, Number(rateLimit) || 0),
            },
          }),
        );
      }

      return unwrap(
        await api.POST("/api/v1/channels", {
          body: {
            name: name.trim(),
            driver,
            enabled,
            is_default: isDefault,
            config: cleanedConfig,
            rate_limit_per_minute: Math.max(0, Number(rateLimit) || 0),
          },
        }),
      );
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["channels"] });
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
        await api.POST("/api/v1/channels/{id}/duplicate", { params: { path: { id } }, body: {} }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["channels"] });
      pushToast(t("common.duplicated"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(await api.DELETE("/api/v1/channels/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["channels"] });
      setDeleteTarget(null);
      pushToast(t("common.deleted"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const runChannelTest = async (ch: Channel, recipient?: string) => {
    setTestingId(ch.id);
    try {
      const res = unwrap(
        await api.POST("/api/v1/channels/{id}/test", {
          params: { path: { id: ch.id } },
          body: recipient?.trim() ? { test_recipient: recipient.trim() } : {},
        }),
      );
      void queryClient.invalidateQueries({ queryKey: ["channels"] });
      const detail = (res.detail ?? {}) as Record<string, unknown>;
      if (detail.live_tested === false) {
        pushToast(t("channels.testConfigValidated", { name: ch.name }), "info");
      } else {
        pushToast(t("channels.testSuccess", { name: ch.name }), "success");
      }
      setEmailTestTarget(null);
      setTestRecipient("");
    } catch (err) {
      const apiErr = toApiError(err);
      void queryClient.invalidateQueries({ queryKey: ["channels"] });
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    } finally {
      setTestingId(null);
    }
  };

  const handleTest = (ch: Channel) => {
    if (ch.category === "email") {
      setEmailTestTarget(ch);
      setTestRecipient("");
      return;
    }
    void runChannelTest(ch);
  };

  const openCreate = () => {
    setEditing(null);
    setName("");
    setDriver("smtp");
    setEnabled(true);
    setIsDefault(false);
    setRateLimit(0);
    setConfig(defaultConfigForDriver("smtp"));
    setFormError(null);
    setFieldErrors({});
    setModalOpen(true);
  };

  const openEdit = (ch: Channel) => {
    const drv = (
      DRIVER_LIST.includes(ch.driver as ChannelDriver) ? ch.driver : "webhook"
    ) as ChannelDriver;
    setEditing(ch);
    setName(ch.name);
    setDriver(drv);
    setEnabled(ch.enabled);
    setIsDefault(ch.is_default);
    setRateLimit(ch.rate_limit_per_minute);
    setConfig({ ...defaultConfigForDriver(drv), ...(ch.config ?? {}) });
    setFormError(null);
    setFieldErrors({});
    setModalOpen(true);
  };

  const handleDriverChange = (next: ChannelDriver) => {
    setDriver(next);
    setConfig(defaultConfigForDriver(next));
    setFieldErrors({});
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    setFieldErrors({});
    saveMutation.mutate();
  };

  const activeSchema = DRIVER_SCHEMAS[driver];
  const hasFilters = category !== "all" || searchQuery.trim() !== "";

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("channels.title")}
        subtitle={t("channels.subtitle")}
        actions={
          canOperate ? (
            <Button variant="default" onClick={openCreate}>
              <Plus aria-hidden="true" />
              <span>{t("channels.create")}</span>
            </Button>
          ) : null
        }
      />

      {allChannels.length > 0 ? (
        <div className="flex flex-col gap-3 rounded-xl border border-border bg-card px-5 py-3.5 sm:flex-row sm:items-center sm:justify-between">
          <div className="min-w-0">
            <p className="text-xs font-medium text-muted-foreground">
              {t("analytics.channelHealthGauge")}
            </p>
            <p className="wp-tabular mt-0.5 text-sm font-semibold text-foreground">
              {healthSummary.healthy} / {healthSummary.total} {t("status.healthy")}
            </p>
            <div className="wp-tabular mt-1.5 flex flex-wrap items-center gap-1.5 text-xs">
              <Badge variant="success" size="sm">
                {healthSummary.healthy} {t("status.healthy")}
              </Badge>
              <Badge variant="secondary" size="sm">
                {healthSummary.untested} {t("status.untested")}
              </Badge>
              <Badge variant={healthSummary.failing > 0 ? "error" : "outline"} size="sm">
                {healthSummary.failing} {t("status.degraded")}
              </Badge>
            </div>
          </div>
          <div className="w-full max-w-sm">
            <Gauge
              orientation="linear"
              value={healthSummary.healthyRatio}
              totalNotches={28}
              linearHeight={18}
              activeFill="var(--chart-1)"
              inactiveFill="var(--border)"
            />
          </div>
        </div>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <SegmentedTabs
          options={tabOptions}
          value={category}
          onChange={setCategory}
          ariaLabel={t("channels.title")}
        />
        <SearchField
          value={searchQuery}
          onChange={setSearchQuery}
          placeholder={t("analytics.searchChannels")}
        />
      </div>

      {channelsQuery.isLoading ? (
        <TableSkeleton rows={4} cols={5} />
      ) : channelsQuery.isError ? (
        <QueryErrorPanel
          error={channelsQuery.error}
          onRetry={() => void channelsQuery.refetch()}
          isRetrying={channelsQuery.isFetching}
        />
      ) : allChannels.length === 0 ? (
        <EmptyPanel
          icon={<Webhook className="size-4" aria-hidden="true" />}
          title={t("channels.emptyTitle")}
          description={t("channels.emptyDesc")}
          action={
            canOperate ? (
              <Button variant="outline" onClick={openCreate}>
                <Plus aria-hidden="true" />
                <span>{t("channels.create")}</span>
              </Button>
            ) : undefined
          }
        />
      ) : filteredChannels.length === 0 ? (
        <EmptyPanel
          icon={<Webhook className="size-4" aria-hidden="true" />}
          title={t("channels.filteredEmpty")}
          description={t("channels.emptyDesc")}
          action={
            hasFilters ? (
              <Button
                variant="outline"
                onClick={() => {
                  setCategory("all");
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
                <TableHead>{t("channels.driver")}</TableHead>
                <TableHead>{t("common.status")}</TableHead>
                <TableHead>{t("dashboard.channelHealth")}</TableHead>
                <TableHead className="text-end">{t("channels.colRateLimit")}</TableHead>
                {canOperate ? (
                  <TableHead className="text-end">{t("common.actions")}</TableHead>
                ) : null}
              </TableRow>
            </TableHeader>
            <TableBody>
              {filteredChannels.map((ch) => (
                <TableRow key={ch.id}>
                  <TableCell className="whitespace-normal">
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-foreground">{ch.name}</span>
                      {ch.is_default ? (
                        <Badge variant="default">
                          <Star aria-hidden="true" />
                          {t("common.default")}
                        </Badge>
                      ) : null}
                    </div>
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-2.5">
                      <ChannelBrandIcon
                        driver={ch.driver}
                        endpoint={
                          typeof ch.config?.endpoint === "string" ? ch.config.endpoint : undefined
                        }
                        size="sm"
                        framed
                      />
                      <div className="min-w-0">
                        <p className="text-sm font-medium text-foreground">
                          {t(`drivers.${ch.driver}`, { defaultValue: ch.driver })}
                        </p>
                        <p className="text-xs text-muted-foreground">
                          {t(`categories.${ch.category}`, { defaultValue: ch.category })}
                        </p>
                      </div>
                    </div>
                  </TableCell>
                  <TableCell>
                    <Badge variant={ch.enabled ? "success" : "secondary"}>
                      {ch.enabled ? t("common.enabled") : t("common.disabled")}
                    </Badge>
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    <HealthBadge
                      consecutiveFailures={ch.consecutive_failures}
                      lastSuccessAt={ch.last_success_at}
                    />
                    {ch.last_success_at ? (
                      <p className="mt-1 text-xs text-muted-foreground">
                        {t("channels.lastSuccess")}:{" "}
                        {formatRelativeTime(ch.last_success_at, locale)}
                      </p>
                    ) : null}
                    {ch.last_error_code ? (
                      <p
                        className="mt-0.5 max-w-xs truncate text-xs text-destructive-foreground"
                        title={ch.last_error_message}
                      >
                        {translateErrorCode(ch.last_error_code, ch.last_error_message)}
                      </p>
                    ) : null}
                  </TableCell>
                  <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                    {ch.rate_limit_per_minute > 0 ? `${ch.rate_limit_per_minute}/min` : "∞"}
                  </TableCell>
                  {canOperate ? (
                    <TableCell>
                      <div className="flex items-center justify-end gap-1">
                        <Button
                          variant="outline"
                          size="xs"
                          loading={testingId === ch.id}
                          onClick={() => void handleTest(ch)}
                          aria-label={`${t("channels.testConnection")} ${ch.name}`}
                        >
                          <PlugZap aria-hidden="true" />
                          <span>{t("channels.test")}</span>
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => openEdit(ch)}
                          aria-label={`${t("common.edit")} ${ch.name}`}
                        >
                          <Pencil aria-hidden="true" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => duplicateMutation.mutate(ch.id)}
                          aria-label={`${t("common.duplicate")} ${ch.name}`}
                        >
                          <Copy aria-hidden="true" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => setDeleteTarget(ch)}
                          aria-label={`${t("common.delete")} ${ch.name}`}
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
        title={editing ? t("channels.edit") : t("channels.create")}
        description={t("channels.drawerDesc")}
        size="lg"
        footer={
          <>
            <Button variant="ghost" onClick={() => setModalOpen(false)}>
              {t("common.cancel")}
            </Button>
            <Button
              type="submit"
              form="channel-form"
              variant="default"
              loading={saveMutation.isPending}
            >
              {editing ? t("common.save") : t("channels.create")}
            </Button>
          </>
        }
      >
        <form id="channel-form" onSubmit={handleSubmit} className="flex flex-col gap-5">
          {formError ? (
            <Alert variant="error">
              <AlertCircle aria-hidden="true" />
              <AlertTitle>{formError}</AlertTitle>
            </Alert>
          ) : null}

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <FormField id="ch-name" label={t("common.name")} error={fieldErrors.name} required>
              <Input
                id="ch-name"
                required
                aria-invalid={Boolean(fieldErrors.name) || undefined}
                placeholder={t("channels.namePlaceholder")}
                value={name}
                onChange={(e) => {
                  setFieldErrors((prev) => ({ ...prev, name: "" }));
                  setName(e.target.value);
                }}
              />
            </FormField>

            <FormField id="ch-driver" label={t("channels.driver")} required>
              <div className="flex items-center gap-2">
                <ChannelBrandIcon
                  driver={driver}
                  endpoint={typeof config.endpoint === "string" ? config.endpoint : undefined}
                  size="sm"
                  framed
                />
                <div className="min-w-0 flex-1">
                  <OptionSelect
                    id="ch-driver"
                    value={driver}
                    disabled={Boolean(editing)}
                    onValueChange={(val) => handleDriverChange(val as ChannelDriver)}
                    options={DRIVER_LIST.map((drv) => ({
                      value: drv,
                      label: `${t(`drivers.${drv}`)} (${t(`categories.${DRIVER_SCHEMAS[drv].category}`)})`,
                    }))}
                  />
                </div>
              </div>
            </FormField>
          </div>

          {editing ? (
            <p className="rounded-lg bg-muted/50 px-3 py-2 text-xs text-muted-foreground">
              {t("channels.secretPreservedHint")}
            </p>
          ) : null}

          {(() => {
            const { primaryFields, optionalFields } = splitDriverFields(activeSchema, config);

            const renderField = (field: DriverFieldSpec) => {
              const fieldId = `ch-cfg-${field.key}`;
              const label = t(`channels.config.${field.key}`, { defaultValue: field.key });

              if (field.type === "boolean") {
                return (
                  <div key={field.key} className="sm:col-span-2">
                    <LabeledSwitch
                      id={fieldId}
                      checked={Boolean(config[field.key])}
                      onChange={(v) => setConfig((prev) => ({ ...prev, [field.key]: v }))}
                      label={label}
                    />
                  </div>
                );
              }

              if (field.type === "select" && field.options) {
                return (
                  <FormField
                    key={field.key}
                    id={fieldId}
                    label={label}
                    error={fieldErrors[field.key]}
                    required={field.required}
                  >
                    <OptionSelect
                      id={fieldId}
                      value={String(config[field.key] ?? field.defaultValue ?? "")}
                      onValueChange={(val) => setConfig((prev) => ({ ...prev, [field.key]: val }))}
                      options={field.options.map((opt) => ({
                        value: opt.value,
                        label: opt.label.startsWith("channels.") ? t(opt.label) : opt.label,
                      }))}
                    />
                  </FormField>
                );
              }

              return (
                <FormField
                  key={field.key}
                  id={fieldId}
                  label={label}
                  error={fieldErrors[field.key]}
                  required={field.required}
                  optionalLabel={!field.required ? t("common.optional") : undefined}
                >
                  <Input
                    id={fieldId}
                    aria-invalid={Boolean(fieldErrors[field.key]) || undefined}
                    type={
                      field.type === "password"
                        ? "password"
                        : field.type === "number"
                          ? "number"
                          : field.type === "url"
                            ? "url"
                            : "text"
                    }
                    required={field.required}
                    placeholder={
                      field.placeholder
                        ? field.placeholder.startsWith("channels.")
                          ? t(field.placeholder)
                          : field.placeholder
                        : field.secret
                          ? t("channels.secretPlaceholder")
                          : label
                    }
                    autoComplete={field.secret ? "new-password" : "off"}
                    value={String(config[field.key] ?? "")}
                    onChange={(e) => {
                      setFieldErrors((prev) => ({ ...prev, [field.key]: "" }));
                      setConfig((prev) => ({
                        ...prev,
                        [field.key]:
                          field.type === "number"
                            ? e.target.value === ""
                              ? ""
                              : Number(e.target.value)
                            : e.target.value,
                      }));
                    }}
                  />
                </FormField>
              );
            };

            return (
              <>
                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                  {primaryFields.map(renderField)}
                </div>

                <AdvancedSection title={t("common.advancedOptions")}>
                  {optionalFields.length > 0 ? (
                    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                      {optionalFields.map(renderField)}
                    </div>
                  ) : null}

                  <FormField
                    id="ch-rate-limit"
                    label={t("channels.rateLimit")}
                    hint={t("channels.rateLimitHint")}
                  >
                    <Input
                      id="ch-rate-limit"
                      type="number"
                      min={0}
                      placeholder="0"
                      value={rateLimit}
                      onChange={(e) => setRateLimit(Number.parseInt(e.target.value, 10) || 0)}
                    />
                  </FormField>

                  <div className="flex flex-col gap-1">
                    <LabeledSwitch
                      id="ch-default"
                      checked={isDefault}
                      onChange={setIsDefault}
                      label={t("channels.isDefault")}
                    />
                    <LabeledSwitch
                      id="ch-enabled"
                      checked={enabled}
                      onChange={setEnabled}
                      label={t("common.enabled")}
                    />
                  </div>
                </AdvancedSection>
              </>
            );
          })()}
        </form>
      </SideDrawer>

      <ModalDialog
        open={Boolean(emailTestTarget)}
        onClose={() => setEmailTestTarget(null)}
        title={t("channels.testRecipientTitle")}
        description={t("channels.testRecipientDesc")}
        footer={
          <>
            <Button variant="ghost" onClick={() => setEmailTestTarget(null)}>
              {t("common.cancel")}
            </Button>
            <Button
              type="submit"
              form="email-channel-test-form"
              loading={Boolean(emailTestTarget && testingId === emailTestTarget.id)}
            >
              <PlugZap aria-hidden="true" />
              <span>{t("channels.testConnection")}</span>
            </Button>
          </>
        }
      >
        <form
          id="email-channel-test-form"
          onSubmit={(e) => {
            e.preventDefault();
            if (emailTestTarget) void runChannelTest(emailTestTarget, testRecipient);
          }}
        >
          <FormField
            id="email-test-recipient"
            label={t("channels.testRecipientLabel")}
            optionalLabel={t("common.optional")}
          >
            <Input
              id="email-test-recipient"
              type="email"
              placeholder={t("channels.testRecipientPlaceholder")}
              value={testRecipient}
              onChange={(e) => setTestRecipient(e.target.value)}
            />
          </FormField>
        </form>
      </ModalDialog>

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        onConfirm={() => {
          if (deleteTarget) deleteMutation.mutate(deleteTarget.id);
        }}
        title={t("channels.deleteTitle", { name: deleteTarget?.name ?? "" })}
        body={t("channels.deleteBody")}
        confirmLabel={t("channels.deleteConfirm")}
        loading={deleteMutation.isPending}
      />
    </div>
  );
}
