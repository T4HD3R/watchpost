import type { Schemas } from "@/api/client";
import i18n from "@/i18n";

export type ContentTemplate = Schemas["ContentTemplate"];
export type ContentBlock = Schemas["ContentBlock"];

export type BlockType =
  | "header"
  | "markdown"
  | "key_value"
  | "attachments"
  | "callout"
  | "button"
  | "divider"
  | "footer";

export interface KeyValueRow {
  label: string;
  value: string;
}

export const BLOCK_TYPES: BlockType[] = [
  "header",
  "markdown",
  "key_value",
  "attachments",
  "callout",
  "button",
  "divider",
  "footer",
];

let blockSeq = 0;

export function nextBlockId(type: BlockType): string {
  blockSeq += 1;
  return `blk_${type}_${Date.now().toString(36)}_${blockSeq}`;
}

export function createBlock(type: BlockType): ContentBlock {
  const id = nextBlockId(type);
  switch (type) {
    case "header":
      return {
        id,
        type,
        props: {
          badge: i18n.t("templates.blocks.defaults.headerBadge", {
            defaultValue: "File Delivered",
          }),
          title: "{{ rule.name }}",
          subtitle: i18n.t("templates.blocks.defaults.headerSubtitle", {
            defaultValue: "Triggered at {{ delivery.run_at_display }}",
          }),
        },
      };
    case "markdown":
      return {
        id,
        type,
        props: {
          content: i18n.t("templates.blocks.defaults.markdownContent", {
            defaultValue:
              "A new file **{{ file.name }}** (`{{ file.size_human }}`) is ready for review.",
          }),
        },
      };
    case "key_value":
      return {
        id,
        type,
        props: {
          items: [
            {
              label: i18n.t("templates.blocks.defaults.kvSourceFile", {
                defaultValue: "Source file",
              }),
              value: "{{ file.name }}",
            },
            {
              label: i18n.t("templates.blocks.defaults.kvSize", { defaultValue: "Size" }),
              value: "{{ file.size_human }}",
            },
            {
              label: i18n.t("templates.blocks.defaults.kvDeliveryId", {
                defaultValue: "Delivery ID",
              }),
              value: "{{ delivery.id }}",
            },
          ],
        },
      };
    case "attachments":
      return {
        id,
        type,
        props: {
          title: i18n.t("templates.blocks.defaults.attachmentsTitle", {
            defaultValue: "Attachments",
          }),
        },
      };
    case "callout":
      return {
        id,
        type,
        props: {
          tone: "info",
          content: i18n.t("templates.blocks.defaults.calloutContent", {
            defaultValue: "SHA-256 digest: {{ file.sha256 }}",
          }),
        },
      };
    case "button":
      return {
        id,
        type,
        props: {
          label: i18n.t("templates.blocks.defaults.buttonLabel", {
            defaultValue: "View delivery record",
          }),
          url: "{{ delivery.detail_url }}",
        },
      };
    case "divider":
      return {
        id,
        type,
        props: {},
      };
    case "footer":
      return {
        id,
        type,
        props: {
          text: i18n.t("templates.blocks.defaults.footerText", {
            defaultValue: "Sent automatically by {{ brand.product_name }} for {{ rule.name }}.",
          }),
        },
      };
  }
}

export function cloneBlock(block: ContentBlock): ContentBlock {
  const clonedProps = JSON.parse(JSON.stringify(block.props ?? {})) as Record<string, unknown>;
  return {
    id: nextBlockId(
      (BLOCK_TYPES.includes(block.type as BlockType) ? block.type : "markdown") as BlockType,
    ),
    type: block.type,
    props: clonedProps,
  };
}

export function reorderBlocks(
  blocks: ContentBlock[],
  fromIdx: number,
  toIdx: number,
): ContentBlock[] {
  if (
    fromIdx === toIdx ||
    fromIdx < 0 ||
    toIdx < 0 ||
    fromIdx >= blocks.length ||
    toIdx >= blocks.length
  ) {
    return blocks;
  }
  const copy = [...blocks];
  const [moved] = copy.splice(fromIdx, 1);
  copy.splice(toIdx, 0, moved);
  return copy;
}

export function extractKvRows(props: Record<string, unknown>): KeyValueRow[] {
  const raw = props.items;
  if (!Array.isArray(raw)) return [];
  return raw
    .filter((item): item is Record<string, unknown> => Boolean(item) && typeof item === "object")
    .map((item) => ({
      label: typeof item.label === "string" ? item.label : "",
      value: typeof item.value === "string" ? item.value : "",
    }));
}

