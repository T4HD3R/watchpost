package im

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

// SlackDriver delivers messages via Slack Incoming Webhooks or Slack Web API (chat.postMessage).
type SlackDriver struct {
	ssrf    security.SSRFPolicy
	clock   domain.Clock
	version string
}

func NewSlackDriver(ssrf security.SSRFPolicy, clock domain.Clock, version string) *SlackDriver {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	return &SlackDriver{ssrf: ssrf, clock: clock, version: version}
}

func (d *SlackDriver) Kind() domain.ChannelDriver       { return domain.DriverSlack }
func (d *SlackDriver) Category() domain.ChannelCategory { return domain.CategoryIM }
func (d *SlackDriver) SecretFields() []string           { return []string{"webhook_url", "bot_token"} }

func (d *SlackDriver) ValidateConfig(cfg map[string]any) error {
	webhookURL := strVal(cfg, "webhook_url")
	botToken := strVal(cfg, "bot_token")
	if webhookURL == "" && botToken == "" {
		return domain.ValidationError("slack requires either webhook_url or bot_token", map[string]any{"field": "webhook_url"})
	}
	if webhookURL != "" && !isValidHTTPURL(webhookURL) {
		return domain.ValidationError("slack webhook_url must start with http:// or https://", map[string]any{"field": "webhook_url"})
	}
	if base := strVal(cfg, "api_base_url"); base != "" && !isValidHTTPURL(base) {
		return domain.ValidationError("slack api_base_url must start with http:// or https://", map[string]any{"field": "api_base_url"})
	}
	return nil
}

func (d *SlackDriver) Test(ctx context.Context, ch domain.Channel, cfg map[string]any) (map[string]any, error) {
	if err := d.ValidateConfig(cfg); err != nil {
		return nil, err
	}
	timeout := time.Duration(intVal(cfg, "timeout_seconds", 15)) * time.Second
	if botToken := strVal(cfg, "bot_token"); botToken != "" {
		base := strings.TrimRight(strVal(cfg, "api_base_url"), "/")
		if base == "" {
			base = "https://slack.com/api"
		}
		code, raw, err := postJSON(ctx, d.ssrf, timeout, base+"/auth.test", map[string]string{
			"Authorization": "Bearer " + botToken,
		}, []byte(`{}`), d.version, "slack")
		if err != nil {
			return nil, err
		}
		if err := classifyHTTPStatus("slack", code, raw); err != nil {
			return nil, err
		}
		return parseSlackAPIResp(code, raw)
	}

	payload, _ := json.Marshal(map[string]any{
		"text": fmt.Sprintf("Watchpost connectivity test for channel *%s*", ch.Name),
	})
	code, raw, err := postJSON(ctx, d.ssrf, timeout, strVal(cfg, "webhook_url"), nil, payload, d.version, "slack")
	if err != nil {
		return nil, err
	}
	if err := classifyHTTPStatus("slack", code, raw); err != nil {
		return nil, err
	}
	return map[string]any{"status_code": code, "body": strings.TrimSpace(string(raw))}, nil
}

func (d *SlackDriver) Send(ctx context.Context, req channels.SendRequest) (channels.SendResult, error) {
	cfg := req.DecryptedConfig
	payloadObj, previewText, err := buildSlackPayload(req, d.clock.Now())
	if err != nil {
		return channels.SendResult{}, err
	}

	if u := strVal(cfg, "username"); u != "" {
		if _, exists := payloadObj["username"]; !exists {
			payloadObj["username"] = u
		}
	}
	if icon := strVal(cfg, "icon_emoji"); icon != "" {
		if _, exists := payloadObj["icon_emoji"]; !exists {
			payloadObj["icon_emoji"] = icon
		}
	}

	useBotAPI := strVal(cfg, "bot_token") != "" && (strVal(cfg, "webhook_url") == "" || strVal(req.Delivery.Plan.TargetConfig, "channel") != "")
	targetURL := strVal(cfg, "webhook_url")
	var headers map[string]string
	if useBotAPI {
		base := strings.TrimRight(strVal(cfg, "api_base_url"), "/")
		if base == "" {
			base = "https://slack.com/api"
		}
		targetURL = base + "/chat.postMessage"
		chTarget := strVal(req.Delivery.Plan.TargetConfig, "channel")
		if chTarget == "" {
			chTarget = strVal(cfg, "default_channel")
		}
		if chTarget == "" {
			return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "slack bot_token mode requires target_config.channel or default_channel", nil, nil)
		}
		payloadObj["channel"] = chTarget
		if ts := strVal(req.Delivery.Plan.TargetConfig, "thread_ts"); ts != "" {
			payloadObj["thread_ts"] = ts
		}
		headers = map[string]string{"Authorization": "Bearer " + strVal(cfg, "bot_token")}
	}
	if targetURL == "" {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "slack channel has neither webhook_url nor bot_token configured", nil, nil)
	}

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
				"driver":  string(domain.DriverSlack),
			},
		}, nil
	}

	timeout := time.Duration(intVal(cfg, "timeout_seconds", 15)) * time.Second
	code, raw, err := postJSON(ctx, d.ssrf, timeout, targetURL, headers, body, d.version, "slack")
	if err != nil {
		return channels.SendResult{}, err
	}
	if err := classifyHTTPStatus("slack", code, raw); err != nil {
		return channels.SendResult{}, err
	}

	if useBotAPI {
		summary, apiErr := parseSlackAPIResp(code, raw)
		if apiErr != nil {
			return channels.SendResult{}, apiErr
		}
		extID, _ := summary["ts"].(string)
		if extID == "" {
			extID = fmt.Sprintf("slack-%d", code)
		}
		return channels.SendResult{
			ExternalID:      extID,
			RequestPreview:  truncate(previewText, storedPreviewLimit),
			ResponseSummary: summary,
		}, nil
	}

	return channels.SendResult{
		ExternalID:     fmt.Sprintf("slack-%d", code),
		RequestPreview: truncate(previewText, storedPreviewLimit),
		ResponseSummary: map[string]any{
			"status_code": code,
			"body":        truncate(strings.TrimSpace(string(raw)), responseBodyLimit),
		},
	}, nil
}

