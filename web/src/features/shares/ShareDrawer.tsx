import { useRef, useState, useEffect } from "react";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import { FileUp, Link2, ShieldCheck } from "lucide-react";
import { useAuth } from "@/features/auth/AuthContext";
import { Button } from "@/components/ui/button";
import {
  Drawer,
  DrawerPopup,
  DrawerHeader,
  DrawerTitle,
  DrawerDescription,
  DrawerPanel,
} from "@/components/ui/drawer";
import { CopyButton } from "@/components/watchpost/CopyButton";
import { api, unwrap } from "@/api/client";
import { sendFile, type LinkResult, type ShareOptions } from "./transfer";

const input =
  "mt-1 block w-full rounded-md border border-input bg-background px-3 py-2 text-sm text-foreground";
export function ShareDrawer({
  onClose,
  delivery,
  index,
  onIssue,
}: {
  onClose: () => void;
  delivery?: string;
  index?: number;
  onIssue?: (v: LinkResult) => void;
}) {
  const { t, i18n } = useTranslation(),
    qc = useQueryClient();
  const [file, setFile] = useState<File | null>(null),
    [ttl, setTTL] = useState(900),
    [cap, setCap] = useState(0),
    [pw, setPW] = useState(""),
    [label, setLabel] = useState(""),
    [notify, setNotify] = useState(false),
    [busy, setBusy] = useState(false),
    [progress, setProgress] = useState(0),
    [err, setErr] = useState(""),
    [result, setResult] = useState<LinkResult | null>(null);
  const { meta } = useAuth();
  const [customTTL, setCustomTTL] = useState(false);
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);
  const url = result?.share_url ? new URL(result.share_url, window.location.origin).href : "",
    expiry = result ? new Date(result.expires_at).toLocaleString(i18n.language) : "";
  const message =
    url +
    "\n" +
    t("shares.expires") +
    ": " +
    expiry +
    (pw ? "\n" + t("shares.password") + ": " + pw : "");
  const issue = async () => {
    setBusy(true);
    setErr("");
    const controller = new AbortController();
    stop.current = controller;
    const opts: ShareOptions = {
      ttl_seconds: ttl,
      max_downloads: cap,
      password: pw,
      label,
      notify_on_first_download: notify,
    };
    try {
      let out: LinkResult;
      if (delivery && index !== undefined) {
        out = unwrap(
          await api.POST("/api/v1/deliveries/{id}/attachments/{index}/share", {
            params: { path: { id: delivery, index } },
            body: { ...opts, apply: true },
            signal: controller.signal,
          }),
        );
      } else {
        if (!file) return;
        out = await sendFile(file, opts, setProgress, controller.signal);
      }
      setResult(out);
      onIssue?.(out);
      await qc.invalidateQueries({ queryKey: ["shares"] });
    } catch (e) {
      if (!controller.signal.aborted) setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Drawer
      position="right"
      open
      onOpenChange={(open) => {
        if (!open) {
          stop.current?.abort();
          onClose();
        }
      }}
    >
      <DrawerPopup className="max-w-lg" showCloseButton>
        <DrawerHeader>
          <DrawerTitle>{t(delivery ? "shares.create" : "shares.quick")}</DrawerTitle>
          <DrawerDescription>{t("shares.drawerHelp")}</DrawerDescription>
        </DrawerHeader>
        <DrawerPanel>
          {result ? (
            <div className="space-y-4">
              <ShieldCheck className="size-7 text-primary" />
              <h3 className="text-lg font-semibold">{t("shares.ready")}</h3>
              <p className="break-words text-sm">{result.filename}</p>
              <div className="rounded-md border bg-muted/40 p-3 font-mono text-xs break-all">
                {url}
              </div>
              <p className="text-sm text-muted-foreground">
                {t("shares.expires")}: {expiry}
              </p>
              <div className="flex flex-wrap gap-2">
                <CopyButton value={url} label={t("recipient.copy")} />
                <CopyButton value={message} label={t("shares.copyMessage")} />
                <a
                  href={url}
                  target="_blank"
                  rel="noreferrer"
                  className="underline self-center text-sm"
                >
                  {t("recipient.open")}
                </a>
              </div>
              <p className="text-xs text-muted-foreground">{t("shares.once")}</p>
            </div>
          ) : (
            <form
              className="space-y-5"
              onSubmit={(e) => {
                e.preventDefault();
                void issue();
              }}
            >
              <fieldset disabled={busy} className="space-y-4">
                {!delivery && (
                  <label
                    className="block cursor-pointer rounded-lg border border-dashed bg-muted/25 p-4 text-sm"
                    onDragOver={(e) => e.preventDefault()}
                    onDrop={(e) => {
                      e.preventDefault();
                      setFile(e.dataTransfer.files[0] ?? null);
                    }}
                  >
                    <FileUp className="mb-2 size-5 text-primary" />
                    {file ? file.name : t("shares.drop")}
                    <input
                      aria-label={t("shares.choose")}
                      type="file"
                      className="mt-2 block w-full text-xs"
                      onChange={(e) => setFile(e.target.files?.[0] ?? null)}
                    />
                  </label>
                )}
                <label className="block text-sm">
                  {t("shares.label")}
                  <input
                    className={input}
                    value={label}
                    maxLength={160}
                    onChange={(e) => setLabel(e.target.value)}
                  />
                </label>
                <div className="grid grid-cols-2 gap-3">
                  <label className="text-sm">
                    {t("shares.validity")}
                    <select
                      className={input}
                      value={customTTL ? "custom" : ttl}
                      onChange={(e) => {
                        setCustomTTL(e.target.value === "custom");
                        if (e.target.value !== "custom") setTTL(Number(e.target.value));
                      }}
                    >
                      {[900, 3600, 86400, 604800].map((n, i) => (
                        <option value={n} key={n}>
                          {t("shares.ttl" + i)}
                        </option>
                      ))}
                      <option value="custom">{t("shares.customTTL")}</option>
                    </select>
                    {customTTL && (
                      <input
                        type="number"
                        aria-label={t("shares.seconds")}
                        min={60}
                        max={604800}
                        required
                        className={input}
                        value={ttl}
                        onChange={(e) => setTTL(Number(e.target.value))}
                      />
                    )}
                  </label>
                  <label className="text-sm">
                    {t("shares.cap")}
                    <input
                      className={input}
                      type="number"
                      min={0}
                      max={1000000}
                      value={cap}
                      onChange={(e) => setCap(Number(e.target.value))}
                    />
                  </label>
                </div>
                <label className="block text-sm">
                  {t("shares.password")}
                  <input
                    className={input}
                    value={pw}
                    type="password"
                    autoComplete="new-password"
                    minLength={8}
                    maxLength={128}
                    onChange={(e) => setPW(e.target.value)}
                  />
                </label>
                <div className="flex items-center gap-3">
                  <Button
                    size="xs"
                    type="button"
                    variant="outline"
                    onClick={() =>
                      setPW(
                        Array.from(crypto.getRandomValues(new Uint8Array(12)), (n) =>
                          n.toString(16).padStart(2, "0"),
                        ).join(""),
                      )
                    }
                  >
                    {t("shares.generate")}
                  </Button>
                  {pw && <CopyButton value={pw} size="xs" label={t("shares.copyPassword")} />}
                </div>
                <label className="flex gap-2 items-center text-sm">
                  <input
                    type="checkbox"
                    checked={notify}
                    onChange={(e) => setNotify(e.target.checked)}
                  />
                  {t("shares.notify")}
                </label>
                <p className="break-all text-xs text-muted-foreground">
                  {meta?.recipient_origin ? (
                    <>
                      <span>{t("shares.preview")}</span>
                      <br />
                      <code>{meta.recipient_origin}/share/…</code>
                    </>
                  ) : (
                    t("shares.previewOrigin")
                  )}
                </p>
              </fieldset>
              {busy && (
                <div role="status">
                  <progress className="w-full" max={100} value={progress || undefined} />
                  <span className="text-xs">{progress ? progress + "%" : t("app.loading")}</span>
                </div>
              )}
              {err && (
                <p role="alert" className="text-sm text-destructive">
                  {err}
                </p>
              )}
              <Button type="submit" disabled={busy || (!file && !delivery)}>
                <Link2 aria-hidden="true" />
                {t("shares.create")}
              </Button>
            </form>
          )}
        </DrawerPanel>
      </DrawerPopup>
    </Drawer>
  );
}
