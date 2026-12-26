import fs from "node:fs";
import path from "node:path";
import { expect, type Page } from "@playwright/test";

// Data, login, keys and files originate only from this test's loopback service.
export async function verifyGateway(
  page: Page,
  base: string,
  token: string,
  rule: string,
  faultURL: string,
  recover: () => void,
) {
  const prefs = async (lang: string, theme: string) => {
    await page.evaluate(
      ([l, t]) => {
        localStorage.setItem("watchpost-locale", l);
        localStorage.setItem("watchpost-color-scheme", t);
        localStorage.setItem("wp-recipient-theme", t);
      },
      [lang, theme],
    );
  };
  await prefs("en", "light");
  await page.goto(base);
  await page.getByRole("button", { name: "Run local rehearsal" }).click();
  await expect(page).toHaveURL(/\/deliveries\/dlv_/);
  await expect(page.getByText("Local rehearsal", { exact: true }).first()).toBeVisible();

  await page.goto(base + "/shares?new=1");
  const dialog = page.getByRole("dialog");
  const payload = Buffer.alloc(17 * 1024 * 1024, 65);
  await dialog
    .locator("input[type=file]")
    .setInputFiles({
      name: "release-bundle.tar",
      mimeType: "application/octet-stream",
      buffer: payload,
    });
  await dialog.getByLabel("Label (optional)").fill("Release handoff");
  await dialog.locator("input[type=password]").fill("local-fixture-only");
  const offsets: number[] = [];
  page.on("response", (r) => {
    if (r.request().method() === "PATCH" && r.url().startsWith(base + "/api/v1/uploads/"))
      offsets.push(Number(r.headers()["upload-offset"]));
  });
  await dialog.getByRole("button", { name: "Issue link", exact: true }).click();
  const recipient = await dialog
    .getByRole("link", { name: "Open recipient page" })
    .getAttribute("href");
  expect(offsets.at(-1)).toBe(payload.length);
  expect(offsets.length).toBeGreaterThan(2);
  const external = await page.context().browser()!.newContext();
  const portal = await external.newPage();
  await portal.goto(recipient! + "?lang=en");
  await expect(portal.getByRole("heading", { name: "Password required" })).toBeVisible();
  expect(await portal.locator("a[download]").count()).toBe(0);
  await portal.locator("#pw").fill("incorrect-fixture");
  await portal.getByRole("button", { name: "Unlock" }).click();
  await expect(portal.getByRole("alert")).toBeVisible();
  await portal.locator("#pw").fill("local-fixture-only");
  await portal.getByRole("button", { name: "Unlock" }).click();
  await expect(portal.getByRole("heading", { name: "Release handoff" })).toBeVisible();
  await portal.getByText(/SHA-256 verification/).click();
  await expect(portal.getByRole("button", { name: "shasum" })).toBeVisible();
  await portal.locator("summary").click();
  await portal.locator("#theme").click();
  expect(await portal.locator("html").getAttribute("data-theme")).toBe("dark");
  await portal.getByRole("link", { name: "中文" }).click();
  await expect(portal.locator("html")).toHaveAttribute("lang", "zh-CN");
  const req = async (endpoint: string, body?: unknown) => {
    const r = await fetch(base + "/api/v1/" + endpoint, {
      method: body ? "POST" : "GET",
      headers: { authorization: "Bearer " + token, "content-type": "application/json" },
      body: body ? JSON.stringify(body) : undefined,
    });
    expect(r.ok, endpoint + ":" + r.status).toBe(true);
    return r.json();
  };
  const fd = new FormData();
  fd.append(
    "policy",
    JSON.stringify({
      apply: true,
      label: "Audit evidence package",
      ttl_seconds: 3600,
      max_downloads: 5,
    }),
  );
  fd.append("file", new Blob(["verified release\n"]), "release-notes.txt");
  fd.append("file", new Blob(["date,files\n2026-12-26,2\n"]), "manifest.csv");
  const created = await fetch(base + "/api/v1/shares", {
    method: "POST",
    headers: { authorization: "Bearer " + token },
    body: fd,
  });
  expect(created.ok).toBe(true);
  const bundle = await created.json();
  await portal.goto(new URL(bundle.share_url, base).href + "?lang=en");
  await expect(portal.getByRole("link", { name: "Download ZIP" })).toBeVisible();
  const down = portal.waitForEvent("download");
  await portal.getByRole("link", { name: "Download ZIP" }).click();
  const file = await (await down).path();
  expect(fs.readFileSync(file!).readUInt32LE()).toBe(0x04034b50);
  await page.goto(base + "/shares");
  const row = page.locator("li").filter({ hasText: "Release handoff" });
  await row.getByRole("button", { name: "Extend validity" }).click();
  await row.getByRole("button", { name: "Confirm", exact: true }).click();
  await row.getByRole("button", { name: "Revoke", exact: true }).click();
  await row.getByRole("button", { name: "Confirm", exact: true }).click();
  await expect(row).toHaveCount(0);
  await portal.goto(recipient! + "?lang=en");
  await expect(
    portal.getByRole("heading", { name: "The sender revoked this link." }),
  ).toBeVisible();

  await page.goto(base + "/settings");
  await page.getByRole("button", { name: "AI & CLI", exact: true }).click();
  await expect(page.getByRole("heading", { name: "AI & CLI" })).toBeVisible();
  await page.getByRole("combobox").filter({ visible: true }).nth(0).selectOption("Cursor");
  await expect(page.getByText(/\.cursor\/mcp.json/)).toBeVisible();
  await page.getByRole("combobox").filter({ visible: true }).nth(1).selectOption("operator");
  const createKey = page.getByRole("button", { name: "Create a 7-day key" });
  await expect(createKey).toBeDisabled();
  await page.getByRole("combobox").filter({ visible: true }).nth(2).selectOption(rule);
  const before = (await req("api-keys")).items.length;
  await createKey.click();
  expect((await req("api-keys")).items.length).toBe(before);
  await page.getByRole("button", { name: /confirm/i }).click();
  await expect.poll(async () => (await req("api-keys")).items.length).toBe(before + 1);
  await page.getByRole("combobox").filter({ visible: true }).nth(1).selectOption("admin");
  expect(await createKey.count()).toBe(0);
  for (const s of ["ops", "integrate"]) {
    const resp = await fetch(base + "/share-assets/skills/" + s + ".md");
    expect(await resp.text()).toBe(
      fs.readFileSync(
        path.resolve(import.meta.dirname, "../../skills/watchpost-" + s + "/SKILL.md"),
        "utf8",
      ),
    );
  }
  const ch = await req("channels", {
    name: "Recovery drill receiver",
    driver: "webhook",
    enabled: true,
    config: { url: faultURL },
  });
  const rr = await req("rules", {
    name: "Recovery drill",
    trigger_kind: "manual",
    enabled: true,
    actions: [
      {
        name: "Local receipt",
        enabled: true,
        channel_id: ch.id,
        retry_policy: { max_attempts: 1 },
      },
    ],
  });
  const enqueue = await fetch(base + "/api/v1/rules/" + rr.id + "/upload/incident.txt", {
    method: "PUT",
    headers: { authorization: "Bearer " + token },
    body: "local incident drill",
  });
  expect(enqueue.ok).toBe(true);
  const failure = (await enqueue.json()).deliveries[0].id;
  await expect
    .poll(async () => (await req("deliveries/" + failure + "/diagnose")).status)
    .toBe("failed");
  await page.goto(base + "/deliveries/" + failure);
  await expect(page.getByRole("heading", { name: "Delivery diagnosis" })).toBeVisible();
  const dx = await req("deliveries/" + failure + "/diagnose");
  expect(dx.error_code).toBeTruthy();
  await page.goto(base + "/deliveries");
  await page.getByRole("textbox", { name: /exact error code/i }).fill(dx.error_code);
  await page.getByRole("button", { name: "Preview retry", exact: true }).click();
  await expect(page.getByText("Eligible deliveries: 1")).toBeVisible();
  expect((await req("deliveries/" + failure + "/diagnose")).status).toBe("failed");
  recover();
  await page.getByRole("button", { name: "Apply to these IDs" }).click();
  await expect
    .poll(async () => (await req("deliveries/" + failure + "/diagnose")).status)
    .toBe("succeeded");
  const assetRoot = process.env.WATCHPOST_GALLERY_DIR,
    proof = process.env.WATCHPOST_SCREENSHOT_DIR;
  const canvas = await external.newPage();
  async function snap(p: Page, slug: string, loc: string, color: string, width: number) {
    const overflow = await p.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1);
    expect(overflow, slug + " at " + width).toBe(false);
    if (!assetRoot && !proof) return;
    await p.evaluate(() => document.fonts.ready);
    const png = await p.screenshot({ animations: "disabled" });
    if (proof) {
      fs.mkdirSync(proof, { recursive: true });
      fs.writeFileSync(
        path.join(proof, slug + "-" + loc + "-" + color + "-" + width + ".png"),
        png,
      );
    }
    if (width === 1600 && assetRoot) {
      const data = await canvas.evaluate(
        async (src) => {
          const im = new Image();
          im.src = src;
          await im.decode();
          const c = document.createElement("canvas");
          c.width = im.width;
          c.height = im.height;
          c.getContext("2d")!.drawImage(im, 0, 0);
          return c.toDataURL("image/webp", 0.85);
        },
        "data:image/png;base64," + png.toString("base64"),
      );
      expect(data.startsWith("data:image/webp;")).toBe(true);
      fs.mkdirSync(assetRoot, { recursive: true });
      fs.writeFileSync(
        path.join(assetRoot, slug + "-" + loc + "-" + color + ".webp"),
        Buffer.from(data.split(",")[1], "base64"),
      );
    }
  }
  for (const width of [1600, 390])
    for (const color of ["light", "dark"] as const)
      for (const loc of ["en", "zh"]) {
        const size = { width, height: width === 390 ? 844 : 900 };
        await page.setViewportSize(size);
        await portal.setViewportSize(size);
        await page.emulateMedia({ colorScheme: color });
        await portal.emulateMedia({ colorScheme: color });
        await prefs(loc === "zh" ? "zh-CN" : "en", color);
        for (const [name, route] of [
          ["dashboard", "/"],
          ["channels", "/channels"],
          ["studio", "/templates"],
          ["deliveries", "/deliveries"],
          ["shares", "/shares"],
          ["agent", "/settings"],
        ]) {
          await page.goto(base + route, { waitUntil: "domcontentloaded" });
          await expect(page.locator("main h1").first()).toBeVisible();
          if (name === "agent") {
            await page.getByRole("button", { name: /AI.*CLI/ }).click();
            await expect(page.getByText("Claude Desktop", { exact: true }).last()).toBeVisible();
          }
          await page.waitForLoadState("networkidle");
          await page.evaluate(() => document.fonts.ready);
          await snap(page, name, loc, color, width);
        }
        await portal.goto(new URL(bundle.share_url, base).href + "?lang=" + loc);
        await portal.evaluate((c) => localStorage.setItem("wp-recipient-theme", c), color);
        await portal.reload();
        await expect(portal.locator("html")).toHaveAttribute("data-theme", color);
        await expect(portal.getByRole("heading", { name: "Audit evidence package" })).toBeVisible();
        await snap(portal, "portal", loc, color, width);
      }
  await external.close();
}
