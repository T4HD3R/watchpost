package email

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"

	gomail "github.com/wneessen/go-mail"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

const (
	defaultMaxEmailAttachmentBytes = 25 << 20 // 25 MiB
	streamCopyBufSize              = 64 * 1024
)

// RegisterAll installs all five email channel drivers (SMTP, Resend, SendGrid, Mailgun, Generic HTTP).
func RegisterAll(reg *channels.Registry, ssrfPolicy security.SSRFPolicy, version string) {
	reg.Register(&SMTPDriver{ssrf: ssrfPolicy})
	reg.Register(&HTTPMailDriver{driver: domain.DriverResend, ssrf: ssrfPolicy, version: version})
	reg.Register(&HTTPMailDriver{driver: domain.DriverSendGrid, ssrf: ssrfPolicy, version: version})
	reg.Register(&HTTPMailDriver{driver: domain.DriverMailgun, ssrf: ssrfPolicy, version: version})
	reg.Register(&HTTPMailDriver{driver: domain.DriverHTTPMail, ssrf: ssrfPolicy, version: version})
}

// ---------------------------------------------------------------------------
// SMTP Driver
// ---------------------------------------------------------------------------

type SMTPDriver struct {
	ssrf security.SSRFPolicy
}

func (d *SMTPDriver) Kind() domain.ChannelDriver       { return domain.DriverSMTP }
func (d *SMTPDriver) Category() domain.ChannelCategory { return domain.CategoryEmail }
func (d *SMTPDriver) SecretFields() []string           { return []string{"password"} }

func (d *SMTPDriver) ValidateConfig(cfg map[string]any) error {
	if strings.TrimSpace(strVal(cfg, "host")) == "" {
		return domain.ValidationError("SMTP host is required", map[string]any{"field": "host"})
	}
	return nil
}

