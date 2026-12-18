package composer

import (
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

// MarkdownDialect selects the platform-specific Markdown output format.
type MarkdownDialect string

const (
	DialectStandard     MarkdownDialect = "standard"
	DialectSlackMrkdwn  MarkdownDialect = "slack"
	DialectTelegramHTML MarkdownDialect = "telegram_html"
	DialectTelegramMDV2 MarkdownDialect = "telegram_mdv2"
	DialectDingTalk     MarkdownDialect = "dingtalk"
	DialectFeishu       MarkdownDialect = "feishu"
)

// SummaryField represents one key-value line in a cross-channel structured summary.
type SummaryField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// StructuredSummary is the normalized channel-agnostic summary payload rendered natively
// by Slack Block Kit, Discord Embeds, Telegram messages, DingTalk ActionCards, and Feishu Cards.
type StructuredSummary struct {
	Title       string                    `json:"title"`
	Subtitle    string                    `json:"subtitle,omitempty"`
	Body        string                    `json:"body,omitempty"`
	Tone        string                    `json:"tone,omitempty"`   // info | success | warning | danger
	Locale      string                    `json:"locale,omitempty"` // en | zh-CN
	Fields      []SummaryField            `json:"fields"`
	Attachments []domain.AttachmentRecord `json:"attachments,omitempty"`
	DetailURL   string                    `json:"detail_url,omitempty"`
	Footer      string                    `json:"footer,omitempty"`
	Timestamp   time.Time                 `json:"timestamp"`
}

// DefaultSummaryFields lists the default structured summary fields when a rule action does not customize them.
var DefaultSummaryFields = []string{
	"file_name",
	"file_size",
	"file_event",
	"attachments",
	"delivery_id",
	"run_at",
}

// SummaryFieldOption describes one selectable field in the Format Studio field picker.
type SummaryFieldOption struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// NormalizeLocale normalizes an optional locale identifier into a supported composer locale ("en" or "zh-CN").
func NormalizeLocale(locale string) string {
	s := strings.ToLower(strings.TrimSpace(locale))
	if strings.HasPrefix(s, "zh") {
		return "zh-CN"
	}
	return "en"
}

// ExtractLocale resolves the first configured "locale" string across one or more config maps, defaulting to "en".
func ExtractLocale(cfgs ...map[string]any) string {
	for _, cfg := range cfgs {
		if cfg == nil {
			continue
		}
		if raw, ok := cfg["locale"]; ok {
			if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
				return NormalizeLocale(s)
			}
		}
	}
	return "en"
}

// NormalizeSummaryFieldKey maps underscore, short, and dot-notation summary field keys to canonical keys.
func NormalizeSummaryFieldKey(key string) string {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "rule", "rule.name":
		return "rule"
	case "action", "action.name":
		return "action"
	case "trigger", "trigger.kind", "delivery.trigger_kind":
		return "trigger"
	case "file_name", "file", "file.name":
		return "file_name"
	case "file_path", "path", "file.path", "file.relative_path":
		return "file_path"
	case "file_size", "size", "file.size", "file.size_human":
		return "file_size"
	case "file_event", "event", "event.type", "file.event":
		return "file_event"
	case "file_sha256", "sha256", "file.sha256":
		return "file_sha256"
	case "file_mod_time", "mod_time", "file.mod_time":
		return "file_mod_time"
	case "attachments":
		return "attachments"
	case "download_url", "download":
		return "download_url"
	case "delivery_id", "delivery.id":
		return "delivery_id"
	case "attempt", "delivery.attempt":
		return "attempt"
	case "run_at", "timestamp", "delivery.run_at":
		return "run_at"
	default:
		return ""
	}
}

