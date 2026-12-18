import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, KeyRound, Plus, Trash2 } from "lucide-react";
import { type FormEvent, useState } from "react";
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
import { CopyButton } from "@/components/watchpost/CopyButton";
import { EmptyPanel, TableSkeleton } from "@/components/watchpost/EmptyPanel";
import { FormField, OptionSelect } from "@/components/watchpost/FormControls";
import { ConfirmDialog, ModalDialog } from "@/components/watchpost/ModalDialog";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { useToast } from "@/components/watchpost/ToastBridge";
import { translateErrorCode } from "@/i18n";
import { formatDateTime, formatRelativeTime } from "@/lib/format";

type APIKey = Schemas["APIKey"];

export function ApiKeysSection() {
  const { t, i18n } = useTranslation();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const locale = i18n.language;

  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState("");
  const [scope, setScope] = useState<"ingest" | "operator" | "admin">("ingest");
  const [allowedRuleIds, setAllowedRuleIds] = useState<string[]>([]);
  const [expiresDays, setExpiresDays] = useState("90");
  const [formError, setFormError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [createdToken, setCreatedToken] = useState<string | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<APIKey | null>(null);

  const keysQuery = useQuery({
    queryKey: ["api-keys"],
    queryFn: async () => unwrap(await api.GET("/api/v1/api-keys")),
  });

  const rulesQuery = useQuery({
    queryKey: ["rules"],
    queryFn: async () => unwrap(await api.GET("/api/v1/rules")),
  });

  const createMutation = useMutation({
    mutationFn: async () => {
      const days = Number.parseInt(expiresDays, 10);
      const expiresAt =
        Number.isFinite(days) && days > 0
          ? new Date(Date.now() + days * 86_400_000).toISOString()
          : undefined;
      const backendRole = scope === "admin" ? "admin" : "operator";
      return unwrap(
        await api.POST("/api/v1/api-keys", {
          body: {
            name: name.trim(),
            role: backendRole,
            ingest_only: scope === "ingest",
            allowed_rule_ids:
              scope === "ingest" && allowedRuleIds.length > 0 ? allowedRuleIds : undefined,
            expires_at: expiresAt,
          },
        }),
      );
    },
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: ["api-keys"] });
      setCreateOpen(false);
      setName("");
      setScope("ingest");
      setAllowedRuleIds([]);
      setExpiresDays("90");
      setFormError(null);
      setCreatedToken(res.token);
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

  const revokeMutation = useMutation({
    mutationFn: async (id: string) =>
      unwrap(await api.DELETE("/api/v1/api-keys/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["api-keys"] });
      setRevokeTarget(null);
      pushToast(t("apiKeys.revokedToast"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const keys = keysQuery.data?.items ?? [];
  const rules = rulesQuery.data?.items ?? [];

  const toggleRule = (id: string) => {
    setAllowedRuleIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    setFieldErrors({});
    createMutation.mutate();
  };

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-foreground">{t("apiKeys.title")}</h2>
          <p className="text-sm text-muted-foreground">{t("apiKeys.subtitle")}</p>
        </div>
        <Button onClick={() => setCreateOpen(true)}>
          <Plus aria-hidden="true" />
          <span>{t("apiKeys.create")}</span>
        </Button>
      </div>

      {keysQuery.isLoading ? (
        <TableSkeleton rows={4} cols={5} />
      ) : keysQuery.isError ? (
        <QueryErrorPanel
          error={keysQuery.error}
          onRetry={() => void keysQuery.refetch()}
          isRetrying={keysQuery.isFetching}
        />
      ) : keys.length === 0 ? (
        <EmptyPanel
          icon={<KeyRound className="size-4" aria-hidden="true" />}
          title={t("apiKeys.emptyTitle")}
          description={t("apiKeys.emptyDesc")}
          action={
            <Button variant="outline" onClick={() => setCreateOpen(true)}>
              <Plus aria-hidden="true" />
              <span>{t("apiKeys.create")}</span>
            </Button>
          }
        />
      ) : (
        <div className="overflow-hidden rounded-xl border border-border bg-card">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("apiKeys.colName")}</TableHead>
                <TableHead>{t("apiKeys.colPrefix")}</TableHead>
                <TableHead>{t("apiKeys.colScope")}</TableHead>
                <TableHead className="text-end">{t("apiKeys.colLastUsed")}</TableHead>
                <TableHead className="text-end">{t("apiKeys.colExpires")}</TableHead>
                <TableHead className="text-end">{t("common.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {keys.map((k) => (
                <TableRow key={k.id}>
                  <TableCell className="font-medium text-foreground">{k.name}</TableCell>
                  <TableCell>
                    <code className="font-mono text-xs text-muted-foreground">{k.key_prefix}…</code>
                  </TableCell>
                  <TableCell>
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge variant="outline">
                        {k.ingest_only || (k.allowed_rule_ids?.length ?? 0) > 0
                          ? t("apiKeys.roleIngest")
                          : k.role === "admin"
                            ? t("apiKeys.roleAdmin")
                            : k.role === "operator"
                              ? t("apiKeys.roleOperator")
                              : t(`roles.${k.role}`, { defaultValue: k.role })}
                      </Badge>
                      {k.allowed_rule_ids && k.allowed_rule_ids.length > 0 ? (
                        <Badge variant="secondary" className="wp-tabular">
                          {k.allowed_rule_ids.length} {t("nav.rules")}
                        </Badge>
                      ) : null}
                    </div>
                  </TableCell>
                  <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                    {k.last_used_at
                      ? formatRelativeTime(k.last_used_at, locale)
                      : t("apiKeys.neverUsed")}
                  </TableCell>
                  <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                    {k.expires_at
                      ? formatDateTime(k.expires_at, locale)
                      : t("apiKeys.expiresNever")}
                  </TableCell>
                  <TableCell className="text-end">
                    <Button
                      variant="ghost"
                      size="xs"
                      className="text-destructive-foreground"
                      onClick={() => setRevokeTarget(k)}
                    >
                      <Trash2 aria-hidden="true" />
                      <span>{t("apiKeys.revokeAction")}</span>
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <ModalDialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        title={t("apiKeys.create")}
        description={t("apiKeys.subtitle")}
        footer={
          <>
            <Button variant="ghost" onClick={() => setCreateOpen(false)}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" form="api-key-create-form" loading={createMutation.isPending}>
              {t("apiKeys.create")}
            </Button>
          </>
        }
      >
        <form id="api-key-create-form" onSubmit={handleSubmit} className="flex flex-col gap-4">
          {formError ? (
            <Alert variant="error">
              <AlertCircle aria-hidden="true" />
              <AlertTitle>{formError}</AlertTitle>
            </Alert>
          ) : null}

          <FormField
            id="apikey-name"
            label={t("apiKeys.nameLabel")}
            error={fieldErrors.name}
            required
          >
            <Input
              id="apikey-name"
              required
              aria-invalid={Boolean(fieldErrors.name) || undefined}
              placeholder={t("apiKeys.namePlaceholder")}
              value={name}
              onChange={(e) => {
                setFieldErrors((prev) => ({ ...prev, name: "" }));
                setName(e.target.value);
              }}
            />
          </FormField>

          <FormField id="apikey-role" label={t("apiKeys.roleLabel")}>
            <OptionSelect
              id="apikey-role"
              value={scope}
              onValueChange={(v) => setScope(v as "ingest" | "operator" | "admin")}
              options={[
                { value: "ingest", label: t("apiKeys.roleIngest") },
                { value: "operator", label: t("apiKeys.roleOperator") },
                { value: "admin", label: t("apiKeys.roleAdmin") },
              ]}
            />
          </FormField>

          {scope === "ingest" && rules.length > 0 ? (
            <fieldset className="flex flex-col gap-2">
              <legend className="text-sm font-medium text-foreground">
                {t("apiKeys.ruleIdsLabel")}
              </legend>
              <p className="text-xs text-muted-foreground">{t("apiKeys.ruleIdsHint")}</p>
              <div className="flex max-h-40 flex-col gap-1.5 overflow-auto rounded-lg border border-border bg-muted/20 p-2.5">
                {rules.map((r) => {
                  const id = r.id ?? "";
                  return (
                    <label
                      key={id}
                      className="inline-flex cursor-pointer items-center gap-2 text-xs text-foreground"
                    >
                      <Checkbox
                        checked={allowedRuleIds.includes(id)}
                        onCheckedChange={() => toggleRule(id)}
                      />
                      <span>{r.name}</span>
                    </label>
                  );
                })}
              </div>
            </fieldset>
          ) : null}

          <FormField id="apikey-expires" label={t("apiKeys.expiresLabel")}>
            <OptionSelect
              id="apikey-expires"
              value={expiresDays}
              onValueChange={setExpiresDays}
              options={[
                { value: "30", label: t("apiKeys.expires30d") },
                { value: "90", label: t("apiKeys.expires90d") },
                { value: "365", label: t("apiKeys.expires365d") },
                { value: "0", label: t("apiKeys.expiresNever") },
              ]}
            />
          </FormField>
        </form>
      </ModalDialog>

      <ModalDialog
        open={Boolean(createdToken)}
        onClose={() => setCreatedToken(null)}
        title={t("apiKeys.createdTitle")}
        description={t("apiKeys.createdDesc")}
        footer={<Button onClick={() => setCreatedToken(null)}>{t("common.close")}</Button>}
      >
        {createdToken ? (
          <div className="flex items-center justify-between gap-2 rounded-lg border border-border bg-muted/40 p-3">
            <code className="min-w-0 break-all font-mono text-xs text-foreground">
              {createdToken}
            </code>
            <CopyButton
              value={createdToken}
              label={t("apiKeys.copyKey")}
              size="xs"
              variant="outline"
            />
          </div>
        ) : null}
      </ModalDialog>

      <ConfirmDialog
        open={Boolean(revokeTarget)}
        onClose={() => setRevokeTarget(null)}
        onConfirm={() => {
          if (revokeTarget) revokeMutation.mutate(revokeTarget.id);
        }}
        title={t("apiKeys.revokeTitle", { name: revokeTarget?.name ?? "" })}
        body={t("apiKeys.revokeBody")}
        confirmLabel={t("apiKeys.revokeConfirm")}
        loading={revokeMutation.isPending}
      />
    </div>
  );
}
