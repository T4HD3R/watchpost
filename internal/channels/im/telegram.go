package im

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

const telegramMediaGroupMax = 10

// TelegramDriver delivers messages and optional streaming documents via the Telegram Bot API.
type TelegramDriver struct {
	ssrf    security.SSRFPolicy
	clock   domain.Clock
	version string
}

func NewTelegramDriver(ssrf security.SSRFPolicy, clock domain.Clock, version string) *TelegramDriver {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	return &TelegramDriver{ssrf: ssrf, clock: clock, version: version}
}

func (d *TelegramDriver) Kind() domain.ChannelDriver       { return domain.DriverTelegram }
func (d *TelegramDriver) Category() domain.ChannelCategory { return domain.CategoryIM }
func (d *TelegramDriver) SecretFields() []string           { return []string{"bot_token"} }

func (d *TelegramDriver) ValidateConfig(cfg map[string]any) error {
	if strVal(cfg, "bot_token") == "" {
		return domain.ValidationError("telegram bot_token is required", map[string]any{"field": "bot_token"})
	}
	if base := strVal(cfg, "api_base_url"); base != "" && !isValidHTTPURL(base) {
		return domain.ValidationError("telegram api_base_url must start with http:// or https://", map[string]any{"field": "api_base_url"})
	}
	return nil
}

func (d *TelegramDriver) apiBase(cfg map[string]any) string {
	base := strings.TrimRight(strVal(cfg, "api_base_url"), "/")
	if base == "" {
		base = "https://api.telegram.org"
	}
	return base
}

func (d *TelegramDriver) Test(ctx context.Context, _ domain.Channel, cfg map[string]any) (map[string]any, error) {
	if err := d.ValidateConfig(cfg); err != nil {
		return nil, err
	}
	token := strVal(cfg, "bot_token")
	timeout := time.Duration(intVal(cfg, "timeout_seconds", 15)) * time.Second
	client := security.NewSafeHTTPClient(d.ssrf, timeout)
	endpoint := fmt.Sprintf("%s/bot%s/getMe", d.apiBase(cfg), token)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid telegram api_base_url", nil, nil)
	}
	req.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
	resp, err := client.Do(req)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return nil, err
		}
		return nil, domain.TransientDeliveryError("telegram API unreachable", nil, nil)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, responseBodyLimit))
	_ = resp.Body.Close()

	return parseTelegramResponse(resp.StatusCode, raw)
}

