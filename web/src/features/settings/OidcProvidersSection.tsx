import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, KeyRound, Pencil, Plus, Trash2 } from "lucide-react";
import { type FormEvent, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type Schemas, toApiError, unwrap } from "@/api/client";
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
import { CopyButton } from "@/components/watchpost/CopyButton";
import { EmptyPanel, TableSkeleton } from "@/components/watchpost/EmptyPanel";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import {
  AdvancedSection,
  FormField,
  LabeledSwitch,
  OptionSelect,
} from "@/components/watchpost/FormControls";
import { ConfirmDialog } from "@/components/watchpost/ModalDialog";
import { SideDrawer } from "@/components/watchpost/SideDrawer";
import { RoleBadge } from "@/components/watchpost/StatusBadges";
import { useToast } from "@/components/watchpost/ToastBridge";
import { translateErrorCode } from "@/i18n";

type OIDCProvider = Schemas["OIDCProvider"];

interface OidcForm {
  slug: string;
  name: string;
  issuer_url: string;
  client_id: string;
  client_secret: string;
  scopes: string;
  default_role: "viewer" | "operator" | "admin";
  auto_create_users: boolean;
  allowed_domains: string;
  enabled: boolean;
}

const EMPTY_FORM: OidcForm = {
  slug: "",
  name: "",
  issuer_url: "",
  client_id: "",
  client_secret: "",
  scopes: "openid profile email",
  default_role: "viewer",
  auto_create_users: true,
  allowed_domains: "",
  enabled: true,
};