func (d *SMTPDriver) Test(ctx context.Context, ch domain.Channel, cfg map[string]any) (map[string]any, error) {
	if err := d.ValidateConfig(cfg); err != nil {
		return nil, err
	}
	recipient := strVal(cfg, "test_recipient")
	if recipient == "" {
		client, err := buildSMTPClient(cfg, d.ssrf)
		if err != nil {
			return nil, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid SMTP configuration", err, nil)
		}
		if err := client.DialWithContext(ctx); err != nil {
			return nil, classifySMTPError(err)
		}
		_ = client.Close()
		return map[string]any{"status": "connected", "live_tested": true, "host": strVal(cfg, "host")}, nil
	}

	fromAddr := strVal(cfg, "from_address")
	if fromAddr == "" {
		if user := strVal(cfg, "username"); strings.Contains(user, "@") {
			if parsed, parseErr := mail.ParseAddress(user); parseErr == nil && parsed.Address != "" {
				fromAddr = parsed.Address
			}
		}
	}
	if fromAddr == "" {
		fromAddr = "watchpost@localhost"
	}
	fromName := strVal(cfg, "from_name")
	if fromName == "" {
		fromName = "Watchpost"
	}
	chName := strings.TrimSpace(ch.Name)
	if chName == "" {
		chName = strVal(cfg, "host")
	}

	res, err := d.Send(ctx, channels.SendRequest{
		Delivery: domain.Delivery{
			ID: "test-" + ch.ID,
			Plan: domain.DeliveryPlan{
				TargetConfig: map[string]any{
					"to": []string{recipient},
				},
			},
		},
		AttemptNumber:   1,
		Channel:         ch,
		DecryptedConfig: cfg,
		Rendered: composer.RenderOutput{
			Subject: fmt.Sprintf("Watchpost connectivity test — %s", chName),
			Text:    fmt.Sprintf("This is a live connectivity test from Watchpost channel %q (%s).", chName, domain.DriverSMTP),
			HTML:    fmt.Sprintf("<p>This is a live connectivity test from Watchpost channel <strong>%s</strong> (%s).</p>", html.EscapeString(chName), html.EscapeString(string(domain.DriverSMTP))),
		},
		FromAddress: fromAddr,
		FromName:    fromName,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status":      "ok",
		"live_tested": true,
		"driver":      string(domain.DriverSMTP),
		"host":        strVal(cfg, "host"),
		"recipient":   recipient,
		"external_id": res.ExternalID,
	}, nil
}

func (d *SMTPDriver) Send(ctx context.Context, req channels.SendRequest) (channels.SendResult, error) {
	recipients := extractEmailTargets(req.Delivery.Plan.TargetConfig)
	if len(recipients.To) == 0 {
		return channels.SendResult{}, domain.PermanentDeliveryError(
			domain.ErrCodeValidation,
			"at least one email recipient is required",
			nil,
			nil,
		)
	}

	fromAddr, fromName := resolveSender(req)
	bodyHTML, bodyText, attsToSend, degraded, err := prepareEmailContentAndAttachments(req)
	if err != nil {
		return channels.SendResult{}, err
	}

	if req.DryRun {
		renderedOverride := ""
		if degraded {
			renderedOverride = bodyHTML
			if renderedOverride == "" {
				renderedOverride = bodyText
			}
		}
		return channels.SendResult{
			ExternalID:     "dry-run-" + req.Delivery.ID,
			RequestPreview: fmt.Sprintf("DRY-RUN SMTP from=%s to=%v subject=%q attachments=%d degraded_to_links=%t", fromAddr, recipients.To, req.Rendered.Subject, len(attsToSend), degraded),
			ResponseSummary: map[string]any{
				"dry_run":           true,
				"to":                recipients.To,
				"degraded_to_links": degraded,
			},
			RenderedBody: renderedOverride,
		}, nil
	}

	msg := gomail.NewMsg()
	if fromName != "" {
		if err := msg.FromFormat(fromName, fromAddr); err != nil {
			return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeValidation, "invalid sender address", err, nil)
		}
	} else if err := msg.From(fromAddr); err != nil {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeValidation, "invalid sender address", err, nil)
	}

	if err := msg.To(recipients.To...); err != nil {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeValidation, "invalid recipient address", err, nil)
	}
	if len(recipients.CC) > 0 {
		if err := msg.Cc(recipients.CC...); err != nil {
			return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeValidation, "invalid CC address", err, nil)
		}
	}
	if len(recipients.BCC) > 0 {
		if err := msg.Bcc(recipients.BCC...); err != nil {
			return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeValidation, "invalid BCC address", err, nil)
		}
	}
	if recipients.ReplyTo != "" {
		_ = msg.ReplyTo(recipients.ReplyTo)
	}

	msg.Subject(req.Rendered.Subject)
	msg.SetGenHeader("X-Watchpost-Delivery", req.Delivery.ID)
	msg.SetGenHeader("X-Watchpost-Attempt", strconv.Itoa(req.AttemptNumber))

	switch {
	case bodyHTML != "" && bodyText != "":
		msg.SetBodyString(gomail.TypeTextPlain, bodyText)
		msg.AddAlternativeString(gomail.TypeTextHTML, bodyHTML)
	case bodyHTML != "":
		msg.SetBodyString(gomail.TypeTextHTML, bodyHTML)
	default:
		msg.SetBodyString(gomail.TypeTextPlain, bodyText)
	}

	// Verify every non-LinkOnly attachment exists on disk before opening SMTP connection / DATA.
	for _, att := range attsToSend {
		srcPath := attachmentPath(att)
		if _, statErr := os.Stat(srcPath); statErr != nil {
			return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to locate attachment for SMTP", statErr, map[string]any{"file": att.DeliveredName})
		}
		msg.AttachFile(srcPath, gomail.WithFileName(att.DeliveredName))
	}

	client, err := buildSMTPClient(req.DecryptedConfig, d.ssrf)
	if err != nil {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid SMTP configuration", err, nil)
	}
	if err := client.DialAndSendWithContext(ctx, msg); err != nil {
		return channels.SendResult{}, classifySMTPError(err)
	}

	msgID := msg.GetMessageID()
	renderedOverride := ""
	if degraded {
		renderedOverride = bodyHTML
		if renderedOverride == "" {
			renderedOverride = bodyText
		}
	}
	return channels.SendResult{
		ExternalID:     msgID,
		RequestPreview: fmt.Sprintf("SMTP to=%v subject=%q", recipients.To, req.Rendered.Subject),
		ResponseSummary: map[string]any{
			"message_id":        msgID,
			"recipients":        len(recipients.To) + len(recipients.CC) + len(recipients.BCC),
			"degraded_to_links": degraded,
		},
		RenderedBody: renderedOverride,
	}, nil
}