func (d *TelegramDriver) Send(ctx context.Context, req channels.SendRequest) (channels.SendResult, error) {
	cfg := req.DecryptedConfig
	token := strVal(cfg, "bot_token")
	if token == "" {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "telegram bot_token is missing", nil, nil)
	}

	payloadObj, previewText, err := buildTelegramPayload(req, d.clock.Now())
	if err != nil {
		return channels.SendResult{}, err
	}
	if _, exists := payloadObj["chat_id"]; !exists || fmt.Sprint(payloadObj["chat_id"]) == "" {
		chatID := strVal(req.Delivery.Plan.TargetConfig, "chat_id")
		if chatID == "" {
			chatID = strVal(cfg, "default_chat_id")
		}
		if chatID == "" {
			return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "telegram requires target_config.chat_id or default_chat_id", nil, nil)
		}
		payloadObj["chat_id"] = chatID
	}
	threadID := intVal(req.Delivery.Plan.TargetConfig, "message_thread_id", 0)
	if threadID > 0 {
		payloadObj["message_thread_id"] = threadID
	}
	disableNotify := boolVal(cfg, "disable_notification")
	if disableNotify {
		payloadObj["disable_notification"] = true
	}

	if req.DryRun {
		return channels.SendResult{
			ExternalID:     "dry-run-" + req.Delivery.ID,
			RequestPreview: truncate(previewText, storedPreviewLimit),
			ResponseSummary: map[string]any{
				"dry_run": true,
				"driver":  string(domain.DriverTelegram),
				"chat_id": payloadObj["chat_id"],
			},
		}, nil
	}

	timeout := time.Duration(intVal(cfg, "timeout_seconds", 30)) * time.Second
	chatIDStr := fmt.Sprint(payloadObj["chat_id"])
	caption, _ := payloadObj["text"].(string)
	parseMode, _ := payloadObj["parse_mode"].(string)

	// Atomic attachment delivery (skipping LinkOnly attachments):
	// - 1 file: single sendDocument with caption + reply_markup (no separate sendMessage)
	// - 2..10 files: atomic sendMediaGroup with attach://fileN and caption (including download links) on the last item
	if boolVal(req.Delivery.Plan.TargetConfig, "upload_attachments") && len(req.Attachments) > 0 {
		var uploadAtts []domain.AttachmentRecord
		for _, att := range req.Attachments {
			if att.LinkOnly {
				continue
			}
			src := att.SnapshotPath
			if src == "" {
				src = att.SourcePath
			}
			if _, statErr := os.Stat(src); statErr != nil {
				return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to locate attachment for telegram upload", statErr, map[string]any{"file": att.DeliveredName})
			}
			uploadAtts = append(uploadAtts, att)
		}

		if len(uploadAtts) > 0 {
			var summary map[string]any
			var sendErr error
			if len(uploadAtts) == 1 {
				docEndpoint := fmt.Sprintf("%s/bot%s/sendDocument", d.apiBase(cfg), token)
				docCaption := truncateTelegramCaption(caption, parseMode, 1024)
				summary, sendErr = d.sendDocumentStreaming(ctx, timeout, docEndpoint, chatIDStr, threadID, disableNotify, docCaption, parseMode, payloadObj["reply_markup"], uploadAtts[0])
			} else {
				// sendMediaGroup does not accept reply_markup, so preserve download links in the caption.
				groupCaption := appendDownloadLinksToCaption(caption, parseMode, collectDownloadLinks(req.Attachments, resolveIMLocale(req)))
				groupCaption = truncateTelegramCaption(groupCaption, parseMode, 1024)
				groupEndpoint := fmt.Sprintf("%s/bot%s/sendMediaGroup", d.apiBase(cfg), token)
				summary, sendErr = d.sendMediaGroupStreaming(ctx, timeout, groupEndpoint, chatIDStr, threadID, disableNotify, groupCaption, parseMode, uploadAtts)
			}
			if sendErr != nil {
				return channels.SendResult{}, sanitizeTelegramErr(sendErr, token)
			}
			summary["documents_uploaded"] = len(uploadAtts)
			return channels.SendResult{
				ExternalID:      extractTelegramExternalID(summary, 200),
				RequestPreview:  truncate(previewText, storedPreviewLimit),
				ResponseSummary: summary,
			}, nil
		}
	}

	body, err := json.Marshal(payloadObj)
	if err != nil {
		return channels.SendResult{}, err
	}
	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", d.apiBase(cfg), token)
	code, raw, err := postJSON(ctx, d.ssrf, timeout, endpoint, nil, body, d.version, "telegram")
	if err != nil {
		return channels.SendResult{}, sanitizeTelegramErr(err, token)
	}
	summary, parseErr := parseTelegramResponse(code, raw)
	if parseErr != nil {
		return channels.SendResult{}, parseErr
	}
	return channels.SendResult{
		ExternalID:      extractTelegramExternalID(summary, code),
		RequestPreview:  truncate(previewText, storedPreviewLimit),
		ResponseSummary: summary,
	}, nil
}

func (d *TelegramDriver) sendDocumentStreaming(
	ctx context.Context,
	respHeaderTimeout time.Duration,
	endpoint, chatID string,
	threadID int,
	disableNotify bool,
	caption, parseMode string,
	replyMarkup any,
	att domain.AttachmentRecord,
) (map[string]any, error) {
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
		_ = mw.WriteField("chat_id", chatID)
		if threadID > 0 {
			_ = mw.WriteField("message_thread_id", strconv.Itoa(threadID))
		}
		if disableNotify {
			_ = mw.WriteField("disable_notification", "true")
		}
		if caption != "" {
			_ = mw.WriteField("caption", caption)
		}
		if parseMode != "" {
			_ = mw.WriteField("parse_mode", parseMode)
		}
		if replyMarkup != nil {
			if rmJSON, err := json.Marshal(replyMarkup); err == nil {
				_ = mw.WriteField("reply_markup", string(rmJSON))
			}
		}
		src := att.SnapshotPath
		if src == "" {
			src = att.SourcePath
		}
		f, err := os.Open(src) //nolint:gosec // CAS blob or sandbox-validated path
		if err != nil {
			pipeErr = domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to open attachment for telegram sendDocument", err, nil)
			return
		}
		defer func() { _ = f.Close() }()
		fw, err := mw.CreateFormFile("document", att.DeliveredName)
		if err != nil {
			pipeErr = err
			return
		}
		buf := make([]byte, imStreamBufSize)
		_, pipeErr = io.CopyBuffer(fw, f, buf)
	}()

	return d.doTelegramMultipart(ctx, respHeaderTimeout, endpoint, contentType, pr)
}

