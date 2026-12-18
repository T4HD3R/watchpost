package im

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

const imStreamBufSize = 64 * 1024

// DiscordDriver delivers messages to Discord Webhooks using Rich Embeds, Markdown, Raw JSON, or streaming multipart file uploads.
type DiscordDriver struct {
	ssrf    security.SSRFPolicy
	clock   domain.Clock
	version string
}

func NewDiscordDriver(ssrf security.SSRFPolicy, clock domain.Clock, version string) *DiscordDriver {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	return &DiscordDriver{ssrf: ssrf, clock: clock, version: version}
}

func (d *DiscordDriver) Kind() domain.ChannelDriver       { return domain.DriverDiscord }
func (d *DiscordDriver) Category() domain.ChannelCategory { return domain.CategoryIM }
func (d *DiscordDriver) SecretFields() []string           { return []string{"webhook_url"} }

func (d *DiscordDriver) ValidateConfig(cfg map[string]any) error {
	if !isValidHTTPURL(strVal(cfg, "webhook_url")) {
		return domain.ValidationError("discord webhook_url must start with http:// or https://", map[string]any{"field": "webhook_url"})
	}
	return nil
}

func (d *DiscordDriver) Test(ctx context.Context, ch domain.Channel, cfg map[string]any) (map[string]any, error) {
	if err := d.ValidateConfig(cfg); err != nil {
		return nil, err
	}
	body, _ := json.Marshal(map[string]any{
		"content": fmt.Sprintf("Watchpost connectivity test for channel **%s**", ch.Name),
	})
	timeout := time.Duration(intVal(cfg, "timeout_seconds", 15)) * time.Second
	code, raw, err := postJSON(ctx, d.ssrf, timeout, withDiscordQuery(strVal(cfg, "webhook_url"), ""), nil, body, d.version, "discord")
	if err != nil {
		return nil, err
	}
	if err := classifyHTTPStatus("discord", code, raw); err != nil {
		return nil, err
	}
	return map[string]any{"status_code": code, "body": truncate(strings.TrimSpace(string(raw)), responseBodyLimit)}, nil
}

func (d *DiscordDriver) Send(ctx context.Context, req channels.SendRequest) (channels.SendResult, error) {
	cfg := req.DecryptedConfig
	webhookURL := strVal(cfg, "webhook_url")
	if !isValidHTTPURL(webhookURL) {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid discord webhook_url", nil, nil)
	}

	payloadObj, previewText, err := buildDiscordPayload(req, d.clock.Now())
	if err != nil {
		return channels.SendResult{}, err
	}
	if u := strVal(cfg, "username"); u != "" {
		if _, exists := payloadObj["username"]; !exists {
			payloadObj["username"] = u
		}
	}
	if av := strVal(cfg, "avatar_url"); av != "" {
		if _, exists := payloadObj["avatar_url"]; !exists {
			payloadObj["avatar_url"] = av
		}
	}

	if req.DryRun {
		return channels.SendResult{
			ExternalID:     "dry-run-" + req.Delivery.ID,
			RequestPreview: truncate(previewText, storedPreviewLimit),
			ResponseSummary: map[string]any{
				"dry_run": true,
				"driver":  string(domain.DriverDiscord),
			},
		}, nil
	}

	targetURL := withDiscordQuery(webhookURL, strVal(req.Delivery.Plan.TargetConfig, "thread_id"))
	timeout := time.Duration(intVal(cfg, "timeout_seconds", 30)) * time.Second
	payloadBytes, err := json.Marshal(payloadObj)
	if err != nil {
		return channels.SendResult{}, err
	}

	var code int
	var raw []byte
	var uploadAtts []domain.AttachmentRecord
	if boolVal(req.Delivery.Plan.TargetConfig, "upload_attachments") && len(req.Attachments) > 0 {
		for _, a := range req.Attachments {
			if !a.LinkOnly {
				uploadAtts = append(uploadAtts, a)
			}
		}
	}
	if len(uploadAtts) > 0 {
		code, raw, err = d.postMultipartStreaming(ctx, timeout, targetURL, payloadBytes, uploadAtts)
	} else {
		code, raw, err = postJSON(ctx, d.ssrf, timeout, targetURL, nil, payloadBytes, d.version, "discord")
	}
	if err != nil {
		return channels.SendResult{}, err
	}
	if err := classifyHTTPStatus("discord", code, raw); err != nil {
		return channels.SendResult{}, err
	}

	extID := fmt.Sprintf("discord-%d", code)
	var respObj map[string]any
	if json.Unmarshal(raw, &respObj) == nil {
		if id, ok := respObj["id"].(string); ok && id != "" {
			extID = id
		}
	}
	return channels.SendResult{
		ExternalID:     extID,
		RequestPreview: truncate(previewText, storedPreviewLimit),
		ResponseSummary: map[string]any{
			"status_code": code,
			"message_id":  extID,
			"body":        truncate(strings.TrimSpace(string(raw)), responseBodyLimit),
		},
	}, nil
}