export function readStrProp(props: Record<string, unknown>, key: string): string {
  const v = props[key];
  return typeof v === "string" ? v : "";
}

// Mirrors Go composer varExprRe: `{{\s*([a-zA-Z_][a-zA-Z0-9_.]*)\s*(?:\|[^}]*)?}}`
const VAR_EXPR_RE = /\{\{\s*([a-zA-Z_][a-zA-Z0-9_.]*)\s*(?:\|[^}]*)?\}\}/g;

const BUILTIN_ROOT_PATHS = new Set<string>([
  "file",
  "file.path",
  "file.relative_path",
  "file.name",
  "file.stem",
  "file.ext",
  "file.size",
  "file.size_human",
  "file.sha256",
  "file.mod_time",
  "file.event",
  "rule",
  "rule.id",
  "rule.name",
  "action",
  "action.id",
  "action.name",
  "delivery",
  "delivery.id",
  "delivery.attempt",
  "delivery.trigger_kind",
  "delivery.run_at",
  "delivery.run_at_display",
  "delivery.detail_url",
  "download_url",
  "attachments",
  "vars",
  "brand",
  "brand.product_name",
  "brand.logo_url",
  "brand.accent_color",
  "brand.footer_text",
]);

function isKnownVariablePath(
  path: string,
  customVars: Record<string, unknown>,
  includeAttachment = false,
): boolean {
  if (BUILTIN_ROOT_PATHS.has(path)) return true;
  if (
    includeAttachment &&
    (path === "attachment" ||
      path === "attachment.source_name" ||
      path === "attachment.delivered_name" ||
      path === "attachment.size" ||
      path === "attachment.size_human" ||
      path === "attachment.sha256" ||
      path === "attachment.content_type" ||
      path === "attachment.download_url")
  ) {
    return true;
  }
  if (/^attachments(?:\[\d+\])?\.download_url$/.test(path)) {
    return true;
  }
  if (path.startsWith("vars.")) {
    const parts = path.slice(5).split(".");
    let cur: unknown = customVars;
    for (const part of parts) {
      if (!cur || typeof cur !== "object" || !(part in (cur as Record<string, unknown>))) {
        return false;
      }
      cur = (cur as Record<string, unknown>)[part];
    }
    return true;
  }
  return false;
}

export function findUndeclaredInText(
  text: string,
  customVars: Record<string, unknown>,
  includeAttachment = false,
): string[] {
  if (!text) return [];
  const missing = new Set<string>();
  VAR_EXPR_RE.lastIndex = 0;
  let match: RegExpExecArray | null = VAR_EXPR_RE.exec(text);
  while (match !== null) {
    const varPath = match[1];
    if (varPath && !isKnownVariablePath(varPath, customVars, includeAttachment)) {
      missing.add(varPath);
    }
    match = VAR_EXPR_RE.exec(text);
  }
  return [...missing].toSorted();
}

export function findUndeclaredInBlock(
  block: ContentBlock,
  customVars: Record<string, unknown>,
): string[] {
  const props = block.props ?? {};
  const texts: string[] = [];
  for (const key of ["title", "subtitle", "badge", "content", "label", "url", "text"]) {
    const s = readStrProp(props, key);
    if (s) texts.push(s);
  }
  if (block.type === "key_value") {
    for (const row of extractKvRows(props)) {
      if (row.label) texts.push(row.label);
      if (row.value) texts.push(row.value);
    }
  }
  const missing = new Set<string>();
  for (const t of texts) {
    for (const v of findUndeclaredInText(t, customVars)) {
      missing.add(v);
    }
  }
  return [...missing].toSorted();
}