func (d *TelegramDriver) sendMediaGroupStreaming(
	ctx context.Context,
	respHeaderTimeout time.Duration,
	endpoint, chatID string,
	threadID int,
	disableNotify bool,
	caption, parseMode string,
	atts []domain.AttachmentRecord,
) (map[string]any, error) {
	var lastSummary map[string]any
	for start := 0; start < len(atts); start += telegramMediaGroupMax {
		end := min(start+telegramMediaGroupMax, len(atts))
		chunk := atts[start:end]

		mediaItems := make([]map[string]any, 0, len(chunk))
		for i := range chunk {
			item := map[string]any{
				"type":  "document",
				"media": fmt.Sprintf("attach://file%d", i),
			}
			// Telegram displays group caption cleanly when attached to the last document of the first batch.
			if start == 0 && i == len(chunk)-1 && caption != "" {
				item["caption"] = caption
				if parseMode != "" {
					item["parse_mode"] = parseMode
				}
			}
			mediaItems = append(mediaItems, item)
		}
		mediaJSON, err := json.Marshal(mediaItems)
		if err != nil {
			return nil, err
		}

		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)
		contentType := mw.FormDataContentType()

		go func(batch []domain.AttachmentRecord, mJSON string) {
			var pipeErr error
			defer func() {
				if closeErr := mw.Close(); closeErr != nil && pipeErr == nil {
					pipeErr = closeErr
				}
				_ = pw.CloseWithError(pipeErr)
			}()
			_ = mw.WriteField("chat_id", chatID)
			if threadID > 0 {
				_ = mw.WriteField("message_thread_id", strconv.Itoa(threadID))
			}
			if disableNotify {
				_ = mw.WriteField("disable_notification", "true")
			}
			if err := mw.WriteField("media", mJSON); err != nil {
				pipeErr = err
				return
			}
			buf := make([]byte, imStreamBufSize)
			for i, att := range batch {
				src := att.SnapshotPath
				if src == "" {
					src = att.SourcePath
				}
				f, openErr := os.Open(src) //nolint:gosec // CAS blob or sandbox-validated path
				if openErr != nil {
					pipeErr = domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to open attachment for telegram sendMediaGroup", openErr, nil)
					return
				}
				fw, fwErr := mw.CreateFormFile(fmt.Sprintf("file%d", i), att.DeliveredName)
				if fwErr != nil {
					_ = f.Close()
					pipeErr = fwErr
					return
				}
				_, copyErr := io.CopyBuffer(fw, f, buf)
				_ = f.Close()
				if copyErr != nil {
					pipeErr = copyErr
					return
				}
			}
		}(chunk, string(mediaJSON))

		summary, err := d.doTelegramMultipart(ctx, respHeaderTimeout, endpoint, contentType, pr)
		if err != nil {
			return nil, err
		}
		lastSummary = summary
	}
	return lastSummary, nil
}

func (d *TelegramDriver) doTelegramMultipart(ctx context.Context, respHeaderTimeout time.Duration, endpoint, contentType string, body io.ReadCloser) (map[string]any, error) {
	client := security.NewSafeStreamingHTTPClient(d.ssrf, respHeaderTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		_ = body.Close()
		return nil, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid telegram document URL", nil, nil)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
	resp, err := client.Do(req)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return nil, err
		}
		return nil, domain.TransientDeliveryError("telegram upload network error", nil, nil)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, responseBodyLimit))
	_ = resp.Body.Close()
	return parseTelegramResponse(resp.StatusCode, raw)
}

func extractTelegramExternalID(summary map[string]any, code int) string {
	extID := fmt.Sprintf("tg-%d", code)
	if resObj, ok := summary["result"].(map[string]any); ok {
		if msgID, ok := resObj["message_id"].(float64); ok {
			return fmt.Sprintf("%.0f", msgID)
		}
	}
	if resArr, ok := summary["result"].([]any); ok && len(resArr) > 0 {
		if first, ok := resArr[0].(map[string]any); ok {
			if msgID, ok := first["message_id"].(float64); ok {
				return fmt.Sprintf("%.0f", msgID)
			}
		}
	}
	return extID
}

