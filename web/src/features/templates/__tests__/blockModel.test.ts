import { describe, expect, it } from "vitest";
import { toApiError } from "@/api/client";
import { setAppLocale, translateErrorCode } from "@/i18n";
import { formatTimezoneLabel } from "@/lib/timezone";
import {
  BLOCK_TYPES,
  cloneBlock,
  computeLineDiff,
  createBlock,
  findUndeclaredInBlock,
  findUndeclaredInText,
  normalizeBlocks,
  reorderBlocks,
  serializeTemplateForDiff,
} from "../blockModel";
import { fileEventToContext } from "../variableCatalog";

describe("blockModel", () => {
  it("creates all 8 artifact-delivery block types with unique IDs", () => {
    const blocks = BLOCK_TYPES.map((type) => createBlock(type));
    const ids = new Set(blocks.map((b) => b.id));
    expect(blocks).toHaveLength(8);
    expect(ids.size).toBe(8);
    expect(blocks.map((b) => b.type)).toEqual(BLOCK_TYPES);
  });

  it("deep-clones block props with a fresh ID", () => {
    const original = createBlock("key_value");
    const copy = cloneBlock(original);
    expect(copy.id).not.toBe(original.id);
    expect(copy.type).toBe("key_value");

    const copyItems = copy.props.items as { label: string; value: string }[];
    copyItems[0].label = "Mutated";
    const origItems = original.props.items as { label: string; value: string }[];
    expect(origItems[0].label).not.toBe("Mutated");
  });

  it("reorders blocks safely and ignores out-of-bounds moves", () => {
    const a = createBlock("header");
    const b = createBlock("markdown");
    const c = createBlock("button");

    const moved = reorderBlocks([a, b, c], 0, 2);
    expect(moved.map((x) => x.id)).toEqual([b.id, c.id, a.id]);

    expect(reorderBlocks([a, b, c], -1, 1)).toEqual([a, b, c]);
    expect(reorderBlocks([a, b, c], 0, 9)).toEqual([a, b, c]);
  });

  it("detects undeclared variables accurately across built-in and vars.* namespaces", () => {
    const vars = { environment: "prod", team: { lead: "Priya" } };
    expect(
      findUndeclaredInText(
        "Rule {{ rule.name }} file {{ file.name }} ({{ vars.environment }} / {{ vars.team.lead }})",
        vars,
      ),
    ).toEqual([]);

    expect(
      findUndeclaredInText(
        "Hello {{ vars.missing }} and {{ unknown.field }} and {{ file.name|upper }}",
        vars,
      ),
    ).toEqual(["unknown.field", "vars.missing"]);

    expect(findUndeclaredInText("{{ attachment.delivered_name }}", vars, true)).toEqual([]);
    expect(findUndeclaredInText("{{ attachment.delivered_name }}", vars, false)).toEqual([
      "attachment.delivered_name",
    ]);
  });

  it("scans key_value rows and header props inside blocks for undeclared variables", () => {
    const kv = createBlock("key_value");
    kv.props.items = [
      { label: "Env", value: "{{ vars.env_code }}" },
      { label: "File", value: "{{ file.name }}" },
    ];
    expect(findUndeclaredInBlock(kv, {})).toEqual(["vars.env_code"]);
    expect(findUndeclaredInBlock(kv, { env_code: "eu" })).toEqual([]);
  });

  it("computes accurate line diffs for template revision snapshots", () => {
    const v1 = serializeTemplateForDiff({
      key: "ops",
      name: "Ops v1",
      category: "email",
      mode: "markdown",
      theme: "clean",
      subject_tpl: "Subject A",
      markdown_tpl: "Line 1\nLine 2",
      enabled: true,
    });
    const v2 = serializeTemplateForDiff({
      key: "ops",
      name: "Ops v2",
      category: "email",
      mode: "markdown",
      theme: "branded",
      subject_tpl: "Subject A",
      markdown_tpl: "Line 1\nLine 3",
      enabled: true,
    });

    const diff = computeLineDiff(v1, v2);
    expect(diff.additions).toBe(3);
    expect(diff.deletions).toBe(3);
    expect(diff.lines.some((l) => l.kind === "added" && l.text.includes('"branded"'))).toBe(true);
    expect(diff.lines.some((l) => l.kind === "removed" && l.text.includes('"clean"'))).toBe(true);
    expect(diff.lines.some((l) => l.kind === "added" && l.text === "Line 3")).toBe(true);
    expect(diff.lines.some((l) => l.kind === "removed" && l.text === "Line 2")).toBe(true);
  });

  it("normalizes duplicate or empty block IDs and handles large bounded diffs without hanging", () => {
    const normalized = normalizeBlocks([
      { id: "", type: "header", props: { title: "A" } },
      { id: "dup", type: "markdown", props: { content: "B" } },
      { id: "dup", type: "divider", props: {} },
    ]);
    expect(normalized.every((b) => b.id.length > 0)).toBe(true);
    expect(new Set(normalized.map((b) => b.id)).size).toBe(3);

    // 700 x 700 = 490,000 cells > 250,000 cap exercises bounded linear fallback cleanly.
    const bigA = Array.from({ length: 700 }, (_, i) => `old-${i}`).join("\n");
    const bigB = Array.from({ length: 700 }, (_, i) => `new-${i}`).join("\n");
    const bigDiff = computeLineDiff(bigA, bigB);
    expect(bigDiff.deletions).toBe(700);
    expect(bigDiff.additions).toBe(700);
  });

  it("converts a real FileEvent record into a complete FileContext and AttachmentRecord", () => {
    const { file, attachments } = fileEventToContext({
      id: "evt_1",
      watch_source_id: "src_1",
      event_type: "created",
      path: "/watch/finance/q4_summary.csv",
      relative_path: "finance/q4_summary.csv",
      size: 2048,
      sha256: "abc123",
      matched_rule_ids: ["rul_1"],
      deliveries_created: 1,
      created_at: "2026-11-23T09:00:00Z",
    });

    expect(file.name).toBe("q4_summary.csv");
    expect(file.stem).toBe("q4_summary");
    expect(file.ext).toBe(".csv");
    expect(file.size_human).toBe("2.0 KiB");
    expect(attachments).toHaveLength(1);
    expect(attachments[0].delivered_name).toBe("q4_summary.csv");
  });

  it("recognizes download_url and attachments[0].download_url as built-in variables", () => {
    expect(findUndeclaredInText("Link: {{ download_url }}", {})).toEqual([]);
    expect(findUndeclaredInText("First: {{ attachments[0].download_url }}", {})).toEqual([]);
  });

  it("extracts params/field in toApiError and surfaces concrete validation detail in translateErrorCode", () => {
    setAppLocale("en");
    const errFromLocation = toApiError(
      {
        title: "ERR_VALIDATION",
        detail: "validation failed",
        errors: [{ location: "body.cron_expression", message: "expected 5 fields" }],
      },
      new Response(null, { status: 422 }),
    );
    expect(errFromLocation.code).toBe("ERR_VALIDATION");
    expect(errFromLocation.field).toBe("cron_expression");
    expect(errFromLocation.params).toEqual({ field: "cron_expression" });
    expect(
      translateErrorCode(errFromLocation.code, errFromLocation.message, errFromLocation.params),
    ).toBe("Schedule (Cron): expected 5 fields");

    const errFromParams = toApiError(
      {
        title: "ERR_CHANNEL_CONFIG",
        detail: "SMTP host is required",
        params: { field: "endpoint" },
      },
      new Response(null, { status: 422 }),
    );
    expect(errFromParams.field).toBe("endpoint");
    expect(
      translateErrorCode(errFromParams.code, errFromParams.message, errFromParams.params),
    ).toBe("Endpoint: SMTP host is required");
  });

  it("formats human-friendly localized timezone labels without leaking raw IANA IDs", () => {
    const fixedDate = new Date("2026-01-15T12:00:00Z");
    const zhBeijing = formatTimezoneLabel("Asia/Shanghai", "zh-CN", fixedDate);
    expect(zhBeijing).toContain("北京时间");
    expect(zhBeijing).not.toContain("Asia/Shanghai");

    const zhUtc = formatTimezoneLabel("UTC", "zh-CN", fixedDate);
    expect(zhUtc).toBe("协调世界时 (UTC)");

    const enBeijing = formatTimezoneLabel("Asia/Shanghai", "en", fixedDate);
    expect(enBeijing).toContain("Beijing Time");
    expect(enBeijing).not.toContain("Asia/Shanghai");
  });
});
