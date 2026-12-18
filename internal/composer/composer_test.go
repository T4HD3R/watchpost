package composer

import (
	"strings"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

func TestRenderBlockTemplateAndUndeclaredVars(t *testing.T) {
	tpls := BuiltinTemplates()
	if len(tpls) < 2 {
		t.Fatalf("expected builtin templates")
	}
	tpl := tpls[0]
	tpl.SubjectTpl = "[{{ rule.name }}] {{ file.name }} {{ missing_var.foo }}"
	tpl.Blocks[0].Props["badge"] = "{{ z_missing }} {{ a_missing }}"

	plan := domain.DeliveryPlan{
		RuleID:      "rul_1",
		RuleName:    "Daily Export",
		ActionID:    "act_1",
		ActionName:  "Email Finance",
		TriggerKind: domain.TriggerFileChange,
		Timezone:    "UTC",
		File: &domain.FileContext{
			Name:      "sales_20261123.csv",
			Size:      2048,
			SizeHuman: "2.0 KiB",
			ModTime:   time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC),
			Event:     "created",
		},
	}
	atts := []domain.AttachmentRecord{
		{SourceName: "sales_20261123.csv", DeliveredName: "Finance-20261123.csv", Size: 2048},
	}

	ctx := BuildContext(plan, "dlv_1", 1, atts, time.Date(2026, 11, 23, 8, 5, 0, 0, time.UTC), "https://wp.local/deliveries/dlv_1", DefaultBrand())
	out, err := Render(RenderInput{
		Template:    tpl,
		Context:     ctx,
		Attachments: atts,
		Brand:       DefaultBrand(),
	})
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	if !strings.Contains(out.Subject, "[Daily Export] sales_20261123.csv") {
		t.Fatalf("unexpected subject: %q", out.Subject)
	}
	if !strings.Contains(out.HTML, "Finance-20261123.csv") || !strings.Contains(out.HTML, "Inspect Delivery Record") {
		t.Fatalf("rendered HTML missing expected block output")
	}
	wantUndeclared := []string{"a_missing", "missing_var.foo", "z_missing"}
	if len(out.UndeclaredVariables) != len(wantUndeclared) {
		t.Fatalf("expected undeclared variables %v, got %v", wantUndeclared, out.UndeclaredVariables)
	}
	for i, w := range wantUndeclared {
		if out.UndeclaredVariables[i] != w {
			t.Fatalf("expected sorted undeclared[%d]=%q, got %v", i, w, out.UndeclaredVariables)
		}
	}

	// Verify sandbox blocks include, macro, and lorem tags.
	for _, expr := range []string{
		`{% include "/etc/passwd" %}`,
		`{% macro x() %}hi{% endmacro %}{{ x() }}`,
		`{% lorem 100 p %}`,
	} {
		if _, err := RenderString(expr, ctx); err == nil {
			t.Fatalf("expected sandboxed pongo2 to reject %q", expr)
		}
	}
}

