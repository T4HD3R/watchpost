import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useQuery } from "@tanstack/react-query";
import { api, unwrap } from "@/api/client";
import { CopyButton } from "@/components/watchpost/CopyButton";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/features/auth/AuthContext";
export function AgentAccess() {
  const { t } = useTranslation(),
    { isAdmin } = useAuth(),
    [client, setClient] = useState("Claude Desktop"),
    [profile, setProfile] = useState("readonly"),
    [rule, setRule] = useState(""),
    [secret, setSecret] = useState(""),
    [confirm, setConfirm] = useState(false),
    [busy, setBusy] = useState(false),
    [err, setErr] = useState("");
  const origin = window.location.origin;
  const rules = useQuery({
    queryKey: ["agent-access-rules"],
    queryFn: async () => unwrap(await api.GET("/api/v1/rules")),
  });
  const config = {
    mcpServers: {
      watchpost: { command: "watchpost", args: ["mcp", "--profile", profile, "--url", origin] },
    },
  };
  const text = JSON.stringify(config, null, 2);
  const issue = async () => {
    setBusy(true);
    try {
      const v = unwrap(
        await api.POST("/api/v1/api-keys", {
          body: {
            name: "Agent / " + profile,
            role: profile === "readonly" ? "viewer" : "operator",
            allowed_rule_ids: profile === "operator" ? [rule] : [],
            expires_at: new Date(Date.now() + 7 * 86400000).toISOString(),
          },
        }),
      );
      setSecret(v.token);
      setConfirm(false);
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  const login = "watchpost login --url " + origin + " --token-stdin --apply";
  const push =
    "watchpost push ./artifact.tar --rule " + (rule || '"$RULE_ID"') + " --dry-run --json";
  return (
    <section className="max-w-3xl space-y-6 rounded-lg border bg-card p-5">
      <div>
        <h2 className="font-semibold">{t("ops.agent")}</h2>
        <p className="text-sm text-muted-foreground">{t("ops.agentHelp")}</p>
      </div>
      <div className="flex flex-wrap gap-3">
        {[
          [
            t("ops.client"),
            client,
            setClient,
            ["Claude Desktop", "Claude Code", "Cursor", "Antigravity", "MCP JSON"],
          ],
          [
            t("ops.profile"),
            profile,
            (x: string) => {
              setProfile(x);
              setSecret("");
              setConfirm(false);
            },
            ["readonly", "operator", "admin"],
          ],
        ].map((row, i) => (
          <label key={i} className="text-sm">
            {String(row[0])}
            <select
              className="ml-2 rounded border bg-background p-2"
              value={row[1] as string}
              onChange={(e) => (row[2] as (s: string) => void)(e.target.value)}
            >
              {(row[3] as string[]).map((o) => (
                <option key={o}>{o}</option>
              ))}
            </select>
          </label>
        ))}
      </div>
      <p className="text-sm">{t("ops." + profile)}</p>
      <div className="space-y-1">
        <h3 className="text-sm font-semibold">{client}</h3>
        <p className="text-xs text-muted-foreground">
          {t(
            "ops.clientPlacement" +
              ["Claude Desktop", "Claude Code", "Cursor", "Antigravity", "MCP JSON"].indexOf(
                client,
              ),
          )}
        </p>
        <pre className="overflow-x-auto rounded bg-muted p-3 text-xs">{text}</pre>
        <CopyButton size="xs" value={text} />
      </div>
      <label className="block text-sm">
        {t("ops.ruleScope")}
        <select
          className="ml-2 max-w-full rounded border bg-background p-2"
          value={rule}
          onChange={(e) => {
            setRule(e.target.value);
            setSecret("");
            setConfirm(false);
          }}
        >
          <option value="">{t("ops.chooseRule")}</option>
          {rules.data?.items?.map((r) => (
            <option key={r.id} value={r.id}>
              {r.name}
            </option>
          ))}
        </select>
      </label>
      {isAdmin && profile !== "admin" && (
        <div className="space-y-2">
          <Button
            size="sm"
            variant="outline"
            disabled={busy || (profile === "operator" && !rule)}
            onClick={() => (confirm ? void issue() : setConfirm(true))}
          >
            {t(confirm ? "ops.confirmKey" : "ops.createKey")}
          </Button>
          {confirm && <p role="status">{t("ops.keyImpact")}</p>}
          {secret && (
            <div className="flex gap-2 text-sm">
              <span>{t("ops.keyReady")}</span>
              <CopyButton size="xs" value={secret} label={t("ops.copyKey")} />
            </div>
          )}
        </div>
      )}
      {[login, push, "watchpost skill ops", "watchpost skill integrate"].map((cmd) => (
        <div key={cmd} className="flex flex-wrap items-center gap-2">
          <code className="break-all text-xs">{cmd}</code>
          <CopyButton size="xs" value={cmd} />
        </div>
      ))}
      <div className="flex flex-wrap gap-4 text-sm">
        {["ops", "integrate"].map((s) => (
          <a key={s} className="underline" download href={"/share-assets/skills/" + s + ".md"}>
            {t("ops.downloadSkill", { skill: s })}
          </a>
        ))}
      </div>
      <CopyButton value={t("ops.handoff")} label={t("ops.copyHandoff")} />
      {err && <p role="alert">{err}</p>}
    </section>
  );
}
