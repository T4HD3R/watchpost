import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import { api, unwrap } from "@/api/client";
import { Button } from "@/components/ui/button";
import { CopyButton } from "@/components/watchpost/CopyButton";
import { sendRequest } from "@/features/shares/transfer";

const post = async (path: string, body: unknown) =>
  (
    await sendRequest("/api/v1/" + path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    })
  ).json();
const panel = "space-y-3 rounded-lg border bg-card p-4 text-sm";
export function BulkOperations({
  ids,
  clear,
  code,
  setCode,
}: {
  ids: string[];
  clear: () => void;
  code: string;
  setCode: (s: string) => void;
}) {
  const { t } = useTranslation(),
    qc = useQueryClient();
  const [op, setOp] = useState(""),
    [plan, setPlan] = useState<{ ids: string[]; plan_hash: string } | null>(null),
    [message, setMsg] = useState(""),
    [busy, setBusy] = useState(false);
  const act = async (kind: string, apply: boolean) => {
    setBusy(true);
    setMsg("");
    try {
      const res = await post("deliveries/bulk-" + kind, {
        ids: ids.length ? ids : undefined,
        error_code: code || undefined,
        apply,
        plan_hash: apply ? plan?.plan_hash : undefined,
      });
      if (apply) {
        setMsg(t("ops.batchDone", { changed: res.changed.length, skipped: res.skipped.length }));
        setPlan(null);
        clear();
        await qc.invalidateQueries();
      } else {
        setOp(kind);
        setPlan(res);
      }
    } catch (e) {
      setPlan(null);
      setMsg(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className={panel}>
      <div className="flex flex-wrap items-center gap-2">
        <strong>{t("ops.batch", { count: ids.length })}</strong>
        <input
          className="rounded-md border bg-background px-2 py-1"
          aria-label={t("ops.errorFilter")}
          placeholder={t("ops.errorFilter")}
          value={code}
          onChange={(e) => {
            setCode(e.target.value);
            setPlan(null);
          }}
        />
        <Button
          size="xs"
          variant="outline"
          disabled={busy || (!ids.length && !code)}
          onClick={() => void act("retry", false)}
        >
          {t("ops.previewRetry")}
        </Button>
        <Button
          size="xs"
          variant="outline"
          disabled={busy || (!ids.length && !code)}
          onClick={() => void act("cancel", false)}
        >
          {t("ops.previewCancel")}
        </Button>
      </div>
      {plan && (
        <div role="status">
          <p>{t("ops.matches", { count: plan.ids.length })}</p>
          <code className="block max-h-16 overflow-auto text-xs">{plan.ids.join(", ")}</code>
          <Button size="xs" disabled={busy || !plan.ids.length} onClick={() => void act(op, true)}>
            {t("ops.applySelection")}
          </Button>
          <Button size="xs" variant="ghost" onClick={() => setPlan(null)}>
            {t("common.cancel")}
          </Button>
        </div>
      )}
      {message && <p role="status">{message}</p>}
    </section>
  );
}
export function Diagnosis({ id }: { id: string }) {
  const { t } = useTranslation();
  const q = useQuery({
    queryKey: ["diagnosis", id],
    queryFn: async () =>
      unwrap(await api.GET("/api/v1/deliveries/{id}/diagnose", { params: { path: { id } } })),
  });
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const x = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(x);
  }, []);
  const d = q.data;
  return (
    <section className={panel}>
      <h2 className="font-semibold">{t("ops.diagnosis")}</h2>
      {d ? (
        <>
          <p>{t("ops." + d.action)}</p>
          <div className="flex flex-wrap gap-3 text-muted-foreground">
            <code>{d.error_code}</code>
            <span>{t("ops.attempts", { count: d.attempts?.length ?? 0 })}</span>
            <span>{t("ops.channelFailures", { count: d.channel_consecutive_failures })}</span>
            {d.next_attempt_at && (
              <span>
                {t("ops.retryIn", {
                  n: Math.max(0, Math.ceil((Date.parse(d.next_attempt_at) - now) / 1000)),
                })}
              </span>
            )}
          </div>
          <details>
            <summary>{t("ops.evidence")}</summary>
            <pre className="max-h-52 overflow-auto rounded bg-muted p-2 text-xs">
              {JSON.stringify(d, null, 2)}
            </pre>
            <CopyButton size="xs" value={JSON.stringify(d, null, 2)} />
          </details>
        </>
      ) : q.error ? (
        <p role="alert">{q.error.message}</p>
      ) : (
        <p role="status">{t("app.loading")}</p>
      )}
    </section>
  );
}
export function ProbeRule({ id }: { id: string }) {
  const { t } = useTranslation(),
    qc = useQueryClient();
  const [probe, setProbe] = useState(""),
    [ready, setReady] = useState(false),
    [text, setText] = useState(""),
    [busy, setBusy] = useState(false);
  const act = async (apply: boolean, resume = false) => {
    setBusy(true);
    try {
      const res = await post("rules/" + encodeURIComponent(id) + "/resume", {
        apply,
        probe: !resume,
        probe_id: resume ? probe : undefined,
      });
      if (res.probe_id) setProbe(res.probe_id);
      setReady(res.status === "probe_queued");
      setText(t("ops." + res.status));
      if (res.resumed) await qc.invalidateQueries();
    } catch (e) {
      setText(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="my-2 space-y-1">
      <Button
        size="xs"
        variant="outline"
        disabled={busy}
        onClick={() => void act(Boolean(probe), ready)}
      >
        {t(ready ? "ops.verifyResume" : probe ? "ops.runProbe" : "ops.previewProbe")}
      </Button>
      {probe && (
        <Link className="ml-2 underline" to={"/deliveries/" + probe}>
          {t("ops.probeDelivery")}
        </Link>
      )}
      <p role="status" className="text-xs">
        {text}
      </p>
    </div>
  );
}
export function FirstTransfer() {
  const { t } = useTranslation(),
    navigate = useNavigate();
  const [err, setErr] = useState(""),
    [busy, setBusy] = useState(false);
  const q = useQuery({
    queryKey: ["capacity"],
    queryFn: async () => (await sendRequest("/api/v1/operations/capacity")).json(),
    refetchInterval: 15000,
  });
  const demo = async () => {
    setBusy(true);
    try {
      const x = await post("demo/delivery", { apply: true });
      navigate("/deliveries/" + x.delivery_id);
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className={panel}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="font-semibold">{t("ops.start")}</h2>
          <p className="text-muted-foreground">{t("ops.rehearsalHelp")}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="outline" onClick={() => navigate("/watch-sources")}>
            {t("nav.watchSources")}
          </Button>
          <Button size="sm" variant="outline" onClick={() => navigate("/shares?new=1")}>
            {t("shares.quick")}
          </Button>
          <Button size="sm" disabled={busy} onClick={() => void demo()}>
            {t("ops.sample")}
          </Button>
        </div>
      </div>
      {q.data && (
        <div className="grid gap-3 sm:grid-cols-2">
          {[
            [t("ops.transfers"), q.data.transfers, q.data.transfer_limit],
            [t("ops.storage"), q.data.bytes, q.data.byte_limit],
          ].map(([name, v, max]) => (
            <div key={name}>
              <span className="text-xs text-muted-foreground">
                {name} ·{" "}
                {name === t("ops.storage")
                  ? t("ops.mibUsage", {
                      used: (v / 1048576).toFixed(1),
                      limit: (max / 1048576).toFixed(0),
                    })
                  : v + " / " + max}
              </span>
              <progress className="block h-1 w-full" value={v} max={max} />
            </div>
          ))}
        </div>
      )}
      {err && <p role="alert">{err}</p>}
    </section>
  );
}