func TestRenderNoDoubleEscapingAndSecurityGuards(t *testing.T) {
	plan := domain.DeliveryPlan{
		RuleID:      "rul_2",
		RuleName:    "R&D Ops",
		ActionID:    "act_2",
		ActionName:  "Notify",
		TriggerKind: domain.TriggerFileChange,
		Timezone:    "UTC",
		File: &domain.FileContext{
			Name:      "Bob's_Q1&Q2.csv",
			Size:      1024,
			SizeHuman: "1.0 KiB",
			ModTime:   time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC),
			Event:     "created",
		},
	}
	brand := BrandSettings{
		ProductName: "Watchpost",
		AccentColor: "#18181b;background-image:url(https://evil.invalid/x.png)",
		LogoURL:     "javascript:alert(1)",
	}
	ctx := BuildContext(plan, "dlv_2", 1, nil, time.Date(2026, 11, 23, 8, 5, 0, 0, time.UTC), "https://wp.local/deliveries/dlv_2?a=1&b=2", brand)

	tpl := domain.ContentTemplate{
		Mode:       domain.TemplateModeBlocks,
		Theme:      "branded",
		SubjectTpl: "[{{ rule.name }}] {{ file.name }}",
		Blocks: []domain.ContentBlock{
			{ID: "h1", Type: "header", Props: map[string]any{"badge": "R&D", "title": "{{ rule.name }}"}},
			{ID: "b1", Type: "button", Props: map[string]any{"label": "Open", "url": "{{ delivery.detail_url }}"}},
			{ID: "b2", Type: "button", Props: map[string]any{"label": "Bad", "url": "javascript:alert(1)"}},
		},
	}

	out, err := Render(RenderInput{Template: tpl, Context: ctx, Brand: brand})
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	if out.Subject != "[R&D Ops] Bob's_Q1&Q2.csv" {
		t.Fatalf("expected raw subject without HTML entities, got %q", out.Subject)
	}
	if strings.Contains(out.HTML, "&amp;amp;") {
		t.Fatalf("detected HTML double-escaping in output: %s", out.HTML)
	}
	if !strings.Contains(out.HTML, `href="https://wp.local/deliveries/dlv_2?a=1&amp;b=2"`) {
		t.Fatalf("expected properly single-escaped query param in button href")
	}
	if strings.Contains(out.HTML, "javascript:alert(1)") {
		t.Fatalf("unsafe javascript: scheme leaked into HTML")
	}
	if strings.Contains(out.HTML, "evil.invalid") {
		t.Fatalf("CSS injection in accent_color leaked into HTML")
	}

	// HTML mode keeps pongo2 autoescape enabled.
	htmlOut, err := Render(RenderInput{
		Template: domain.ContentTemplate{
			Mode:    domain.TemplateModeHTML,
			HTMLTpl: "<p>{{ rule.name }}</p>",
		},
		Context: ctx,
		Brand:   DefaultBrand(),
	})
	if err != nil || !strings.Contains(htmlOut.HTML, "&amp;") {
		t.Fatalf("expected HTML mode to autoescape variables, got err=%v html=%q", err, htmlOut.HTML)
	}

	// Verify output size cap prevents exponential doubling DoS.
	bomb := `{% set s = "0123456789abcdef" %}` + strings.Repeat(`{% set s = s|add:s %}`, 18) + `{{ s }}`
	if _, err := RenderString(bomb, ctx); err == nil {
		t.Fatalf("expected output cap to reject >512 KiB rendered output")
	}
}

func TestKeyValueLabelCellPreventsNarrowWrapping(t *testing.T) {
	plan := domain.DeliveryPlan{
		RuleID:      "rul_kv",
		RuleName:    "Settlement",
		ActionID:    "act_kv",
		ActionName:  "Email",
		TriggerKind: domain.TriggerFileChange,
		Timezone:    "UTC",
		File: &domain.FileContext{
			Name:      "very_long_settlement_report_20261212_final_checksum_verified.csv",
			Size:      4096,
			SizeHuman: "4.0 KiB",
			ModTime:   time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC),
			Event:     "created",
		},
	}
	ctx := BuildContext(plan, "dlv_kv", 1, nil, time.Date(2026, 12, 12, 8, 5, 0, 0, time.UTC), "", DefaultBrand())
	tpl := domain.ContentTemplate{
		Mode:       domain.TemplateModeBlocks,
		Theme:      "clean",
		SubjectTpl: "Report",
		Blocks: []domain.ContentBlock{
			{
				ID:   "kv_1",
				Type: "key_value",
				Props: map[string]any{
					"items": []any{
						map[string]any{"label": "源文件", "value": "{{ file.name }}"},
					},
				},
			},
		},
	}
	out, err := Render(RenderInput{Template: tpl, Context: ctx, Brand: DefaultBrand()})
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	for _, want := range []string{"white-space: nowrap;", "min-width: 110px;", "vertical-align: top;", "源文件"} {
		if !strings.Contains(out.HTML, want) {
			t.Fatalf("expected key_value HTML to contain %q, got:\n%s", want, out.HTML)
		}
	}
}
