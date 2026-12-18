package im

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

// DingTalkDriver delivers signed custom robot messages to DingTalk group webhooks.
type DingTalkDriver struct {
	ssrf    security.SSRFPolicy
	clock   domain.Clock
	version string
}

func NewDingTalkDriver(ssrf security.SSRFPolicy, clock domain.Clock, version string) *DingTalkDriver {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	return &DingTalkDriver{ssrf: ssrf, clock: clock, version: version}
}

func (d *DingTalkDriver) Kind() domain.ChannelDriver       { return domain.DriverDingTalk }
func (d *DingTalkDriver) Category() domain.ChannelCategory { return domain.CategoryIM }
func (d *DingTalkDriver) SecretFields() []string           { return []string{"webhook_url", "secret"} }

func (d *DingTalkDriver) ValidateConfig(cfg map[string]any) error {
	if !isValidHTTPURL(strVal(cfg, "webhook_url")) {
		return domain.ValidationError("dingtalk webhook_url must start with http:// or https://", map[string]any{"field": "webhook_url"})
	}
	return nil
}

func (d *DingTalkDriver) Test(ctx context.Context, ch domain.Channel, cfg map[string]any) (map[string]any, error) {
	if err := d.ValidateConfig(cfg); err != nil {
		return nil, err
	}
	body, _ := json.Marshal(map[string]any{
		"msgtype": "text",
		"text": map[string]any{
			"content": fmt.Sprintf("Watchpost connectivity test for channel %s", ch.Name),
		},
	})
	signedURL, err := signDingTalkURL(strVal(cfg, "webhook_url"), strVal(cfg, "secret"), d.clock.Now())
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(intVal(cfg, "timeout_seconds", 15)) * time.Second
	code, raw, err := postJSON(ctx, d.ssrf, timeout, signedURL, nil, body, d.version, "dingtalk")
	if err != nil {
		return nil, err
	}
	return parseDingTalkResponse(code, raw)
}

func (d *DingTalkDriver) Send(ctx context.Context, req channels.SendRequest) (channels.SendResult, error) {
	cfg := req.DecryptedConfig
	webhookURL := strVal(cfg, "webhook_url")
	if !isValidHTTPURL(webhookURL) {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid dingtalk webhook_url", nil, nil)
	}

	payloadObj, previewText, err := buildDingTalkPayload(req, d.clock.Now())
	if err != nil {
		return channels.SendResult{}, err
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
				"driver":  string(domain.DriverDingTalk),
			},
		}, nil
	}

	signedURL, err := signDingTalkURL(webhookURL, strVal(cfg, "secret"), d.clock.Now())
	if err != nil {
		return channels.SendResult{}, err
	}
	timeout := time.Duration(intVal(cfg, "timeout_seconds", 15)) * time.Second
	code, raw, err := postJSON(ctx, d.ssrf, timeout, signedURL, nil, body, d.version, "dingtalk")
	if err != nil {
		return channels.SendResult{}, err
	}
	summary, parseErr := parseDingTalkResponse(code, raw)
	if parseErr != nil {
		return channels.SendResult{}, parseErr
	}
	return channels.SendResult{
		ExternalID:      fmt.Sprintf("dingtalk-%d", code),
		RequestPreview:  truncate(previewText, storedPreviewLimit),
		ResponseSummary: summary,
	}, nil
}

