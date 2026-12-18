package composer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/flosch/pongo2/v6"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"

	"github.com/T4HD3R/watchpost/internal/domain"
)

type denyLoader struct{}

func (denyLoader) Abs(_, name string) string { return name }
func (denyLoader) Get(_ string) (io.Reader, error) {
	return nil, errors.New("filesystem template loading is disabled")
}

const maxRenderedOutputBytes = 512 * 1024

var errOutputLimitExceeded = errors.New("rendered template output exceeds 512 KiB limit")

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		return 0, errOutputLimitExceeded
	}
	return l.buf.Write(p)
}

func newSandboxSet(name string) *pongo2.TemplateSet {
	ts := pongo2.NewSet(name, denyLoader{})
	for _, tag := range []string{"include", "extends", "ssi", "import", "from", "macro", "lorem"} {
		_ = ts.BanTag(tag)
	}
	return ts
}

var (
	sandboxSet = newSandboxSet("watchpost-sandbox")

	mdEngine = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(gmhtml.WithHardWraps()),
	)

	varExprRe  = regexp.MustCompile(`\{\{\s*([a-zA-Z_][a-zA-Z0-9_.]*)\s*(?:\|[^}]*)?\}\}`)
	hexColorRe = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
)

func sanitizeAccentColor(raw string) string {
	c := strings.TrimSpace(raw)
	if hexColorRe.MatchString(c) {
		return c
	}
	return "#18181b"
}

func sanitizeURL(raw string, allowMailto bool) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		if parsed.Host == "" {
			return ""
		}
		return trimmed
	case "mailto":
		if allowMailto && parsed.Opaque != "" {
			return trimmed
		}
		return ""
	default:
		return ""
	}
}

// BrandSettings controls global visual styling for rendered emails.
type BrandSettings struct {
	ProductName string `json:"product_name"`
	LogoURL     string `json:"logo_url"`
	AccentColor string `json:"accent_color"`
	FooterText  string `json:"footer_text"`
	FromName    string `json:"from_name"`
}

func DefaultBrand() BrandSettings {
	return BrandSettings{
		ProductName: "Watchpost",
		AccentColor: "#18181b",
		FooterText:  "Delivered by Watchpost",
		FromName:    "Watchpost",
	}
}

// RenderInput encapsulates all template inputs for delivery or edit-time preview.
type RenderInput struct {
	Template    domain.ContentTemplate
	Context     map[string]any
	Attachments []domain.AttachmentRecord
	Brand       BrandSettings
}

// RenderOutput is the compiled result ready for outbound channel delivery or UI preview.
type RenderOutput struct {
	Subject             string   `json:"subject"`
	HTML                string   `json:"html"`
	Text                string   `json:"text"`
	JSON                string   `json:"json,omitempty"`
	UndeclaredVariables []string `json:"undeclared_variables,omitempty"`
}

// BuildContext constructs the standard variable map exposed to all templates.
func BuildContext(
	plan domain.DeliveryPlan,
	deliveryID string,
	attempt int,
	attachments []domain.AttachmentRecord,
	runAt time.Time,
	detailURL string,
	brand BrandSettings,
) map[string]any {
	loc := time.UTC
	if plan.Timezone != "" {
		if loaded, err := time.LoadLocation(plan.Timezone); err == nil {
			loc = loaded
		}
	}
	localRun := runAt.In(loc)

	fileMap := map[string]any{}
	if plan.File != nil {
		fileMap = map[string]any{
			"path":          plan.File.Path,
			"relative_path": plan.File.RelativePath,
			"name":          plan.File.Name,
			"stem":          plan.File.Stem,
			"ext":           plan.File.Ext,
			"size":          plan.File.Size,
			"size_human":    plan.File.SizeHuman,
			"sha256":        plan.File.SHA256,
			"mod_time":      plan.File.ModTime.In(loc).Format("2006-01-02 15:04:05 MST"),
			"event":         plan.File.Event,
		}
	}

	attList := make([]map[string]any, 0, len(attachments))
	firstDownloadURL := ""
	for _, a := range attachments {
		if firstDownloadURL == "" && a.DownloadURL != "" {
			firstDownloadURL = a.DownloadURL
		}
		attList = append(attList, map[string]any{
			"source_name":    a.SourceName,
			"delivered_name": a.DeliveredName,
			"size":           a.Size,
			"size_human":     domain.FormatBytes(a.Size),
			"sha256":         a.SHA256,
			"blob_sha256":    a.BlobSHA256,
			"content_type":   a.ContentType,
			"download_url":   a.DownloadURL,
		})
	}

	return map[string]any{
		"file": fileMap,
		"rule": map[string]any{
			"id":   plan.RuleID,
			"name": plan.RuleName,
		},
		"action": map[string]any{
			"id":   plan.ActionID,
			"name": plan.ActionName,
		},
		"delivery": map[string]any{
			"id":             deliveryID,
			"attempt":        attempt,
			"trigger_kind":   string(plan.TriggerKind),
			"run_at":         runAt.UTC().Format(time.RFC3339),
			"run_at_display": localRun.Format("2006-01-02 15:04:05 MST"),
			"detail_url":     detailURL,
		},
		"attachments":  attList,
		"download_url": firstDownloadURL,
		"vars":         plan.Variables,
		"brand": map[string]any{
			"product_name": brand.ProductName,
			"logo_url":     brand.LogoURL,
			"accent_color": brand.AccentColor,
			"footer_text":  brand.FooterText,
		},
	}
}