func buildSMTPClient(cfg map[string]any, ssrf security.SSRFPolicy) (*gomail.Client, error) {
	host := strings.TrimSpace(strVal(cfg, "host"))
	port := intVal(cfg, "port", 587)
	username := strVal(cfg, "username")
	password := strVal(cfg, "password")
	useSSL := boolVal(cfg, "use_ssl", port == 465)
	useStartTLS := boolVal(cfg, "starttls", !useSSL)
	timeoutSec := intVal(cfg, "timeout_seconds", 30)

	opts := []gomail.Option{
		gomail.WithPort(port),
		gomail.WithTimeout(time.Duration(timeoutSec) * time.Second),
		gomail.WithDialContextFunc(security.NewSafeDialContext(ssrf)),
	}
	if username != "" {
		opts = append(opts,
			gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover),
			gomail.WithUsername(username),
			gomail.WithPassword(password),
		)
	}
	switch {
	case useSSL:
		opts = append(opts, gomail.WithSSLPort(false), gomail.WithSSL())
	case useStartTLS:
		opts = append(opts, gomail.WithTLSPortPolicy(gomail.TLSMandatory))
	default:
		opts = append(opts, gomail.WithTLSPortPolicy(gomail.NoTLS))
	}
	return gomail.NewClient(host, opts...)
}

func classifySMTPError(err error) error {
	if _, isApp := domain.AsAppError(err); isApp {
		return err
	}
	var sendErr *gomail.SendError
	if errors.As(err, &sendErr) {
		if sendErr.IsTemp() {
			return domain.TransientDeliveryError("temporary SMTP error; delivery will be retried", err, nil)
		}
		return domain.PermanentDeliveryError(domain.ErrCodeDeliveryPermanent,
			"permanent SMTP rejection; retrying will only consume quota", err, nil)
	}
	// Connection timeouts, resets, and DNS blips default to retryable.
	return domain.TransientDeliveryError("SMTP transport error; delivery will be retried", err, nil)
}

// ---------------------------------------------------------------------------
// HTTP API Email Drivers (Resend / SendGrid / Mailgun / Generic HTTP Mail)
// ---------------------------------------------------------------------------

type HTTPMailDriver struct {
	driver  domain.ChannelDriver
	ssrf    security.SSRFPolicy
	version string
}

func (d *HTTPMailDriver) Kind() domain.ChannelDriver       { return d.driver }
func (d *HTTPMailDriver) Category() domain.ChannelCategory { return domain.CategoryEmail }
func (d *HTTPMailDriver) SecretFields() []string           { return []string{"api_key", "auth_header_value"} }

func (d *HTTPMailDriver) ValidateConfig(cfg map[string]any) error {
	switch d.driver {
	case domain.DriverResend, domain.DriverSendGrid:
		if strVal(cfg, "api_key") == "" {
			return domain.ValidationError("api_key is required", map[string]any{"field": "api_key"})
		}
	case domain.DriverMailgun:
		if strVal(cfg, "api_key") == "" || strVal(cfg, "domain") == "" {
			return domain.ValidationError("api_key and domain are required for Mailgun", map[string]any{"field": "api_key"})
		}
	case domain.DriverHTTPMail:
		ep := strVal(cfg, "endpoint")
		if !strings.HasPrefix(ep, "http://") && !strings.HasPrefix(ep, "https://") {
			return domain.ValidationError("endpoint must start with http:// or https://", map[string]any{"field": "endpoint"})
		}
	default:
		return domain.ValidationError("unsupported HTTP mail driver", map[string]any{"driver": string(d.driver)})
	}
	return nil
}

