// Generate release-matched, readable sources alongside the built HTML.
import { readdir, readFile, writeFile, mkdir, copyFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
const root = fileURLToPath(new URL("../", import.meta.url));
const dist = path.join(root, ".vitepress/dist");
const base = (process.env.DOCS_BASE || "/watchpost/").replace(/^\/+|\/+$/g, "");
const origin = "https://t4hd3r.github.io/" + (base ? base + "/" : "");
async function walk(dir) {
  const out = [];
  for (const ent of (await readdir(dir, { withFileTypes: true })).sort((a, b) =>
    a.name.localeCompare(b.name, "en"),
  )) {
    if (ent.name.startsWith(".") || ["node_modules", "public", "scripts"].includes(ent.name))
      continue;
    const p = path.join(dir, ent.name);
    if (ent.isDirectory()) out.push(...(await walk(p)));
    else if (ent.name.endsWith(".md")) out.push(p);
  }
  return out;
}
let index =
  "# Watchpost\n\n> Single-binary, self-hosted file and artifact delivery gateway. Select sources for the installed revision. Endpoint contracts are generated from the server.\n";
let full = "# Watchpost operations manual\n";
const groups = new Map();
for (const filename of [
  ...(await walk(root)),
  path.join(root, "../skills/watchpost-ops/SKILL.md"),
  path.join(root, "../AGENTS.md"),
]) {
  const rel = path
    .relative(root, filename)
    .split(path.sep)
    .join("/")
    .replace(/^\.\.\//, "repository/");
  const body = (await readFile(filename, "utf8"))
    .replace(/^---\r?\n[\s\S]*?\r?\n---\r?\n/, "")
    .trim();
  const title = body.match(/^#\s+(.+)$/m)?.[1] || rel;
  const target = path.join(dist, "manual", rel);
  await mkdir(path.dirname(target), { recursive: true });
  await writeFile(target, body + "\n");
  const grp = rel.startsWith("zh/")
    ? "简体中文"
    : rel.startsWith("repository/")
      ? "Agent operations"
      : "English";
  if (!groups.has(grp)) groups.set(grp, []);
  groups.get(grp).push("- [" + title + "](" + origin + "manual/" + rel + ")");
  full += "\n\n---\n\nSource: " + rel + "\n\n" + body;
}
for (const [group, links] of groups) index += "\n## " + group + "\n\n" + links.join("\n") + "\n";
await writeFile(path.join(dist, "llms.txt"), index);
await writeFile(path.join(dist, "llms-full.txt"), full + "\n");
console.log(
  "Generated machine index and full text for " + [...groups.values()].flat().length + " sources.",
);

// Package the exact client profiles and skill alongside the manual, not links to a moving branch.
const assets = path.join(dist, "operations-kit");
await mkdir(assets, { recursive: true });
for (const client of ["claude-desktop", "cursor", "antigravity"])
  await copyFile(
    path.join(root, "../integrations/mcp", client + ".json"),
    path.join(assets, client + ".json"),
  );
await copyFile(path.join(root, "../skills/watchpost-ops/SKILL.md"), path.join(assets, "SKILL.txt"));