// RenderString evaluates a single pongo2 template string against ctx without HTML autoescaping.
func RenderString(src string, ctx map[string]any) (string, error) {
	if strings.TrimSpace(src) == "" {
		return "", nil
	}
	return renderSandboxed("{% autoescape off %}"+src+"{% endautoescape %}", ctx)
}

func renderHTMLString(src string, ctx map[string]any) (string, error) {
	if strings.TrimSpace(src) == "" {
		return "", nil
	}
	return renderSandboxed(src, ctx)
}

func renderSandboxed(src string, ctx map[string]any) (string, error) {
	tpl, err := sandboxSet.FromString(src)
	if err != nil {
		return "", domain.NewError(domain.ErrCodeTemplateSyntax, 400, fmt.Sprintf("template syntax error: %v", err)).WithCause(err)
	}
	lb := &limitedBuffer{max: maxRenderedOutputBytes}
	if err := tpl.ExecuteWriter(pongo2.Context(ctx), lb); err != nil {
		if errors.Is(err, errOutputLimitExceeded) {
			return "", domain.NewError(domain.ErrCodeTemplateSyntax, 400, errOutputLimitExceeded.Error()).WithCause(err)
		}
		return "", domain.NewError(domain.ErrCodeTemplateSyntax, 400, fmt.Sprintf("template execution error: %v", err)).WithCause(err)
	}
	return lb.buf.String(), nil
}

