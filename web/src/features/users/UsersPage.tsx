import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, Pencil, Plus, Shield, Trash2, Users } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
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
import { EmptyPanel, TableSkeleton } from "@/components/watchpost/EmptyPanel";
import { FormField, LabeledSwitch, OptionSelect } from "@/components/watchpost/FormControls";
import { ConfirmDialog, ModalDialog } from "@/components/watchpost/ModalDialog";
import { PageHeader } from "@/components/watchpost/PageHeader";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { SearchField } from "@/components/watchpost/SearchField";
import { RoleBadge } from "@/components/watchpost/StatusBadges";
import { useToast } from "@/components/watchpost/ToastBridge";
import { UserAvatar } from "@/components/watchpost/UserAvatar";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";
import { formatDateTime } from "@/lib/format";

type User = Schemas["User"];

export function UsersPage() {
  const { t, i18n } = useTranslation();
  const { isAdmin, principal } = useAuth();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const locale = i18n.language;

  const [searchQuery, setSearchQuery] = useState("");
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<User | null>(null);
  const [username, setUsername] = useState("");
  const [email, setEmail] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [role, setRole] = useState<"viewer" | "operator" | "admin">("operator");
  const [enabled, setEnabled] = useState(true);
  const [password, setPassword] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [deleteTarget, setDeleteTarget] = useState<User | null>(null);

  const usersQuery = useQuery({
    queryKey: ["users"],
    enabled: isAdmin,
    queryFn: async () => unwrap(await api.GET("/api/v1/users")),
  });

  const saveMutation = useMutation({
    mutationFn: async () => {
      if (editing) {
        return unwrap(
          await api.PUT("/api/v1/users/{id}", {
            params: { path: { id: editing.id } },
            body: {
              email: email.trim() || undefined,
              display_name: displayName.trim() || undefined,
              role,
              enabled,
              password: password || undefined,
            },
          }),
        );
      }
      return unwrap(
        await api.POST("/api/v1/users", {
          body: {
            username: username.trim(),
            email: email.trim() || undefined,
            display_name: displayName.trim() || undefined,
            role,
            password,
          },
        }),
      );
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["users"] });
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
      unwrap(await api.DELETE("/api/v1/users/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["users"] });
      setDeleteTarget(null);
      pushToast(t("common.deleted"), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    },
  });

  const allUsers = useMemo(() => usersQuery.data?.items ?? [], [usersQuery.data?.items]);
  const filteredUsers = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return allUsers;
    return allUsers.filter(
      (u) =>
        u.username.toLowerCase().includes(q) ||
        (u.email ?? "").toLowerCase().includes(q) ||
        (u.display_name ?? "").toLowerCase().includes(q) ||
        u.role.toLowerCase().includes(q),
    );
  }, [allUsers, searchQuery]);

  if (!isAdmin) {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("users.title")} subtitle={t("users.subtitle")} />
        <EmptyPanel
          icon={<Shield className="size-5" strokeWidth={1.75} />}
          title={t("errors.ERR_FORBIDDEN")}
          description={t("common.readOnlyNotice")}
        />
      </div>
    );
  }

  const openCreate = () => {
    setEditing(null);
    setUsername("");
    setEmail("");
    setDisplayName("");
    setRole("operator");
    setEnabled(true);
    setPassword("");
    setFormError(null);
    setFieldErrors({});
    setModalOpen(true);
  };

  const openEdit = (u: User) => {
    setEditing(u);
    setUsername(u.username);
    setEmail(u.email ?? "");
    setDisplayName(u.display_name ?? "");
    setRole((u.role as "viewer" | "operator" | "admin") || "viewer");
    setEnabled(u.enabled);
    setPassword("");
    setFormError(null);
    setFieldErrors({});
    setModalOpen(true);
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    setFieldErrors({});
    saveMutation.mutate();
  };

  const roleOptions = [
    { value: "viewer", label: t("roles.viewer") },
    { value: "operator", label: t("roles.operator") },
    { value: "admin", label: t("roles.admin") },
  ];

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("users.title")}
        subtitle={t("users.subtitle")}
        actions={
          <Button onClick={openCreate}>
            <Plus aria-hidden="true" />
            <span>{t("users.create")}</span>
          </Button>
        }
      />

      {/* Role summary */}
      <section className="overflow-hidden rounded-xl border border-border bg-card">
        <div className="grid grid-cols-1 gap-px bg-border md:grid-cols-3">
          {(["admin", "operator", "viewer"] as const).map((r) => (
            <div key={r} className="flex flex-col gap-2 bg-card p-4">
              <div className="flex items-center justify-between gap-2">
                <RoleBadge role={r} />
                <span className="wp-tabular text-xs text-muted-foreground">
                  {allUsers.filter((u) => u.role === r).length}
                </span>
              </div>
              <p className="text-xs leading-relaxed text-muted-foreground">{t(`roles.${r}Desc`)}</p>
            </div>
          ))}
        </div>
      </section>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <SearchField
          value={searchQuery}
          onChange={setSearchQuery}
          placeholder={t("common.searchPlaceholder")}
          ariaLabel={t("common.search")}
          className="w-full sm:w-72"
        />
        <span className="wp-tabular text-xs text-muted-foreground">
          {filteredUsers.length} / {allUsers.length}
        </span>
      </div>

      {usersQuery.isLoading ? (
        <TableSkeleton rows={4} cols={5} />
      ) : usersQuery.isError ? (
        <QueryErrorPanel
          error={usersQuery.error}
          onRetry={() => void usersQuery.refetch()}
          isRetrying={usersQuery.isFetching}
        />
      ) : filteredUsers.length === 0 ? (
        <EmptyPanel
          icon={<Users className="size-4" aria-hidden="true" />}
          title={t("common.noMatchingResults")}
          description={t("users.subtitle")}
          action={
            searchQuery ? (
              <Button variant="outline" size="sm" onClick={() => setSearchQuery("")}>
                {t("common.clearFilters")}
              </Button>
            ) : undefined
          }
        />
      ) : (
        <div className="overflow-hidden rounded-xl border border-border bg-card">
          <Table aria-label={t("users.title")}>
            <TableHeader>
              <TableRow>
                <TableHead>{t("auth.username")}</TableHead>
                <TableHead>{t("users.role")}</TableHead>
                <TableHead>{t("common.status")}</TableHead>
                <TableHead className="text-end">{t("users.lastLogin")}</TableHead>
                <TableHead className="text-end">{t("common.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {filteredUsers.map((u) => {
                const isSelf = principal?.user_id === u.id;
                return (
                  <TableRow key={u.id}>
                    <TableCell className="whitespace-normal">
                      <div className="flex items-center gap-2.5">
                        <UserAvatar
                          name={u.display_name || u.username}
                          avatarUrl={u.avatar_url}
                          size="md"
                        />
                        <div className="min-w-0">
                          <div className="flex items-center gap-2">
                            <span className="font-medium text-foreground">
                              {u.display_name || u.username}
                            </span>
                            {isSelf ? (
                              <Badge variant="default" size="sm">
                                {t("users.youBadge")}
                              </Badge>
                            ) : null}
                          </div>
                          <p className="mt-0.5 text-xs text-muted-foreground">
                            {[`@${u.username}`, u.email].filter(Boolean).join(" · ")}
                          </p>
                        </div>
                      </div>
                    </TableCell>
                    <TableCell>
                      <RoleBadge role={u.role} />
                    </TableCell>
                    <TableCell>
                      <Badge variant={u.enabled ? "success" : "secondary"}>
                        {u.enabled ? t("common.enabled") : t("common.disabled")}
                      </Badge>
                    </TableCell>
                    <TableCell className="wp-tabular text-end text-xs text-muted-foreground">
                      {u.last_login_at
                        ? formatDateTime(u.last_login_at, locale)
                        : t("users.neverSignedIn")}
                    </TableCell>
                    <TableCell>
                      <div className="flex items-center justify-end gap-1">
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => openEdit(u)}
                          aria-label={`${t("common.edit")} ${u.username}`}
                        >
                          <Pencil aria-hidden="true" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          disabled={isSelf}
                          onClick={() => setDeleteTarget(u)}
                          aria-label={`${t("common.delete")} ${u.username}`}
                          className="text-destructive-foreground hover:text-destructive-foreground"
                        >
                          <Trash2 aria-hidden="true" />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </div>
      )}

      <ModalDialog
        open={modalOpen}
        onClose={() => setModalOpen(false)}
        title={editing ? t("users.edit") : t("users.create")}
        footer={
          <>
            <Button variant="ghost" onClick={() => setModalOpen(false)}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" form="user-form" loading={saveMutation.isPending}>
              {editing ? t("common.save") : t("users.create")}
            </Button>
          </>
        }
      >
        <form id="user-form" onSubmit={handleSubmit} className="flex flex-col gap-4">
          {formError ? (
            <Alert variant="error">
              <AlertCircle aria-hidden="true" />
              <AlertTitle>{formError}</AlertTitle>
            </Alert>
          ) : null}

          <FormField
            id="user-username"
            label={t("auth.username")}
            error={fieldErrors.username}
            required
          >
            <Input
              id="user-username"
              required
              minLength={2}
              disabled={Boolean(editing)}
              aria-invalid={Boolean(fieldErrors.username) || undefined}
              placeholder={t("auth.usernamePlaceholder")}
              value={username}
              onChange={(e) => {
                setFieldErrors((prev) => ({ ...prev, username: "" }));
                setUsername(e.target.value);
              }}
            />
          </FormField>

          <FormField
            id="user-display"
            label={t("users.displayName")}
            optionalLabel={t("common.optional")}
          >
            <Input
              id="user-display"
              placeholder={t("profile.nicknamePlaceholder")}
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
            />
          </FormField>

          <FormField
            id="user-email"
            label={t("auth.email")}
            error={fieldErrors.email}
            optionalLabel={t("common.optional")}
          >
            <Input
              id="user-email"
              type="email"
              aria-invalid={Boolean(fieldErrors.email) || undefined}
              placeholder="operator@example.org"
              value={email}
              onChange={(e) => {
                setFieldErrors((prev) => ({ ...prev, email: "" }));
                setEmail(e.target.value);
              }}
            />
          </FormField>

          <FormField id="user-role" label={t("users.role")} required>
            <OptionSelect
              id="user-role"
              value={role}
              onValueChange={(v) => setRole(v as "viewer" | "operator" | "admin")}
              options={roleOptions}
            />
          </FormField>

          <FormField
            id="user-password"
            label={editing ? t("users.newPassword") : t("auth.password")}
            hint={editing ? t("users.newPasswordHint") : t("auth.passwordHint")}
            required={!editing}
            optionalLabel={editing ? t("common.optional") : undefined}
          >
            <Input
              id="user-password"
              type="password"
              autoComplete="new-password"
              placeholder={
                editing ? t("users.newPasswordPlaceholder") : t("auth.newPasswordPlaceholder")
              }
              required={!editing}
              minLength={editing ? undefined : 8}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </FormField>

          {editing ? (
            <LabeledSwitch
              id="user-enabled"
              checked={enabled}
              onChange={setEnabled}
              label={t("users.accountEnabled")}
            />
          ) : null}
        </form>
      </ModalDialog>

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        onConfirm={() => {
          if (deleteTarget) deleteMutation.mutate(deleteTarget.id);
        }}
        title={t("users.deleteTitle", { name: deleteTarget?.username ?? "" })}
        body={t("users.deleteBody")}
        confirmLabel={t("users.deleteConfirm")}
        loading={deleteMutation.isPending}
      />
    </div>
  );
}
