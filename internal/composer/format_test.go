package composer

import (
	"strings"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

func TestAdaptMarkdownDialects(t *testing.T) {
	src := "# Daily Report\n\nCheck **sales** and ~~old~~ metrics at [Dashboard](https://example.com/a?x=1&y=2) with `col_a`.\n\n```sql\nSELECT * FROM **tbl**;\n```"

	slack := AdaptMarkdown(src, DialectSlackMrkdwn)
	if !strings.Contains(slack, "*Daily Report*") ||
		!strings.Contains(slack, "*sales*") ||
		!strings.Contains(slack, "~old~") ||
		!strings.Contains(slack, "<https://example.com/a?x=1&y=2|Dashboard>") ||
		!strings.Contains(slack, "SELECT * FROM **tbl**;") {
		t.Fatalf("unexpected slack mrkdwn output:\n%s", slack)
	}

	tgHTML := AdaptMarkdown(src, DialectTelegramHTML)
	if !strings.Contains(tgHTML, "<b>Daily Report</b>") ||
		!strings.Contains(tgHTML, "<b>sales</b>") ||
		!strings.Contains(tgHTML, "<s>old</s>") ||
		!strings.Contains(tgHTML, `<a href="https://example.com/a?x=1&amp;y=2">Dashboard</a>`) ||
		!strings.Contains(tgHTML, "<code>col_a</code>") ||
		!strings.Contains(tgHTML, "<pre><code>SELECT * FROM **tbl**;</code></pre>") {
		t.Fatalf("unexpected telegram html output:\n%s", tgHTML)
	}

	tgMDV2 := AdaptMarkdown("Hello. **Bold** [Docs](https://example.com/a) `x_y`", DialectTelegramMDV2)
	if !strings.Contains(tgMDV2, `Hello\.`) || !strings.Contains(tgMDV2, "*Bold*") || !strings.Contains(tgMDV2, "`x_y`") {
		t.Fatalf("unexpected telegram mdv2 output:\n%s", tgMDV2)
	}

	dt := AdaptMarkdown("Line 1\nLine 2\n\nLine 3", DialectDingTalk)
	if !strings.Contains(dt, "Line 1  \nLine 2") {
		t.Fatalf("expected dingtalk hard line break, got:\n%s", dt)
	}

	fs := AdaptMarkdown("## Alert Title\nBody **ok**", DialectFeishu)
	if !strings.Contains(fs, "**Alert Title**") {
		t.Fatalf("expected feishu heading converted to bold, got:\n%s", fs)
	}
}

func TestStructuredSummaryFieldSelector(t *testing.T) {
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	plan := domain.DeliveryPlan{
		RuleID:      "rul_1",
		RuleName:    "Finance Drop",
		ActionName:  "Slack Alert",
		TriggerKind: domain.TriggerFileChange,
		Timezone:    "UTC",
		File: &domain.FileContext{
			Name:      "ledger.csv",
			Size:      2048,
			SizeHuman: "2.0 KiB",
			Event:     "created",
			SHA256:    "0123456789abcdef0123456789abcdef",
		},
	}
	atts := []domain.AttachmentRecord{{DeliveredName: "Ledger-2026.csv", Size: 2048}}
	sum := BuildStructuredSummary(plan, "dlv_1", 1, atts, now, "https://wp.local/deliveries/dlv_1", "", "", "success", []string{"file_name", "file_sha256", "attachments"})
	if len(sum.Fields) != 3 {
		t.Fatalf("expected 3 selected fields, got %d: %+v", len(sum.Fields), sum.Fields)
	}
	if sum.Fields[0].Value != "ledger.csv" || !strings.HasPrefix(sum.Fields[1].Value, "0123456789abcdef") {
		t.Fatalf("unexpected field values: %+v", sum.Fields)
	}
}

func TestRenderS3Key(t *testing.T) {
	now := time.Date(2026, 11, 23, 8, 30, 0, 0, time.UTC)
	ctx := map[string]any{
		"rule": map[string]any{"name": "finance"},
		"file": map[string]any{"name": "raw.csv", "stem": "raw"},
	}
	att := &domain.AttachmentRecord{DeliveredName: "Sales-20261123.csv"}

	key, err := RenderS3Key("{YYYY}/{MM}/{DD}/{{ rule.name }}/{{ attachment.delivered_name }}", ctx, att, "/exports/", now, "UTC")
	if err != nil {
		t.Fatalf("RenderS3Key failed: %v", err)
	}
	if key != "exports/2026/11/23/finance/Sales-20261123.csv" {
		t.Fatalf("unexpected key: %s", key)
	}

	if _, err := RenderS3Key("../secret/{{ file.name }}", ctx, att, "", now, "UTC"); err == nil {
		t.Fatal("expected traversal rejection")
	}

	// Single-brace shorthand {file.name} uses DeliveredName when att != nil, and falls back to ctx.file.name.
	k1, err := RenderS3Key("{YYYY}/{MM}/{file.name}", ctx, att, "reports", now, "UTC")
	if err != nil || k1 != "reports/2026/11/Sales-20261123.csv" {
		t.Fatalf("unexpected single-brace att key: %q err=%v", k1, err)
	}
	k2, err := RenderS3Key("{YYYY}/{MM}/{DD}/{file.stem}{file.ext}", ctx, nil, "", now, "UTC")
	if err != nil || k2 != "2026/11/23/raw.csv" {
		t.Fatalf("unexpected single-brace file stem/ext key: %q err=%v", k2, err)
	}
	// Double-brace pongo2 {{file.name}} without spaces must remain intact for pongo2 evaluation.
	k3, err := RenderS3Key("{YYYY}/{{file.name}}", ctx, att, "", now, "UTC")
	if err != nil || k3 != "2026/raw.csv" {
		t.Fatalf("unexpected double-brace pongo2 key: %q err=%v", k3, err)
	}
}

func TestStructuredSummaryFieldAliasesAndLocalization(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	plan := domain.DeliveryPlan{
		RuleID:       "rul_1",
		RuleName:     "Finance Drop",
		ActionName:   "Feishu Alert",
		TriggerKind:  domain.TriggerFileChange,
		Timezone:     "UTC",
		TargetConfig: map[string]any{"locale": "zh-CN"},
		File: &domain.FileContext{
			Name:  "ledger.csv",
			Size:  2048,
			Event: "created",
		},
	}
	atts := []domain.AttachmentRecord{{
		SourceName:    "ledger.csv",
		DeliveredName: "Ledger-2026.csv",
		Size:          2048,
		DownloadURL:   "https://files.example.com/d/wpd_123",
	}}

	// Dot-notation, short, and underscore aliases all resolve cleanly to all 6 fields.
	for _, selector := range [][]string{
		{"file.name", "file.size", "rule.name", "event.type", "attachments", "download_url"},
		{"file", "size", "rule", "event", "attachments", "download_url"},
		{"file_name", "file_size", "rule", "file_event", "attachments", "download_url"},
	} {
		sum := BuildStructuredSummary(plan, "dlv_1", 1, atts, now, "https://wp.local/deliveries/dlv_1", "", "", "info", selector)
		if len(sum.Fields) != 6 {
			t.Fatalf("selector %v: expected 6 fields, got %d: %+v", selector, len(sum.Fields), sum.Fields)
		}
		wantLabels := []string{"文件", "大小", "规则", "事件", "附件", "下载链接"}
		for i, wantLbl := range wantLabels {
			if sum.Fields[i].Label != wantLbl {
				t.Fatalf("selector %v field[%d]: expected zh-CN label %q, got %q", selector, i, wantLbl, sum.Fields[i].Label)
			}
			if sum.Fields[i].Value == "" {
				t.Fatalf("selector %v field[%d] (%s) has empty value", selector, i, sum.Fields[i].Key)
			}
		}
		if sum.Fields[1].Value != "2.0 KiB" {
			t.Fatalf("expected fallback formatted size '2.0 KiB', got %q", sum.Fields[1].Value)
		}
		md := RenderSummaryMarkdown(sum)
		if !strings.Contains(md, "[查看详情](https://wp.local/deliveries/dlv_1)") ||
			!strings.Contains(md, "[下载 Ledger-2026.csv](https://files.example.com/d/wpd_123)") {
			t.Fatalf("expected localized zh-CN action links in summary markdown, got:\n%s", md)
		}
	}

	// Deduplicate equivalent aliases and default to English when locale is omitted.
	plan.TargetConfig = nil
	enSum := BuildStructuredSummary(plan, "dlv_1", 1, atts, now, "https://wp.local/deliveries/dlv_1", "", "", "info",
		[]string{"file", "file.name", "file_name", "rule.name", "download_url"})
	if len(enSum.Fields) != 3 {
		t.Fatalf("expected 3 deduplicated fields, got %d: %+v", len(enSum.Fields), enSum.Fields)
	}
	if enSum.Fields[0].Label != "File" || enSum.Fields[1].Label != "Rule" || enSum.Fields[2].Label != "Download" {
		t.Fatalf("expected default English labels, got %+v", enSum.Fields)
	}

	// Relative download URLs must not be emitted into download_url field or markdown links.
	relSum := BuildStructuredSummaryForLocale(plan, "dlv_1", 1, []domain.AttachmentRecord{{
		DeliveredName: "a.csv",
		Size:          10,
		DownloadURL:   "/d/wpd_relative",
	}}, now, "", "", "", "info", []string{"file.name", "download_url"}, "en")
	if len(relSum.Fields) != 1 || relSum.Fields[0].Key != "file_name" {
		t.Fatalf("expected relative download_url to be omitted, got %+v", relSum.Fields)
	}
	if strings.Contains(RenderSummaryMarkdown(relSum), "/d/wpd_relative") {
		t.Fatalf("relative download URL leaked into summary markdown")
	}

	// Localized catalog includes download_url with Chinese label.
	zhCatalog := SummaryFieldCatalogForLocale("zh-CN")
	foundDL := false
	for _, opt := range zhCatalog {
		if opt.Key == "download_url" && opt.Label == "下载链接" {
			foundDL = true
		}
	}
	if !foundDL {
		t.Fatalf("expected zh-CN SummaryFieldCatalog to contain download_url=下载链接, got %+v", zhCatalog)
	}
}