// Test validates config and, when test_recipient is supplied, performs a real live test send.
// Without test_recipient, it honestly returns live_tested=false so channel health is not falsely marked green.
func (d *HTTPMailDriver) Test(ctx context.Context, ch domain.Channel, cfg map[string]any) (map[string]any, error) {
	if err := d.ValidateConfig(cfg); err != nil {
		return nil, err
	}
	recipient := strVal(cfg, "test_recipient")
	if recipient == "" {
		return map[string]any{
			"status":      "configured",
			"live_tested": false,
			"driver":      string(d.driver),
			"message":     "Configuration validated. Provide test_recipient to send a live test email.",
		}, nil
	}

	fromAddr := strVal(cfg, "from_address")
	if fromAddr == "" {
		fromAddr = "watchpost@localhost"
	}
	fromName := strVal(cfg, "from_name")
	if fromName == "" {
		fromName = "Watchpost"
	}
	res, err := d.Send(ctx, channels.SendRequest{
		Delivery: domain.Delivery{
			ID: "test-" + ch.ID,
			Plan: domain.DeliveryPlan{
				TargetConfig: map[string]any{
					"to": []string{recipient},
				},
			},
		},
		AttemptNumber:   1,
		Channel:         ch,
		DecryptedConfig: cfg,
		Rendered: composer.RenderOutput{
			Subject: fmt.Sprintf("Watchpost connectivity test — %s", ch.Name),
			Text:    fmt.Sprintf("This is a live connectivity test from Watchpost channel %q (%s).", ch.Name, d.driver),
			HTML:    fmt.Sprintf("<p>This is a live connectivity test from Watchpost channel <strong>%s</strong> (%s).</p>", html.EscapeString(ch.Name), html.EscapeString(string(d.driver))),
		},
		FromAddress: fromAddr,
		FromName:    fromName,
	})
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"status":      "ok",
		"live_tested": true,
		"driver":      string(d.driver),
		"recipient":   recipient,
		"external_id": res.ExternalID,
	}
	return out, nil
}

func (d *HTTPMailDriver) Send(ctx context.Context, req channels.SendRequest) (channels.SendResult, error) {
	recipients := extractEmailTargets(req.Delivery.Plan.TargetConfig)
	if len(recipients.To) == 0 {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeValidation, "at least one email recipient is required", nil, nil)
	}
	fromAddr, fromName := resolveSender(req)
	fromDisplay := fromAddr
	if fromName != "" {
		fromDisplay = (&mail.Address{Name: fromName, Address: fromAddr}).String()
	}

	bodyHTML, bodyText, attsToSend, degraded, err := prepareEmailContentAndAttachments(req)
	if err != nil {
		return channels.SendResult{}, err
	}

	if req.DryRun {
		renderedOverride := ""
		if degraded {
			renderedOverride = bodyHTML
			if renderedOverride == "" {
				renderedOverride = bodyText
			}
		}
		return channels.SendResult{
			ExternalID:     "dry-run-" + req.Delivery.ID,
			RequestPreview: fmt.Sprintf("DRY-RUN %s from=%s to=%v subject=%q attachments=%d degraded_to_links=%t", d.driver, fromDisplay, recipients.To, req.Rendered.Subject, len(attsToSend), degraded),
			ResponseSummary: map[string]any{
				"dry_run":           true,
				"degraded_to_links": degraded,
			},
			RenderedBody: renderedOverride,
		}, nil
	}

	// Verify every attachment file can be opened before starting the streaming request pipe.
	for _, att := range attsToSend {
		src := attachmentPath(att)
		if _, statErr := os.Stat(src); statErr != nil {
			return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to locate attachment", statErr, map[string]any{"file": att.DeliveredName})
		}
	}

	respHeaderTimeout := time.Duration(intVal(req.DecryptedConfig, "timeout_seconds", 30)) * time.Second
	client := security.NewSafeStreamingHTTPClient(d.ssrf, respHeaderTimeout)

	httpReq, err := d.buildStreamingHTTPRequest(ctx, req, recipients, fromAddr, fromName, fromDisplay, bodyHTML, bodyText, attsToSend)
	if err != nil {
		return channels.SendResult{}, err
	}
	httpReq.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
	httpReq.Header.Set("X-Watchpost-Delivery", req.Delivery.ID)

	resp, err := client.Do(httpReq)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return channels.SendResult{}, err
		}
		return channels.SendResult{}, domain.TransientDeliveryError("HTTP mail transport error", err, nil)
	}
	defer func() { _ = resp.Body.Close() }()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	bodyTextResp := strings.TrimSpace(string(bodyBytes))

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		extID := extractMessageID(bodyBytes, resp.Header)
		renderedOverride := ""
		if degraded {
			renderedOverride = bodyHTML
			if renderedOverride == "" {
				renderedOverride = bodyText
			}
		}
		return channels.SendResult{
			ExternalID:     extID,
			RequestPreview: fmt.Sprintf("%s to=%v subject=%q", d.driver, recipients.To, req.Rendered.Subject),
			ResponseSummary: map[string]any{
				"status_code":       resp.StatusCode,
				"message_id":        extID,
				"degraded_to_links": degraded,
			},
			RenderedBody: renderedOverride,
		}, nil
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout {
		return channels.SendResult{}, domain.TransientDeliveryError(
			fmt.Sprintf("mail provider returned retryable HTTP %d: %s", resp.StatusCode, truncate(bodyTextResp, 300)),
			nil,
			map[string]any{"status_code": resp.StatusCode},
		)
	}
	return channels.SendResult{}, domain.PermanentDeliveryError(
		domain.ErrCodeDeliveryPermanent,
		fmt.Sprintf("mail provider rejected request with HTTP %d: %s", resp.StatusCode, truncate(bodyTextResp, 300)),
		nil,
		map[string]any{"status_code": resp.StatusCode},
	)
}

