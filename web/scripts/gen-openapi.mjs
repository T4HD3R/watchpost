import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const webDir = path.resolve(__dirname, "..");
const repoRoot = path.resolve(webDir, "..");
const openApiPath = path.join(webDir, "openapi.json");
const schemaOut = path.join(webDir, "src", "api", "schema.d.ts");

console.log("Exporting OpenAPI 3.1 schema from Go Huma server...");
const raw = execFileSync("go", ["run", "./cmd/watchpost", "openapi"], {
  cwd: repoRoot,
  encoding: "utf8",
  maxBuffer: 20 * 1024 * 1024,
});
fs.writeFileSync(openApiPath, raw, "utf8");

fs.mkdirSync(path.dirname(schemaOut), { recursive: true });
const cliPath = path.join(webDir, "node_modules", "openapi-typescript", "bin", "cli.js");

console.log("Generating TypeScript contract via openapi-typescript...");
execFileSync(process.execPath, [cliPath, openApiPath, "-o", schemaOut], {
  cwd: webDir,
  stdio: "inherit",
});
console.log(`Updated ${path.relative(repoRoot, schemaOut)}`);
