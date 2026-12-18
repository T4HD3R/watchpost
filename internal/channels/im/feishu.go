package im

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

// FeishuDriver delivers messages and interactive cards to Feishu / Lark Custom Bot webhooks.
type FeishuDriver struct {
	ssrf    security.SSRFPolicy
	clock   domain.Clock
	version string
}

func NewFeishuDriver(ssrf security.SSRFPolicy, clock domain.Clock, version string) *FeishuDriver {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	return &FeishuDriver{ssrf: ssrf, clock: clock, version: version}
}

func (d *FeishuDriver) Kind() domain.ChannelDriver       { return domain.DriverFeishu }
func (d *FeishuDriver) Category() domain.ChannelCategory { return domain.CategoryIM }
func (d *FeishuDriver) SecretFields() []string           { return []string{"webhook_url", "secret"} }

func (d *FeishuDriver) ValidateConfig(cfg map[string]any) error {
	if !isValidHTTPURL(strVal(cfg, "webhook_url")) {
		return domain.ValidationError("feishu webhook_url must start with http:// or https://", map[string]any{"field": "webhook_url"})
	}
	return nil
}

func (d *FeishuDriver) Test(ctx context.Context, ch domain.Channel, cfg map[string]any) (map[string]any, error) {
	if err := d.ValidateConfig(cfg); err != nil {
		return nil, err
	}
	payload := map[string]any{
		"msg_type": "text",
		"content": map[string]any{
			"text": fmt.Sprintf("Watchpost connectivity test for channel %s", ch.Name),
		},
	}
	applyFeishuSignature(payload, strVal(cfg, "secret"), d.clock.Now())
	body, _ := json.Marshal(payload)
	timeout := time.Duration(intVal(cfg, "timeout_seconds", 15)) * time.Second
	code, raw, err := postJSON(ctx, d.ssrf, timeout, strVal(cfg, "webhook_url"), nil, body, d.version, "feishu")
	if err != nil {
		return nil, err
	}
	return parseFeishuResponse(code, raw)
}

func (d *FeishuDriver) Send(ctx context.Context, req channels.SendRequest) (channels.SendResult, error) {
	cfg := req.DecryptedConfig
	webhookURL := strVal(cfg, "webhook_url")
	if !isValidHTTPURL(webhookURL) {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid feishu webhook_url", nil, nil)
	}

	now := d.clock.Now()
	payloadObj, previewText, err := buildFeishuPayload(req, now)
	if err != nil {
		return channels.SendResult{}, err
	}
	applyFeishuSignature(payloadObj, strVal(cfg, "secret"), now)

	body, err := json.Marshal(payloadObj)
	if err != nil {
		return channels.SendResult{}, err
	}
	if req.DryRun {
		return channels.SendResult{
			ExternalID:     "dry-run-" + req.Delivery.ID,
			RequestPreview: truncate(previewText, storedPreviewLimit),
			ResponseSummary: map[string]any{
				"dry_run": true,
				"driver":  string(domain.DriverFeishu),
			},
		}, nil
	}

	timeout := time.Duration(intVal(cfg, "timeout_seconds", 15)) * time.Second
	code, raw, err := postJSON(ctx, d.ssrf, timeout, webhookURL, nil, body, d.version, "feishu")
	if err != nil {
		return channels.SendResult{}, err
	}
	summary, parseErr := parseFeishuResponse(code, raw)
	if parseErr != nil {
		return channels.SendResult{}, parseErr
	}
	return channels.SendResult{
		ExternalID:      fmt.Sprintf("feishu-%d", code),
		RequestPreview:  truncate(previewText, storedPreviewLimit),
		ResponseSummary: summary,
	}, nil
}

// applyFeishuSignature injects Feishu v2 bot HMAC-SHA256 timestamp and sign fields when a secret is set.
// Per Feishu specification, the HMAC key is "<unix_seconds>\n<secret>" and the signed payload is empty.
func applyFeishuSignature(payload map[string]any, secret string, now time.Time) {
	if secret == "" {
		return
	}
	ts := strconv.FormatInt(now.Unix(), 10)
	key := ts + "\n" + secret
	mac := hmac.New(sha256.New, []byte(key))
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	payload["timestamp"] = ts
	payload["sign"] = sig
}

