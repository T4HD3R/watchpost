import { AgentAccess } from "./AgentAccess";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type Schemas, toApiError, unwrap } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { ChannelBrandIcon } from "@/components/watchpost/ChannelBrandIcon";
import { FormField, LabeledSwitch } from "@/components/watchpost/FormControls";
import { PageHeader } from "@/components/watchpost/PageHeader";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import { useToast } from "@/components/watchpost/ToastBridge";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";
import { ApiKeysSection } from "./ApiKeysSection";
import { ArtifactStorageCard } from "./ArtifactStorageCard";
import { AuditLogsSection } from "./AuditLogsSection";
import { BackupSection } from "./BackupSection";
import { OidcProvidersSection } from "./OidcProvidersSection";

type SettingsTab =
  | "agent"
  | "general"
  | "branding"
  | "notifications"
  | "oidc"
  | "api_keys"
  | "audit_logs"
  | "backup";
type NotificationSettings = Schemas["NotificationSettings"];

interface BrandingDraft {
  product_name: string;
  from_name: string;
  accent_color: string;
  logo_url: string;
  footer_text: string;
}

export function SettingsPage() {
  const { t } = useTranslation();
  const { meta, authRequired, isAdmin, canOperate, refreshAuth } = useAuth();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();

  const [tab, setTab] = useState<SettingsTab>("general");
  const [dryRunOverride, setDryRunOverride] = useState<boolean | null>(null);
  const [dryRunEnvLocked, setDryRunEnvLocked] = useState(false);
  const [requireLoginOverride, setRequireLoginOverride] = useState<boolean | null>(null);
  const [brandingDraft, setBrandingDraft] = useState<BrandingDraft | null>(null);
  const [notifDraft, setNotifDraft] = useState<NotificationSettings | null>(null);
  const [notifEmailsDraft, setNotifEmailsDraft] = useState<string | null>(null);

  const brandingQuery = useQuery({
    queryKey: ["settings", "branding"],
    queryFn: async () => unwrap(await api.GET("/api/v1/settings/branding")),
  });

  const notifQuery = useQuery({
    queryKey: ["settings", "notifications"],
    enabled: isAdmin,
    queryFn: async () => unwrap(await api.GET("/api/v1/settings/notifications")),
  });

  const channelsQuery = useQuery({
    queryKey: ["channels"],
    enabled: isAdmin,
    queryFn: async () => unwrap(await api.GET("/api/v1/channels")),
  });

  const rawBrand = brandingQuery.data as Record<string, unknown> | undefined;
  const brand: BrandingDraft = brandingDraft ?? {
    product_name: String(rawBrand?.product_name ?? "Watchpost"),
    from_name: String(rawBrand?.from_name ?? "Watchpost"),
    accent_color: String(rawBrand?.accent_color ?? "#186066"),
    logo_url: String(rawBrand?.logo_url ?? ""),
    footer_text: String(rawBrand?.footer_text ?? ""),
  };

  const serverNotif = notifQuery.data;
  const notif: NotificationSettings = notifDraft ?? {
    enabled: Boolean(serverNotif?.enabled),
    channel_ids: serverNotif?.channel_ids ?? [],
    email_recipients: serverNotif?.email_recipients ?? [],
    on_delivery_succeeded: Boolean(serverNotif?.on_delivery_succeeded),
    on_delivery_failed: serverNotif?.on_delivery_failed ?? true,
    on_rule_auto_paused: serverNotif?.on_rule_auto_paused ?? true,
    dedupe_window_seconds: serverNotif?.dedupe_window_seconds ?? 300,
  };
  const notifEmails = notifEmailsDraft ?? (serverNotif?.email_recipients ?? []).join(", ");

  const dryRun = dryRunOverride ?? Boolean(meta?.dry_run);
  const requireLogin = requireLoginOverride ?? authRequired;

  const dryRunMutation = useMutation({
    mutationFn: async (next: boolean) =>
      unwrap(await api.PUT("/api/v1/settings/delivery", { body: { dry_run: next } })),
    onSuccess: (res) => {
      setDryRunOverride(res.dry_run);
      setDryRunEnvLocked(res.env_locked);
      void refreshAuth();
      pushToast(t("common.saved"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const authReqMutation = useMutation({
    mutationFn: async (next: boolean) =>
      unwrap(await api.PUT("/api/v1/settings/auth", { body: { require_login: next } })),
    onSuccess: (res) => {
      setRequireLoginOverride(res.require_login);
      void refreshAuth();
      pushToast(t("common.saved"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const saveBrandingMutation = useMutation({
    mutationFn: async () =>
      unwrap(
        await api.PUT("/api/v1/settings/branding", {
          body: {
            product_name: brand.product_name.trim(),
            from_name: brand.from_name.trim(),
            accent_color: brand.accent_color.trim(),
            logo_url: brand.logo_url.trim(),
            footer_text: brand.footer_text.trim(),
          },
        }),
      ),
    onSuccess: () => {
      setBrandingDraft(null);
      void queryClient.invalidateQueries({ queryKey: ["settings", "branding"] });
      pushToast(t("common.saved"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const saveNotifMutation = useMutation({
    mutationFn: async () => {
      const emails = notifEmails
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
      return unwrap(
        await api.PUT("/api/v1/settings/notifications", {
          body: {
            ...notif,
            email_recipients: emails,
          },
        }),
      );
    },
    onSuccess: () => {
      setNotifDraft(null);
      setNotifEmailsDraft(null);
      void queryClient.invalidateQueries({ queryKey: ["settings", "notifications"] });
      pushToast(t("common.saved"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const tabs = useMemo(() => {
    const base: { value: SettingsTab; label: string }[] = [
      { value: "general", label: t("settings.tabs.general") },
      { value: "branding", label: t("settings.tabs.branding") },
      { value: "agent", label: t("ops.agent") },
    ];
    if (isAdmin) {
      base.push(
        { value: "notifications", label: t("settings.tabs.notifications") },
        { value: "oidc", label: t("settings.tabs.oidc") },
        { value: "api_keys", label: t("apiKeys.tabLabel") },
        { value: "audit_logs", label: t("auditLogs.tabLabel") },
        { value: "backup", label: t("settings.tabs.backup") },
      );
    }
    return base;
  }, [isAdmin, t]);

  const channels = channelsQuery.data?.items ?? [];
  const alertChannels = channels.filter((ch) => ch.category !== "storage");

  const updateBrand = (patch: Partial<BrandingDraft>) => {
    setBrandingDraft({ ...brand, ...patch });
  };

  const updateNotif = (patch: Partial<NotificationSettings>) => {
    setNotifDraft({ ...notif, ...patch });
  };

  const toggleNotifChannel = (chId: string) => {
    const list = notif.channel_ids ?? [];
    updateNotif({
      channel_ids: list.includes(chId) ? list.filter((x) => x !== chId) : [...list, chId],
    });
  };

  const handleBrandingSubmit = (e: FormEvent) => {
    e.preventDefault();
    saveBrandingMutation.mutate();
  };

  const handleNotifSubmit = (e: FormEvent) => {
    e.preventDefault();
    saveNotifMutation.mutate();
  };

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={t("settings.title")} subtitle={t("settings.subtitle")} />

      <SegmentedTabs options={tabs} value={tab} onChange={setTab} ariaLabel={t("settings.title")} />

      {tab === "agent" && <AgentAccess />}
      {tab === "general" ? (
        <div className="flex max-w-2xl flex-col gap-5">
          {isAdmin ? (
            <section className="wp-grid-frame flex flex-col gap-4 p-5">
              <h2 className="text-base font-semibold text-foreground">
                {t("settings.safetySection")}
              </h2>
              <LabeledSwitch
                id="safety-dry-run"
                checked={dryRun}
                disabled={dryRunMutation.isPending || dryRunEnvLocked}
                onChange={(v) => dryRunMutation.mutate(v)}
                label={t("settings.dryRunToggle")}
                description={
                  dryRunEnvLocked ? t("settings.dryRunEnvLocked") : t("settings.dryRunDesc")
                }
              />
              <LabeledSwitch
                id="safety-require-login"
                checked={requireLogin}
                disabled={authReqMutation.isPending}
                onChange={(v) => authReqMutation.mutate(v)}
                label={t("settings.requireLoginToggle")}
                description={t("settings.requireLoginDesc")}
              />
            </section>
          ) : null}

          {isAdmin ? <ArtifactStorageCard /> : null}

          <section className="wp-grid-frame flex flex-col gap-4 p-5">
            <h2 className="text-base font-semibold text-foreground">
              {t("settings.runtimeSection")}
            </h2>
            <dl className="flex flex-col gap-4 text-sm">
              <div className="flex items-center justify-between gap-4">
                <dt className="text-muted-foreground">{t("settings.version")}</dt>
                <dd className="font-mono text-xs text-foreground">{meta?.version ?? "-"}</dd>
              </div>
              <div className="flex items-center justify-between gap-4">
                <dt className="text-muted-foreground">{t("settings.environment")}</dt>
                <dd>
                  <Badge variant="outline">
                    {meta?.environment
                      ? t(`settings.environments.${meta.environment}`, {
                          defaultValue: meta.environment,
                        })
                      : "—"}
                  </Badge>
                </dd>
              </div>
              <div>
                <dt className="text-xs font-medium text-muted-foreground">
                  {t("settings.watchRoots")}
                </dt>
                <dd className="mt-1.5 flex flex-wrap gap-1.5">
                  {(meta?.watch_roots ?? []).map((root) => (
                    <code
                      key={root}
                      className="rounded-md border border-border bg-muted/50 px-2 py-0.5 font-mono text-xs text-foreground"
                    >
                      {root}
                    </code>
                  ))}
                </dd>
              </div>
              <div>
                <dt className="text-xs font-medium text-muted-foreground">
                  {t("settings.registeredDrivers")}
                </dt>
                <dd className="mt-1.5 flex flex-wrap gap-1.5">
                  {(meta?.drivers ?? []).map((drv) => (
                    <Badge key={drv} variant="secondary" className="gap-1.5">
                      <ChannelBrandIcon driver={drv} size="xs" />
                      <span>{t(`drivers.${drv}`, { defaultValue: drv })}</span>
                    </Badge>
                  ))}
                </dd>
              </div>
            </dl>
          </section>
        </div>
      ) : null}

      {tab === "branding" ? (
        brandingQuery.isError ? (
          <QueryErrorPanel
            error={brandingQuery.error}
            onRetry={() => void brandingQuery.refetch()}
            isRetrying={brandingQuery.isFetching}
          />
        ) : (
          <form onSubmit={handleBrandingSubmit} className="wp-grid-frame max-w-2xl p-5">
            <h2 className="mb-4 text-base font-semibold text-foreground">
              {t("settings.tabs.branding")}
            </h2>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <FormField id="brand-name" label={t("settings.branding.productName")}>
                <Input
                  id="brand-name"
                  disabled={!canOperate}
                  placeholder="Watchpost"
                  value={brand.product_name}
                  onChange={(e) => updateBrand({ product_name: e.target.value })}
                />
              </FormField>
              <FormField id="brand-from" label={t("settings.branding.fromName")}>
                <Input
                  id="brand-from"
                  disabled={!canOperate}
                  placeholder="Watchpost Delivery"
                  value={brand.from_name}
                  onChange={(e) => updateBrand({ from_name: e.target.value })}
                />
              </FormField>
              <FormField id="brand-accent" label={t("settings.branding.accentColor")}>
                <div className="flex items-center gap-2">
                  <input
                    type="color"
                    aria-label={t("settings.branding.accentColor")}
                    disabled={!canOperate}
                    value={
                      /^#[0-9a-fA-F]{6}$/.test(brand.accent_color) ? brand.accent_color : "#186066"
                    }
                    onChange={(e) => updateBrand({ accent_color: e.target.value })}
                    className="h-9 w-11 shrink-0 cursor-pointer rounded-lg border border-input bg-card p-0.5 sm:h-8"
                  />
                  <Input
                    id="brand-accent"
                    disabled={!canOperate}
                    className="font-mono"
                    placeholder="#186066"
                    value={brand.accent_color}
                    onChange={(e) => updateBrand({ accent_color: e.target.value })}
                  />
                </div>
              </FormField>
              <FormField
                id="brand-logo"
                label={t("settings.branding.logoUrl")}
                optionalLabel={t("common.optional")}
              >
                <Input
                  id="brand-logo"
                  type="url"
                  disabled={!canOperate}
                  placeholder="https://cdn.example.org/logo.png"
                  value={brand.logo_url}
                  onChange={(e) => updateBrand({ logo_url: e.target.value })}
                />
              </FormField>
              <FormField
                id="brand-footer"
                label={t("settings.branding.footerText")}
                className="sm:col-span-2"
              >
                <Input
                  id="brand-footer"
                  disabled={!canOperate}
                  placeholder="Sent automatically by Watchpost"
                  value={brand.footer_text}
                  onChange={(e) => updateBrand({ footer_text: e.target.value })}
                />
              </FormField>
            </div>
            {canOperate ? (
              <div className="mt-5 flex justify-end">
                <Button type="submit" loading={saveBrandingMutation.isPending}>
                  {t("common.save")}
                </Button>
              </div>
            ) : null}
          </form>
        )
      ) : null}

      {tab === "notifications" && isAdmin ? (
        notifQuery.isError ? (
          <QueryErrorPanel
            error={notifQuery.error}
            onRetry={() => void notifQuery.refetch()}
            isRetrying={notifQuery.isFetching}
          />
        ) : (
          <form onSubmit={handleNotifSubmit} className="wp-grid-frame max-w-2xl p-5">
            <div className="flex flex-col gap-5">
              <LabeledSwitch
                id="notif-enabled"
                checked={Boolean(notif.enabled)}
                onChange={(v) => updateNotif({ enabled: v })}
                label={t("settings.notifications.enabled")}
                description={t("settings.notifications.desc")}
              />

              <fieldset>
                <legend className="text-sm font-medium text-foreground">
                  {t("settings.notifications.channels")}
                </legend>
                <div className="mt-2.5 flex flex-wrap gap-2">
                  {alertChannels.length === 0 ? (
                    <p className="text-xs text-muted-foreground">{t("channels.emptyTitle")}</p>
                  ) : (
                    alertChannels.map((ch) => {
                      const checked = (notif.channel_ids ?? []).includes(ch.id);
                      return (
                        <label
                          key={ch.id}
                          className="inline-flex cursor-pointer items-center gap-2 rounded-lg border border-border bg-muted/30 px-3 py-1.5 text-xs font-medium text-foreground transition-colors hover:bg-accent/60"
                        >
                          <Checkbox
                            checked={checked}
                            onCheckedChange={() => toggleNotifChannel(ch.id)}
                          />
                          <span>{ch.name}</span>
                        </label>
                      );
                    })
                  )}
                </div>
              </fieldset>

              <FormField
                id="notif-emails"
                label={t("settings.notifications.emailRecipients")}
                hint={t("rules.recipientsHint")}
                optionalLabel={t("common.optional")}
              >
                <Input
                  id="notif-emails"
                  placeholder="oncall@example.org"
                  value={notifEmails}
                  onChange={(e) => setNotifEmailsDraft(e.target.value)}
                />
              </FormField>

              <div className="flex flex-col gap-1">
                <LabeledSwitch
                  id="notif-failed"
                  checked={Boolean(notif.on_delivery_failed)}
                  onChange={(v) => updateNotif({ on_delivery_failed: v })}
                  label={t("settings.notifications.onFailed")}
                />
                <LabeledSwitch
                  id="notif-autopause"
                  checked={Boolean(notif.on_rule_auto_paused)}
                  onChange={(v) => updateNotif({ on_rule_auto_paused: v })}
                  label={t("settings.notifications.onAutoPaused")}
                />
                <LabeledSwitch
                  id="notif-succeeded"
                  checked={Boolean(notif.on_delivery_succeeded)}
                  onChange={(v) => updateNotif({ on_delivery_succeeded: v })}
                  label={t("settings.notifications.onSucceeded")}
                />
              </div>

              <FormField id="notif-dedupe" label={t("settings.notifications.dedupeWindow")}>
                <Input
                  id="notif-dedupe"
                  type="number"
                  min={0}
                  max={86400}
                  placeholder="300"
                  value={notif.dedupe_window_seconds ?? 300}
                  onChange={(e) =>
                    updateNotif({
                      dedupe_window_seconds: Number.parseInt(e.target.value, 10) || 0,
                    })
                  }
                />
              </FormField>

              <div className="flex justify-end pt-2">
                <Button type="submit" loading={saveNotifMutation.isPending}>
                  {t("common.save")}
                </Button>
              </div>
            </div>
          </form>
        )
      ) : null}

      {tab === "oidc" && isAdmin ? <OidcProvidersSection /> : null}

      {tab === "api_keys" && isAdmin ? <ApiKeysSection /> : null}

      {tab === "audit_logs" && isAdmin ? <AuditLogsSection /> : null}

      {tab === "backup" && isAdmin ? <BackupSection /> : null}
    </div>
  );
}