export function blockSummaryPreview(block: ContentBlock): string {
  const props = block.props ?? {};
  switch (block.type) {
    case "header":
      return (
        readStrProp(props, "title") ||
        readStrProp(props, "badge") ||
        i18n.t("templates.blocks.header.label", { defaultValue: "Header" })
      );
    case "markdown":
      return (
        readStrProp(props, "content").split("\n")[0]?.slice(0, 72) ||
        i18n.t("templates.blocks.summary.emptyMarkdown", { defaultValue: "Empty text" })
      );
    case "key_value": {
      const rows = extractKvRows(props);
      return rows.length === 0
        ? i18n.t("templates.blocks.summary.zeroRows", { defaultValue: "0 rows" })
        : rows
            .slice(0, 2)
            .map((r) => r.label)
            .filter(Boolean)
            .join(", ");
    }
    case "attachments":
      return (
        readStrProp(props, "title") ||
        i18n.t("templates.blocks.defaults.attachmentsTitle", { defaultValue: "Attachments" })
      );
    case "callout":
      return (
        readStrProp(props, "content").slice(0, 72) ||
        i18n.t("templates.blocks.callout.label", { defaultValue: "Callout" })
      );
    case "button":
      return (
        readStrProp(props, "label") ||
        i18n.t("templates.blocks.button.label", { defaultValue: "Action button" })
      );
    case "divider":
      return i18n.t("templates.blocks.summary.horizontalRule", { defaultValue: "Horizontal rule" });
    case "footer":
      return (
        readStrProp(props, "text").slice(0, 72) ||
        i18n.t("templates.blocks.footer.label", { defaultValue: "Footer note" })
      );
    default:
      return block.type;
  }
}

export function createStarterTemplate(
  category: "email" | "im" | "webhook" = "email",
): ContentTemplate {
  if (category === "im") {
    return {
      key: "",
      name: "",
      category: "im",
      mode: "markdown",
      theme: "clean",
      subject_tpl: "{{ rule.name }}",
      markdown_tpl:
        "**{{ rule.name }}**\n- File: `{{ file.name }}` ({{ file.size_human }})\n- Event: {{ file.event }}\n- Delivery: `{{ delivery.id }}`",
      enabled: true,
    };
  }
  if (category === "webhook") {
    return {
      key: "",
      name: "",
      category: "webhook",
      mode: "raw_json",
      theme: "clean",
      subject_tpl: "{{ rule.name }}",
      json_tpl: JSON.stringify(
        {
          event: "artifact.delivered",
          rule: "{{ rule.name }}",
          file_name: "{{ file.name }}",
          size_bytes: "{{ file.size }}",
          delivery_id: "{{ delivery.id }}",
        },
        null,
        2,
      ),
      enabled: true,
    };
  }
  return {
    key: "",
    name: "",
    category: "email",
    mode: "blocks",
    theme: "clean",
    subject_tpl: "[{{ rule.name }}] {{ file.name }}",
    blocks: [
      createBlock("header"),
      createBlock("markdown"),
      createBlock("key_value"),
      createBlock("attachments"),
      createBlock("button"),
    ],
    markdown_tpl:
      "# {{ rule.name }}\n\nA new file **{{ file.name }}** (`{{ file.size_human }}`) was delivered at {{ delivery.run_at_display }}.\n",
    html_tpl:
      '<h2>{{ rule.name }}</h2>\n<p>Delivered <strong>{{ file.name }}</strong> ({{ file.size_human }}).</p>\n<p><a href="{{ delivery.detail_url }}">Inspect Delivery Record</a></p>',
    text_tpl:
      "{{ rule.name }}\nFile: {{ file.name }} ({{ file.size_human }})\nDetails: {{ delivery.detail_url }}",
    enabled: true,
  };
}

// ---------------------------------------------------------------------------
// Block Normalization & Canonical Diff Serialization (for Revision History)
// ---------------------------------------------------------------------------

export function normalizeBlocks(blocks?: ContentBlock[] | null): ContentBlock[] {
  if (!blocks || blocks.length === 0) return [];
  const seen = new Set<string>();
  return blocks.map((blk) => {
    let id = typeof blk.id === "string" ? blk.id.trim() : "";
    if (!id || seen.has(id)) {
      const prefix: BlockType = BLOCK_TYPES.includes(blk.type as BlockType)
        ? (blk.type as BlockType)
        : "markdown";
      id = nextBlockId(prefix);
    }
    seen.add(id);
    return {
      ...blk,
      id,
      props: blk.props && typeof blk.props === "object" ? { ...blk.props } : {},
    };
  });
}