func (d *HTTPMailDriver) buildStreamingHTTPRequest(
	ctx context.Context,
	req channels.SendRequest,
	rcpt emailTargets,
	fromAddr, fromName, fromDisplay string,
	bodyHTML, bodyText string,
	atts []domain.AttachmentRecord,
) (*http.Request, error) {
	cfg := req.DecryptedConfig
	switch d.driver {
	case domain.DriverResend:
		baseFields := map[string]any{
			"from":    fromDisplay,
			"to":      rcpt.To,
			"subject": req.Rendered.Subject,
			"html":    bodyHTML,
			"text":    bodyText,
		}
		if len(rcpt.CC) > 0 {
			baseFields["cc"] = rcpt.CC
		}
		if len(rcpt.BCC) > 0 {
			baseFields["bcc"] = rcpt.BCC
		}
		if rcpt.ReplyTo != "" {
			baseFields["reply_to"] = rcpt.ReplyTo
		}
		endpoint := strVal(cfg, "endpoint")
		if endpoint == "" {
			endpoint = "https://api.resend.com/emails"
		}
		return streamJSONWithAttachmentsRequest(ctx, endpoint, "Bearer "+strVal(cfg, "api_key"), baseFields, atts, false)

	case domain.DriverSendGrid:
		pers := map[string]any{
			"to": emailAddressObjs(rcpt.To),
		}
		if len(rcpt.CC) > 0 {
			pers["cc"] = emailAddressObjs(rcpt.CC)
		}
		if len(rcpt.BCC) > 0 {
			pers["bcc"] = emailAddressObjs(rcpt.BCC)
		}
		content := make([]map[string]string, 0, 2)
		if bodyText != "" {
			content = append(content, map[string]string{"type": "text/plain", "value": bodyText})
		}
		if bodyHTML != "" {
			content = append(content, map[string]string{"type": "text/html", "value": bodyHTML})
		}
		baseFields := map[string]any{
			"personalizations": []map[string]any{pers},
			"from":             map[string]string{"email": fromAddr, "name": fromName},
			"subject":          req.Rendered.Subject,
			"content":          content,
		}
		if rcpt.ReplyTo != "" {
			baseFields["reply_to"] = map[string]string{"email": rcpt.ReplyTo}
		}
		endpoint := strVal(cfg, "endpoint")
		if endpoint == "" {
			endpoint = "https://api.sendgrid.com/v3/mail/send"
		}
		return streamJSONWithAttachmentsRequest(ctx, endpoint, "Bearer "+strVal(cfg, "api_key"), baseFields, atts, true)

	case domain.DriverMailgun:
		base := strings.TrimRight(strVal(cfg, "endpoint"), "/")
		if base == "" {
			base = "https://api.mailgun.net"
		}
		targetURL := fmt.Sprintf("%s/v3/%s/messages", base, strVal(cfg, "domain"))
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
			writeField := func(k, v string) bool {
				if err := mw.WriteField(k, v); err != nil {
					pipeErr = err
					return false
				}
				return true
			}
			if !writeField("from", fromDisplay) {
				return
			}
			for _, t := range rcpt.To {
				if !writeField("to", t) {
					return
				}
			}
			for _, c := range rcpt.CC {
				if !writeField("cc", c) {
					return
				}
			}
			for _, b := range rcpt.BCC {
				if !writeField("bcc", b) {
					return
				}
			}
			if rcpt.ReplyTo != "" {
				if !writeField("h:Reply-To", rcpt.ReplyTo) {
					return
				}
			}
			if !writeField("subject", req.Rendered.Subject) {
				return
			}
			if bodyText != "" && !writeField("text", bodyText) {
				return
			}
			if bodyHTML != "" && !writeField("html", bodyHTML) {
				return
			}
			buf := make([]byte, streamCopyBufSize)
			for _, att := range atts {
				if err := streamMultipartFile(mw, "attachment", att, buf); err != nil {
					pipeErr = err
					return
				}
			}
		}()

		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, pr)
		if err != nil {
			_ = pr.Close()
			return nil, err
		}
		httpReq.SetBasicAuth("api", strVal(cfg, "api_key"))
		httpReq.Header.Set("Content-Type", contentType)
		return httpReq, nil

	default: // DriverHTTPMail
		baseFields := map[string]any{
			"from":    fromDisplay,
			"to":      rcpt.To,
			"cc":      rcpt.CC,
			"bcc":     rcpt.BCC,
			"subject": req.Rendered.Subject,
			"html":    bodyHTML,
			"text":    bodyText,
		}
		if rcpt.ReplyTo != "" {
			baseFields["reply_to"] = rcpt.ReplyTo
		}
		authHeader := ""
		if key := strVal(cfg, "api_key"); key != "" {
			authHeader = "Bearer " + key
		}
		httpReq, err := streamJSONWithAttachmentsRequest(ctx, strVal(cfg, "endpoint"), authHeader, baseFields, atts, false)
		if err != nil {
			return nil, err
		}
		if hn := strVal(cfg, "auth_header_name"); hn != "" && strVal(cfg, "auth_header_value") != "" {
			httpReq.Header.Set(hn, strVal(cfg, "auth_header_value"))
		}
		return httpReq, nil
	}
}

