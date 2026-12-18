import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import { serializeTemplateForDiff } from "../blockModel";
import { enhanceEmailPreviewHtml } from "../EmailPreviewPane";
import { ImPlatformPreview } from "../ImPlatformPreview";
import { ImStructuredCardEditor } from "../ImStructuredCardEditor";
import { DEFAULT_SUMMARY_FIELDS, IM_DRIVERS, normalizeSummaryFields } from "../studioPresets";
import { buildDeclaredVariablesList } from "../variableCatalog";
import { VariableTextField } from "../VariableTextField";

function StructuredHarness() {
  const [tone, setTone] = useState("info");
  const [fields, setFields] = useState<string[]>([...DEFAULT_SUMMARY_FIELDS]);

  return (
    <div>
      <ImStructuredCardEditor
        tone={tone}
        summaryFields={fields}
        onChangeTone={setTone}
        onChangeSummaryFields={setFields}
      />
      <output data-testid="fields-state">{fields.join(",")}</output>
    </div>
  );
}

describe("Unified IM Template Components", () => {
  it("toggles, reorders, and resets localized summary_fields in ImStructuredCardEditor", async () => {
    const user = userEvent.setup();
    render(<StructuredHarness />);

    // Localized field labels (never raw keys)
    expect(screen.getByText("File name")).toBeInTheDocument();
    expect(screen.getByText("Download link")).toBeInTheDocument();

    // Move "File size" up to position 0
    await user.click(screen.getByRole("button", { name: /Move File size up/i }));
    expect(screen.getByTestId("fields-state")).toHaveTextContent(
      "file_size,file_name,rule,file_event,attachments,download_url",
    );

    // Reset defaults restores original order
    await user.click(screen.getByRole("button", { name: /Reset defaults/i }));
    expect(screen.getByTestId("fields-state")).toHaveTextContent(DEFAULT_SUMMARY_FIELDS.join(","));
  });

  it("normalizes legacy short summary_fields keys to canonical backend keys", () => {
    expect(
      normalizeSummaryFields(["file", "size", "event", "sha256", "mod_time", "rule", "file_name"]),
    ).toEqual(["file_name", "file_size", "file_event", "file_sha256", "file_mod_time", "rule"]);
  });

  it("renders ImPlatformPreview for all 5 IM drivers with localized labels and buttons", () => {
    const samplePayloads = {
      slack: {
        text: "Slack report",
        blocks: [
          { type: "header", text: { text: "Daily Report" } },
          { type: "section", fields: [{ text: "*File*\nreport.pdf" }] },
          { type: "actions", elements: [{ text: { text: "Inspect Delivery" } }] },
        ],
      },
      feishu: {
        card: {
          header: { title: { content: "Feishu Report" }, template: "green" },
          elements: [
            { tag: "div", fields: [{ is_short: true, text: { content: "**File**\nreport.pdf" } }] },
            { tag: "action", actions: [{ text: { content: "Inspect Delivery" } }] },
          ],
        },
      },
      dingtalk: {
        actionCard: {
          title: "DingTalk Report",
          text: "- **File:** report.pdf",
          btns: [
            { title: "Download report.pdf", actionURL: "https://example.org/d/tok" },
            { title: "Inspect Delivery", actionURL: "https://example.org/deliveries/1" },
          ],
        },
      },
      discord: {
        embeds: [
          {
            title: "Discord Report",
            fields: [{ name: "File", value: "report.pdf", inline: true }],
          },
        ],
      },
      telegram: {
        text: "<b>Telegram Report</b>\n• <b>File:</b> report.pdf",
        parse_mode: "HTML",
        reply_markup: {
          inline_keyboard: [
            [{ text: "Inspect Delivery", url: "https://example.org/deliveries/1" }],
          ],
        },
      },
    } as const;

    for (const drv of IM_DRIVERS) {
      const { unmount } = render(
        <ImPlatformPreview
          driver={drv}
          formatMode="structured"
          tone="success"
          locale="zh-CN"
          payload={samplePayloads[drv]}
          adaptedMarkdown="**Report**"
        />,
      );
      expect(screen.getAllByText(/Report/i).length).toBeGreaterThan(0);
      expect(screen.getByText(/文件名/)).toBeInTheDocument();
      if (drv !== "discord") {
        expect(screen.getByText("查看发送记录")).toBeInTheDocument();
      }
      if (drv === "dingtalk") {
        expect(screen.getByText("下载 report.pdf")).toBeInTheDocument();
      }
      unmount();
    }
  });

  it("injects CJK-safe metadata table styles into visual email preview HTML", () => {
    const raw =
      '<!DOCTYPE html><html><head><meta charset="utf-8"></head><body><table role="presentation"><tr><td style="width:36%;">源文件</td><td>meridian_settlement_20261123.csv</td></tr></table></body></html>';
    const enhanced = enhanceEmailPreviewHtml(raw);
    expect(enhanced).toContain('data-watchpost-preview="true"');
    expect(enhanced).toContain("word-break: keep-all");
    expect(enhanced).toContain("overflow-wrap: anywhere");
    expect(enhanced.indexOf('data-watchpost-preview="true"')).toBeLessThan(
      enhanced.indexOf("</head>"),
    );
  });

  it("includes format_config in revision diff serialization", () => {
    const out = serializeTemplateForDiff({
      key: "im-alert",
      name: "IM Alert",
      category: "im",
      mode: "structured",
      format_config: { tone: "warning", summary_fields: ["file", "download_url"] },
    });
    expect(out).toContain("format_config");
    expect(out).toContain("download_url");
  });

  it("inserts a variable token exactly once when clicked with mouse in VariableTextField", async () => {
    const user = userEvent.setup();
    function FieldHarness() {
      const [val, setVal] = useState("File: ");
      return (
        <VariableTextField
          id="var-test"
          ariaLabel="Template input"
          value={val}
          onChange={setVal}
          variables={buildDeclaredVariablesList({})}
        />
      );
    }

    render(<FieldHarness />);
    const input = screen.getByLabelText("Template input");
    await user.click(input);
    await user.type(input, "{{{{file.na");

    const option = await screen.findByRole("option", { name: /file\.name/i });
    await user.click(option);
    expect(input).toHaveValue("File: {{ file.name }}");
  });
});