// LocalizedLabel returns the localized label for a canonical summary field or IM card action key.
func LocalizedLabel(key, locale string) string {
	zh := NormalizeLocale(locale) == "zh-CN"
	switch key {
	case "rule":
		if zh {
			return "规则"
		}
		return "Rule"
	case "action":
		if zh {
			return "动作"
		}
		return "Action"
	case "trigger":
		if zh {
			return "触发方式"
		}
		return "Trigger"
	case "file_name":
		if zh {
			return "文件"
		}
		return "File"
	case "file_path":
		if zh {
			return "路径"
		}
		return "Path"
	case "file_size":
		if zh {
			return "大小"
		}
		return "Size"
	case "file_event":
		if zh {
			return "事件"
		}
		return "Event"
	case "file_sha256":
		return "SHA-256"
	case "file_mod_time":
		if zh {
			return "修改时间"
		}
		return "Modified"
	case "attachments":
		if zh {
			return "附件"
		}
		return "Attachments"
	case "download_url":
		if zh {
			return "下载链接"
		}
		return "Download"
	case "delivery_id":
		if zh {
			return "投递 ID"
		}
		return "Delivery ID"
	case "attempt":
		if zh {
			return "尝试次数"
		}
		return "Attempt"
	case "run_at":
		if zh {
			return "时间"
		}
		return "Timestamp"
	case "inspect_delivery":
		if zh {
			return "查看详情"
		}
		return "Inspect Delivery"
	case "download_artifact":
		if zh {
			return "下载附件"
		}
		return "Download Artifact"
	default:
		return key
	}
}

// LocalizedDownloadLabel builds a localized button or link label for downloading an artifact.
func LocalizedDownloadLabel(filename, locale string) string {
	name := strings.TrimSpace(filename)
	if name == "" {
		return LocalizedLabel("download_artifact", locale)
	}
	if NormalizeLocale(locale) == "zh-CN" {
		return "下载 " + name
	}
	return "Download " + name
}

// SummaryFieldCatalog returns all selectable structured summary field descriptors in English.
func SummaryFieldCatalog() []SummaryFieldOption {
	return SummaryFieldCatalogForLocale("en")
}

// SummaryFieldCatalogForLocale returns all selectable structured summary field descriptors localized for locale.
func SummaryFieldCatalogForLocale(locale string) []SummaryFieldOption {
	loc := NormalizeLocale(locale)
	keys := []string{
		"rule",
		"action",
		"trigger",
		"file_name",
		"file_path",
		"file_size",
		"file_event",
		"file_sha256",
		"file_mod_time",
		"attachments",
		"download_url",
		"delivery_id",
		"attempt",
		"run_at",
	}
	out := make([]SummaryFieldOption, 0, len(keys))
	for _, k := range keys {
		out = append(out, SummaryFieldOption{
			Key:   k,
			Label: LocalizedLabel(k, loc),
		})
	}
	return out
}

// BuildStructuredSummary constructs a StructuredSummary using the requested field selector
// (or DefaultSummaryFields when fields is empty), honoring any locale in TargetConfig or FormatConfig.
func BuildStructuredSummary(
	plan domain.DeliveryPlan,
	deliveryID string,
	attempt int,
	attachments []domain.AttachmentRecord,
	runAt time.Time,
	detailURL string,
	title string,
	body string,
	tone string,
	fields []string,
) StructuredSummary {
	var tplFmt map[string]any
	if plan.TemplateSnapshot != nil {
		tplFmt = plan.TemplateSnapshot.FormatConfig
	}
	locale := ExtractLocale(plan.TargetConfig, tplFmt)
	return BuildStructuredSummaryForLocale(plan, deliveryID, attempt, attachments, runAt, detailURL, title, body, tone, fields, locale)
}

