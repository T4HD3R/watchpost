import { type ChildProcess, spawn, spawnSync } from "node:child_process";
import fs from "node:fs";
import { verifyGateway } from "./gateway";
import http from "node:http";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { expect, type Page, test } from "@playwright/test";

async function findFreePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.unref();
    srv.on("error", reject);
    srv.listen(0, "127.0.0.1", () => {
      const addr = srv.address();
      if (!addr || typeof addr === "string") {
        srv.close();
        reject(new Error("failed to allocate ephemeral port"));
        return;
      }
      const { port } = addr;
      srv.close(() => resolve(port));
    });
  });
}

async function waitForHealth(baseURL: string, timeoutMs = 15_000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(`${baseURL}/healthz`);
      if (res.ok) return;
    } catch {
      // retry until ready
    }
    await new Promise((r) => setTimeout(r, 150));
  }
  throw new Error(`Watchpost server at ${baseURL} did not become healthy within ${timeoutMs}ms`);
}

async function selectOption(page: Page, triggerSelector: string, optionLabel: string | RegExp) {
  await page.locator(triggerSelector).click();
  await page.getByRole("option", { name: optionLabel }).first().click();
}

interface CapturedSinkRequest {
  method: string;
  path: string;
  body: string;
}

test.describe("Watchpost v1.0 Single-Binary True-UI Smoke E2E", () => {
  let tmpRoot = "";
  let dataDir = "";
  let watchDir = "";
  let sinkServer: http.Server | null = null;
  let sinkPort = 0;
  let rehearsalFault = true;
  let wpProc: ChildProcess | null = null;
  let baseURL = "";
  const sinkRequests: CapturedSinkRequest[] = [];

  test.beforeAll(async () => {
    tmpRoot = fs.mkdtempSync(path.join(os.tmpdir(), "watchpost-pw-e2e-"));
    dataDir = path.join(tmpRoot, "data");
    watchDir = path.join(tmpRoot, "watch");
    fs.mkdirSync(dataDir, { recursive: true });
    fs.mkdirSync(path.join(watchDir, "reports"), { recursive: true });
    fs.writeFileSync(
      path.join(watchDir, "reports", "sample-sales.csv"),
      "date,amount\n2026-12-13,42000\n",
      "utf8",
    );

    // Local mock sink for S3 + Feishu
    sinkServer = http.createServer(async (req, res) => {
      const chunks: Buffer[] = [];
      for await (const chunk of req) {
        chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk));
      }
      const body = Buffer.concat(chunks).toString("utf8");
      const reqPath = new URL(req.url || "/", "http://127.0.0.1").pathname;
      sinkRequests.push({ method: req.method || "GET", path: reqPath, body });

      if (reqPath === "/recovery-fixture") {
        res.writeHead(rehearsalFault ? 503 : 200, { "content-type": "application/json" });
        res.end(JSON.stringify({ ok: !rehearsalFault }));
        return;
      }
      if (reqPath.startsWith("/s3/")) {
        res.writeHead(200, { etag: '"e2e-etag"' });
        res.end();
        return;
      }
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify({ code: 0, msg: "ok" }));
    });

    await new Promise<void>((resolve) => {
      sinkServer?.listen(0, "127.0.0.1", () => resolve());
    });
    const sinkAddr = sinkServer.address();
    if (!sinkAddr || typeof sinkAddr === "string") {
      throw new Error("failed to bind mock sink server");
    }
    sinkPort = sinkAddr.port;

    const wpPort = await findFreePort();
    baseURL = `http://127.0.0.1:${wpPort}`;
    const binDir = path.resolve(import.meta.dirname, "../../bin");
    const candidates = process.env.WATCHPOST_BIN
      ? [path.resolve(process.env.WATCHPOST_BIN)]
      : process.platform === "win32"
        ? [path.join(binDir, "watchpost.exe"), path.join(binDir, "watchpost")]
        : [path.join(binDir, "watchpost"), path.join(binDir, "watchpost.exe")];
    const binaryPath = candidates.find((p) => fs.existsSync(p));
    if (!binaryPath) {
      throw new Error(
        `Compiled binary not found (checked: ${candidates.join(", ")}). Run 'node scripts/build.mjs' or 'make build' first.`,
      );
    }

    wpProc = spawn(
      binaryPath,
      ["serve", "-addr", `127.0.0.1:${wpPort}`, "-data-dir", dataDir, "-watch-root", watchDir],
      {
        env: {
          ...process.env,
          WATCHPOST_WEBHOOK_ALLOW_PRIVATE: "true",
          WATCHPOST_WEB_ORIGIN: baseURL,
          WATCHPOST_WATCHER_SETTLE_SECONDS: "1",
        },
        stdio: "pipe",
      },
    );

    // Consume service logs during the full gallery run. A full stderr pipe stalls HTTP handlers.
    wpProc.stdout?.resume();
    wpProc.stderr?.resume();
    await waitForHealth(baseURL);
  });

  test.afterAll(async () => {
    if (wpProc) {
      const proc = wpProc;
      wpProc = null;
      const exited = new Promise<void>((resolve) => {
        if (proc.exitCode !== null || proc.killed) {
          resolve();
          return;
        }
        proc.once("exit", () => resolve());
      });
      proc.kill(process.platform === "win32" ? undefined : "SIGTERM");
      await Promise.race([exited, new Promise((r) => setTimeout(r, 3_000))]);
      if (proc.exitCode === null) {
        proc.kill("SIGKILL");
        await Promise.race([exited, new Promise((r) => setTimeout(r, 1_000))]);
      }
    }
    if (sinkServer) {
      await new Promise<void>((resolve) => sinkServer?.close(() => resolve()));
      sinkServer = null;
    }
    if (tmpRoot && fs.existsSync(tmpRoot)) {
      fs.rmSync(tmpRoot, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 });
    }
  });

  test("Full real-UI flow: Setup -> Theme/Locale -> Templates -> WatchSource -> Channels -> Two-Stage Rule -> RuleRunModal -> Scoped Ingest Key -> Download", async ({
    page,
  }) => {
    test.setTimeout(240000);
    const pageErrors: string[] = [];
    const consoleErrors: string[] = [];
    let allowTransientPreview400 = false;
    page.on("pageerror", (err) => pageErrors.push(err.message));
    page.on("console", (msg) => {
      if (msg.type() === "error") {
        const text = msg.text();
        if (
          allowTransientPreview400 &&
          text.includes("the server responded with a status of 400")
        ) {
          return;
        }
        consoleErrors.push(text);
      }
    });

    // 1. Setup initial admin account via /setup UI form
    await page.goto(baseURL);
    await expect(page).toHaveURL(/\/setup$/);
    await page.fill('input[name="username"]', "admin");
    await page.fill('input[name="email"]', "admin@example.com");
    await page.fill('input[name="password"]', "WatchpostE2E123!");
    await page.fill('input[name="confirm_password"]', "WatchpostE2E123!");
    await page.getByRole("button", { name: "Create account" }).click();

    await expect(page).toHaveURL(`${baseURL}/`);
    await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();

    // 2. Toggle BOTH language (en -> zh-CN) AND theme (Dark <-> Light) via real UI menus
    await page.getByRole("button", { name: "Account menu" }).click();
    await page.getByRole("menuitem", { name: "Language" }).hover();
    await page.getByText("简体中文", { exact: true }).click();
    await expect(page.getByRole("heading", { name: "仪表盘" })).toBeVisible();

    await page.getByRole("menuitem", { name: "外观" }).hover();
    await page.getByRole("menuitemradio", { name: "深色" }).click();
    await expect
      .poll(() => page.evaluate(() => document.documentElement.classList.contains("dark")))
      .toBe(true);

    await page.getByRole("menuitem", { name: "外观" }).hover();
    await page.getByRole("menuitemradio", { name: "浅色" }).click();
    await expect
      .poll(() => page.evaluate(() => document.documentElement.classList.contains("dark")))
      .toBe(false);

    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");

    // 3. Visit /studio and verify clean redirect to /templates
    await page.goto(`${baseURL}/studio`);
    await expect(page).toHaveURL(`${baseURL}/templates`);

    // 4. Create an IM template via real /templates UI
    await page.getByRole("button", { name: /即时通讯/ }).click();
    await page.getByRole("button", { name: "创建模板" }).first().click();
    await expect(page).toHaveURL(/\/templates\/new\?category=im$/);

    await page.locator("#tpl-name").fill("E2E IM Card");

    // Verify Tone dropdown options are localized (zero raw templates.tones.* keys)
    await page.locator("#im-card-tone").click();
    const toneListboxText = await page.getByRole("listbox").innerText();
    expect(toneListboxText).not.toContain("templates.tones.");
    expect(toneListboxText).toContain("中性 / 信息");
    await page.getByRole("option", { name: "成功" }).click();

    // Switch IM preview platform tabs
    await page.getByRole("button", { name: "飞书", exact: true }).click();
    await page.getByRole("button", { name: "Slack", exact: true }).click();
    await page.getByRole("button", { name: "飞书", exact: true }).click();

    // Type "{{" in VariableTextField and mouse-click file.name, asserting single insertion.
    // Debounced live preview (220ms) may legitimately return 400 ERR_TEMPLATE_SYNTAX while "{{" is unclosed.
    const subjectInput = page.locator("#tpl-subject");
    allowTransientPreview400 = true;
    await subjectInput.click();
    await subjectInput.fill("E2E Report {{");
    await page.getByRole("option", { name: /file\.name/ }).click();
    await expect(subjectInput).toHaveValue("E2E Report {{ file.name }}");
    await page.waitForTimeout(300);
    allowTransientPreview400 = false;

    await page.getByRole("button", { name: "创建模板" }).click();
    await expect(page).toHaveURL(/\/templates\/tpl_/);

    // 5. Create Watch Folder ("E2E Reports") via /watch-sources UI dialog + live preview-match
    await page.goto(`${baseURL}/watch-sources`);
    await page.getByRole("button", { name: "添加目录" }).first().click();
    await page.getByPlaceholder("例如：财务导出目录").fill("E2E Reports");
    await page.getByPlaceholder("./watch/reports").fill(path.join(watchDir, "reports"));
    await page.getByRole("button", { name: "测试匹配" }).click();
    await expect(page.getByText("sample-sales.csv")).toBeVisible();
    await page.getByRole("dialog").getByRole("button", { name: "添加目录" }).click();
    await expect(page.getByText("E2E Reports")).toBeVisible();

    // 6. Create "E2E S3" (with force_path_style ON) and "E2E Feishu" channels via /channels UI drawer
    const sinkUrl = `http://127.0.0.1:${sinkPort}`;
    await page.goto(`${baseURL}/channels`);

    // 6a. E2E S3 channel
    await page.getByRole("button", { name: "添加渠道" }).first().click();
    await page.locator("#ch-name").fill("E2E S3");
    await selectOption(page, "#ch-driver", /S3 兼容存储/);
    await page.locator("#ch-cfg-bucket").fill("e2e-bucket");
    await page.locator("#ch-cfg-region").fill("us-east-1");
    await page.locator("#ch-cfg-access_key_id").fill("AKIA_E2E");
    await page.locator("#ch-cfg-secret_access_key").fill("SECRET_E2E");
    await page.getByRole("dialog").getByRole("button", { name: "更多选项" }).click();
    await page.locator("#ch-cfg-endpoint").fill(`${sinkUrl}/s3`);
    const pathStyleSwitch = page
      .getByRole("dialog")
      .getByRole("switch", { name: "强制使用 Path-Style URL" });
    await pathStyleSwitch.click();
    await expect(pathStyleSwitch).toHaveAttribute("aria-checked", "true");
    await page.getByRole("dialog").getByRole("button", { name: "添加渠道" }).click();
    await expect(page.getByText("E2E S3")).toBeVisible();

    // 6b. E2E Feishu channel
    await page.getByRole("button", { name: "添加渠道" }).first().click();
    await page.locator("#ch-name").fill("E2E Feishu");
    await selectOption(page, "#ch-driver", /飞书/);
    await page.locator("#ch-cfg-webhook_url").fill(`${sinkUrl}/feishu`);
    await page.getByRole("dialog").getByRole("button", { name: "添加渠道" }).click();
    await expect(page.getByText("E2E Feishu")).toBeVisible();

    // 7. Create "E2E Two-Stage Rule" via /rules -> RuleEditorModal UI drawer
    await page.goto(`${baseURL}/rules`);
    await page.getByRole("button", { name: "新建规则" }).first().click();
    await page.locator("#rule-name").fill("E2E Two-Stage Rule");
    await selectOption(page, "#rule-ws", /E2E Reports/);
    await page.locator("#rule-pattern").fill("*.csv");

    // Action #1: S3 storage + inline S3 key preview
    await selectOption(page, "#act-ch-0", /E2E S3/);
    await page.locator("#act-s3-key-0").fill("e2e/{YYYY}/{MM}/{file.name}");
    await expect(page.getByRole("dialog")).toContainText("s3://e2e-bucket/e2e/");

    // Action #2: Feishu IM + saved IM template
    await page.getByRole("dialog").getByRole("button", { name: "添加动作" }).click();
    await selectOption(page, "#act-ch-1", /E2E Feishu/);
    await selectOption(page, "#act-tpl-1", /E2E IM Card/);

    // Assert Two-Stage Store -> Notify banner appears before saving
    await expect(
      page.getByText("两阶段流水线：阶段 1 先上传至 S3 并生成下载链接，阶段 2 再携链接发送通知。"),
    ).toBeVisible();

    const createRuleResponsePromise = page.waitForResponse(
      (res) => res.url().endsWith("/api/v1/rules") && res.request().method() === "POST",
    );
    await page.getByRole("dialog").getByRole("button", { name: "新建规则" }).click();
    const createRuleRes = await createRuleResponsePromise;
    expect(createRuleRes.ok()).toBe(true);
    const createdRule = (await createRuleRes.json()) as { id: string };
    const ruleId = createdRule.id;
    expect(ruleId).toBeTruthy();
    await expect(page.getByText("E2E Two-Stage Rule")).toBeVisible();

    // 8. Open RuleRunModal from /rules, verify empty-upload guard, then upload CSV via UI modal
    await page
      .getByRole("button", { name: /E2E Two-Stage Rule/ })
      .first()
      .click();
    await page.getByRole("dialog").getByRole("button", { name: "上传本地文件" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "立即发送" }).click();
    await expect(page.getByRole("dialog").getByText("请先选择要上传的本地文件。")).toBeVisible();

    const uiCsvPath = path.join(tmpRoot, "ui-upload.csv");
    fs.writeFileSync(uiCsvPath, "col1,col2\nui,200\n", "utf8");
    await page.getByRole("dialog").locator('input[type="file"]').setInputFiles(uiCsvPath);
    await page.getByRole("dialog").getByRole("button", { name: "立即发送" }).click();

    await expect
      .poll(
        () =>
          sinkRequests.some((r) => r.method === "PUT" && r.path.endsWith("/ui-upload.csv")) &&
          sinkRequests.some(
            (r) =>
              r.method === "POST" && r.path === "/feishu" && r.body.includes("X-Amz-Signature"),
          ),
        { timeout: 15_000 },
      )
      .toBe(true);

    // 9. Create Scoped Ingest-Only API Key (wpk_...) via /settings -> API 密钥 UI dialog
    await page.goto(`${baseURL}/settings`);
    await page.getByRole("button", { name: "API 密钥" }).click();
    await page.getByRole("button", { name: "新建 API 密钥" }).first().click();
    const keyDialog = page.getByRole("dialog");
    await keyDialog.locator("#apikey-name").fill("E2E Scoped Key");
    await keyDialog.getByRole("checkbox").first().click();
    await keyDialog.getByRole("button", { name: "新建 API 密钥" }).click();

    await expect(page.getByRole("dialog")).toContainText(/wpk_[A-Za-z0-9_-]+/);
    const secretText = await page.getByRole("dialog").innerText();
    const keyMatch = secretText.match(/wpk_[A-Za-z0-9_-]+/);
    expect(keyMatch).not.toBeNull();
    const apiKey = keyMatch![0];

    // Verify ingest_only enforcement: management API GET /api/v1/rules -> 403
    const forbiddenRes = await fetch(`${baseURL}/api/v1/rules`, {
      headers: { authorization: `Bearer ${apiKey}` },
    });
    expect(forbiddenRes.status).toBe(403);

    // Push real artifact via external Scoped API Key /ingest -> 200
    const form = new FormData();
    form.append("file", new Blob(["k,v\ne2e,100\n"], { type: "text/csv" }), "e2e-artifact.csv");
    const ingestRes = await fetch(`${baseURL}/api/v1/rules/${ruleId}/ingest`, {
      method: "POST",
      headers: {
        authorization: `Bearer ${apiKey}`,
        "idempotency-key": "pw-e2e-001",
      },
      body: form,
    });
    expect(ingestRes.status).toBe(200);
    const ingestData = (await ingestRes.json()) as {
      deliveries: Array<{ id: string; channel_driver: string; stage: number }>;
    };
    expect(ingestData.deliveries).toHaveLength(2);
    const feishuDelivery = ingestData.deliveries.find((d) => d.channel_driver === "feishu")!;
    expect(feishuDelivery.stage).toBe(2);

    await expect
      .poll(
        () =>
          sinkRequests.some((r) => r.method === "PUT" && r.path.endsWith("/e2e-artifact.csv")) &&
          sinkRequests.filter(
            (r) =>
              r.method === "POST" && r.path === "/feishu" && r.body.includes("X-Amz-Signature"),
          ).length >= 2,
        { timeout: 15_000 },
      )
      .toBe(true);

    // 10. Open Delivery Detail, verify Stage 2 badge, and trigger real UI Download button
    await page.goto(`${baseURL}/deliveries/${feishuDelivery.id}`);
    await expect(page.getByRole("heading", { name: "E2E Two-Stage Rule" })).toBeVisible();
    await expect(page.getByText("阶段 2 · 通知发送")).toBeVisible();

    await page.getByRole("tab", { name: /附件/ }).click();
    const downloadPromise = page.waitForEvent("download");
    await page.getByRole("button", { name: "下载", exact: true }).first().click();
    const download = await downloadPromise;
    expect(download.suggestedFilename()).toBe("e2e-artifact.csv");
    const downloadedPath = await download.path();
    expect(downloadedPath).toBeTruthy();
    expect(fs.readFileSync(downloadedPath!, "utf8").trim()).toBe("k,v\ne2e,100");

    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByRole("button", { name: "签发链接", exact: true }).first().click();
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.getByRole("dialog").getByRole("button", { name: "签发链接", exact: true }).click();
    const recipientPath = await page
      .getByRole("link", { name: "打开交付页" })
      .first()
      .getAttribute("href");
    expect(recipientPath).toBeTruthy();
    const recipient = await page.context().newPage();
    await recipient.goto(new URL(recipientPath!, baseURL).href);
    await expect(
      recipient.getByRole("heading", { name: "e2e-artifact.csv", level: 1 }),
    ).toBeVisible();
    for (const colorScheme of ["light", "dark"] as const) {
      await recipient.emulateMedia({ colorScheme });
      await expect(recipient.locator("a[download]").first()).toBeVisible();
      expect(
        await recipient.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
      ).toBe(true);
    }
    const direct = await recipient.locator("a[download]").first().getAttribute("href");
    const segment = await fetch(new URL(direct!, baseURL), { headers: { range: "bytes=0-2" } });
    expect(segment.status).toBe(206);
    expect(await segment.text()).toBe("k,v");
    await recipient.close();

    // Real operator-scoped CLI and MCP writes: preview is side-effect-free; only apply issues a URL.
    const operator = await page.evaluate(() => localStorage.getItem("watchpost-session-token"));
    const keyReply = await fetch(baseURL + "/api/v1/api-keys", {
      method: "POST",
      headers: { "content-type": "application/json", authorization: "Bearer " + operator },
      body: JSON.stringify({
        name: "E2E link issuer",
        role: "operator",
        allowed_rule_ids: [ruleId],
        ingest_only: false,
      }),
    });
    expect(keyReply.status).toBeLessThan(300);
    const scoped = (await keyReply.json()).token;
    const binary =
      process.env.WATCHPOST_BIN || path.resolve(import.meta.dirname, "../../bin/watchpost");
    const runOps = (args: string[], input?: string) => {
      const result = spawnSync(binary, args, {
        env: { ...process.env, WATCHPOST_CLIENT_TOKEN: scoped },
        input,
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.status).toBe(0);
      return result.stdout;
    };
    const cliPreview = JSON.parse(
      runOps(["share", "--url", baseURL, "--delivery", feishuDelivery.id, "--dry-run", "--json"]),
    );
    expect(cliPreview.result.applied).toBe(false);
    expect(cliPreview.result.share_url).toBeUndefined();
    const mcpInput =
      [
        {
          jsonrpc: "2.0",
          id: 1,
          method: "initialize",
          params: {
            protocolVersion: "2025-11-25",
            capabilities: {},
            clientInfo: { name: "watchpost-e2e", version: "1" },
          },
        },
        { jsonrpc: "2.0", method: "notifications/initialized" },
        {
          jsonrpc: "2.0",
          id: 2,
          method: "tools/call",
          params: { name: "share", arguments: { delivery: feishuDelivery.id, apply: true } },
        },
      ]
        .map((x) => JSON.stringify(x))
        .join("\n") + "\n";
    const rpc = runOps(["mcp", "--url", baseURL, "--allow-share"], mcpInput)
      .trim()
      .split("\n")
      .map((x) => JSON.parse(x));
    expect(rpc[1].result.isError).toBe(false);
    const mcpLink = JSON.parse(rpc[1].result.content[0].text).share_url;
    expect((await fetch(mcpLink)).status).toBe(200);

    // A 16 MiB retained artifact, downloaded as eight concurrent contiguous 206 responses.
    const mib = 1024 * 1024;
    const body = Buffer.alloc(16 * mib);
    for (let i = 0; i < 16; i++) body.fill(i, i * mib, (i + 1) * mib);
    const pushed = await fetch(baseURL + "/api/v1/rules/" + ruleId + "/ingest", {
      method: "POST",
      headers: {
        authorization: "Bearer " + apiKey,
        "content-type": "application/octet-stream",
        "x-filename": "range-fixture.bin",
        "idempotency-key": "e2e-range-16m",
      },
      body,
    });
    expect(pushed.status).toBe(200);
    const id = (await pushed.json()).deliveries[0].id;
    const issued = JSON.parse(
      runOps(["share", "--url", baseURL, "--delivery", id, "--apply", "--json"]),
    );
    const directURL = issued.result.share_url.replace("/share/", "/d/");
    const pieces = await Promise.all(
      Array.from({ length: 8 }, async (_, i) => {
        const first = i * 2 * mib,
          last = first + 2 * mib - 1;
        const res = await fetch(directURL, { headers: { Range: "bytes=" + first + "-" + last } });
        expect(res.status).toBe(206);
        expect(res.headers.get("content-range")).toBe(
          "bytes " + first + "-" + last + "/" + body.length,
        );
        return Buffer.from(await res.arrayBuffer());
      }),
    );
    expect(Buffer.concat(pieces).equals(body)).toBe(true);

    await verifyGateway(
      page,
      baseURL,
      operator!,
      ruleId,
      "http://127.0.0.1:" + sinkPort + "/recovery-fixture",
      () => {
        rehearsalFault = false;
      },
    );
    // 11. Assert 0 uncaught JS errors and 0 console errors
    expect(pageErrors).toEqual([]);
    expect(consoleErrors).toEqual([]);
  });
});