// Render compiles a ContentTemplate into subject, HTML, text, or JSON output.
func Render(in RenderInput) (RenderOutput, error) {
	var out RenderOutput
	brand := in.Brand
	if brand.ProductName == "" {
		brand = DefaultBrand()
	}

	subject, err := RenderString(in.Template.SubjectTpl, in.Context)
	if err != nil {
		return out, err
	}
	out.Subject = strings.TrimSpace(subject)

	undeclared := make(map[string]struct{})
	collectUndeclared(in.Template.SubjectTpl, in.Context, undeclared)

	switch in.Template.Mode {
	case domain.TemplateModeBlocks:
		bodyHTML, bodyText, err := renderBlocks(in.Template.Blocks, in.Template.Theme, in.Context, in.Attachments, brand, undeclared)
		if err != nil {
			return out, err
		}
		out.HTML = wrapEmailShell(in.Template.Theme, out.Subject, bodyHTML, brand)
		out.Text = bodyText

	case domain.TemplateModeMarkdown:
		collectUndeclared(in.Template.MarkdownTpl, in.Context, undeclared)
		renderedMD, err := RenderString(in.Template.MarkdownTpl, in.Context)
		if err != nil {
			return out, err
		}
		var htmlBuf bytes.Buffer
		if err := mdEngine.Convert([]byte(renderedMD), &htmlBuf); err != nil {
			return out, err
		}
		out.HTML = wrapEmailShell(in.Template.Theme, out.Subject, htmlBuf.String(), brand)
		out.Text = renderedMD

	case domain.TemplateModeHTML:
		collectUndeclared(in.Template.HTMLTpl, in.Context, undeclared)
		renderedHTML, err := renderHTMLString(in.Template.HTMLTpl, in.Context)
		if err != nil {
			return out, err
		}
		out.HTML = renderedHTML
		if in.Template.TextTpl != "" {
			collectUndeclared(in.Template.TextTpl, in.Context, undeclared)
			txt, err := RenderString(in.Template.TextTpl, in.Context)
			if err != nil {
				return out, err
			}
			out.Text = txt
		}

	case domain.TemplateModeRawJSON:
		collectUndeclared(in.Template.JSONTpl, in.Context, undeclared)
		renderedJSON, err := RenderString(in.Template.JSONTpl, in.Context)
		if err != nil {
			return out, err
		}
		var js any
		if err := json.Unmarshal([]byte(renderedJSON), &js); err != nil {
			return out, domain.NewError(domain.ErrCodeTemplateSyntax, 400, fmt.Sprintf("rendered JSON template is not valid JSON: %v", err)).WithCause(err)
		}
		out.JSON = renderedJSON
		out.Text = renderedJSON

	case domain.TemplateModeStructured:
		collectUndeclared(in.Template.MarkdownTpl, in.Context, undeclared)
		renderedMD, err := RenderString(in.Template.MarkdownTpl, in.Context)
		if err != nil {
			return out, err
		}
		out.Text = renderedMD

	default:
		return out, domain.ValidationError("unsupported template mode", map[string]any{"mode": string(in.Template.Mode)})
	}

	if len(undeclared) > 0 {
		out.UndeclaredVariables = make([]string, 0, len(undeclared))
		for k := range undeclared {
			out.UndeclaredVariables = append(out.UndeclaredVariables, k)
		}
		slices.Sort(out.UndeclaredVariables)
	}
	return out, nil
}