// BuildStructuredSummaryForLocale constructs a localized StructuredSummary using the requested field selector.
func BuildStructuredSummaryForLocale(
	plan domain.DeliveryPlan,
	deliveryID string,
	attempt int,
	attachments []domain.AttachmentRecord,
	runAt time.Time,
	detailURL string,
	title string,
	body string,
	tone string,
	fields []string,
	locale string,
) StructuredSummary {
	loc := time.UTC
	if plan.Timezone != "" {
		if loaded, err := time.LoadLocation(plan.Timezone); err == nil {
			loc = loaded
		}
	}
	localRun := runAt.In(loc)
	normLocale := NormalizeLocale(locale)

	if strings.TrimSpace(title) == "" {
		if plan.RuleName != "" {
			title = plan.RuleName
		} else {
			title = "Watchpost Delivery"
		}
	}
	if tone == "" {
		tone = "info"
	}

	selected := fields
	if len(selected) == 0 {
		selected = DefaultSummaryFields
	}

	attSummary := ""
	downloadURLs := make([]string, 0, len(attachments))
	if len(attachments) > 0 {
		names := make([]string, 0, len(attachments))
		for _, a := range attachments {
			name := strings.TrimSpace(a.DeliveredName)
			if name == "" {
				name = strings.TrimSpace(a.SourceName)
			}
			if name != "" {
				names = append(names, fmt.Sprintf("%s (%s)", name, domain.FormatBytes(a.Size)))
			}
			if safeDL := sanitizeURL(a.DownloadURL, false); safeDL != "" {
				downloadURLs = append(downloadURLs, safeDL)
			}
		}
		attSummary = strings.Join(names, ", ")
	}
	downloadSummary := strings.Join(downloadURLs, "\n")

	seen := make(map[string]struct{}, len(selected))
	resolved := make([]SummaryField, 0, len(selected))
	for _, key := range selected {
		canonical := NormalizeSummaryFieldKey(key)
		if canonical == "" {
			continue
		}
		if _, dup := seen[canonical]; dup {
			continue
		}
		seen[canonical] = struct{}{}
		label, val := resolveSummaryField(canonical, normLocale, plan, deliveryID, attempt, attSummary, downloadSummary, localRun, loc)
		if val == "" {
			continue
		}
		resolved = append(resolved, SummaryField{
			Key:   canonical,
			Label: label,
			Value: val,
		})
	}

	return StructuredSummary{
		Title:       title,
		Subtitle:    plan.ActionName,
		Body:        strings.TrimSpace(body),
		Tone:        tone,
		Locale:      normLocale,
		Fields:      resolved,
		Attachments: attachments,
		DetailURL:   detailURL,
		Footer:      "Watchpost",
		Timestamp:   runAt.UTC(),
	}
}

func resolveSummaryField(
	canonicalKey string,
	locale string,
	plan domain.DeliveryPlan,
	deliveryID string,
	attempt int,
	attSummary string,
	downloadSummary string,
	localRun time.Time,
	loc *time.Location,
) (string, string) {
	label := LocalizedLabel(canonicalKey, locale)
	switch canonicalKey {
	case "rule":
		return label, plan.RuleName
	case "action":
		return label, plan.ActionName
	case "trigger":
		return label, string(plan.TriggerKind)
	case "file_name":
		if plan.File != nil {
			return label, plan.File.Name
		}
	case "file_path":
		if plan.File != nil {
			if plan.File.RelativePath != "" {
				return label, plan.File.RelativePath
			}
			return label, plan.File.Path
		}
	case "file_size":
		if plan.File != nil {
			if plan.File.SizeHuman != "" {
				return label, plan.File.SizeHuman
			}
			if plan.File.Size > 0 {
				return label, domain.FormatBytes(plan.File.Size)
			}
		}
	case "file_event":
		if plan.File != nil && plan.File.Event != "" {
			return label, plan.File.Event
		}
		if plan.TriggerKind != "" {
			return label, string(plan.TriggerKind)
		}
	case "file_sha256":
		if plan.File != nil && plan.File.SHA256 != "" {
			sha := plan.File.SHA256
			if len(sha) > 16 {
				sha = sha[:16] + "…"
			}
			return label, sha
		}
	case "file_mod_time":
		if plan.File != nil && !plan.File.ModTime.IsZero() {
			return label, plan.File.ModTime.In(loc).Format("2006-01-02 15:04:05 MST")
		}
	case "attachments":
		return label, attSummary
	case "download_url":
		return label, downloadSummary
	case "delivery_id":
		return label, deliveryID
	case "attempt":
		if attempt > 0 {
			return label, fmt.Sprintf("#%d", attempt)
		}
	case "run_at":
		return label, localRun.Format("2006-01-02 15:04:05 MST")
	}
	return "", ""
}

