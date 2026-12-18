import type { Schemas } from "@/api/client";
import i18n from "@/i18n";

type FileContext = Schemas["FileContext"];
type AttachmentRecord = Schemas["AttachmentRecord"];
type FileEvent = Schemas["FileEvent"];

export type VariableGroup = "file" | "rule" | "delivery" | "attachments" | "brand" | "vars";

export interface TemplateVariableSpec {
  path: string;
  token: string;
  group: VariableGroup;
  description: string;
  descriptionKey?: string;
  sampleValue: string;
  scope?: "all" | "s3";
}

export const TEMPLATE_VARIABLES: TemplateVariableSpec[] = [
  {
    path: "file.name",
    token: "{{ file.name }}",
    group: "file",
    description: "Filename with extension",
    descriptionKey: "templates.variables.desc.file_name",
    sampleValue: "meridian_settlement_20261123.csv",
  },
  {
    path: "file.stem",
    token: "{{ file.stem }}",
    group: "file",
    description: "Filename without extension",
    descriptionKey: "templates.variables.desc.file_stem",
    sampleValue: "meridian_settlement_20261123",
  },
  {
    path: "file.ext",
    token: "{{ file.ext }}",
    group: "file",
    description: "File extension including leading dot",
    descriptionKey: "templates.variables.desc.file_ext",
    sampleValue: ".csv",
  },
  {
    path: "file.relative_path",
    token: "{{ file.relative_path }}",
    group: "file",
    description: "Path relative to watch folder",
    descriptionKey: "templates.variables.desc.file_relative_path",
    sampleValue: "settlements/meridian_settlement_20261123.csv",
  },
  {
    path: "file.path",
    token: "{{ file.path }}",
    group: "file",
    description: "Absolute sandboxed file path",
    descriptionKey: "templates.variables.desc.file_path",
    sampleValue: "/watch/settlements/meridian_settlement_20261123.csv",
  },
  {
    path: "file.size_human",
    token: "{{ file.size_human }}",
    group: "file",
    description: "Human-readable file size",
    descriptionKey: "templates.variables.desc.file_size_human",
    sampleValue: "142.8 KiB",
  },
  {
    path: "file.size",
    token: "{{ file.size }}",
    group: "file",
    description: "Exact file size in bytes",
    descriptionKey: "templates.variables.desc.file_size",
    sampleValue: "146227",
  },
  {
    path: "file.sha256",
    token: "{{ file.sha256 }}",
    group: "file",
    description: "SHA-256 integrity digest",
    descriptionKey: "templates.variables.desc.file_sha256",
    sampleValue: "9f4b2c8a71e05d3f...",
  },
  {
    path: "file.mod_time",
    token: "{{ file.mod_time }}",
    group: "file",
    description: "Last modified timestamp in rule timezone",
    descriptionKey: "templates.variables.desc.file_mod_time",
    sampleValue: "2026-11-23 09:14:22 UTC",
  },
  {
    path: "file.event",
    token: "{{ file.event }}",
    group: "file",
    description: "Filesystem event (created, modified, renamed, manual)",
    descriptionKey: "templates.variables.desc.file_event",
    sampleValue: "created",
  },
  {
    path: "rule.name",
    token: "{{ rule.name }}",
    group: "rule",
    description: "Matched delivery rule name",
    descriptionKey: "templates.variables.desc.rule_name",
    sampleValue: "Morning Settlement Dispatch",
  },
  {
    path: "rule.id",
    token: "{{ rule.id }}",
    group: "rule",
    description: "Unique rule identifier",
    descriptionKey: "templates.variables.desc.rule_id",
    sampleValue: "rul_01jf8m2k",
  },
  {
    path: "action.name",
    token: "{{ action.name }}",
    group: "rule",
    description: "Delivery action label",
    descriptionKey: "templates.variables.desc.action_name",
    sampleValue: "Finance Distribution Email",
  },
  {
    path: "action.id",
    token: "{{ action.id }}",
    group: "rule",
    description: "Delivery action identifier",
    descriptionKey: "templates.variables.desc.action_id",
    sampleValue: "act_01jf8m2n",
  },
  {
    path: "delivery.id",
    token: "{{ delivery.id }}",
    group: "delivery",
    description: "Delivery execution ID",
    descriptionKey: "templates.variables.desc.delivery_id",
    sampleValue: "dlv_01jf8m9q",
  },
  {
    path: "delivery.attempt",
    token: "{{ delivery.attempt }}",
    group: "delivery",
    description: "Current delivery attempt number",
    descriptionKey: "templates.variables.desc.delivery_attempt",
    sampleValue: "1",
  },
  {
    path: "delivery.trigger_kind",
    token: "{{ delivery.trigger_kind }}",
    group: "delivery",
    description: "Trigger kind (file_change, schedule, manual)",
    descriptionKey: "templates.variables.desc.delivery_trigger_kind",
    sampleValue: "file_change",
  },
  {
    path: "delivery.run_at_display",
    token: "{{ delivery.run_at_display }}",
    group: "delivery",
    description: "Localized dispatch timestamp",
    descriptionKey: "templates.variables.desc.delivery_run_at_display",
    sampleValue: "2026-11-23 09:15:04 UTC",
  },
  {
    path: "delivery.run_at",
    token: "{{ delivery.run_at }}",
    group: "delivery",
    description: "UTC RFC3339 dispatch timestamp",
    descriptionKey: "templates.variables.desc.delivery_run_at",
    sampleValue: "2026-11-23T09:15:04Z",
  },
  {
    path: "delivery.detail_url",
    token: "{{ delivery.detail_url }}",
    group: "delivery",
    description: "Direct link to the delivery record",
    descriptionKey: "templates.variables.desc.delivery_detail_url",
    sampleValue: "https://watchpost.local/deliveries/dlv_preview",
  },
  {
    path: "download_url",
    token: "{{ download_url }}",
    group: "delivery",
    description: "Primary signed or S3 presigned download link",
    descriptionKey: "templates.variables.desc.download_url",
    sampleValue: "https://watchpost.local/d/tok_preview",
  },
  {
    path: "attachments",
    token: "{{ attachments|length }}",
    group: "attachments",
    description: "Total resolved attachment count",
    descriptionKey: "templates.variables.desc.attachments",
    sampleValue: "2",
  },
  {
    path: "attachments[].download_url",
    token: "{{ attachments[0].download_url }}",
    group: "attachments",
    description: "Download link for a specific attachment",
    descriptionKey: "templates.variables.desc.attachments_download_url",
    sampleValue: "https://watchpost.local/d/tok_preview",
  },
  {
    path: "attachment.delivered_name",
    token: "{{ attachment.delivered_name }}",
    group: "attachments",
    description: "Renamed attachment filename (S3 key templates)",
    descriptionKey: "templates.variables.desc.attachment_delivered_name",
    sampleValue: "Meridian-Settlement-20261123.csv",
    scope: "s3",
  },
  {
    path: "attachment.source_name",
    token: "{{ attachment.source_name }}",
    group: "attachments",
    description: "Original source filename (S3 key templates)",
    descriptionKey: "templates.variables.desc.attachment_source_name",
    sampleValue: "meridian_settlement_20261123.csv",
    scope: "s3",
  },
  {
    path: "brand.product_name",
    token: "{{ brand.product_name }}",
    group: "brand",
    description: "Configured brand display name",
    descriptionKey: "templates.variables.desc.brand_product_name",
    sampleValue: "Watchpost",
  },
  {
    path: "brand.footer_text",
    token: "{{ brand.footer_text }}",
    group: "brand",
    description: "Configured global email footer",
    descriptionKey: "templates.variables.desc.brand_footer_text",
    sampleValue: "Delivered by Watchpost",
  },
];

