import { readFile, writeFile } from "node:fs/promises";
const get = (path) => readFile(new URL(path, import.meta.url), "utf8");
const src = await get("../../internal/domain/errors.go");
const codes = [...src.matchAll(/ErrCode\w+\s*=\s*"(ERR_[A-Z_]+)"/g)].map((m) => m[1]).sort();
const data = codes.map((code) => ({ code }));
for (const [locale, target] of [
  ["en", "../api/error-codes.md"],
  ["zh-CN", "../zh/api/error-codes.md"],
]) {
  const zh = locale === "zh-CN",
    i18n = JSON.parse(await get("../../web/src/i18n/locales/" + locale + ".json"));
  let out = zh
    ? "# 错误码参考\n\n按稳定的 code 分支处理，不要解析本地化 message。"
    : "# Error codes\n\nBranch on the stable code, not localized message text.";
  out += "\n\n<ErrorCodeExplorer />\n";
  out +=
    "\n\n" + (zh ? "| 错误码 | 操作提示 |" : "| Code | Operator message |") + "\n| --- | --- |\n";
  for (const code of codes) {
    data.find((row) => row.code === code)[zh ? "zh" : "en"] = i18n.errors[code];
    if (!i18n.errors[code]) throw Error("Missing " + locale + " " + code);
    out += "| `" + code + "` | " + i18n.errors[code].replaceAll("|", "\\|") + " |\n";
  }
  await writeFile(new URL(target, import.meta.url), out);
}

await writeFile(
  new URL("../.vitepress/theme/components/error-data.json", import.meta.url),
  JSON.stringify(data, null, 2) + "\n",
);
