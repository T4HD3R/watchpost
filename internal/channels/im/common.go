package im

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

const (
	storedPreviewLimit = 16_000
	responseBodyLimit  = 1_024
)

// RegisterAll registers all five IM channel drivers: Slack, Discord, Telegram, DingTalk, and Feishu.
func RegisterAll(reg *channels.Registry, ssrf security.SSRFPolicy, clock domain.Clock, version string) {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	reg.Register(NewSlackDriver(ssrf, clock, version))
	reg.Register(NewDiscordDriver(ssrf, clock, version))
	reg.Register(NewTelegramDriver(ssrf, clock, version))
	reg.Register(NewDingTalkDriver(ssrf, clock, version))
	reg.Register(NewFeishuDriver(ssrf, clock, version))
}

// resolveIMMode resolves the effective IM formatting mode: structured | markdown | raw_json.
// A TargetConfig format_mode of "" or "from_template" inherits from TemplateSnapshot.Mode.
func resolveIMMode(req channels.SendRequest) domain.TemplateMode {
	if m := strings.TrimSpace(strVal(req.Delivery.Plan.TargetConfig, "format_mode")); m != "" && m != "from_template" {
		return domain.TemplateMode(m)
	}
	if req.Delivery.Plan.TemplateSnapshot != nil && req.Delivery.Plan.TemplateSnapshot.Mode != "" {
		return req.Delivery.Plan.TemplateSnapshot.Mode
	}
	if req.Rendered.JSON != "" {
		return domain.TemplateModeRawJSON
	}
	if strings.TrimSpace(strVal(req.Delivery.Plan.TargetConfig, "raw_json_template")) != "" {
		return domain.TemplateModeRawJSON
	}
	return domain.TemplateModeStructured
}

// resolveRawJSON obtains validated raw JSON from Rendered.JSON or TargetConfig["raw_json_template"].
func resolveRawJSON(req channels.SendRequest, now time.Time) (map[string]any, []byte, error) {
	raw := strings.TrimSpace(req.Rendered.JSON)
	if raw == "" {
		tpl := strVal(req.Delivery.Plan.TargetConfig, "raw_json_template")
		if tpl == "" {
			return nil, nil, domain.PermanentDeliveryError(domain.ErrCodeTemplateSyntax, "raw_json mode requires a JSON template", nil, nil)
		}
		ctx := composer.BuildContext(req.Delivery.Plan, req.Delivery.ID, req.AttemptNumber, req.Attachments, now, req.DetailURL, composer.DefaultBrand())
		var err error
		raw, err = composer.RenderRawJSON(tpl, ctx)
		if err != nil {
			return nil, nil, domain.PermanentDeliveryError(domain.ErrCodeTemplateSyntax, err.Error(), err, nil)
		}
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return nil, nil, domain.PermanentDeliveryError(domain.ErrCodeTemplateSyntax, "raw_json payload must be a JSON object", err, nil)
	}
	b, _ := json.Marshal(obj)
	return obj, b, nil
}

// resolveIMLocale extracts the effective locale ("en" or "zh-CN") from TargetConfig or TemplateSnapshot.FormatConfig.
func resolveIMLocale(req channels.SendRequest) string {
	plan := req.Delivery.Plan
	var tplFmt map[string]any
	if plan.TemplateSnapshot != nil {
		tplFmt = plan.TemplateSnapshot.FormatConfig
	}
	return composer.ExtractLocale(plan.TargetConfig, tplFmt)
}

