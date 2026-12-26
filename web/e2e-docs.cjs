// Real Chromium checks against the output of pnpm --dir docs build.
const { chromium } = require("@playwright/test");
const http = require("node:http"),
  fs = require("node:fs"),
  path = require("node:path"),
  assert = require("node:assert/strict");
const { once } = require("node:events");
(async () => {
  const baseline = Boolean(process.env.WATCHPOST_MAIN_BASELINE_DIR);
  const root = baseline
      ? path.resolve(process.env.WATCHPOST_MAIN_BASELINE_DIR)
      : path.resolve(__dirname, "../docs/.vitepress/dist"),
    base = "/watchpost/";
  const srv = http.createServer((req, res) => {
    const url = new URL(req.url, "http://localhost");
    if (!url.pathname.startsWith(base)) {
      res.writeHead(404).end();
      return;
    }
    let f = path.join(root, decodeURIComponent(url.pathname.slice(base.length)));
    if (!f.startsWith(root + path.sep) && f !== root) {
      res.writeHead(400).end();
      return;
    }
    if (fs.existsSync(f) && fs.statSync(f).isDirectory()) f = path.join(f, "index.html");
    else if (!fs.existsSync(f)) f += ".html";
    if (!fs.existsSync(f)) {
      res.writeHead(404).end();
      return;
    }
    const types = {
      ".js": "text/javascript",
      ".css": "text/css",
      ".html": "text/html",
      ".svg": "image/svg+xml",
      ".json": "application/json",
      ".woff2": "font/woff2",
    };
    res.setHeader("Content-Type", types[path.extname(f)] || "application/octet-stream");
    fs.createReadStream(f).pipe(res);
  });
  srv.listen(0, "127.0.0.1");
  await once(srv, "listening");
  let browser;
  try {
    browser = await chromium.launch({
      executablePath: process.env.PLAYWRIGHT_EXECUTABLE_PATH || undefined,
      args: ["--no-sandbox"],
    });
    for (const width of [1600, 390])
      for (const theme of ["light", "dark"])
        for (const locale of ["en", "zh"]) {
          const height = width === 390 ? 844 : 900,
            zh = locale === "zh";
          const page = await browser.newPage({ viewport: { width, height }, colorScheme: theme });
          const errs = [];
          page.on("pageerror", (e) => errs.push(e.message));
          const origin = "http://127.0.0.1:" + srv.address().port + base;
          await page.goto(origin + (zh ? "zh/" : ""), { waitUntil: "networkidle" });
          if (baseline) {
            for (const selector of [
              ".wp-release-line",
              ".wp-trace-frame",
              ".wp-console-showcase",
              ".wp-feature-grid",
              ".wp-eco-wrap",
            ]) {
              assert.ok(await page.locator(selector).first().isVisible());
            }
            if (!process.env.WATCHPOST_SCREENSHOT_DIR)
              throw Error("Set a screenshot destination for baseline comparisons");
            fs.mkdirSync(process.env.WATCHPOST_SCREENSHOT_DIR, { recursive: true });
            await page.screenshot({
              path: path.join(
                process.env.WATCHPOST_SCREENSHOT_DIR,
                "main-" + locale + "-" + theme + "-" + width + ".png",
              ),
            });
            await page.close();
            continue;
          }
          for (const selector of [
            ".wp-release-line",
            ".wp-trace-frame",
            ".wp-console-showcase",
            ".wp-feature-grid",
            ".wp-eco-wrap",
            ".wp-workbench",
          ]) {
            const el = page.locator(selector).first();
            await el.scrollIntoViewIfNeeded();
            assert.ok(await el.isVisible(), selector + " not rendered at " + width);
          }
          for (const selector of [".wp-workbench", ".wp-console-showcase"]) {
            const tabs = page.locator(selector + " [role=tab]");
            await tabs.first().focus();
            await page.keyboard.press("ArrowRight");
            assert.equal(await tabs.nth(1).getAttribute("aria-selected"), "true");
            await page.keyboard.press("Home");
            assert.equal(await tabs.first().getAttribute("aria-selected"), "true");
          }
          const gallery = page.locator(".wp-console-showcase [role=tab]");
          for (let i = 0; i < (await gallery.count()); i++) {
            await gallery.nth(i).click();
            const shot = page.locator(".wp-console-viewport img:visible").first();
            await shot.evaluate((x) => x.decode());
            assert.ok(await shot.evaluate((x) => x.naturalWidth >= 1200));
          }
          await gallery.first().click();
          const screens = page.locator(".wp-console-viewport img:visible");
          assert.ok(await screens.count());
          await screens.first().evaluate((img) => img.decode());
          assert.ok(await screens.evaluateAll((nodes) => nodes.every((n) => n.naturalWidth > 0)));
          assert.equal(
            await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1),
            true,
            "homepage overflow " + locale + " " + width,
          );
          if (process.env.WATCHPOST_SCREENSHOT_DIR) {
            fs.mkdirSync(process.env.WATCHPOST_SCREENSHOT_DIR, { recursive: true });
            await page.evaluate(() => window.scrollTo(0, 0));
            await page.screenshot({
              path: path.join(
                process.env.WATCHPOST_SCREENSHOT_DIR,
                "docs-" + locale + "-" + theme + "-" + width + ".png",
              ),
            });
          }
          await page
            .getByRole("link", { name: zh ? "恢复手册" : "Recovery runbook", exact: true })
            .click();
          await page
            .getByRole("heading", { name: zh ? "离线备份与恢复" : /back up and recover/i })
            .waitFor();
          assert.equal(
            await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1),
            true,
          );
          await page
            .getByRole("button", { name: /搜索|Search/ })
            .first()
            .click();
          const search = page.getByRole("searchbox").or(page.locator("#localsearch-input"));
          await search.first().fill(zh ? "备份" : "backup");
          await page.locator(".VPLocalSearchBox .result").first().waitFor({ timeout: 8000 });
          await page.keyboard.press("Escape");
          await page.goto(origin + (zh ? "zh/" : "") + "channels/overview", {
            waitUntil: "networkidle",
          });
          const icons = page.locator(".wp-channel-strip img:visible");
          assert.ok((await icons.count()) >= 12);
          assert.ok(
            await icons.evaluateAll((nodes) =>
              nodes.every((n) => n.complete && n.naturalWidth > 0),
            ),
            "channel icon missing",
          );
          await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
          const langRoot = origin + (zh ? "zh/" : "");
          await page.goto(langRoot + "guide/installation");
          const cfg = page.locator(".cfg");
          await cfg.locator("select").first().selectOption("systemd");
          await cfg.locator("select").nth(1).selectOption("nginx");
          assert.match(await cfg.locator("pre").innerText(), /Type=notify/);
          assert.match(await cfg.locator("pre").innerText(), /proxy_request_buffering off/);
          await cfg.locator("input").first().fill("not a domain");
          assert.ok(await cfg.getByRole("alert").isVisible());
          await cfg.locator("input").first().fill("files.example.org");
          await page
            .getByRole("button", { name: zh ? "复制本页 Markdown" : "Copy page Markdown" })
            .click();
          const original = fs.readFileSync(
            path.join(root, "manual", zh ? "zh/guide/installation.md" : "guide/installation.md"),
            "utf8",
          );
          await page.waitForFunction(
            async (text) => (await navigator.clipboard.readText()) === text,
            original,
            { timeout: 8000 },
          );
          assert.equal(await page.evaluate(() => navigator.clipboard.readText()), original);
          await page
            .getByRole("button", { name: zh ? "复制 AI 提示词" : "Copy AI prompt" })
            .click();
          await page.waitForFunction(
            async (text) => {
              const c = await navigator.clipboard.readText();
              return c.length > text.length && c.endsWith(text);
            },
            original,
            { timeout: 8000 },
          );
          await page.goto(langRoot + "api/error-codes");
          const ex = page.locator(".ex");
          await ex.locator("input").fill("ERR_ATTACHMENT_MISSING");
          assert.equal(await ex.locator("details").count(), 1);
          await ex.locator("summary").click();
          assert.ok(await ex.locator("details p").first().isVisible());
          assert.deepEqual(errs, []);
          await page.close();
        }
    // Every article, not just one manual page, must copy the exact version it displays.
    if (!baseline) {
      const page = await browser.newPage();
      await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
      const docs = path.join(root, "manual");
      const files = fs
        .readdirSync(docs, { recursive: true })
        .filter(
          (rel) =>
            rel.endsWith(".md") &&
            !rel.startsWith("repository" + path.sep) &&
            !/(^|[\\/])index\.md$/.test(rel),
        )
        .sort();
      assert.ok(files.length >= 50);
      for (const rel of files) {
        const zh = rel.startsWith("zh" + path.sep);
        const url =
          "http://127.0.0.1:" +
          srv.address().port +
          base +
          rel.replaceAll(path.sep, "/").replace(/\.md$/, "");
        const original = fs.readFileSync(path.join(docs, rel), "utf8");
        await page.goto(url, { waitUntil: "domcontentloaded" });
        await page
          .getByRole("button", { name: zh ? "复制本页 Markdown" : "Copy page Markdown" })
          .click();
        await page.waitForFunction(
          async (src) => (await navigator.clipboard.readText()) === src,
          original,
          { timeout: 8000 },
        );
        await page.getByRole("button", { name: zh ? "复制 AI 提示词" : "Copy AI prompt" }).click();
        await page.waitForFunction(
          async (src) => {
            const v = await navigator.clipboard.readText();
            return v.length > src.length && v.endsWith(src);
          },
          original,
          { timeout: 8000 },
        );
      }
      console.log(
        "PASS: both clipboard actions byte-verified on all " + files.length + " articles.",
      );
      await page.close();
    }
    console.log(
      "PASS: English/Chinese × dark/light × 1600/390px visual and keyboard matrix for the selected static build.",
    );
  } finally {
    if (browser) await browser.close();
    await new Promise((r) => srv.close(r));
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
