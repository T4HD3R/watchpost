// Extra real-process coverage for the gateway. No credentials, data or targets from the host.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { createInterface } from "node:readline";
import { once } from "node:events";
import { setTimeout as sleep } from "node:timers/promises";
import { open, writeFile, readFile } from "node:fs/promises";
import path from "node:path";

export async function gatewaySmoke({
  bin,
  root,
  temp,
  data,
  watch,
  origin,
  env,
  cli,
  stop,
  start,
  mcp,
  rpc,
}) {
  const auth = await fetch(origin + "/api/v1/auth/login", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ username: "smoke", password: "another-test-password" }),
  });
  assert.equal(auth.status, 200);
  const { token } = await auth.json();
  assert.ok(token);
  const send = async (route, body, method = "POST", headers = {}) =>
    fetch(origin + "/api/v1/" + route, {
      method,
      headers: {
        authorization: "Bearer " + token,
        ...(body && typeof body === "object" && !Buffer.isBuffer(body)
          ? { "content-type": "application/json" }
          : {}),
        ...headers,
      },
      body:
        body && typeof body === "object" && !Buffer.isBuffer(body) ? JSON.stringify(body) : body,
    });
  const cmd = (op, args = [], opts = {}) =>
    cli([...op.split(" "), ...args, "--json"], opts.code ?? 0, opts.input ?? "", opts.env ?? {})
      .result;
  assert.equal(cmd("login", ["--url", origin, "--token-stdin", "--dry-run"]).applied, false);
  assert.equal(
    cmd("login", ["--url", origin, "--token-stdin", "--apply"], { input: token + "\n" }).applied,
    true,
  );
  assert.equal(cmd("whoami").role, "admin");
  for (const s of ["ops", "integrate"]) {
    const text = cmd("skill", [s]);
    assert.equal(
      Object.values(text).find((x) => typeof x === "string" && x.includes("---")),
      await readFile(path.join(root, "skills/watchpost-" + s + "/SKILL.md"), "utf8"),
    );
  }
  const sink = spawn(
    process.execPath,
    [
      "-e",
      `const http=require('node:http');let code=200;const s=http.createServer((req,res)=>{req.resume();req.on('end',()=>{res.writeHead(code,{'content-type':'application/json'});res.end('{"ok":true}')})});s.listen(0,'127.0.0.1',()=>process.send(s.address().port));process.on('message',v=>{code=v;process.send('ready')})`,
    ],
    { stdio: ["ignore", "ignore", "ignore", "ipc"] },
  );
  const [port] = await once(sink, "message");
  try {
    const url = "http://127.0.0.1:" + port + "/sink",
      body = (v) => ["--body", JSON.stringify(v)];
    // Treat the endpoint itself as a credential, including opaque path and query components.
    env.WATCHPOST_GITOPS_SECRET_LOCAL_RECEIVER_URL = url + "?key=local-only-test";
    await stop();
    await start(origin, data);
    const spec = {
      apiVersion: "watchpost.dev/v1",
      channels: [
        {
          name: "Local receiver",
          driver: "webhook",
          enabled: true,
          config: {
            url: "${ENV:WATCHPOST_GITOPS_SECRET_LOCAL_RECEIVER_URL}",
            method: "POST",
            hmac_secret: "${ENV:WATCHPOST_GITOPS_SECRET_REHEARSAL}",
          },
        },
      ],
      rules: [
        {
          name: "Push rehearsal",
          enabled: true,
          trigger_kind: "manual",
          actions: [
            {
              name: "Deliver locally",
              enabled: true,
              channel_name: "Local receiver",
              position: 0,
              retry_policy: { max_attempts: 1 },
            },
          ],
        },
      ],
    };
    const f = path.join(temp, "spec.json");
    await writeFile(f, JSON.stringify(spec));
    let plan = cmd("diff", ["-f", f]);
    assert.equal(plan.changes.length, 2);
    assert.equal(cmd("apply", ["-f", f, "--plan-hash", plan.plan_hash, "--apply"]).applied, true);
    assert.deepEqual(cmd("diff", ["-f", f]).changes, [], JSON.stringify(cmd("export").rules));
    const snapshot = path.join(temp, "snapshot.yaml");
    assert.equal(cmd("export", ["-o", snapshot]).file, snapshot);
    const exported = await readFile(snapshot, "utf8");
    assert.ok(!exported.includes(env.WATCHPOST_GITOPS_SECRET_REHEARSAL));
    assert.ok(!exported.includes("local-only-test"));
    assert.ok(exported.includes("WATCHPOST_GITOPS_SECRET_LOCAL_RECEIVER_URL"));
    const id = cmd("rules list").items.find((x) => x.name === "Push rehearsal").id,
      ch = cmd("channels list").items.find((x) => x.name === "Local receiver").id;
    for (const op of ["rules get", "rules enable", "rules disable", "rules resume", "rules run"]) {
      cmd(op, ["--id", id, ...(op === "rules get" ? [] : ["--dry-run"])]);
    }
    cmd("rules disable", ["--id", id, "--apply"]);
    assert.equal(cmd("rules get", ["--id", id]).enabled, false);
    cmd("rules enable", ["--id", id, "--apply"]);
    cmd("channels test", ["--id", ch, "--apply"]);
    const key = cmd("keys create", [
      ...body({ name: "read-only rehearsal", role: "viewer" }),
      "--apply",
    ]);
    assert.ok(key.token);
    const deny = cli(
      [
        "shares",
        "create",
        "--body",
        JSON.stringify({ delivery_id: "dlv_fixture", attachment_indices: [0] }),
        "--apply",
        "--json",
      ],
      3,
      "",
      { WATCHPOST_CLIENT_TOKEN: key.token },
    );
    assert.equal(deny.ok, false);
    cmd("keys list");
    cmd("keys revoke", ["--id", key.api_key.id, "--apply"]);
    const fx = "hello from stdin\n";
    const pushed = cmd("push", ["-", "--rule", id, "--name", "stdin.txt", "--apply"], {
      input: fx,
    });
    assert.equal(pushed.deliveries_created, 1);
    const did = pushed.deliveries[0].id;
    cmd("deliveries get", ["--id", did]);
    cmd("deliveries diagnose", ["--id", did]);
    cmd("deliveries retry", ["--id", did, "--dry-run"]);
    cmd("deliveries cancel", ["--id", did, "--dry-run"]);
    for (const op of [
      "deliveries list",
      "events list",
      "audit list",
      "storage stats",
      "storage gc",
      "queue stats",
      "keys list",
      "templates list",
      "sources list",
      "shares list",
    ]) {
      cmd(op, op === "storage gc" ? ["--dry-run"] : []);
    }
    const quick = cmd("quick-share", ["-", "--name", "handoff.txt", "--ttl", "1h", "--apply"], {
      input: fx,
    });
    assert.ok(quick.share_url);
    const share = cmd("shares create", [
      ...body({ delivery_id: did, attachment_indices: [0], label: "Rehearsal" }),
      "--apply",
    ]);
    assert.ok(share.id);
    cmd("shares extend", ["--id", share.id, ...body({ ttl_seconds: 7200 }), "--apply"]);
    cmd("shares revoke", ["--id", share.id, "--apply"]);
    const size = 17 * 1024 * 1024 + 7,
      filename = path.join(temp, "release.bin"),
      file = await open(filename, "w");
    await file.truncate(size);
    await file.close();
    const reserve = await send("uploads", { quick_share: true, filename: "release.bin", size });
    assert.equal(reserve.status, 201);
    const { upload_id } = await reserve.json();
    const prefix = Buffer.alloc(65536);
    const first = await send("uploads/" + upload_id, prefix, "PATCH", {
      "content-type": "application/offset+octet-stream",
      "upload-offset": "0",
    });
    assert.equal(first.status, 204);
    await stop();
    await start(origin, data);
    const head = await send("uploads/" + upload_id, undefined, "HEAD");
    assert.equal(head.headers.get("upload-offset"), String(prefix.length));
    const resumed = cmd("quick-share", [filename, "--resume", upload_id, "--apply"]);
    assert.ok(resumed.share_url);
    const dl = await fetch(new URL(resumed.share_url, origin).href.replace("/share/", "/d/"), {
      headers: { range: "bytes=" + (size - 7) + "-" },
    });
    assert.equal(dl.status, 206);
    assert.equal((await dl.arrayBuffer()).byteLength, 7);
    const re = cmd("quick-share", [filename, "--resume", upload_id, "--apply"]);
    assert.equal(re.id, resumed.id);
    const filePush = cmd("push", [filename, "--rule", id, "--apply"]);
    assert.equal(filePush.deliveries_created, 1);
    for (const [tier, visible, hidden] of [
      ["readonly", "diagnose_delivery", "run_rule"],
      ["operator", "run_rule", "apply_declarative_spec"],
      ["admin", "apply_declarative_spec", "arbitrary_shell"],
    ]) {
      const [list, resources, prompts] = mcp(
        ["mcp", "--url", origin, "--profile", tier],
        [rpc(2, "tools/list"), rpc(3, "resources/list"), rpc(4, "prompts/list")],
      );
      const names = list.result.tools.map((t) => t.name);
      assert.ok(names.includes(visible) && !names.includes(hidden));
      assert.equal(resources.result.resources.length, 3);
      assert.equal(prompts.result.prompts.length, 4);
    }
    // With one long-lived stdio client, assert no write with missing preview; then commit exactly once.
    const proc = spawn(bin, ["mcp", "--url", origin, "--profile", "operator"], {
      cwd: temp,
      env,
      stdio: ["pipe", "pipe", "ignore"],
    });
    const lines = createInterface({ input: proc.stdout })[Symbol.asyncIterator]();
    async function ask(q) {
      proc.stdin.write(JSON.stringify(q) + "\n");
      let timer;
      try {
        return JSON.parse(
          (
            await Promise.race([
              lines.next(),
              new Promise((_, rej) => {
                timer = setTimeout(() => rej(Error("MCP response timed out")), 8000);
              }),
            ])
          ).value,
        );
      } finally {
        clearTimeout(timer);
      }
    }
    try {
      await ask(
        rpc(1, "initialize", {
          protocolVersion: "2025-11-25",
          capabilities: {},
          clientInfo: { name: "smoke", version: "1" },
        }),
      );
      proc.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n');
      const args = { id: quick.id, body: { ttl_seconds: 3600 } },
        call = (i, v) =>
          rpc(i, "tools/call", { name: "extend_share_link", arguments: { ...args, ...v } });
      assert.equal((await ask(call(3, { apply: true }))).result.isError, true);
      const pv = JSON.parse((await ask(call(4, {}))).result.content[0].text);
      assert.ok(pv.revision);
      assert.equal(pv.applied, false);
      const result = await ask(call(5, { apply: true, revision: pv.revision }));
      assert.equal(JSON.parse(result.result.content[0].text).applied, true);
      assert.equal(
        (await ask(call(6, { apply: true, revision: pv.revision }))).result.isError,
        true,
      );
    } finally {
      proc.stdin.end();
      proc.kill();
    }
    const gate = async (c) => {
      const ready = once(sink, "message");
      sink.send(c);
      await ready;
    };
    await gate(503);
    const fail = cmd("push", ["-", "--rule", id, "--name", "service-unavailable.txt"], {
      input: "recoverable fixture",
    }).deliveries[0].id;
    for (let i = 0; i < 100; i++) {
      if (cmd("deliveries get", ["--id", fail]).delivery.status === "failed") break;
      await sleep(120);
    }
    const dx = cmd("deliveries diagnose", ["--id", fail]);
    assert.equal(dx.status, "failed");
    assert.ok(dx.error_code && dx.attempts.length > 0);
    await gate(200);
    const sel = { ids: [fail] };
    const prev = cmd("deliveries bulk-retry", body(sel));
    assert.deepEqual(prev.ids, [fail]);
    const retry = cmd("deliveries bulk-retry", [
      ...body(sel),
      "--plan-hash",
      prev.plan_hash,
      "--apply",
    ]);
    assert.deepEqual(retry.changed, [fail]);
    for (let i = 0; i < 100; i++) {
      if (cmd("deliveries get", ["--id", fail]).delivery.status === "succeeded") break;
      await sleep(120);
    }
    assert.equal(cmd("deliveries get", ["--id", fail]).delivery.status, "succeeded");
    const check = cmd("doctor", ["--sqlite-check"]);
    assert.ok(check.checks.some((x) => x.check === "sqlite_quick_check" && x.level === "pass"));
    assert.equal(cmd("logout", ["--apply"]).applied, true);
    console.log(
      "PASS: isolated CLI context, full resource matrix, stdin and 17 MiB resumable transfer across restart, declarative CAS + redacted export, 3 MCP tiers + one-use approval, injected HTTP 503 and recovered delivery.",
    );
  } finally {
    sink.kill();
  }
}