export interface SampleContextPreset {
  id: string;
  label: string;
  labelKey: string;
  file: FileContext;
  attachments: AttachmentRecord[];
  variables: Record<string, unknown>;
}

export const SAMPLE_CONTEXT_PRESETS: SampleContextPreset[] = [
  {
    id: "meridian-csv",
    label: "Meridian Logistics — CSV ledger",
    labelKey: "templates.presets.meridianCsv",
    file: {
      path: "/watch/settlements/meridian_settlement_20261123.csv",
      relative_path: "settlements/meridian_settlement_20261123.csv",
      name: "meridian_settlement_20261123.csv",
      stem: "meridian_settlement_20261123",
      ext: ".csv",
      size: 146_227,
      size_human: "142.8 KiB",
      sha256: "9f4b2c8a71e05d3f6b8e1c4a2d907f5e11c3a8b4d7e6f0123456789abcdef012",
      mod_time: "2026-11-23T09:14:22Z",
      event: "created",
    },
    attachments: [
      {
        source_path: "/watch/settlements/meridian_settlement_20261123.csv",
        source_name: "meridian_settlement_20261123.csv",
        delivered_name: "Meridian-Settlement-20261123.csv",
        size: 146_227,
        content_type: "text/csv",
      },
      {
        source_path: "/watch/settlements/checksums.sha256",
        source_name: "checksums.sha256",
        delivered_name: "Meridian-Settlement-20261123.sha256",
        size: 184,
        content_type: "text/plain",
      },
    ],
    variables: {
      environment: "production",
      region: "eu-central",
      owner: "Priya Mehta",
    },
  },
  {
    id: "hokkaido-pdf",
    label: "Hokkaido Ceramics — PDF invoice",
    labelKey: "templates.presets.hokkaidoPdf",
    file: {
      path: "/watch/invoices/hokkaido_invoice_0842.pdf",
      relative_path: "invoices/hokkaido_invoice_0842.pdf",
      name: "hokkaido_invoice_0842.pdf",
      stem: "hokkaido_invoice_0842",
      ext: ".pdf",
      size: 384_912,
      size_human: "375.9 KiB",
      sha256: "3d8c9a1b4f2e607891ab23cd45ef67890123456789abcdef0123456789abcdef",
      mod_time: "2026-11-23T07:42:11Z",
      event: "modified",
    },
    attachments: [
      {
        source_path: "/watch/invoices/hokkaido_invoice_0842.pdf",
        source_name: "hokkaido_invoice_0842.pdf",
        delivered_name: "INV-0842-Hokkaido-Ceramics.pdf",
        size: 384_912,
        content_type: "application/pdf",
      },
    ],
    variables: {
      environment: "production",
      region: "ap-northeast",
      owner: "Kenji Sato",
    },
  },
  {
    id: "vantage-tarball",
    label: "Vantage Bioworks — Release archive",
    labelKey: "templates.presets.vantageTarball",
    file: {
      path: "/watch/releases/vantage_pipeline_v2.4.1.tar.gz",
      relative_path: "releases/vantage_pipeline_v2.4.1.tar.gz",
      name: "vantage_pipeline_v2.4.1.tar.gz",
      stem: "vantage_pipeline_v2.4.1.tar",
      ext: ".gz",
      size: 6_418_290,
      size_human: "6.1 MiB",
      sha256: "7e12a4b6c8d0e2f4a6b8c0d2e4f6a8b0c2d4e6f8a0b2c4d6e8f0a2b4c6d8e0f2",
      mod_time: "2026-11-23T04:08:55Z",
      event: "renamed",
    },
    attachments: [
      {
        source_path: "/watch/releases/vantage_pipeline_v2.4.1.tar.gz",
        source_name: "vantage_pipeline_v2.4.1.tar.gz",
        delivered_name: "vantage-pipeline-2.4.1.tar.gz",
        size: 6_418_290,
        content_type: "application/gzip",
      },
    ],
    variables: {
      environment: "staging",
      region: "us-west",
      owner: "Nia Okafor",
    },
  },
];

function formatHumanBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let val = bytes / 1024;
  let i = 0;
  while (val >= 1024 && i < units.length - 1) {
    val /= 1024;
    i += 1;
  }
  return `${val.toFixed(1)} ${units[i]}`;
}

export function fileEventToContext(event: FileEvent): {
  file: FileContext;
  attachments: AttachmentRecord[];
} {
  const normalized = event.path.replaceAll("\\", "/");
  const segments = normalized.split("/");
  const name = segments[segments.length - 1] || event.relative_path || "artifact.bin";
  const lastDot = name.lastIndexOf(".");
  const hasExt = lastDot > 0 && lastDot < name.length - 1;
  const ext = hasExt ? name.slice(lastDot) : "";
  const stem = hasExt ? name.slice(0, lastDot) : name;

  const file: FileContext = {
    path: event.path,
    relative_path: event.relative_path || name,
    name,
    stem,
    ext,
    size: event.size,
    size_human: formatHumanBytes(event.size),
    sha256: event.sha256 ?? "",
    mod_time: event.created_at,
    event: event.event_type,
  };

  const attachments: AttachmentRecord[] = [
    {
      source_path: event.path,
      source_name: name,
      delivered_name: name,
      size: event.size,
      sha256: event.sha256,
      content_type: "application/octet-stream",
    },
  ];

  return { file, attachments };
}

export function buildDeclaredVariablesList(
  extraVars: Record<string, unknown>,
  includeS3 = false,
): TemplateVariableSpec[] {
  const base = TEMPLATE_VARIABLES.filter((v) => includeS3 || v.scope !== "s3").map((v) => ({
    ...v,
    description: v.descriptionKey
      ? i18n.t(v.descriptionKey, { defaultValue: v.description })
      : v.description,
  }));
  const customVars: TemplateVariableSpec[] = Object.entries(extraVars).map(([key, val]) => ({
    path: `vars.${key}`,
    token: `{{ vars.${key} }}`,
    group: "vars",
    description: i18n.t("templates.variables.customVarDesc", {
      type: typeof val,
      defaultValue: `Custom variable (${typeof val})`,
    }),
    sampleValue: typeof val === "string" ? val : JSON.stringify(val),
  }));
  return [...base, ...customVars];
}