func parseSlackAPIResp(code int, raw []byte) (map[string]any, error) {
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	if parsed == nil {
		return map[string]any{"status_code": code, "body": truncate(string(raw), responseBodyLimit)}, nil
	}
	okVal, _ := parsed["ok"].(bool)
	if okVal {
		parsed["status_code"] = code
		return parsed, nil
	}
	errCode, _ := parsed["error"].(string)
	switch errCode {
	case "ratelimited", "internal_error", "service_unavailable", "request_timeout":
		return nil, domain.TransientDeliveryError("slack API transient error: "+errCode, nil, parsed)
	default:
		return nil, domain.PermanentDeliveryError(domain.ErrCodeDeliveryPermanent, "slack API rejected request: "+errCode, nil, parsed)
	}
}

func buildSlackPayload(req channels.SendRequest, now time.Time) (map[string]any, string, error) {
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
		mrkdwn := composer.AdaptMarkdown(md, composer.DialectSlackMrkdwn)
		blocks := []any{
			map[string]any{
				"type": "section",
				"text": map[string]any{"type": "mrkdwn", "text": mrkdwn},
			},
		}
		locale := resolveIMLocale(req)
		if dlActions := buildSlackActionButtons(collectDownloadLinks(req.Attachments, locale), "", locale); len(dlActions) > 0 {
			blocks = append(blocks, map[string]any{
				"type":     "actions",
				"elements": dlActions,
			})
		}
		payload := map[string]any{
			"text":   mrkdwn,
			"blocks": blocks,
		}
		return payload, mrkdwn, nil

	default: // structured Block Kit
		sum := buildSummary(req, now)
		blocks := []any{
			map[string]any{
				"type": "header",
				"text": map[string]any{"type": "plain_text", "text": truncate(sum.Title, 150)},
			},
		}
		if sum.Body != "" {
			blocks = append(blocks, map[string]any{
				"type": "section",
				"text": map[string]any{"type": "mrkdwn", "text": composer.AdaptMarkdown(sum.Body, composer.DialectSlackMrkdwn)},
			})
		}
		if len(sum.Fields) > 0 {
			// Slack Block Kit allows at most 10 fields per section block.
			const maxFieldsPerSection = 10
			for start := 0; start < len(sum.Fields); start += maxFieldsPerSection {
				end := min(start+maxFieldsPerSection, len(sum.Fields))
				chunk := sum.Fields[start:end]
				fields := make([]any, 0, len(chunk))
				for _, f := range chunk {
					fields = append(fields, map[string]any{
						"type": "mrkdwn",
						"text": fmt.Sprintf("*%s*\n%s", f.Label, f.Value),
					})
				}
				blocks = append(blocks, map[string]any{
					"type":   "section",
					"fields": fields,
				})
			}
		}
		if actionEls := buildSlackActionButtons(collectDownloadLinks(req.Attachments, sum.Locale), sum.DetailURL, sum.Locale); len(actionEls) > 0 {
			blocks = append(blocks, map[string]any{
				"type":     "actions",
				"elements": actionEls,
			})
		}
		blocks = append(blocks, map[string]any{
			"type": "context",
			"elements": []any{
				map[string]any{"type": "mrkdwn", "text": fmt.Sprintf("_%s · %s_", sum.Footer, sum.Timestamp.Format(time.RFC3339))},
			},
		})

		fallback := composer.AdaptMarkdown(composer.RenderSummaryMarkdown(sum), composer.DialectSlackMrkdwn)
		return map[string]any{
			"text":   fallback,
			"blocks": blocks,
		}, fallback, nil
	}
}

var _ = http.MethodPost

func buildSlackActionButtons(links []downloadLink, detailURL, locale string) []any {
	var els []any
	for _, dl := range links {
		els = append(els, map[string]any{
			"type":  "button",
			"style": "primary",
			"text":  map[string]any{"type": "plain_text", "text": truncate(dl.Label, 75)},
			"url":   dl.URL,
		})
	}
	if detailURL != "" {
		els = append(els, map[string]any{
			"type": "button",
			"text": map[string]any{"type": "plain_text", "text": composer.LocalizedLabel("inspect_delivery", locale)},
			"url":  detailURL,
		})
	}
	return els
}