// streamJSONWithAttachmentsRequest streams a JSON object with base64-encoded file attachments
// over an io.Pipe so memory stays O(1) (64 KiB buffer) regardless of attachment size.
func streamJSONWithAttachmentsRequest(
	ctx context.Context,
	endpoint string,
	authHeader string,
	baseFields map[string]any,
	atts []domain.AttachmentRecord,
	sendGridSchema bool,
) (*http.Request, error) {
	if len(atts) == 0 {
		body, err := json.Marshal(baseFields)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.ContentLength = int64(len(body))
		req.Header.Set("Content-Type", "application/json")
		if authHeader != "" {
			req.Header.Set("Authorization", authHeader)
		}
		return req, nil
	}

	prefixJSON, err := json.Marshal(baseFields)
	if err != nil {
		return nil, err
	}
	// Strip trailing '}' so we can stream ,"attachments":[...] directly into the JSON object.
	if len(prefixJSON) < 2 || prefixJSON[len(prefixJSON)-1] != '}' {
		return nil, fmt.Errorf("unexpected JSON object encoding")
	}
	prefix := prefixJSON[:len(prefixJSON)-1]

	pr, pw := io.Pipe()
	go func() {
		err := writeStreamingAttachmentsJSON(pw, prefix, atts, sendGridSchema)
		_ = pw.CloseWithError(err)
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pr)
	if err != nil {
		_ = pr.Close()
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	return req, nil
}

func writeStreamingAttachmentsJSON(w io.Writer, prefix []byte, atts []domain.AttachmentRecord, sendGridSchema bool) error {
	if _, err := w.Write(prefix); err != nil {
		return err
	}
	if _, err := io.WriteString(w, `,"attachments":[`); err != nil {
		return err
	}
	buf := make([]byte, streamCopyBufSize)
	for i, att := range atts {
		if i > 0 {
			if _, err := io.WriteString(w, ","); err != nil {
				return err
			}
		}
		ct := att.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		fnJSON, _ := json.Marshal(att.DeliveredName)
		ctJSON, _ := json.Marshal(ct)

		if sendGridSchema {
			if _, err := fmt.Fprintf(w, `{"filename":%s,"type":%s,"disposition":"attachment","content":"`, fnJSON, ctJSON); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(w, `{"filename":%s,"content_type":%s,"content":"`, fnJSON, ctJSON); err != nil {
				return err
			}
		}

		f, err := os.Open(attachmentPath(att)) //nolint:gosec // CAS blob or sandbox-validated attachment path
		if err != nil {
			return domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to open attachment", err, map[string]any{"file": att.DeliveredName})
		}
		enc := base64.NewEncoder(base64.StdEncoding, w)
		_, copyErr := io.CopyBuffer(enc, f, buf)
		encErr := enc.Close()
		_ = f.Close()
		if copyErr != nil {
			return copyErr
		}
		if encErr != nil {
			return encErr
		}
		if _, err := io.WriteString(w, `"}`); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, `]}`)
	return err
}

func streamMultipartFile(mw *multipart.Writer, fieldName string, att domain.AttachmentRecord, buf []byte) error {
	f, err := os.Open(attachmentPath(att)) //nolint:gosec // CAS blob or sandbox-validated attachment path
	if err != nil {
		return domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to open attachment", err, map[string]any{"file": att.DeliveredName})
	}
	defer func() { _ = f.Close() }()

	fw, err := mw.CreateFormFile(fieldName, att.DeliveredName)
	if err != nil {
		return err
	}
	_, err = io.CopyBuffer(fw, f, buf)
	return err
}

// prepareEmailContentAndAttachments enforces per-channel attachment size caps (default 25 MiB),
// skips LinkOnly attachments from binary encoding, and automatically degrades oversized attachments
// into a prominent download-link callout rendered inside the 600px HTML card table.
func prepareEmailContentAndAttachments(req channels.SendRequest) (string, string, []domain.AttachmentRecord, bool, error) {
	bodyHTML := req.Rendered.HTML
	bodyText := req.Rendered.Text
	if len(req.Attachments) == 0 {
		return bodyHTML, bodyText, nil, false, nil
	}

	maxBytes := int64(intVal(req.DecryptedConfig, "max_attachment_bytes", defaultMaxEmailAttachmentBytes))
	if maxBytes <= 0 {
		maxBytes = defaultMaxEmailAttachmentBytes
	}

	var totalBinaryBytes int64
	hasDownloadLinks := false
	binaryAtts := make([]domain.AttachmentRecord, 0, len(req.Attachments))
	for _, a := range req.Attachments {
		if a.DownloadURL != "" {
			hasDownloadLinks = true
		}
		if a.LinkOnly {
			continue
		}
		totalBinaryBytes += a.Size
		binaryAtts = append(binaryAtts, a)
	}

	if totalBinaryBytes <= maxBytes {
		return bodyHTML, bodyText, binaryAtts, false, nil
	}

	// In Two-Stage DryRun (Stage 2 where Stage 1 S3 was dry-run so no presigned URL was minted),
	// degrade gracefully with a dry-run notice rather than failing with ERR_ATTACHMENT_TOO_LARGE.
	if !hasDownloadLinks && (!req.DryRun || req.Delivery.Stage != 2) {
		return "", "", nil, false, domain.PermanentDeliveryError(
			domain.ErrCodeAttachmentTooLarge,
			fmt.Sprintf("email attachments (%s) exceed limit (%s) and no download link is available", domain.FormatBytes(totalBinaryBytes), domain.FormatBytes(maxBytes)),
			nil,
			map[string]any{"total_bytes": totalBinaryBytes, "max_bytes": maxBytes},
		)
	}

	// Automatically degrade oversized attachments into download-link callouts inside the email card.
	calloutHTML, calloutText := renderDownloadCallout(req.Attachments, totalBinaryBytes, maxBytes)
	bodyHTML = injectHTMLCallout(bodyHTML, calloutHTML)
	if strings.TrimSpace(bodyText) != "" {
		bodyText = bodyText + "\n\n" + calloutText
	} else {
		bodyText = calloutText
	}
	return bodyHTML, bodyText, nil, true, nil
}

func renderDownloadCallout(atts []domain.AttachmentRecord, totalBytes, maxBytes int64) (string, string) {
	var hb strings.Builder
	var tb strings.Builder

	fmt.Fprintf(&hb,
		`<div style="margin:20px 0;padding:14px 16px;border-left:3px solid #0f766e;background:#f0fdfa;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;font-size:13px;line-height:1.6;color:#134e4a;">`+
			`<div style="font-weight:600;margin-bottom:8px;">Artifacts available for download (%s exceeds %s email attachment limit)</div>`+
			`<ul style="margin:0;padding-left:18px;">`,
		html.EscapeString(domain.FormatBytes(totalBytes)),
		html.EscapeString(domain.FormatBytes(maxBytes)),
	)
	fmt.Fprintf(&tb, "Artifacts available for download (%s exceeds %s email attachment limit):\n",
		domain.FormatBytes(totalBytes), domain.FormatBytes(maxBytes))

	linkCount := 0
	for _, a := range atts {
		if a.DownloadURL == "" {
			continue
		}
		linkCount++
		name := a.DeliveredName
		if name == "" {
			name = a.SourceName
		}
		fmt.Fprintf(&hb, `<li><a href="%s" style="color:#0f766e;font-weight:600;text-decoration:underline;">%s</a> (%s)</li>`,
			html.EscapeString(a.DownloadURL), html.EscapeString(name), html.EscapeString(domain.FormatBytes(a.Size)))
		fmt.Fprintf(&tb, "- %s (%s): %s\n", name, domain.FormatBytes(a.Size), a.DownloadURL)
	}
	if linkCount == 0 {
		for _, a := range atts {
			name := a.DeliveredName
			if name == "" {
				name = a.SourceName
			}
			fmt.Fprintf(&hb, `<li>%s (%s) — download link will be generated on live delivery</li>`,
				html.EscapeString(name), html.EscapeString(domain.FormatBytes(a.Size)))
			fmt.Fprintf(&tb, "- %s (%s) — download link will be generated on live delivery\n", name, domain.FormatBytes(a.Size))
		}
	}
	hb.WriteString(`</ul></div>`)
	return hb.String(), strings.TrimSpace(tb.String())
}

// injectHTMLCallout places the callout inside the 600px email card <table> (just above the footer row)
// when Watchpost's standard shell is present, falling back cleanly to before </body> or appending.
func injectHTMLCallout(bodyHTML, calloutHTML string) string {
	if strings.TrimSpace(bodyHTML) == "" {
		return calloutHTML
	}
	// Watchpost's wrapEmailShell ends the main body cell right before the footer row:
	// </td></tr>\n<tr><td style="padding:16px 28px;background-color:#fafafa;
	const footerMarker = `<tr><td style="padding:16px 28px;background-color:#fafafa;`
	if idx := strings.Index(bodyHTML, footerMarker); idx > 0 {
		return bodyHTML[:idx] + `<tr><td style="padding:0 28px 20px;">` + calloutHTML + `</td></tr>` + "\n" + bodyHTML[idx:]
	}
	idx := strings.LastIndex(strings.ToLower(bodyHTML), "</body>")
	if idx >= 0 {
		return bodyHTML[:idx] + calloutHTML + bodyHTML[idx:]
	}
	return bodyHTML + calloutHTML
}

func attachmentPath(a domain.AttachmentRecord) string {
	if a.SnapshotPath != "" {
		return a.SnapshotPath
	}
	return a.SourcePath
}

func emailAddressObjs(addrs []string) []map[string]string {
	out := make([]map[string]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, map[string]string{"email": a})
	}
	return out
}