// RenderSummaryMarkdown produces a clean standard Markdown fallback representation of a StructuredSummary.
func RenderSummaryMarkdown(s StructuredSummary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s**", s.Title)
	if s.Body != "" {
		b.WriteString("\n\n")
		b.WriteString(s.Body)
	}
	if len(s.Fields) > 0 {
		b.WriteString("\n")
		for _, f := range s.Fields {
			fmt.Fprintf(&b, "\n- **%s:** %s", f.Label, f.Value)
		}
	}
	for _, a := range s.Attachments {
		if safeDL := sanitizeURL(a.DownloadURL, false); safeDL != "" {
			name := strings.TrimSpace(a.DeliveredName)
			if name == "" {
				name = strings.TrimSpace(a.SourceName)
			}
			fmt.Fprintf(&b, "\n\n[%s](%s)", LocalizedDownloadLabel(name, s.Locale), safeDL)
		}
	}
	if s.DetailURL != "" {
		fmt.Fprintf(&b, "\n\n[%s](%s)", LocalizedLabel("inspect_delivery", s.Locale), s.DetailURL)
	}
	return b.String()
}

// ExtractSummaryFields extracts a []string field selector from TargetConfig["summary_fields"].
func ExtractSummaryFields(targetCfg map[string]any) []string {
	if targetCfg == nil {
		return nil
	}
	raw, ok := targetCfg["summary_fields"]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}

// ---------------------------------------------------------------------------
// Markdown Dialect Adapters
// ---------------------------------------------------------------------------

var (
	mdHeadingRe = regexp.MustCompile(`(?m)^#{1,6}\s+(.+?)\s*$`)
	mdLinkRe    = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	mdBoldRe    = regexp.MustCompile(`\*\*(.+?)\*\*`)
	mdItalicRe  = regexp.MustCompile(`(^|[^*])\*([^*]+?)\*([^*]|$)`)
	mdStrikeRe  = regexp.MustCompile(`~~(.+?)~~`)
	mdCodeRe    = regexp.MustCompile("`([^`\n]+)`")
	mdFenceRe   = regexp.MustCompile("(?s)```(?:[a-zA-Z0-9_-]*)\n?(.*?)```")
)

// AdaptMarkdown converts standard GFM/CommonMark text to a channel-specific Markdown dialect.
func AdaptMarkdown(md string, dialect MarkdownDialect) string {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	switch dialect {
	case DialectSlackMrkdwn:
		return adaptSlackMrkdwn(md)
	case DialectTelegramHTML:
		return adaptTelegramHTML(md)
	case DialectTelegramMDV2:
		return adaptTelegramMDV2(md)
	case DialectDingTalk:
		return adaptDingTalk(md)
	case DialectFeishu:
		return adaptFeishu(md)
	default:
		return md
	}
}

// adaptSlackMrkdwn maps CommonMark syntax to Slack mrkdwn while protecting code spans and fences.
func adaptSlackMrkdwn(md string) string {
	protected, tokens := protectCodeBlocks(md)
	protected = mdHeadingRe.ReplaceAllString(protected, "*$1*")
	protected = mdLinkRe.ReplaceAllString(protected, "<$2|$1>")
	protected = mdBoldRe.ReplaceAllString(protected, "*$1*")
	protected = mdStrikeRe.ReplaceAllString(protected, "~$1~")
	return restoreCodeBlocks(protected, tokens, func(t codeToken) string {
		if t.fenced {
			return "```\n" + t.body + "```"
		}
		return "`" + t.body + "`"
	})
}