func renderBlocks(
	blocks []domain.ContentBlock,
	theme string,
	ctx map[string]any,
	attachments []domain.AttachmentRecord,
	brand BrandSettings,
	undeclared map[string]struct{},
) (string, string, error) {
	var htmlParts []string
	var textParts []string
	accent := sanitizeAccentColor(brand.AccentColor)
	monoFont := ""
	if theme == "technical" {
		monoFont = "font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;"
	}

	for _, blk := range blocks {
		props := blk.Props
		if props == nil {
			props = map[string]any{}
		}
		switch blk.Type {
		case "header":
			titleRaw := strProp(props, "title")
			subRaw := strProp(props, "subtitle")
			badgeRaw := strProp(props, "badge")
			collectUndeclared(titleRaw, ctx, undeclared)
			collectUndeclared(subRaw, ctx, undeclared)
			collectUndeclared(badgeRaw, ctx, undeclared)
			title, err := RenderString(titleRaw, ctx)
			if err != nil {
				return "", "", err
			}
			sub, err := RenderString(subRaw, ctx)
			if err != nil {
				return "", "", err
			}
			badge, err := RenderString(badgeRaw, ctx)
			if err != nil {
				return "", "", err
			}
			var b strings.Builder
			b.WriteString(`<div style="margin-bottom:20px;">`)
			if badge != "" {
				fmt.Fprintf(&b, `<span style="display:inline-block;padding:2px 10px;border-radius:999px;font-size:12px;font-weight:600;background:#f4f4f5;color:%s;margin-bottom:8px;">%s</span><br>`,
					html.EscapeString(accent), html.EscapeString(badge))
			}
			fmt.Fprintf(&b, `<h1 style="margin:0;font-size:22px;line-height:1.3;font-weight:600;color:#09090b;letter-spacing:-0.02em;">%s</h1>`,
				html.EscapeString(title))
			if sub != "" {
				fmt.Fprintf(&b, `<p style="margin:6px 0 0;font-size:14px;color:#71717a;">%s</p>`, html.EscapeString(sub))
			}
			b.WriteString(`</div>`)
			htmlParts = append(htmlParts, b.String())
			textParts = append(textParts, title+"\n"+sub)

		case "markdown":
			contentRaw := strProp(props, "content")
			collectUndeclared(contentRaw, ctx, undeclared)
			rendered, err := RenderString(contentRaw, ctx)
			if err != nil {
				return "", "", err
			}
			var mdBuf bytes.Buffer
			if err := mdEngine.Convert([]byte(rendered), &mdBuf); err != nil {
				return "", "", err
			}
			htmlParts = append(htmlParts, fmt.Sprintf(`<div style="margin:14px 0;font-size:14px;line-height:1.65;color:#27272a;%s">%s</div>`, monoFont, mdBuf.String()))
			textParts = append(textParts, rendered)

		case "key_value":
			rows := kvRowsProp(props, "items")
			if len(rows) == 0 {
				continue
			}
			var b strings.Builder
			b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="margin:16px 0;border-collapse:collapse;border:1px solid #e4e4e7;border-radius:8px;overflow:hidden;">`)
			for _, row := range rows {
				collectUndeclared(row.Label, ctx, undeclared)
				collectUndeclared(row.Value, ctx, undeclared)
				lbl, err := RenderString(row.Label, ctx)
				if err != nil {
					return "", "", err
				}
				val, err := RenderString(row.Value, ctx)
				if err != nil {
					return "", "", err
				}
				fmt.Fprintf(&b,
					`<tr><td style="padding:10px 14px;border-bottom:1px solid #f4f4f5;font-size:13px;color:#71717a;width:36%%;white-space: nowrap; min-width: 110px; vertical-align: top;">%s</td><td style="padding:10px 14px;border-bottom:1px solid #f4f4f5;font-size:13px;color:#09090b;font-weight:500;word-break:break-word;%s">%s</td></tr>`,
					html.EscapeString(lbl), monoFont, html.EscapeString(val),
				)
				textParts = append(textParts, fmt.Sprintf("%s: %s", lbl, val))
			}
			b.WriteString(`</table>`)
			htmlParts = append(htmlParts, b.String())

		case "attachments":
			if len(attachments) == 0 {
				continue
			}
			titleRaw := strProp(props, "title")
			if titleRaw == "" {
				titleRaw = "Attachments"
			}
			collectUndeclared(titleRaw, ctx, undeclared)
			title, err := RenderString(titleRaw, ctx)
			if err != nil {
				return "", "", err
			}
			var b strings.Builder
			fmt.Fprintf(&b, `<div style="margin:18px 0;"><div style="font-size:12px;font-weight:600;text-transform:uppercase;letter-spacing:0.04em;color:#71717a;margin-bottom:8px;">%s</div>`,
				html.EscapeString(title))
			b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="border-collapse:collapse;border:1px solid #e4e4e7;">`)
			for _, a := range attachments {
				linkHTML := ""
				if safeDL := sanitizeURL(a.DownloadURL, false); safeDL != "" {
					linkHTML = fmt.Sprintf(` &middot; <a href="%s" style="color:%s;text-decoration:none;font-weight:500;">Download</a>`,
						html.EscapeString(safeDL), html.EscapeString(accent))
				}
				fmt.Fprintf(&b,
					`<tr><td style="padding:9px 14px;border-bottom:1px solid #f4f4f5;font-size:13px;color:#09090b;font-weight:500;">%s</td><td align="right" style="padding:9px 14px;border-bottom:1px solid #f4f4f5;font-size:12px;color:#71717a;white-space:nowrap;">%s%s</td></tr>`,
					html.EscapeString(a.DeliveredName), html.EscapeString(domain.FormatBytes(a.Size)), linkHTML,
				)
				if a.DownloadURL != "" {
					textParts = append(textParts, fmt.Sprintf("- %s (%s) — %s", a.DeliveredName, domain.FormatBytes(a.Size), a.DownloadURL))
				} else {
					textParts = append(textParts, fmt.Sprintf("- %s (%s)", a.DeliveredName, domain.FormatBytes(a.Size)))
				}
			}
			b.WriteString(`</table></div>`)
			htmlParts = append(htmlParts, b.String())

		case "callout":
			textRaw := strProp(props, "content")
			tone := strProp(props, "tone")
			collectUndeclared(textRaw, ctx, undeclared)
			rendered, err := RenderString(textRaw, ctx)
			if err != nil {
				return "", "", err
			}
			borderColor := "#3f3f46"
			bgColor := "#f4f4f5"
			switch tone {
			case "warning":
				borderColor, bgColor = "#d97706", "#fffbeb"
			case "danger":
				borderColor, bgColor = "#dc2626", "#fef2f2"
			case "success":
				borderColor, bgColor = "#16a34a", "#f0fdf4"
			}
			htmlParts = append(htmlParts, fmt.Sprintf(
				`<div style="margin:16px 0;padding:12px 16px;border-left:3px solid %s;background:%s;font-size:13px;line-height:1.6;color:#27272a;">%s</div>`,
				borderColor, bgColor, html.EscapeString(rendered),
			))
			textParts = append(textParts, "> "+rendered)

		case "button":
			labelRaw := strProp(props, "label")
			urlRaw := strProp(props, "url")
			collectUndeclared(labelRaw, ctx, undeclared)
			collectUndeclared(urlRaw, ctx, undeclared)
			label, err := RenderString(labelRaw, ctx)
			if err != nil {
				return "", "", err
			}
			href, err := RenderString(urlRaw, ctx)
			if err != nil {
				return "", "", err
			}
			safeHref := sanitizeURL(href, true)
			if safeHref == "" {
				continue
			}
			htmlParts = append(htmlParts, fmt.Sprintf(
				`<div style="margin:20px 0;"><a href="%s" style="display:inline-block;padding:10px 18px;border-radius:8px;background:%s;color:#ffffff;font-size:14px;font-weight:500;text-decoration:none;">%s</a></div>`,
				html.EscapeString(safeHref), html.EscapeString(accent), html.EscapeString(label),
			))
			textParts = append(textParts, fmt.Sprintf("%s: %s", label, safeHref))

		case "divider":
			htmlParts = append(htmlParts, `<hr style="border:none;border-top:1px solid #e4e4e7;margin:20px 0;">`)
			textParts = append(textParts, "---")

		case "footer":
			noteRaw := strProp(props, "text")
			collectUndeclared(noteRaw, ctx, undeclared)
			note, err := RenderString(noteRaw, ctx)
			if err != nil {
				return "", "", err
			}
			if note != "" {
				htmlParts = append(htmlParts, fmt.Sprintf(`<p style="margin:18px 0 0;font-size:12px;color:#71717a;">%s</p>`, html.EscapeString(note)))
				textParts = append(textParts, note)
			}
		}
	}

	return strings.Join(htmlParts, "\n"), strings.Join(textParts, "\n\n"), nil
}