export function OidcProvidersSection() {
  const { t } = useTranslation();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();

  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<OIDCProvider | null>(null);
  const [form, setForm] = useState<OidcForm>(EMPTY_FORM);
  const [formError, setFormError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [deleteTarget, setDeleteTarget] = useState<OIDCProvider | null>(null);

  const providersQuery = useQuery({
    queryKey: ["settings", "oidc-providers"],
    queryFn: async () => unwrap(await api.GET("/api/v1/settings/oidc-providers")),
  });

  const saveMutation = useMutation({
    mutationFn: async () => {
      const domains = form.allowed_domains
        .split(",")
        .map((d) => d.trim())
        .filter(Boolean);
      const body: OIDCProvider = {
        slug: form.slug.trim().toLowerCase(),
        name: form.name.trim(),
        issuer_url: form.issuer_url.trim(),
        client_id: form.client_id.trim(),
        client_secret: form.client_secret.trim() || undefined,
        scopes: form.scopes.trim() || "openid profile email",
        default_role: form.default_role,
        auto_create_users: form.auto_create_users,
        allowed_domains: domains.length > 0 ? domains : undefined,
        enabled: form.enabled,
      };
      if (editing?.id) {
        return unwrap(
          await api.PUT("/api/v1/settings/oidc-providers/{id}", {
            params: { path: { id: editing.id } },
            body,
          }),
        );
      }
      return unwrap(await api.POST("/api/v1/settings/oidc-providers", { body }));
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["settings", "oidc-providers"] });
      void queryClient.invalidateQueries({ queryKey: ["auth", "oidc-providers-public"] });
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

  const deleteMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(
        await api.DELETE("/api/v1/settings/oidc-providers/{id}", { params: { path: { id } } }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["settings", "oidc-providers"] });
      setDeleteTarget(null);
      pushToast(t("common.deleted"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const openCreate = () => {
    setEditing(null);
    setForm(EMPTY_FORM);
    setFormError(null);
    setModalOpen(true);
  };

  const openEdit = (p: OIDCProvider) => {
    setEditing(p);
    setForm({
      slug: p.slug,
      name: p.name,
      issuer_url: p.issuer_url,
      client_id: p.client_id,
      client_secret: p.client_secret ?? "",
      scopes: p.scopes || "openid profile email",
      default_role: (p.default_role as "viewer" | "operator" | "admin") || "viewer",
      auto_create_users: Boolean(p.auto_create_users),
      allowed_domains: (p.allowed_domains ?? []).join(", "),
      enabled: Boolean(p.enabled),
    });
    setFormError(null);
    setModalOpen(true);
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    setFieldErrors({});
    saveMutation.mutate();
  };

  const items = providersQuery.data?.items ?? [];
  const callbackPreview = `${window.location.origin}/auth/oidc/callback/${form.slug.trim().toLowerCase() || "<slug>"}`;
  const roleOptions = [
    { value: "viewer", label: t("roles.viewer") },
    { value: "operator", label: t("roles.operator") },
    { value: "admin", label: t("roles.admin") },
  ];

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted-foreground">{t("settings.oidc.emptyDesc")}</p>
        <Button onClick={openCreate}>
          <Plus aria-hidden="true" />
          <span>{t("settings.oidc.add")}</span>
        </Button>
      </div>

      {providersQuery.isLoading ? (
        <TableSkeleton rows={3} cols={5} />
      ) : providersQuery.isError ? (
        <QueryErrorPanel
          error={providersQuery.error}
          onRetry={() => void providersQuery.refetch()}
          isRetrying={providersQuery.isFetching}
        />
      ) : items.length === 0 ? (
        <EmptyPanel
          icon={<KeyRound className="size-5" strokeWidth={1.75} />}
          title={t("settings.oidc.emptyTitle")}
          description={t("settings.oidc.emptyDesc")}
          action={
            <Button size="sm" onClick={openCreate}>
              <Plus aria-hidden="true" />
              <span>{t("settings.oidc.add")}</span>
            </Button>
          }
        />
      ) : (
        <div className="overflow-hidden rounded-xl border border-border bg-card">
          <Table aria-label={t("settings.tabs.oidc")}>
            <TableHeader>
              <TableRow>
                <TableHead>{t("common.name")}</TableHead>
                <TableHead>{t("settings.oidc.issuerUrl")}</TableHead>
                <TableHead>{t("settings.oidc.defaultRole")}</TableHead>
                <TableHead>{t("common.status")}</TableHead>
                <TableHead className="text-end">{t("common.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((p) => (
                <TableRow key={p.id}>
                  <TableCell className="whitespace-normal">
                    <p className="font-medium text-foreground">{p.name}</p>
                    <p className="mt-0.5 font-mono text-xs text-muted-foreground">{p.slug}</p>
                  </TableCell>
                  <TableCell>
                    <code
                      className="block max-w-xs truncate font-mono text-xs text-muted-foreground"
                      title={p.issuer_url}
                    >
                      {p.issuer_url}
                    </code>
                  </TableCell>
                  <TableCell>
                    <RoleBadge role={p.default_role || "viewer"} />
                  </TableCell>
                  <TableCell>
                    <Badge variant={p.enabled ? "success" : "secondary"}>
                      {p.enabled ? t("common.enabled") : t("common.disabled")}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center justify-end gap-1">
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => openEdit(p)}
                        aria-label={`${t("common.edit")} ${p.name}`}
                      >
                        <Pencil aria-hidden="true" />
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => setDeleteTarget(p)}
                        aria-label={`${t("common.delete")} ${p.name}`}
                        className="text-destructive-foreground hover:text-destructive-foreground"
                      >
                        <Trash2 aria-hidden="true" />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <SideDrawer
        open={modalOpen}
        onClose={() => setModalOpen(false)}
        title={editing ? t("settings.oidc.edit") : t("settings.oidc.add")}
        description={t("settings.oidc.drawerDesc")}
        size="lg"
        footer={
          <>
            <Button variant="ghost" onClick={() => setModalOpen(false)}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" form="oidc-form" loading={saveMutation.isPending}>
              {editing ? t("common.save") : t("settings.oidc.add")}
            </Button>
          </>
        }
      >
        <form id="oidc-form" onSubmit={handleSubmit} className="flex flex-col gap-5">
          {formError ? (
            <Alert variant="error">
              <AlertCircle aria-hidden="true" />
              <AlertTitle>{formError}</AlertTitle>
            </Alert>
          ) : null}

          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-muted/45 px-3.5 py-2.5 text-xs">
            <div className="min-w-0">
              <p className="font-medium text-muted-foreground">{t("settings.oidc.callbackUrl")}</p>
              <code className="mt-0.5 block truncate font-mono text-foreground">
                {callbackPreview}
              </code>
            </div>
            <CopyButton value={callbackPreview} />
          </div>

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <FormField id="oidc-name" label={t("common.name")} error={fieldErrors.name} required>
              <Input
                id="oidc-name"
                required
                aria-invalid={Boolean(fieldErrors.name) || undefined}
                placeholder="Company SSO"
                value={form.name}
                onChange={(e) => {
                  setFieldErrors((prev) => ({ ...prev, name: "" }));
                  setForm((p) => ({ ...p, name: e.target.value }));
                }}
              />
            </FormField>
            <FormField
              id="oidc-slug"
              label={t("settings.oidc.slug")}
              hint={t("settings.oidc.slugHint")}
              error={fieldErrors.slug}
              required
            >
              <Input
                id="oidc-slug"
                required
                aria-invalid={Boolean(fieldErrors.slug) || undefined}
                className="font-mono"
                placeholder="authentik"
                value={form.slug}
                onChange={(e) => {
                  setFieldErrors((prev) => ({ ...prev, slug: "" }));
                  setForm((p) => ({ ...p, slug: e.target.value }));
                }}
              />
            </FormField>
            <FormField
              id="oidc-issuer"
              label={t("settings.oidc.issuerUrl")}
              error={fieldErrors.issuer_url}
              required
              className="sm:col-span-2"
            >
              <Input
                id="oidc-issuer"
                type="url"
                required
                aria-invalid={Boolean(fieldErrors.issuer_url) || undefined}
                placeholder="https://sso.example.org/application/o/watchpost/"
                value={form.issuer_url}
                onChange={(e) => {
                  setFieldErrors((prev) => ({ ...prev, issuer_url: "" }));
                  setForm((p) => ({ ...p, issuer_url: e.target.value }));
                }}
              />
            </FormField>
            <FormField id="oidc-client-id" label={t("settings.oidc.clientId")} required>
              <Input
                id="oidc-client-id"
                required
                placeholder="watchpost-web"
                value={form.client_id}
                onChange={(e) => setForm((p) => ({ ...p, client_id: e.target.value }))}
              />
            </FormField>
            <FormField
              id="oidc-client-secret"
              label={t("settings.oidc.clientSecret")}
              hint={editing ? t("channels.secretPreservedHint") : undefined}
              optionalLabel={t("common.optional")}
            >
              <Input
                id="oidc-client-secret"
                type="password"
                autoComplete="new-password"
                placeholder={t("channels.secretPlaceholder")}
                value={form.client_secret}
                onChange={(e) => setForm((p) => ({ ...p, client_secret: e.target.value }))}
              />
            </FormField>
          </div>

          <AdvancedSection title={t("common.advancedOptions")}>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <FormField id="oidc-scopes" label={t("settings.oidc.scopes")}>
                <Input
                  id="oidc-scopes"
                  className="font-mono"
                  placeholder="openid profile email"
                  value={form.scopes}
                  onChange={(e) => setForm((p) => ({ ...p, scopes: e.target.value }))}
                />
              </FormField>
              <FormField id="oidc-role" label={t("settings.oidc.defaultRole")}>
                <OptionSelect
                  id="oidc-role"
                  value={form.default_role}
                  onValueChange={(v) =>
                    setForm((p) => ({
                      ...p,
                      default_role: v as "viewer" | "operator" | "admin",
                    }))
                  }
                  options={roleOptions}
                />
              </FormField>
              <FormField
                id="oidc-domains"
                label={t("settings.oidc.allowedDomains")}
                optionalLabel={t("common.optional")}
                className="sm:col-span-2"
              >
                <Input
                  id="oidc-domains"
                  placeholder="example.org, subsidiary.example"
                  value={form.allowed_domains}
                  onChange={(e) => setForm((p) => ({ ...p, allowed_domains: e.target.value }))}
                />
              </FormField>
            </div>

            <div className="flex flex-col gap-1">
              <LabeledSwitch
                id="oidc-auto-create"
                checked={form.auto_create_users}
                onChange={(v) => setForm((p) => ({ ...p, auto_create_users: v }))}
                label={t("settings.oidc.autoCreate")}
              />
              <LabeledSwitch
                id="oidc-enabled"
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
          if (deleteTarget?.id) deleteMutation.mutate(deleteTarget.id);
        }}
        title={t("settings.oidc.deleteTitle", { name: deleteTarget?.name ?? "" })}
        body={t("settings.oidc.deleteBody")}
        confirmLabel={t("settings.oidc.deleteConfirm")}
        loading={deleteMutation.isPending}
      />
    </div>
  );
}