type emailTargets struct {
	To      []string
	CC      []string
	BCC     []string
	ReplyTo string
}

func extractEmailTargets(cfg map[string]any) emailTargets {
	return emailTargets{
		To:      strSliceVal(cfg, "to"),
		CC:      strSliceVal(cfg, "cc"),
		BCC:     strSliceVal(cfg, "bcc"),
		ReplyTo: strVal(cfg, "reply_to"),
	}
}

func resolveSender(req channels.SendRequest) (string, string) {
	addr := strVal(req.Delivery.Plan.TargetConfig, "from_address")
	if addr == "" {
		addr = strVal(req.DecryptedConfig, "from_address")
	}
	if addr == "" {
		addr = req.FromAddress
	}

	name := strVal(req.Delivery.Plan.TargetConfig, "from_name")
	if name == "" {
		name = strVal(req.DecryptedConfig, "from_name")
	}
	if name == "" {
		name = req.FromName
	}
	return addr, name
}

func extractMessageID(body []byte, hdr http.Header) string {
	if id := hdr.Get("X-Message-Id"); id != "" {
		return id
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err == nil {
		if id, ok := obj["id"].(string); ok && id != "" {
			return id
		}
		if id, ok := obj["message_id"].(string); ok && id != "" {
			return id
		}
	}
	return ""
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
	case int64:
		return int(n)
	case float64:
		return int(n)
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return parsed
		}
	}
	return def
}

func boolVal(m map[string]any, k string, def bool) bool {
	if m == nil {
		return def
	}
	v, ok := m[k]
	if !ok || v == nil {
		return def
	}
	if b, ok := v.(bool); ok {
		return b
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
	switch s := raw.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok && strings.TrimSpace(str) != "" {
				out = append(out, strings.TrimSpace(str))
			}
		}
		return out
	}
	return nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
