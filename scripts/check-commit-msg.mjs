#!/usr/bin/env node
/**
 * Cross-platform Conventional Commits validator (English-only subjects).
 * Invoked by lefthook commit-msg hook with the commit message file path.
 */
import fs from "node:fs";

const msgPath = process.argv[2];
if (!msgPath) {
  console.error("Usage: node scripts/check-commit-msg.mjs <commit-msg-file>");
  process.exit(1);
}

const raw = fs.readFileSync(msgPath, "utf8");
const firstLine = raw
  .split(/\r?\n/)
  .map((line) => line.trim())
  .find((line) => line.length > 0 && !line.startsWith("#"));

if (!firstLine) {
  console.error("Commit message cannot be empty.");
  process.exit(1);
}

// Allow git-generated merge / revert / fixup messages
if (/^(Merge |Revert |fixup! |squash! )/.test(firstLine)) {
  process.exit(0);
}

const pattern =
  /^(feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert)(\([a-z0-9][a-z0-9._/-]*\))?!?: [^\s].{1,99}$/;

if (!pattern.test(firstLine)) {
  console.error(`Invalid commit message: "${firstLine}"`);
  console.error(
    "Expected Conventional Commits format: <type>(<optional-scope>): <english description>",
  );
  console.error(
    "Allowed types: feat, fix, docs, style, refactor, perf, test, build, ci, chore, revert",
  );
  console.error("Example: feat(watcher): add settle window and reconcile scan");
  process.exit(1);
}

// Enforce ASCII/English in commit subject (exclude CJK ranges)
if (/[\u3000-\u9fff\uf900-\ufaff\uff00-\uffef]/.test(firstLine)) {
  console.error(`Commit subject must be written in English: "${firstLine}"`);
  process.exit(1);
}