func (d *DiscordDriver) postMultipartStreaming(ctx context.Context, respHeaderTimeout time.Duration, targetURL string, payloadJSON []byte, atts []domain.AttachmentRecord) (int, []byte, error) {
	// Verify all files exist before starting the streaming pipe so missing-file errors stay permanent.
	for _, att := range atts {
		src := att.SnapshotPath
		if src == "" {
			src = att.SourcePath
		}
		if _, err := os.Stat(src); err != nil {
			return 0, nil, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to locate attachment for discord upload", err, map[string]any{"file": att.DeliveredName})
		}
	}

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	contentType := mw.FormDataContentType()

	go func() {
		var pipeErr error
		defer func() {
			if closeErr := mw.Close(); closeErr != nil && pipeErr == nil {
				pipeErr = closeErr
			}
			_ = pw.CloseWithError(pipeErr)
		}()
		if err := mw.WriteField("payload_json", string(payloadJSON)); err != nil {
			pipeErr = err
			return
		}
		buf := make([]byte, imStreamBufSize)
		for i, att := range atts {
			src := att.SnapshotPath
			if src == "" {
				src = att.SourcePath
			}
			f, err := os.Open(src) //nolint:gosec // CAS blob or sandbox-validated path
			if err != nil {
				pipeErr = domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to open attachment for discord upload", err, nil)
				return
			}
			fw, err := mw.CreateFormFile(fmt.Sprintf("files[%d]", i), att.DeliveredName)
			if err != nil {
				_ = f.Close()
				pipeErr = err
				return
			}
			_, copyErr := io.CopyBuffer(fw, f, buf)
			_ = f.Close()
			if copyErr != nil {
				pipeErr = copyErr
				return
			}
		}
	}()

	client := security.NewSafeStreamingHTTPClient(d.ssrf, respHeaderTimeout)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, pr)
	if err != nil {
		_ = pr.Close()
		return 0, nil, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid discord webhook URL", err, nil)
	}
	httpReq.Header.Set("Content-Type", contentType)
	httpReq.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
	resp, err := client.Do(httpReq)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return 0, nil, err
		}
		return 0, nil, domain.TransientDeliveryError("discord network error", err, nil)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, responseBodyLimit))
	_ = resp.Body.Close()
	return resp.StatusCode, raw, nil
}

func withDiscordQuery(baseURL, threadID string) string {
	u, err := url.Parse(baseURL)
	if err != nil {
		return baseURL
	}
	q := u.Query()
	q.Set("wait", "true")
	if threadID != "" {
		q.Set("thread_id", threadID)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func buildDiscordPayload(req channels.SendRequest, now time.Time) (map[string]any, string, error) {
	mode := resolveIMMode(req)
	locale := resolveIMLocale(req)
	links := collectDownloadLinks(req.Attachments, locale)

	switch mode {
	case domain.TemplateModeRawJSON:
		obj, raw, err := resolveRawJSON(req, now)
		return obj, string(raw), err

	case domain.TemplateModeMarkdown:
		md, err := resolveMarkdownBody(req, now)
		if err != nil {
			return nil, "", err
		}
		for _, dl := range links {
			md += fmt.Sprintf("\n[%s](%s)", dl.Label, dl.URL)
		}
		adapted := composer.AdaptMarkdown(md, composer.DialectStandard)
		return map[string]any{
			"content": truncate(adapted, 2000),
		}, adapted, nil

	default: // structured Rich Embed
		sum := buildSummary(req, now)
		color := 0x2563EB // blue
		switch sum.Tone {
		case "success":
			color = 0x16A34A
		case "warning":
			color = 0xD97706
		case "danger":
			color = 0xDC2626
		}
		fields := make([]any, 0, len(sum.Fields)+1)
		for _, f := range sum.Fields {
			fields = append(fields, map[string]any{
				"name":   truncate(f.Label, 256),
				"value":  truncate(f.Value, 1024),
				"inline": len(f.Value) <= 36,
			})
		}
		if len(links) > 0 && !hasSummaryField(sum.Fields, "download_url") {
			mdLinks := make([]string, 0, len(links))
			for _, dl := range links {
				mdLinks = append(mdLinks, fmt.Sprintf("[%s](%s)", dl.Label, dl.URL))
			}
			fields = append(fields, map[string]any{
				"name":   composer.LocalizedLabel("download_artifact", sum.Locale),
				"value":  truncate(strings.Join(mdLinks, "\n"), 1024),
				"inline": false,
			})
		}
		embed := map[string]any{
			"title":     truncate(sum.Title, 256),
			"color":     color,
			"fields":    fields,
			"timestamp": sum.Timestamp.Format(time.RFC3339),
			"footer":    map[string]any{"text": sum.Footer},
		}
		if sum.Body != "" {
			embed["description"] = truncate(sum.Body, 4096)
		}
		if len(links) > 0 {
			embed["url"] = links[0].URL
		} else if sum.DetailURL != "" {
			embed["url"] = sum.DetailURL
		}
		preview := composer.RenderSummaryMarkdown(sum)
		return map[string]any{
			"embeds": []any{embed},
		}, preview, nil
	}
}
