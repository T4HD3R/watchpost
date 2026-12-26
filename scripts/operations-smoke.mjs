// Runs only a private loopback instance with disposable state; never selects a production target.
import { gatewaySmoke } from "./operations-gateway-smoke.mjs";
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { mkdtemp, mkdir, writeFile, readFile, stat, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import net from "node:net";
import { once } from "node:events";
import { fileURLToPath } from "node:url";
import { setTimeout as delay } from "node:timers/promises";
const root = fileURLToPath(new URL("../", import.meta.url)),
  bin = path.resolve(process.argv[2] || path.join(root, "bin/watchpost"));
const temp = await mkdtemp(path.join(tmpdir(), "watchpost-ops-")),
  data = path.join(temp, "data"),
  watch = path.join(temp, "inbox"),
  cfg = path.join(temp, "watchpost.yaml"),
  bundle = path.join(temp, "bundle"),
  out = path.join(temp, "restored");
const env = Object.fromEntries(
  Object.entries(process.env).filter(([k]) => !k.startsWith("WATCHPOST_")),
);
Object.assign(env, {
  HOME: temp,
  USERPROFILE: temp,
  APPDATA: temp,
  LOCALAPPDATA: temp,
  XDG_CONFIG_HOME: temp,
  WATCHPOST_WEBHOOK_ALLOW_PRIVATE: "true",
  WATCHPOST_GITOPS_SECRET_REHEARSAL: "disposable-gateway-signature",
  WATCHPOST_CONFIG: cfg,
  WATCHPOST_DATA_DIR: data,
  WATCHPOST_WATCH_ROOTS: watch,
  WATCHPOST_ENVIRONMENT: "production",
});
function cli(args, code = 0, input = "", over = {}) {
  const res = spawnSync(bin, args, {
    cwd: temp,
    env: { ...env, ...over },
    input,
    encoding: "utf8",
    timeout: 10000,
  });
  assert.equal(
    res.status,
    code,
    args.join(" ") +
      " " +
      (res.error?.message || res.stderr || (res.status !== 0 ? res.stdout : "")),
  );
  return JSON.parse(res.stdout);
}
let proc = null,
  svcLog = "";
async function start(origin, dir) {
  svcLog = "";
  proc = spawn(bin, ["serve", "--addr", new URL(origin).host, "--data-dir", dir], {
    cwd: temp,
    env,
    stdio: ["ignore", "ignore", "pipe"],
  });
  proc.stderr.on("data", (x) => (svcLog += x.toString()));
  for (let i = 0; i < 120; i++) {
    try {
      const r = await fetch(origin + "/readyz");
      if (r.ok) return;
    } catch {}
    if (proc.exitCode !== null) break;
    await delay(60);
  }
  throw Error("service did not become ready");
}
async function stop() {
  if (proc) {
    const p = proc;
    proc = null;
    if (p.exitCode === null) {
      const closed = once(p, "exit");
      p.kill("SIGTERM");
      const [code] = await closed;
      assert.equal(code, 0, "shutdown failed");
    }
  }
}
const rpc = (id, method, params = {}) => ({ jsonrpc: "2.0", id, method, params });
function mcp(args, requests) {
  const init = [
    rpc(1, "initialize", {
      protocolVersion: "2025-11-25",
      capabilities: {},
      clientInfo: { name: "smoke", version: "1" },
    }),
    { jsonrpc: "2.0", method: "notifications/initialized" },
  ];
  const res = spawnSync(bin, args, {
    cwd: temp,
    env,
    input: [...init, ...requests].map((x) => JSON.stringify(x)).join("\n") + "\n",
    encoding: "utf8",
    timeout: 15000,
  });
  assert.equal(res.status, 0, res.stderr);
  const messages = res.stdout
    .trim()
    .split("\n")
    .map((x) => JSON.parse(x));
  assert.equal(messages.length, requests.length + 1);
  assert.equal(messages[0].result.protocolVersion, "2025-11-25");
  return messages.slice(1);
}
try {
  await mkdir(watch);
  await writeFile(cfg, "log_level: info\n");
  const socket = net.createServer();
  socket.listen(0, "127.0.0.1");
  await once(socket, "listening");
  const port = socket.address().port;
  await new Promise((r) => socket.close(r));
  const origin = "http://127.0.0.1:" + port;
  assert(cli(["version", "--json"]).result.version);
  assert.equal(cli(["config", "validate", "--json"]).result.valid, true);
  assert.equal(cli(["doctor", "--json"]).result.database_present, false);
  assert.equal(
    cli(["config", "validate", "--json"], 2, "", { WATCHPOST_QUEUE_CONCURRENCY: "invalid" }).ok,
    false,
  );
  assert.equal(cli(["serve", "--dry-run", "--json"]).applied, false);
  assert.equal(
    cli(
      ["user", "create", "--username", "smoke", "--password-stdin", "--dry-run", "--json"],
      0,
      "another-test-password\n",
    ).applied,
    false,
  );
  await assert.rejects(stat(data), { code: "ENOENT" });
  assert.equal(cli(["status", "--url", origin, "--json"], 3).ok, false);
  const user = cli(
    ["user", "create", "--username", "smoke", "--password-stdin", "--json"],
    0,
    "another-test-password\n",
  );
  assert.equal(user.username, "smoke");
  await start(origin, data);
  assert.equal(cli(["status", "--url", origin, "--json"]).result.ready, true);
  assert.equal(cli(["backup", "--from", data, "--to", bundle, "--apply", "--json"], 1).ok, false);
  for (const profile of ["claude-desktop", "claude-code", "cursor", "antigravity", "generic"]) {
    const entry = JSON.parse(
      await readFile(path.join(root, "integrations/mcp", profile + ".json"), "utf8"),
    ).mcpServers.watchpost;
    assert.equal(entry.command, "watchpost");
    const args = entry.args.map((x) => (x === "http://127.0.0.1:8080" ? origin : x));
    const [list, status, resource, prompt, deny] = mcp(args, [
      rpc(2, "tools/list"),
      rpc(3, "tools/call", { name: "status", arguments: {} }),
      rpc(4, "resources/read", { uri: "watchpost://operations/runbook" }),
      rpc(5, "prompts/get", { name: "inspect" }),
      rpc(6, "tools/call", {
        name: "config_log_level",
        arguments: { level: "debug", apply: true },
      }),
    ]);
    const names = list.result.tools.map((t) => t.name);
    for (const n of [
      "status",
      "doctor",
      "config_validate",
      "queue_stats",
      "storage_stats",
      "get_rule",
      "diagnose_delivery",
      "list_shares",
      "diff_declarative_spec",
    ]) {
      assert.ok(names.includes(n), n);
    }
    assert.ok(!names.includes("run_rule"));
    assert.ok(!names.includes("apply_declarative_spec"));
    assert.equal(JSON.parse(status.result.content[0].text).ready, true);
    assert.ok(resource.result.contents[0].text.includes("backup"));
    assert.ok(prompt.result.messages.length);
    assert.equal(deny.error.code, -32602);
  }
  await gatewaySmoke({ bin, root, temp, data, watch, origin, env, cli, stop, start, mcp, rpc });
  const editArgs = ["mcp", "--url", origin, "--allow-config"];
  const call = (v) => rpc(4, "tools/call", { name: "config_log_level", arguments: v });
  const [pv] = mcp(editArgs, [call({ level: "debug" })]);
  const plan = JSON.parse(pv.result.content[0].text);
  assert.equal(plan.applied, false);
  const [done] = mcp(editArgs, [call({ level: "debug", revision: plan.revision, apply: true })]);
  assert.equal(JSON.parse(done.result.content[0].text).applied, true);
  if (process.platform !== "win32") {
    proc.kill("SIGHUP");
    for (let i = 0; i < 40 && !svcLog.includes("log level reloaded"); i++) await delay(50);
    assert.ok(svcLog.includes("log level reloaded"), "SIGHUP was not confirmed");
  }
  await stop();
  const run = (name, a, b, mode) => cli([name, "--from", a, "--to", b, mode, "--json"]).result;
  assert.equal(run("backup", data, bundle, "--dry-run").applied, false);
  assert.equal(run("backup", data, bundle, "--apply").applied, true);
  assert.equal(run("restore", bundle, out, "--dry-run").applied, false);
  assert.equal(run("restore", bundle, out, "--apply").applied, true);
  const sum = JSON.parse(await readFile(path.join(bundle, "watchpost-backup.json"), "utf8"));
  assert.ok(sum.files.some((x) => x.path === "watchpost.sqlite3"));
  await start(origin, out);
  assert.equal(cli(["status", "--url", origin, "--json"]).result.ready, true);
  await stop();
  console.log(
    "PASS: fresh startup, no-write previews, five real MCP client configurations, config CAS/SIGHUP, offline lock, backup/verified restore, restored service readiness and graceful shutdown.",
  );
} finally {
  try {
    await stop();
  } finally {
    await rm(temp, { recursive: true, force: true });
  }
}