// signDingTalkURL appends DingTalk's required millisecond timestamp and HMAC-SHA256 signature query params.
func signDingTalkURL(rawURL, secret string, now time.Time) (string, error) {
	if secret == "" {
		return rawURL, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid dingtalk webhook_url", err, nil)
	}
	ts := strconv.FormatInt(now.UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(ts + "\n" + secret))
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	q := u.Query()
	q.Set("timestamp", ts)
	q.Set("sign", sig)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func parseDingTalkResponse(code int, raw []byte) (map[string]any, error) {
	if err := classifyHTTPStatus("dingtalk", code, raw); err != nil {
		return nil, err
	}
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	if parsed == nil {
		return map[string]any{"status_code": code, "body": truncate(strings.TrimSpace(string(raw)), responseBodyLimit)}, nil
	}
	parsed["status_code"] = code
	if errCodeFloat, ok := parsed["errcode"].(float64); ok && int(errCodeFloat) != 0 {
		errCode := int(errCodeFloat)
		errMsg, _ := parsed["errmsg"].(string)
		// DingTalk rate limit (130101) and server busy errors are retryable.
		if errCode == 130101 || errCode == -1 || errCode == http.StatusTooManyRequests {
			return nil, domain.TransientDeliveryError(fmt.Sprintf("dingtalk transient error %d: %s", errCode, errMsg), nil, parsed)
		}
		return nil, domain.PermanentDeliveryError(domain.ErrCodeDeliveryPermanent, fmt.Sprintf("dingtalk rejected request (%d): %s", errCode, errMsg), nil, parsed)
	}
	return parsed, nil
}

func buildDingTalkPayload(req channels.SendRequest, now time.Time) (map[string]any, string, error) {
	mode := resolveIMMode(req)
	atBlock := buildDingTalkAt(req.Delivery.Plan.TargetConfig)

	switch mode {
	case domain.TemplateModeRawJSON:
		obj, raw, err := resolveRawJSON(req, now)
		return obj, string(raw), err

	case domain.TemplateModeMarkdown:
		md, err := resolveMarkdownBody(req, now)
		if err != nil {
			return nil, "", err
		}
		locale := resolveIMLocale(req)
		for _, dl := range collectDownloadLinks(req.Attachments, locale) {
			md += fmt.Sprintf("\n\n[%s](%s)", dl.Label, dl.URL)
		}
		adapted := composer.AdaptMarkdown(md, composer.DialectDingTalk)
		title := req.Rendered.Subject
		if title == "" {
			title = req.Delivery.Plan.RuleName
		}
		if title == "" {
			title = "Watchpost"
		}
		payload := map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"title": title,
				"text":  adapted,
			},
		}
		if len(atBlock) > 0 {
			payload["at"] = atBlock
		}
		return payload, adapted, nil

	default: // structured actionCard (when download or detail URLs exist) or markdown card
		sum := buildSummary(req, now)
		md := composer.AdaptMarkdown(composer.RenderSummaryMarkdown(sum), composer.DialectDingTalk)
		links := collectDownloadLinks(req.Attachments, sum.Locale)
		inspectLabel := composer.LocalizedLabel("inspect_delivery", sum.Locale)
		if len(links) > 0 {
			btns := make([]any, 0, len(links)+1)
			for _, dl := range links {
				btns = append(btns, map[string]any{
					"title":     truncate(dl.Label, 48),
					"actionURL": dl.URL,
				})
			}
			if sum.DetailURL != "" {
				btns = append(btns, map[string]any{
					"title":     inspectLabel,
					"actionURL": sum.DetailURL,
				})
			}
			if len(btns) == 1 {
				payload := map[string]any{
					"msgtype": "actionCard",
					"actionCard": map[string]any{
						"title":       sum.Title,
						"text":        md,
						"singleTitle": truncate(links[0].Label, 48),
						"singleURL":   links[0].URL,
					},
				}
				return payload, md, nil
			}
			payload := map[string]any{
				"msgtype": "actionCard",
				"actionCard": map[string]any{
					"title":          sum.Title,
					"text":           md,
					"btnOrientation": "0",
					"btns":           btns,
				},
			}
			return payload, md, nil
		}
		if sum.DetailURL != "" {
			payload := map[string]any{
				"msgtype": "actionCard",
				"actionCard": map[string]any{
					"title":       sum.Title,
					"text":        md,
					"singleTitle": inspectLabel,
					"singleURL":   sum.DetailURL,
				},
			}
			return payload, md, nil
		}
		payload := map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"title": sum.Title,
				"text":  md,
			},
		}
		if len(atBlock) > 0 {
			payload["at"] = atBlock
		}
		return payload, md, nil
	}
}

func buildDingTalkAt(targetCfg map[string]any) map[string]any {
	at := map[string]any{}
	if mobiles := strSliceVal(targetCfg, "at_mobiles"); len(mobiles) > 0 {
		at["atMobiles"] = mobiles
	}
	if userIDs := strSliceVal(targetCfg, "at_user_ids"); len(userIDs) > 0 {
		at["atUserIds"] = userIDs
	}
	if boolVal(targetCfg, "at_all") {
		at["isAtAll"] = true
	}
	return at
}
