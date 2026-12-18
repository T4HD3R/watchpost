import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const webDir = path.resolve(__dirname, "..");
const srcDir = path.join(webDir, "dist");
const targetDir = path.resolve(webDir, "..", "internal", "webui", "dist");

if (!fs.existsSync(srcDir)) {
  throw new Error(`Expected Vite build output at ${srcDir}`);
}

fs.mkdirSync(targetDir, { recursive: true });
for (const entry of fs.readdirSync(targetDir)) {
  if (entry === ".gitkeep") continue;
  fs.rmSync(path.join(targetDir, entry), { recursive: true, force: true });
}

fs.cpSync(srcDir, targetDir, { recursive: true });
if (!fs.existsSync(path.join(targetDir, ".gitkeep"))) {
  fs.writeFileSync(path.join(targetDir, ".gitkeep"), "");
}
console.log(`Synced web/dist -> ${path.relative(path.resolve(webDir, ".."), targetDir)}`);
