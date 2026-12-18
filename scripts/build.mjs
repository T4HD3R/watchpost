#!/usr/bin/env node
/**
 * Cross-platform Watchpost single-binary build helper (Linux, macOS, Windows).
 * Usage:
 *   node scripts/build.mjs [--go-only] [--ui-only] [--version <ver>] [--output <path>]
 */
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, "..");
const isWin = process.platform === "win32";

const args = process.argv.slice(2);
const goOnly = args.includes("--go-only");
const uiOnly = args.includes("--ui-only");

function readFlag(name) {
  const idx = args.indexOf(name);
  if (idx !== -1 && idx + 1 < args.length) {
    return args[idx + 1];
  }
  return "";
}

const version = readFlag("--version");
const defaultBinary = path.join(repoRoot, "bin", isWin ? "watchpost.exe" : "watchpost");
const outputPath = path.resolve(repoRoot, readFlag("--output") || defaultBinary);

function run(cmd, cmdArgs, extraEnv = {}) {
  const execCmd = isWin && cmd === "pnpm" ? "cmd.exe" : cmd;
  const execArgs = isWin && cmd === "pnpm" ? ["/d", "/s", "/c", "pnpm", ...cmdArgs] : cmdArgs;
  const res = spawnSync(execCmd, execArgs, {
    cwd: repoRoot,
    stdio: "inherit",
    env: { ...process.env, ...extraEnv },
  });
  if (res.error) {
    console.error(`Failed to execute ${cmd}:`, res.error.message);
    process.exit(1);
  }
  if (res.status !== 0) {
    process.exit(res.status ?? 1);
  }
}

if (!goOnly) {
  console.log("Building embedded Web UI...");
  run("pnpm", ["--dir", "web", "build"]);
}

if (!uiOnly) {
  fs.mkdirSync(path.dirname(outputPath), { recursive: true });
  let ldflags = "-s -w";
  if (version) {
    ldflags += ` -X github.com/T4HD3R/watchpost/internal/app.Version=${version}`;
  }
  console.log(`Building Watchpost binary -> ${path.relative(repoRoot, outputPath)}`);
  run(
    "go",
    ["build", "-trimpath", `-ldflags=${ldflags}`, "-o", outputPath, "./cmd/watchpost"],
    { CGO_ENABLED: "0" },
  );
}