// adaptTelegramHTML converts CommonMark into Telegram's supported safe HTML subset.
func adaptTelegramHTML(md string) string {
	protected, tokens := protectCodeBlocks(md)
	// Escape raw HTML first so user/file values cannot break Telegram's HTML parser.
	escaped := html.EscapeString(protected)
	escaped = mdHeadingRe.ReplaceAllString(escaped, "<b>$1</b>")
	escaped = mdLinkRe.ReplaceAllString(escaped, `<a href="$2">$1</a>`)
	escaped = mdBoldRe.ReplaceAllString(escaped, "<b>$1</b>")
	escaped = mdItalicRe.ReplaceAllString(escaped, "${1}<i>${2}</i>${3}")
	escaped = mdStrikeRe.ReplaceAllString(escaped, "<s>$1</s>")
	return restoreCodeBlocks(escaped, tokens, func(t codeToken) string {
		if t.fenced {
			return "<pre><code>" + html.EscapeString(strings.TrimSuffix(t.body, "\n")) + "</code></pre>"
		}
		return "<code>" + html.EscapeString(t.body) + "</code>"
	})
}

var telegramMDV2Special = strings.NewReplacer(
	`\`, `\\`,
	`_`, `\_`,
	`*`, `\*`,
	`[`, `\[`,
	`]`, `\]`,
	`(`, `\(`,
	`)`, `\)`,
	`~`, `\~`,
	"`", "\\`",
	`>`, `\>`,
	`#`, `\#`,
	`+`, `\+`,
	`-`, `\-`,
	`=`, `\=`,
	`|`, `\|`,
	`{`, `\{`,
	`}`, `\}`,
	`.`, `\.`,
	`!`, `\!`,
)