// buildSummary constructs a StructuredSummary honoring TargetConfig and TemplateSnapshot.FormatConfig
// (TargetConfig takes precedence, falling back to TemplateSnapshot.FormatConfig).
func buildSummary(req channels.SendRequest, now time.Time) composer.StructuredSummary {
	plan := req.Delivery.Plan
	var tplFmt map[string]any
	if plan.TemplateSnapshot != nil {
		tplFmt = plan.TemplateSnapshot.FormatConfig
	}

	fields := composer.ExtractSummaryFields(plan.TargetConfig)
	if len(fields) == 0 {
		fields = composer.ExtractSummaryFields(tplFmt)
	}
	tone := strVal(plan.TargetConfig, "tone")
	if tone == "" {
		tone = strVal(tplFmt, "tone")
	}
	if tone == "" {
		tone = "info"
	}
	title := req.Rendered.Subject
	if title == "" {
		title = plan.RuleName
	}
	body := req.Rendered.Text
	locale := composer.ExtractLocale(plan.TargetConfig, tplFmt)
	return composer.BuildStructuredSummaryForLocale(
		plan,
		req.Delivery.ID,
		req.AttemptNumber,
		req.Attachments,
		now,
		req.DetailURL,
		title,
		body,
		tone,
		fields,
		locale,
	)
}

func hasSummaryField(fields []composer.SummaryField, key string) bool {
	for _, f := range fields {
		if f.Key == key {
			return true
		}
	}
	return false
}

type downloadLink struct {
	Label string
	URL   string
}

func collectDownloadLinks(atts []domain.AttachmentRecord, locale string) []downloadLink {
	var links []downloadLink
	for _, a := range atts {
		dl := strings.TrimSpace(a.DownloadURL)
		if !isValidHTTPURL(dl) {
			continue
		}
		name := strings.TrimSpace(a.DeliveredName)
		if name == "" {
			name = strings.TrimSpace(a.SourceName)
		}
		links = append(links, downloadLink{
			Label: composer.LocalizedDownloadLabel(name, locale),
			URL:   dl,
		})
	}
	return links
}

// resolveMarkdownBody obtains Markdown text from Rendered.Text, TargetConfig["markdown_template"], or StructuredSummary fallback.
func resolveMarkdownBody(req channels.SendRequest, now time.Time) (string, error) {
	if strings.TrimSpace(req.Rendered.Text) != "" {
		return req.Rendered.Text, nil
	}
	if tpl := strVal(req.Delivery.Plan.TargetConfig, "markdown_template"); tpl != "" {
		ctx := composer.BuildContext(req.Delivery.Plan, req.Delivery.ID, req.AttemptNumber, req.Attachments, now, req.DetailURL, composer.DefaultBrand())
		rendered, err := composer.RenderString(tpl, ctx)
		if err != nil {
			return "", domain.PermanentDeliveryError(domain.ErrCodeTemplateSyntax, err.Error(), err, nil)
		}
		return rendered, nil
	}
	return composer.RenderSummaryMarkdown(buildSummary(req, now)), nil
}

// BuildPreviewPayload constructs the native JSON payload for any IM driver without sending HTTP traffic.
// Used by the Format Studio preview API so UI previews stay 100% aligned with runtime drivers.
func BuildPreviewPayload(driver domain.ChannelDriver, req channels.SendRequest, now time.Time) (map[string]any, string, error) {
	switch driver {
	case domain.DriverSlack:
		return buildSlackPayload(req, now)
	case domain.DriverDiscord:
		return buildDiscordPayload(req, now)
	case domain.DriverTelegram:
		return buildTelegramPayload(req, now)
	case domain.DriverDingTalk:
		return buildDingTalkPayload(req, now)
	case domain.DriverFeishu:
		return buildFeishuPayload(req, now)
	default:
		return nil, "", domain.ValidationError("unsupported IM driver for preview", map[string]any{"driver": string(driver)})
	}
}

func postJSON(
	ctx context.Context,
	ssrf security.SSRFPolicy,
	timeout time.Duration,
	targetURL string,
	headers map[string]string,
	body []byte,
	version string,
	driverName string,
) (int, []byte, error) {
	client := security.NewSafeHTTPClient(ssrf, timeout)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, fmt.Sprintf("invalid %s request URL", driverName), err, nil)
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	httpReq.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", version))
	for k, v := range headers {
		httpReq.Header.Set(k, v)
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return 0, nil, err
		}
		return 0, nil, domain.TransientDeliveryError(fmt.Sprintf("%s network or timeout error", driverName), err, nil)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, responseBodyLimit))
	_ = resp.Body.Close()
	return resp.StatusCode, raw, nil
}