export function serializeTemplateForDiff(tpl: ContentTemplate): string {
  const canonical: Record<string, unknown> = {
    name: tpl.name,
    mode: tpl.mode,
    theme: tpl.theme ?? "clean",
    subject_tpl: tpl.subject_tpl ?? "",
    enabled: Boolean(tpl.enabled),
  };
  if (tpl.mode === "blocks" || (tpl.blocks && tpl.blocks.length > 0)) {
    canonical.blocks = tpl.blocks ?? [];
  }
  if (tpl.format_config && Object.keys(tpl.format_config).length > 0) {
    canonical.format_config = tpl.format_config;
  }
  const sections: string[] = [JSON.stringify(canonical, null, 2)];
  const bodyFields: [string, string | undefined][] = [
    ["markdown_tpl", tpl.markdown_tpl],
    ["html_tpl", tpl.html_tpl],
    ["text_tpl", tpl.text_tpl],
    ["json_tpl", tpl.json_tpl],
  ];
  for (const [label, value] of bodyFields) {
    if (value) {
      sections.push(`--- ${label} ---\n${value}`);
    }
  }
  return sections.join("\n\n");
}

export interface DiffLine {
  kind: "context" | "added" | "removed";
  oldLine?: number;
  newLine?: number;
  text: string;
}

const MAX_LCS_CELLS = 250_000;

export function computeLineDiff(
  beforeText: string,
  afterText: string,
): {
  lines: DiffLine[];
  additions: number;
  deletions: number;
} {
  const a = beforeText.split("\n");
  const b = afterText.split("\n");

  // Trim shared prefix and suffix to shrink the DP window.
  let prefix = 0;
  const minLen = Math.min(a.length, b.length);
  while (prefix < minLen && a[prefix] === b[prefix]) {
    prefix += 1;
  }

  let suffix = 0;
  while (
    suffix < a.length - prefix &&
    suffix < b.length - prefix &&
    a[a.length - 1 - suffix] === b[b.length - 1 - suffix]
  ) {
    suffix += 1;
  }

  const lines: DiffLine[] = [];
  let additions = 0;
  let deletions = 0;

  for (let p = 0; p < prefix; p += 1) {
    lines.push({ kind: "context", oldLine: p + 1, newLine: p + 1, text: a[p] });
  }

  const midA = a.slice(prefix, a.length - suffix);
  const midB = b.slice(prefix, b.length - suffix);
  const m = midA.length;
  const n = midB.length;

  if (m === 0 && n === 0) {
    // Identical
  } else if (m * n > MAX_LCS_CELLS) {
    // Bounded linear fallback for oversized templates to avoid UI freezes/OOM.
    for (let i = 0; i < m; i += 1) {
      lines.push({ kind: "removed", oldLine: prefix + i + 1, text: midA[i] });
      deletions += 1;
    }
    for (let j = 0; j < n; j += 1) {
      lines.push({ kind: "added", newLine: prefix + j + 1, text: midB[j] });
      additions += 1;
    }
  } else {
    const dp: number[][] = Array.from({ length: m + 1 }, () => new Array<number>(n + 1).fill(0));
    for (let i = m - 1; i >= 0; i -= 1) {
      for (let j = n - 1; j >= 0; j -= 1) {
        if (midA[i] === midB[j]) {
          dp[i][j] = dp[i + 1][j + 1] + 1;
        } else {
          dp[i][j] = Math.max(dp[i + 1][j], dp[i][j + 1]);
        }
      }
    }

    let i = 0;
    let j = 0;
    while (i < m && j < n) {
      if (midA[i] === midB[j]) {
        lines.push({
          kind: "context",
          oldLine: prefix + i + 1,
          newLine: prefix + j + 1,
          text: midA[i],
        });
        i += 1;
        j += 1;
      } else if (dp[i + 1][j] >= dp[i][j + 1]) {
        lines.push({ kind: "removed", oldLine: prefix + i + 1, text: midA[i] });
        deletions += 1;
        i += 1;
      } else {
        lines.push({ kind: "added", newLine: prefix + j + 1, text: midB[j] });
        additions += 1;
        j += 1;
      }
    }
    while (i < m) {
      lines.push({ kind: "removed", oldLine: prefix + i + 1, text: midA[i] });
      deletions += 1;
      i += 1;
    }
    while (j < n) {
      lines.push({ kind: "added", newLine: prefix + j + 1, text: midB[j] });
      additions += 1;
      j += 1;
    }
  }

  for (let s = 0; s < suffix; s += 1) {
    const oldIdx = a.length - suffix + s;
    const newIdx = b.length - suffix + s;
    lines.push({ kind: "context", oldLine: oldIdx + 1, newLine: newIdx + 1, text: a[oldIdx] });
  }

  return { lines, additions, deletions };
}