// adaptTelegramMDV2 escapes plain text safely for Telegram MarkdownV2 while retaining basic formatting.
func adaptTelegramMDV2(md string) string {
	protected, tokens := protectCodeBlocks(md)

	// Extract links and bold spans into placeholders before escaping plain text.
	var spans []string
	stash := func(rendered string) string {
		idx := len(spans)
		spans = append(spans, rendered)
		return fmt.Sprintf("\x00SPAN%d\x00", idx)
	}

	work := mdHeadingRe.ReplaceAllStringFunc(protected, func(m string) string {
		sub := mdHeadingRe.FindStringSubmatch(m)
		return stash("*" + telegramMDV2Special.Replace(sub[1]) + "*")
	})
	work = mdLinkRe.ReplaceAllStringFunc(work, func(m string) string {
		sub := mdLinkRe.FindStringSubmatch(m)
		urlEsc := strings.NewReplacer(`\`, `\\`, `)`, `\)`).Replace(sub[2])
		return stash("[" + telegramMDV2Special.Replace(sub[1]) + "](" + urlEsc + ")")
	})
	work = mdBoldRe.ReplaceAllStringFunc(work, func(m string) string {
		sub := mdBoldRe.FindStringSubmatch(m)
		return stash("*" + telegramMDV2Special.Replace(sub[1]) + "*")
	})
	work = mdStrikeRe.ReplaceAllStringFunc(work, func(m string) string {
		sub := mdStrikeRe.FindStringSubmatch(m)
		return stash("~" + telegramMDV2Special.Replace(sub[1]) + "~")
	})

	work = telegramMDV2Special.Replace(work)
	for i, s := range spans {
		work = strings.ReplaceAll(work, fmt.Sprintf("\x00SPAN%d\x00", i), s)
	}
	return restoreCodeBlocks(work, tokens, func(t codeToken) string {
		esc := strings.NewReplacer(`\`, `\\`, "`", "\\`").Replace(t.body)
		if t.fenced {
			return "```\n" + esc + "```"
		}
		return "`" + esc + "`"
	})
}

// adaptDingTalk normalizes single newlines to two-space hard breaks required by DingTalk Markdown cards.
func adaptDingTalk(md string) string {
	lines := strings.Split(md, "\n")
	inFence := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if !inFence && trimmed != "" && !strings.HasSuffix(line, "  ") && i < len(lines)-1 && strings.TrimSpace(lines[i+1]) != "" {
			lines[i] = line + "  "
		}
	}
	return strings.Join(lines, "\n")
}

// adaptFeishu converts ATX headings to bold text for Feishu lark_md compatibility.
func adaptFeishu(md string) string {
	protected, tokens := protectCodeBlocks(md)
	protected = mdHeadingRe.ReplaceAllString(protected, "**$1**")
	return restoreCodeBlocks(protected, tokens, func(t codeToken) string {
		if t.fenced {
			return "```\n" + t.body + "```"
		}
		return "`" + t.body + "`"
	})
}

type codeToken struct {
	fenced bool
	body   string
}

func protectCodeBlocks(src string) (string, []codeToken) {
	var tokens []codeToken
	out := mdFenceRe.ReplaceAllStringFunc(src, func(m string) string {
		sub := mdFenceRe.FindStringSubmatch(m)
		idx := len(tokens)
		tokens = append(tokens, codeToken{fenced: true, body: sub[1]})
		return fmt.Sprintf("\x00CODE%d\x00", idx)
	})
	out = mdCodeRe.ReplaceAllStringFunc(out, func(m string) string {
		sub := mdCodeRe.FindStringSubmatch(m)
		idx := len(tokens)
		tokens = append(tokens, codeToken{fenced: false, body: sub[1]})
		return fmt.Sprintf("\x00CODE%d\x00", idx)
	})
	return out, tokens
}

func restoreCodeBlocks(src string, tokens []codeToken, render func(codeToken) string) string {
	out := src
	for i, tok := range tokens {
		out = strings.ReplaceAll(out, fmt.Sprintf("\x00CODE%d\x00", i), render(tok))
	}
	return out
}

// ---------------------------------------------------------------------------
// Raw JSON Template Helper
// ---------------------------------------------------------------------------

// RenderRawJSON renders a pongo2 JSON template and verifies that the output is syntactically valid JSON.
func RenderRawJSON(tpl string, ctx map[string]any) (string, error) {
	if strings.TrimSpace(tpl) == "" {
		return "", domain.ValidationError("raw JSON template is empty", nil)
	}
	rendered, err := RenderString(tpl, ctx)
	if err != nil {
		return "", err
	}
	var js any
	if err := json.Unmarshal([]byte(rendered), &js); err != nil {
		return "", domain.NewError(
			domain.ErrCodeTemplateSyntax,
			400,
			fmt.Sprintf("rendered JSON template is not valid JSON: %v", err),
		).WithCause(err)
	}
	return strings.TrimSpace(rendered), nil
}

// ---------------------------------------------------------------------------
// S3 Object Key Templates
// ---------------------------------------------------------------------------

// RenderS3Key renders an S3 object key template using date placeholders + pongo2 variables,
// prepends prefix, normalizes slashes, and rejects path traversal segments.
func RenderS3Key(
	keyTpl string,
	ctx map[string]any,
	att *domain.AttachmentRecord,
	prefix string,
	now time.Time,
	tz string,
) (string, error) {
	loc := time.UTC
	if tz != "" {
		if loaded, err := time.LoadLocation(tz); err == nil {
			loc = loaded
		}
	}
	local := now.In(loc)

	if strings.TrimSpace(keyTpl) == "" {
		switch {
		case att != nil && att.DeliveredName != "":
			keyTpl = "{{ attachment.delivered_name }}"
		default:
			keyTpl = "{{ file.name }}"
		}
	}

	// Expand shorthand date tokens before pongo2 evaluation.
	expanded := strings.NewReplacer(
		"{YYYY}", local.Format("2006"),
		"{YY}", local.Format("06"),
		"{MM}", local.Format("01"),
		"{DD}", local.Format("02"),
		"{HH}", local.Format("15"),
		"{mm}", local.Format("04"),
		"{ss}", local.Format("05"),
		"{YYYYMMDD}", local.Format("20060102"),
		"{YYYY-MM-DD}", local.Format("2006-01-02"),
	).Replace(keyTpl)

	// Expand single-brace file shorthand tokens ({file.name}, {file.stem}, {file.ext}, {filename})
	// without disturbing double-brace pongo2 expressions ({{ file.name }} or {{file.name}}).
	expanded = expandSingleBraceFileTokens(expanded, ctx, att)

	renderCtx := maps.Clone(ctx)
	if renderCtx == nil {
		renderCtx = map[string]any{}
	}
	if att != nil {
		renderCtx["attachment"] = map[string]any{
			"source_name":    att.SourceName,
			"delivered_name": att.DeliveredName,
			"size":           att.Size,
			"size_human":     domain.FormatBytes(att.Size),
			"sha256":         att.SHA256,
			"content_type":   att.ContentType,
		}
	}

	rendered, err := RenderString(expanded, renderCtx)
	if err != nil {
		return "", err
	}

	combined := strings.TrimSpace(rendered)
	cleanPrefix := strings.Trim(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")
	if cleanPrefix != "" {
		combined = cleanPrefix + "/" + strings.TrimLeft(combined, "/")
	}
	combined = strings.ReplaceAll(combined, "\\", "/")

	// Collapse duplicate slashes and verify no traversal segments exist.
	rawParts := strings.Split(combined, "/")
	parts := make([]string, 0, len(rawParts))
	for _, seg := range rawParts {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", domain.ValidationError("S3 object key must not contain '..' path traversal segments", map[string]any{"key": combined})
		}
		parts = append(parts, seg)
	}
	if len(parts) == 0 {
		return "", domain.ValidationError("rendered S3 object key is empty", map[string]any{"key_template": keyTpl})
	}
	return strings.Join(parts, "/"), nil
}

var singleBraceFileTokenRe = regexp.MustCompile(`(\{?)\{(file\.name|file\.stem|file\.ext|filename)\}(\}?)`)

func expandSingleBraceFileTokens(src string, ctx map[string]any, att *domain.AttachmentRecord) string {
	if !strings.Contains(src, "{file") {
		return src
	}
	var fileName, fileStem, fileExt string
	if att != nil && att.DeliveredName != "" {
		fileName = att.DeliveredName
	}
	if fileMap, ok := ctx["file"].(map[string]any); ok {
		if fileName == "" {
			if s, ok := fileMap["name"].(string); ok {
				fileName = s
			}
		}
		if s, ok := fileMap["stem"].(string); ok {
			fileStem = s
		}
		if s, ok := fileMap["ext"].(string); ok {
			fileExt = s
		}
	}
	if fileName != "" {
		if fileExt == "" {
			fileExt = path.Ext(fileName)
		}
		if fileStem == "" {
			fileStem = strings.TrimSuffix(fileName, fileExt)
		}
	}

	return singleBraceFileTokenRe.ReplaceAllStringFunc(src, func(m string) string {
		sub := singleBraceFileTokenRe.FindStringSubmatch(m)
		if len(sub) < 4 {
			return m
		}
		// Leave double-brace pongo2 expressions untouched.
		if sub[1] == "{" && sub[3] == "}" {
			return m
		}
		var replacement string
		switch sub[2] {
		case "file.name", "filename":
			replacement = fileName
		case "file.stem":
			replacement = fileStem
		case "file.ext":
			replacement = fileExt
		}
		return sub[1] + replacement + sub[3]
	})
}