func classifyHTTPStatus(driverName string, statusCode int, body []byte) error {
	summary := map[string]any{
		"status_code": statusCode,
		"body":        truncate(strings.TrimSpace(string(body)), responseBodyLimit),
	}
	if statusCode >= 200 && statusCode < 300 {
		return nil
	}
	if statusCode == http.StatusRequestTimeout || statusCode == http.StatusTooEarly ||
		statusCode == http.StatusTooManyRequests || statusCode >= 500 {
		return domain.TransientDeliveryError(fmt.Sprintf("%s returned retryable HTTP %d", driverName, statusCode), nil, summary)
	}
	return domain.PermanentDeliveryError(
		domain.ErrCodeDeliveryPermanent,
		fmt.Sprintf("%s rejected request with HTTP %d", driverName, statusCode),
		nil,
		summary,
	)
}

func strVal(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[k]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func boolVal(m map[string]any, k string) bool {
	if m == nil {
		return false
	}
	if v, ok := m[k]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return false
}

func intVal(m map[string]any, k string, def int) int {
	if m == nil {
		return def
	}
	v, ok := m[k]
	if !ok || v == nil {
		return def
	}
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return parsed
		}
	}
	return def
}

func strSliceVal(m map[string]any, k string) []string {
	if m == nil {
		return nil
	}
	raw, ok := m[k]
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

// truncate shortens s on UTF-8 rune boundaries so the resulting string (including "...")
// never exceeds maxLen bytes.
func truncate(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		cut := 0
		for i, r := range s {
			rl := utf8.RuneLen(r)
			if i+rl > maxLen {
				break
			}
			cut = i + rl
		}
		return s[:cut]
	}
	limit := maxLen - 3
	cut := 0
	for i, r := range s {
		rl := utf8.RuneLen(r)
		if i+rl > limit {
			break
		}
		cut = i + rl
	}
	return s[:cut] + "..."
}

// truncateTelegramHTML truncates a Telegram HTML string to <= maxLen bytes without breaking
// UTF-8 runes, HTML tags (<...>), or HTML entities (&...;), and closes any open tags.
func truncateTelegramHTML(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	if len(s) <= maxLen {
		return s
	}
	// Reserve room for "..." plus closing tags (up to 48 bytes).
	const closingReserve = 48
	budget := maxLen - 3 - closingReserve
	if budget < 1 {
		budget = max(maxLen-3, 0)
	}

	var out strings.Builder
	var openTags []string
	i := 0
	for i < len(s) {
		if s[i] == '<' {
			end := strings.IndexByte(s[i:], '>')
			if end < 0 {
				break
			}
			tag := s[i : i+end+1]
			if out.Len()+len(tag) > budget {
				break
			}
			out.WriteString(tag)
			inner := strings.TrimSpace(tag[1 : len(tag)-1])
			if strings.HasPrefix(inner, "/") {
				closeName := strings.ToLower(strings.TrimSpace(inner[1:]))
				for j := len(openTags) - 1; j >= 0; j-- {
					if openTags[j] == closeName {
						openTags = append(openTags[:j], openTags[j+1:]...)
						break
					}
				}
			} else if !strings.HasSuffix(inner, "/") {
				tagName := strings.ToLower(strings.Fields(inner)[0])
				openTags = append(openTags, tagName)
			}
			i += end + 1
			continue
		}
		if s[i] == '&' {
			semi := strings.IndexByte(s[i:], ';')
			if semi > 0 && semi <= 10 {
				ent := s[i : i+semi+1]
				if out.Len()+len(ent) > budget {
					break
				}
				out.WriteString(ent)
				i += semi + 1
				continue
			}
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		if out.Len()+size > budget {
			break
		}
		out.WriteString(s[i : i+size])
		i += size
	}

	out.WriteString("...")
	for j := len(openTags) - 1; j >= 0; j-- {
		out.WriteString("</")
		out.WriteString(openTags[j])
		out.WriteByte('>')
	}
	res := out.String()
	if len(res) > maxLen {
		return truncate(res, maxLen)
	}
	return res
}

func isValidHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}