func wrapEmailShell(theme, subject, bodyHTML string, brand BrandSettings) string {
	accent := sanitizeAccentColor(brand.AccentColor)
	topBar := ""
	if theme == "branded" {
		topBar = fmt.Sprintf(`<tr><td style="height:4px;background:%s;font-size:0;line-height:0;">&nbsp;</td></tr>`, html.EscapeString(accent))
	}
	logoHTML := fmt.Sprintf(`<span style="font-size:14px;font-weight:600;color:#09090b;">%s</span>`, html.EscapeString(brand.ProductName))
	if safeLogo := sanitizeURL(brand.LogoURL, false); safeLogo != "" {
		logoHTML = fmt.Sprintf(`<img src="%s" alt="%s" style="max-height:28px;border:0;display:block;">`,
			html.EscapeString(safeLogo), html.EscapeString(brand.ProductName))
	}
	footer := brand.FooterText
	if footer == "" {
		footer = "Delivered by " + brand.ProductName
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>%s</title>
</head>
<body style="margin:0;padding:0;background-color:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;-webkit-font-smoothing:antialiased;">
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="background-color:#f4f4f5;padding:32px 16px;">
<tr><td align="center">
<table role="presentation" width="600" cellpadding="0" cellspacing="0" style="max-width:600px;width:100%%;background-color:#ffffff;border:1px solid #e4e4e7;border-radius:12px;overflow:hidden;">
%s
<tr><td style="padding:20px 28px 16px;border-bottom:1px solid #f4f4f5;">%s</td></tr>
<tr><td style="padding:24px 28px;">%s</td></tr>
<tr><td style="padding:16px 28px;background-color:#fafafa;border-top:1px solid #f4f4f5;font-size:12px;color:#71717a;">%s</td></tr>
</table>
</td></tr>
</table>
</body>
</html>`, html.EscapeString(subject), topBar, logoHTML, bodyHTML, html.EscapeString(footer))
}

func collectUndeclared(src string, ctx map[string]any, dst map[string]struct{}) {
	for _, match := range varExprRe.FindAllStringSubmatch(src, -1) {
		if len(match) < 2 {
			continue
		}
		path := match[1]
		if !lookupPath(ctx, strings.Split(path, ".")) {
			dst[path] = struct{}{}
		}
	}
}

func lookupPath(cur any, parts []string) bool {
	if len(parts) == 0 {
		return true
	}
	m, ok := cur.(map[string]any)
	if !ok {
		return false
	}
	next, exists := m[parts[0]]
	if !exists {
		return false
	}
	return lookupPath(next, parts[1:])
}

func strProp(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

type kvRow struct {
	Label string
	Value string
}

func kvRowsProp(m map[string]any, key string) []kvRow {
	raw, ok := m[key]
	if !ok {
		return nil
	}
	slice, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]kvRow, 0, len(slice))
	for _, item := range slice {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, kvRow{
			Label: strProp(obj, "label"),
			Value: strProp(obj, "value"),
		})
	}
	return out
}

// BuiltinTemplates returns the default artifact-delivery templates seeded on initial boot.
func BuiltinTemplates() []domain.ContentTemplate {
	return []domain.ContentTemplate{
		{
			Key:        "file-delivery",
			Name:       "File Artifact Delivery",
			Category:   domain.CategoryEmail,
			Mode:       domain.TemplateModeBlocks,
			Theme:      "clean",
			SubjectTpl: "[{{ rule.name }}] {{ file.name }}",
			IsBuiltin:  true,
			Enabled:    true,
			Blocks: []domain.ContentBlock{
				{
					ID:   "blk_hdr",
					Type: "header",
					Props: map[string]any{
						"badge":    "Artifact Delivered",
						"title":    "{{ rule.name }}",
						"subtitle": "Triggered at {{ delivery.run_at_display }}",
					},
				},
				{
					ID:   "blk_md",
					Type: "markdown",
					Props: map[string]any{
						"content": "A new file has arrived and passed stability checks. Please find the renamed artifact attached below.",
					},
				},
				{
					ID:   "blk_kv",
					Type: "key_value",
					Props: map[string]any{
						"items": []any{
							map[string]any{"label": "Source File", "value": "{{ file.name }}"},
							map[string]any{"label": "Size", "value": "{{ file.size_human }}"},
							map[string]any{"label": "Modified At", "value": "{{ file.mod_time }}"},
							map[string]any{"label": "Delivery ID", "value": "{{ delivery.id }}"},
						},
					},
				},
				{
					ID:    "blk_att",
					Type:  "attachments",
					Props: map[string]any{"title": "Delivered Attachments"},
				},
				{
					ID:   "blk_btn",
					Type: "button",
					Props: map[string]any{
						"label": "Inspect Delivery Record",
						"url":   "{{ delivery.detail_url }}",
					},
				},
			},
		},
		{
			Key:        "scheduled-report",
			Name:       "Scheduled Report Dispatch",
			Category:   domain.CategoryEmail,
			Mode:       domain.TemplateModeBlocks,
			Theme:      "branded",
			SubjectTpl: "{{ rule.name }} — {{ delivery.run_at_display }}",
			IsBuiltin:  true,
			Enabled:    true,
			Blocks: []domain.ContentBlock{
				{
					ID:   "blk_hdr",
					Type: "header",
					Props: map[string]any{
						"badge":    "Scheduled Dispatch",
						"title":    "{{ rule.name }}",
						"subtitle": "Scheduled run at {{ delivery.run_at_display }}",
					},
				},
				{
					ID:   "blk_md",
					Type: "markdown",
					Props: map[string]any{
						"content": "Your scheduled report package is ready. All files were verified against configured freshness rules.",
					},
				},
				{
					ID:    "blk_att",
					Type:  "attachments",
					Props: map[string]any{"title": "Included Files"},
				},
			},
		},
		{
			Key:         "im-summary-default",
			Name:        "IM Artifact Summary",
			Category:    domain.CategoryIM,
			Mode:        domain.TemplateModeStructured,
			SubjectTpl:  "{{ rule.name }}",
			MarkdownTpl: "**{{ rule.name }}**\n- File: `{{ file.name }}` ({{ file.size_human }})\n- Event: {{ file.event }}\n- Delivery: `{{ delivery.id }}`",
			IsBuiltin:   true,
			Enabled:     true,
		},
	}
}