func parseTelegramResponse(code int, raw []byte) (map[string]any, error) {
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	if parsed == nil {
		parsed = map[string]any{"body": truncate(strings.TrimSpace(string(raw)), responseBodyLimit)}
	}
	parsed["status_code"] = code

	okVal, _ := parsed["ok"].(bool)
	if code >= 200 && code < 300 && okVal {
		return parsed, nil
	}
	desc, _ := parsed["description"].(string)
	if desc == "" {
		desc = fmt.Sprintf("HTTP %d", code)
	}
	if code == http.StatusTooManyRequests || code >= 500 {
		return nil, domain.TransientDeliveryError("telegram transient error: "+desc, nil, parsed)
	}
	return nil, domain.PermanentDeliveryError(domain.ErrCodeDeliveryPermanent, "telegram rejected request: "+desc, nil, parsed)
}

func sanitizeTelegramErr(err error, token string) error {
	if err == nil || token == "" {
		return err
	}
	if appErr, ok := domain.AsAppError(err); ok {
		cp := *appErr
		cp.Message = strings.ReplaceAll(cp.Message, token, "***")
		cp.Cause = nil // strip raw net/url error that embeds /bot<token>/
		return &cp
	}
	return domain.TransientDeliveryError(strings.ReplaceAll(err.Error(), token, "***"), nil, nil)
}

func buildTelegramPayload(req channels.SendRequest, now time.Time) (map[string]any, string, error) {
	mode := resolveIMMode(req)
	locale := resolveIMLocale(req)
	parseMode := strVal(req.DecryptedConfig, "parse_mode")
	if parseMode == "" {
		parseMode = "HTML"
	}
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
		dialect := composer.DialectTelegramHTML
		if strings.EqualFold(parseMode, "MarkdownV2") {
			dialect = composer.DialectTelegramMDV2
		} else {
			parseMode = "HTML"
		}
		adapted := composer.AdaptMarkdown(md, dialect)
		payload := map[string]any{
			"text":       truncateTelegramCaption(adapted, parseMode, 4096),
			"parse_mode": parseMode,
		}
		if kb := buildTelegramKeyboard(links, "", locale); len(kb) > 0 {
			payload["reply_markup"] = map[string]any{"inline_keyboard": kb}
		}
		return payload, adapted, nil

	default: // structured HTML message + optional inline URL buttons
		sum := buildSummary(req, now)
		var b strings.Builder
		fmt.Fprintf(&b, "<b>%s</b>", html.EscapeString(sum.Title))
		if sum.Body != "" {
			b.WriteString("\n\n")
			b.WriteString(composer.AdaptMarkdown(sum.Body, composer.DialectTelegramHTML))
		}
		for _, f := range sum.Fields {
			fmt.Fprintf(&b, "\n• <b>%s:</b> %s", html.EscapeString(f.Label), html.EscapeString(f.Value))
		}
		text := truncateTelegramHTML(b.String(), 4096)
		payload := map[string]any{
			"text":       text,
			"parse_mode": "HTML",
		}
		if kb := buildTelegramKeyboard(links, sum.DetailURL, sum.Locale); len(kb) > 0 {
			payload["reply_markup"] = map[string]any{"inline_keyboard": kb}
		}
		return payload, text, nil
	}
}

func truncateTelegramCaption(text, parseMode string, maxLen int) string {
	if strings.EqualFold(parseMode, "HTML") {
		return truncateTelegramHTML(text, maxLen)
	}
	return truncate(text, maxLen)
}

func appendDownloadLinksToCaption(caption, parseMode string, links []downloadLink) string {
	if len(links) == 0 {
		return caption
	}
	var b strings.Builder
	b.WriteString(caption)
	for _, dl := range links {
		if strings.EqualFold(parseMode, "HTML") {
			fmt.Fprintf(&b, "\n<a href=\"%s\">%s</a>", html.EscapeString(dl.URL), html.EscapeString(dl.Label))
		} else {
			fmt.Fprintf(&b, "\n%s: %s", dl.Label, dl.URL)
		}
	}
	return b.String()
}

func buildTelegramKeyboard(links []downloadLink, detailURL, locale string) []any {
	var rows []any
	for _, dl := range links {
		rows = append(rows, []any{
			map[string]any{"text": truncate(dl.Label, 64), "url": dl.URL},
		})
	}
	if detailURL != "" {
		rows = append(rows, []any{
			map[string]any{"text": composer.LocalizedLabel("inspect_delivery", locale), "url": detailURL},
		})
	}
	return rows
}
