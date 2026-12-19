#!/usr/bin/env node
/**
 * Syncs docs/public/openapi.json directly from the Go Huma v2 contract:
 *   go run ../cmd/watchpost openapi
 */
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const docsDir = path.resolve(__dirname, "..");
const outPath = path.join(docsDir, "public", "openapi.json");

const raw = execFileSync("go", ["run", "../cmd/watchpost", "openapi"], {
  cwd: docsDir,
  encoding: "utf8",
  maxBuffer: 20 * 1024 * 1024,
});

// Validate JSON before writing so broken builds fail closed.
const parsed = JSON.parse(raw);
const formatted = JSON.stringify(parsed, null, 2) + "\n";

fs.mkdirSync(path.dirname(outPath), { recursive: true });
fs.writeFileSync(outPath, formatted, "utf8");

const pathCount = Object.keys(parsed.paths ?? {}).length;
let opCount = 0;
for (const methods of Object.values(parsed.paths ?? {})) {
  opCount += Object.keys(methods).length;
}
console.log(`Synced ${path.relative(docsDir, outPath)} (${pathCount} paths, ${opCount} operations)`);
