import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useSearchParams, Link } from "react-router";
import { Link2, LockKeyhole, Plus } from "lucide-react";
import { api, unwrap } from "@/api/client";
import { Button } from "@/components/ui/button";
import { PageHeader } from "@/components/watchpost/PageHeader";
import { CopyButton } from "@/components/watchpost/CopyButton";
import { useAuth } from "@/features/auth/AuthContext";
import { ShareDrawer } from "./ShareDrawer";

type State = "active" | "expired" | "exhausted" | "revoked";
export function SharesPage() {
  const { t, i18n } = useTranslation(),
    qc = useQueryClient(),
    { canOperate } = useAuth(),
    [params, setParams] = useSearchParams();
  const [status, setStatus] = useState<State | "">("active"),
    [q, setQ] = useState(""),
    [offset, setOffset] = useState(0),
    [change, setChange] = useState<{ id: string; op: "revoke" | "extend" } | null>(null),
    [busy, setBusy] = useState(false),
    [err, setErr] = useState(""),
    [fresh, setFresh] = useState<Record<string, string>>({});
  const list = useQuery({
    queryKey: ["shares", status, q, offset, params.get("delivery")],
    queryFn: async () =>
      unwrap(
        await api.GET("/api/v1/shares", {
          params: {
            query: {
              status: status || undefined,
              delivery_id: params.get("delivery") || undefined,
              q,
              offset,
              limit: 25,
            },
          },
        }),
      ),
  });
  const mutate = async () => {
    if (!change) return;
    setBusy(true);
    setErr("");
    try {
      const pp = { params: { path: { id: change.id } }, body: { apply: true, ttl_seconds: 86400 } };
      if (change.op === "revoke") unwrap(await api.POST("/api/v1/shares/{id}/revoke", pp));
      else unwrap(await api.POST("/api/v1/shares/{id}/extend", pp));
      await qc.invalidateQueries({ queryKey: ["shares"] });
      setChange(null);
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  const fmt = (s: string) => new Date(s).toLocaleString(i18n.language);
  return (
    <div className="space-y-5">
      <PageHeader
        title={t("shares.title")}
        subtitle={t("shares.intro")}
        actions={
          canOperate ? (
            <Button onClick={() => setParams({ new: "1" })}>
              <Plus />
              {t("shares.quick")}
            </Button>
          ) : undefined
        }
      />
      <div className="flex flex-wrap items-end gap-3">
        <label className="text-sm">
          {t("shares.filter")}
          <select
            className="ml-2 rounded-md border bg-background p-2"
            value={status}
            onChange={(e) => {
              setStatus(e.target.value as State | "");
              setOffset(0);
            }}
          >
            {["", "active", "expired", "exhausted", "revoked"].map((s) => (
              <option key={s} value={s}>
                {t("shares." + (s || "all"))}
              </option>
            ))}
          </select>
        </label>
        <input
          className="rounded-md border bg-background p-2 text-sm"
          aria-label={t("shares.search")}
          placeholder={t("shares.search")}
          value={q}
          onChange={(e) => {
            setQ(e.target.value);
            setOffset(0);
          }}
        />
      </div>
      {list.isLoading ? (
        <p role="status">{t("app.loading")}</p>
      ) : list.error ? (
        <p role="alert">{list.error.message}</p>
      ) : null}
      {list.data?.items?.length === 0 && (
        <div className="rounded-lg border p-8 text-center">
          <Link2 className="mx-auto mb-2 size-5 text-muted-foreground" />
          <p>{t("shares.empty")}</p>
          <p className="text-sm text-muted-foreground">{t("shares.emptyHint")}</p>
        </div>
      )}
      <ul className="divide-y rounded-lg border empty:hidden">
        {list.data?.items?.map((s) => (
          <li key={s.id} className="space-y-3 p-4">
            <div className="flex flex-wrap justify-between gap-2">
              <div className="min-w-0">
                <strong className="break-all">{s.label || s.filename}</strong>
                {s.protected && (
                  <LockKeyhole className="ml-2 inline size-4" aria-label={t("shares.protected")} />
                )}
                <p className="text-sm text-muted-foreground">
                  {s.delivery_id ? (
                    <Link className="underline" to={"/deliveries/" + s.delivery_id}>
                      {t("nav.deliveries")}
                    </Link>
                  ) : (
                    t("shares.quick")
                  )}{" "}
                  · {s.filename}
                </p>
              </div>
              <div className="text-sm text-muted-foreground">
                {t("shares.used")}: {s.download_count} / {s.max_downloads || "∞"}
                <br />
                {t("shares.expires")}: {fmt(s.expires_at)}
                {s.last_download_at && (
                  <>
                    <br />
                    {t("shares.last")}: {fmt(s.last_download_at)}
                  </>
                )}
              </div>
            </div>
            {canOperate && !s.revoked_at && (
              <div className="flex flex-wrap gap-2">
                {fresh[s.id] && (
                  <CopyButton value={fresh[s.id]} size="xs" label={t("recipient.copy")} />
                )}
                <Button
                  size="xs"
                  variant="outline"
                  onClick={() => setChange({ id: s.id, op: "extend" })}
                >
                  {t("shares.extend")}
                </Button>
                <Button
                  size="xs"
                  variant="outline"
                  onClick={() => setChange({ id: s.id, op: "revoke" })}
                >
                  {t("shares.revoke")}
                </Button>
              </div>
            )}
            {change?.id === s.id && (
              <div className="rounded-md border bg-muted/40 p-3 text-sm">
                <p>{t(change.op === "revoke" ? "shares.confirmRevoke" : "shares.confirmExtend")}</p>
                <div className="mt-2 flex gap-2">
                  <Button size="xs" disabled={busy} onClick={() => void mutate()}>
                    {t("shares.confirm")}
                  </Button>
                  <Button size="xs" variant="ghost" onClick={() => setChange(null)}>
                    {t("common.cancel")}
                  </Button>
                </div>
                {err && <p role="alert">{err}</p>}
              </div>
            )}
          </li>
        ))}
      </ul>
      <div className="flex gap-2">
        <Button
          variant="ghost"
          size="sm"
          disabled={!offset}
          onClick={() => setOffset(Math.max(0, offset - 25))}
        >
          {t("shares.prev")}
        </Button>
        <Button
          variant="ghost"
          size="sm"
          disabled={(list.data?.items?.length ?? 0) < 25}
          onClick={() => setOffset(offset + 25)}
        >
          {t("shares.next")}
        </Button>
      </div>
      {params.get("new") === "1" && canOperate && (
        <ShareDrawer
          onClose={() => setParams({})}
          onIssue={(r) => {
            if (r.id && r.share_url)
              setFresh((x) => ({
                ...x,
                [r.id!]: new URL(r.share_url!, window.location.origin).href,
              }));
          }}
        />
      )}
    </div>
  );
}