func parseFeishuResponse(code int, raw []byte) (map[string]any, error) {
	if err := classifyHTTPStatus("feishu", code, raw); err != nil {
		return nil, err
	}
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	if parsed == nil {
		return map[string]any{"status_code": code, "body": truncate(strings.TrimSpace(string(raw)), responseBodyLimit)}, nil
	}
	parsed["status_code"] = code

	// Feishu returns either {"code":0} or {"StatusCode":0}.
	var errCode int
	var errMsg string
	if c, ok := parsed["code"].(float64); ok {
		errCode = int(c)
		errMsg, _ = parsed["msg"].(string)
	} else if c, ok := parsed["StatusCode"].(float64); ok {
		errCode = int(c)
		errMsg, _ = parsed["StatusMessage"].(string)
	}
	if errCode != 0 {
		// 9499 / 11232 are Feishu rate-limit / frequency-limit codes.
		if errCode == 9499 || errCode == 11232 {
			return nil, domain.TransientDeliveryError(fmt.Sprintf("feishu rate limited (%d): %s", errCode, errMsg), nil, parsed)
		}
		return nil, domain.PermanentDeliveryError(domain.ErrCodeDeliveryPermanent, fmt.Sprintf("feishu rejected request (%d): %s", errCode, errMsg), nil, parsed)
	}
	return parsed, nil
}

func buildFeishuPayload(req channels.SendRequest, now time.Time) (map[string]any, string, error) {
	mode := resolveIMMode(req)
	switch mode {
	case domain.TemplateModeRawJSON:
		obj, raw, err := resolveRawJSON(req, now)
		return obj, string(raw), err

	case domain.TemplateModeMarkdown:
		md, err := resolveMarkdownBody(req, now)
		if err != nil {
			return nil, "", err
		}
		adapted := composer.AdaptMarkdown(md, composer.DialectFeishu)
		title := req.Rendered.Subject
		if title == "" {
			title = req.Delivery.Plan.RuleName
		}
		if title == "" {
			title = "Watchpost"
		}
		elements := []any{
			map[string]any{
				"tag":     "markdown",
				"content": adapted,
			},
		}
		locale := resolveIMLocale(req)
		if actions := buildFeishuActionButtons(collectDownloadLinks(req.Attachments, locale), "", locale); len(actions) > 0 {
			elements = append(elements, map[string]any{
				"tag":     "action",
				"actions": actions,
			})
		}
		payload := map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"header": map[string]any{
					"title":    map[string]any{"tag": "plain_text", "content": title},
					"template": "blue",
				},
				"elements": elements,
			},
		}
		return payload, adapted, nil

	default: // structured Feishu Interactive Card
		sum := buildSummary(req, now)
		templateColor := "blue"
		switch sum.Tone {
		case "success":
			templateColor = "green"
		case "warning":
			templateColor = "orange"
		case "danger":
			templateColor = "red"
		}

		elements := make([]any, 0, 4)
		if sum.Body != "" {
			elements = append(elements, map[string]any{
				"tag":     "markdown",
				"content": composer.AdaptMarkdown(sum.Body, composer.DialectFeishu),
			})
		}
		if len(sum.Fields) > 0 {
			fields := make([]any, 0, len(sum.Fields))
			for _, f := range sum.Fields {
				fields = append(fields, map[string]any{
					"is_short": len(f.Value) <= 36,
					"text": map[string]any{
						"tag":     "lark_md",
						"content": fmt.Sprintf("**%s**\n%s", f.Label, f.Value),
					},
				})
			}
			elements = append(elements, map[string]any{
				"tag":    "div",
				"fields": fields,
			})
		}
		if actions := buildFeishuActionButtons(collectDownloadLinks(req.Attachments, sum.Locale), sum.DetailURL, sum.Locale); len(actions) > 0 {
			elements = append(elements, map[string]any{
				"tag":     "action",
				"actions": actions,
			})
		}
		elements = append(elements, map[string]any{
			"tag": "note",
			"elements": []any{
				map[string]any{
					"tag":     "plain_text",
					"content": fmt.Sprintf("%s · %s", sum.Footer, sum.Timestamp.Format(time.RFC3339)),
				},
			},
		})

		preview := composer.RenderSummaryMarkdown(sum)
		return map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"header": map[string]any{
					"title":    map[string]any{"tag": "plain_text", "content": sum.Title},
					"template": templateColor,
				},
				"elements": elements,
			},
		}, preview, nil
	}
}

func buildFeishuActionButtons(links []downloadLink, detailURL, locale string) []any {
	var actions []any
	for _, dl := range links {
		actions = append(actions, map[string]any{
			"tag":  "button",
			"text": map[string]any{"tag": "plain_text", "content": truncate(dl.Label, 60)},
			"type": "primary",
			"url":  dl.URL,
		})
	}
	if detailURL != "" {
		btnType := "default"
		if len(links) == 0 {
			btnType = "primary"
		}
		actions = append(actions, map[string]any{
			"tag":  "button",
			"text": map[string]any{"tag": "plain_text", "content": composer.LocalizedLabel("inspect_delivery", locale)},
			"type": btnType,
			"url":  detailURL,
		})
	}
	return actions
}
