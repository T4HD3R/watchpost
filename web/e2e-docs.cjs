// Real Chromium checks against the output of pnpm --dir docs build.
const { chromium } = require("@playwright/test");
const http = require("node:http"),
  fs = require("node:fs"),
  path = require("node:path"),
  assert = require("node:assert/strict");
const { once } = require("node:events");
(async () => {
  const root = path.resolve(__dirname, "../docs/.vitepress/dist"),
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
    for (const [width, height, theme] of [
      [1280, 850, "light"],
      [390, 844, "dark"],
    ]) {
      const page = await browser.newPage({ viewport: { width, height }, colorScheme: theme });
      const errs = [];
      page.on("pageerror", (x) => errs.push(x.message));
      const origin = "http://127.0.0.1:" + srv.address().port + base;
      await page.goto(origin + "zh/", { waitUntil: "networkidle" });
      await page.locator("h1#watchpost").waitFor();
      await page.getByRole("link", { name: "恢复手册", exact: true }).click();
      await page.getByRole("heading", { name: "离线备份与恢复" }).waitFor();
      assert.equal(
        await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1),
        true,
      );
      await page
        .getByRole("button", { name: /搜索|Search/ })
        .first()
        .click();
      const search = page.getByRole("searchbox").or(page.locator("#localsearch-input"));
      await search.first().fill("备份");
      await page.locator(".VPLocalSearchBox .result").first().waitFor({ timeout: 8000 });
      await page.keyboard.press("Escape");
      await page.goto(origin + "zh/channels/overview", { waitUntil: "networkidle" });
      const icons = page.locator(".wp-channel-strip img:visible");
      assert.ok((await icons.count()) >= 12);
      assert.ok(
        await icons.evaluateAll((nodes) => nodes.every((n) => n.complete && n.naturalWidth > 0)),
        "channel icon missing",
      );
      assert.deepEqual(errs, []);
      await page.close();
    }
    console.log(
      "PASS: built docs search, navigation and overflow on desktop/light and mobile/dark in Chromium.",
    );
  } finally {
    if (browser) await browser.close();
    await new Promise((r) => srv.close(r));
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
