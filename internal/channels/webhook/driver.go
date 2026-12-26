package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

const (
	SchemaVersion      = 1
	storedBodyLimit    = 16_000
	responseBodyLimit  = 800
	oauthRefreshMargin = 60 * time.Second
	streamBufSize      = 64 * 1024
)

type oauthTokenEntry struct {
	token     string
	expiresAt time.Time
}

// Driver sends SSRF-protected, authenticated HTTP requests in four payload modes:
// envelope | json_template | raw_file | multipart, using O(1)-memory streaming for file payloads.
type Driver struct {
	ssrfPolicy      security.SSRFPolicy
	sandbox         *security.PathSandbox
	spoolDir        string
	maxRequestBytes int64
	clock           domain.Clock
	version         string

	tokenMu    sync.Mutex
	tokenCache map[string]oauthTokenEntry
}

func (d *Driver) SetSpoolDir(dir string) {
	d.spoolDir = dir
}

func (d *Driver) SetSandbox(sb *security.PathSandbox) {
	d.sandbox = sb
}

func NewDriver(ssrf security.SSRFPolicy, maxBytes int64, clock domain.Clock, version string) *Driver {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	if maxBytes <= 0 {
		maxBytes = 2 << 30 // 2 GiB
	}
	return &Driver{
		ssrfPolicy:      ssrf,
		maxRequestBytes: maxBytes,
		clock:           clock,
		version:         version,
		tokenCache:      make(map[string]oauthTokenEntry),
	}
}

func (d *Driver) Kind() domain.ChannelDriver       { return domain.DriverWebhook }
func (d *Driver) Category() domain.ChannelCategory { return domain.CategoryWebhook }
func (d *Driver) SecretFields() []string {
	return []string{"url", "bearer_token", "basic_password", "header_value", "hmac_secret", "oauth2_client_secret"}
}

func (d *Driver) ValidateConfig(cfg map[string]any) error {
	targetURL := strVal(cfg, "url")
	if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
		return domain.ValidationError("webhook url must start with http:// or https://", map[string]any{"field": "url"})
	}
	method := strings.ToUpper(strVal(cfg, "method"))
	if method != "" {
		switch method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodGet, http.MethodHead:
		default:
			return domain.ValidationError("unsupported webhook HTTP method", map[string]any{"method": method})
		}
	}
	authType := domain.WebhookAuthType(strVal(cfg, "auth_type"))
	if authType == domain.WebhookAuthOAuth2 {
		if strVal(cfg, "oauth2_token_url") == "" || strVal(cfg, "oauth2_client_id") == "" {
			return domain.ValidationError("oauth2_token_url and oauth2_client_id are required for oauth2 auth", nil)
		}
	}
	return nil
}

func (d *Driver) Test(ctx context.Context, ch domain.Channel, cfg map[string]any) (map[string]any, error) {
	if err := d.ValidateConfig(cfg); err != nil {
		return nil, err
	}
	payload := map[string]any{
		"schema_version": SchemaVersion,
		"event":          "channel.test",
		"channel":        map[string]any{"id": ch.ID, "name": ch.Name},
		"timestamp":      d.clock.Now().Format(time.RFC3339),
	}
	body, _ := json.Marshal(payload)
	spec := preparedPayload{
		contentType: "application/json",
		size:        int64(len(body)),
		inlineBytes: body,
	}
	res, err := d.dispatchHTTP(ctx, ch.ID, cfg, strVal(cfg, "url"), spec, "test", 1)
	if err != nil {
		return nil, err
	}
	return res.ResponseSummary, nil
}

type preparedPayload struct {
	contentType   string
	size          int64 // >= 0 when known; -1 for chunked pipe
	preview       string
	inlineBytes   []byte
	filePath      string
	tempFilePath  string // removed when cleanup() is called
	needsSpool    bool
	pipeMultipart bool
	multipartReq  channels.SendRequest
}

func (p *preparedPayload) cleanup() {
	if p.tempFilePath != "" {
		_ = os.Remove(p.tempFilePath)
	}
}

func (d *Driver) Send(ctx context.Context, req channels.SendRequest) (channels.SendResult, error) {
	cfg := req.DecryptedConfig
	targetURL := strVal(req.Delivery.Plan.TargetConfig, "url_override")
	if targetURL == "" {
		targetURL = strVal(cfg, "url")
	}
	if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid webhook target URL", nil, nil)
	}

	mode := domain.WebhookPayloadMode(strVal(req.Delivery.Plan.TargetConfig, "payload_mode"))
	if mode == "" || mode == "from_template" {
		if req.Delivery.Plan.TemplateSnapshot != nil && req.Delivery.Plan.TemplateSnapshot.Mode == domain.TemplateModeRawJSON {
			mode = domain.WebhookPayloadJSONTemplate
		} else {
			mode = domain.WebhookPayloadEnvelope
		}
	}

	authType := domain.WebhookAuthType(strVal(cfg, "auth_type"))
	spec, err := d.preparePayload(req, mode, authType)
	if err != nil {
		return channels.SendResult{}, err
	}
	defer spec.cleanup()

	if spec.size > 0 && spec.size > d.maxRequestBytes {
		return channels.SendResult{}, domain.PermanentDeliveryError(
			domain.ErrCodeAttachmentTooLarge,
			fmt.Sprintf("webhook payload exceeds limit of %s", domain.FormatBytes(d.maxRequestBytes)),
			nil,
			map[string]any{"max_bytes": d.maxRequestBytes},
		)
	}

	if req.DryRun {
		return channels.SendResult{
			ExternalID:     "dry-run-" + req.Delivery.ID,
			RequestPreview: truncate(spec.preview, storedBodyLimit),
			ResponseSummary: map[string]any{
				"dry_run":      true,
				"target":       "configured webhook endpoint",
				"payload_mode": string(mode),
			},
		}, nil
	}

	// Spool HMAC/OAuth2 multipart bodies only after DryRun check passes.
	if spec.needsSpool {
		tmpPath, ct, sz, spoolErr := d.spoolMultipartToTempFile(req)
		if spoolErr != nil {
			return channels.SendResult{}, spoolErr
		}
		spec.contentType = ct
		spec.size = sz
		spec.filePath = tmpPath
		spec.tempFilePath = tmpPath
		if spec.size > d.maxRequestBytes {
			return channels.SendResult{}, domain.PermanentDeliveryError(
				domain.ErrCodeAttachmentTooLarge,
				fmt.Sprintf("webhook payload exceeds limit of %s", domain.FormatBytes(d.maxRequestBytes)),
				nil,
				map[string]any{"max_bytes": d.maxRequestBytes},
			)
		}
	}

	res, err := d.dispatchHTTP(ctx, req.Channel.ID, cfg, targetURL, spec, req.Delivery.ID, req.AttemptNumber)
	if err != nil {
		return channels.SendResult{}, err
	}
	res.RequestPreview = truncate(spec.preview, storedBodyLimit)
	return res, nil
}

func (d *Driver) preparePayload(req channels.SendRequest, mode domain.WebhookPayloadMode, authType domain.WebhookAuthType) (preparedPayload, error) {
	plan := req.Delivery.Plan
	switch mode {
	case domain.WebhookPayloadJSONTemplate:
		if req.Rendered.JSON != "" {
			b := []byte(req.Rendered.JSON)
			return preparedPayload{
				contentType: "application/json",
				size:        int64(len(b)),
				preview:     req.Rendered.JSON,
				inlineBytes: b,
			}, nil
		}
		tpl := strVal(plan.TargetConfig, "payload_template")
		rendered, err := composer.RenderString(tpl, composer.BuildContext(
			plan, req.Delivery.ID, req.AttemptNumber, req.Attachments, d.clock.Now(), req.DetailURL, composer.DefaultBrand(),
		))
		if err != nil {
			return preparedPayload{}, err
		}
		var js any
		if err := json.Unmarshal([]byte(rendered), &js); err != nil {
			return preparedPayload{}, domain.PermanentDeliveryError(domain.ErrCodeTemplateSyntax, "rendered webhook JSON template is not valid JSON", err, nil)
		}
		b := []byte(rendered)
		return preparedPayload{
			contentType: "application/json",
			size:        int64(len(b)),
			preview:     rendered,
			inlineBytes: b,
		}, nil

	case domain.WebhookPayloadRawFile:
		var srcPath string
		var selectedAtt *domain.AttachmentRecord
		for i := range req.Attachments {
			if !req.Attachments[i].LinkOnly {
				selectedAtt = &req.Attachments[i]
				break
			}
		}
		if selectedAtt != nil {
			var sbErr error
			srcPath, sbErr = d.resolveSourcePath(selectedAtt, "")
			if sbErr != nil {
				return preparedPayload{}, sbErr
			}
		} else if plan.File != nil && plan.File.Path != "" && attachTriggeredEnabled(plan.TargetConfig) {
			var sbErr error
			srcPath, sbErr = d.resolveSourcePath(nil, plan.File.Path)
			if sbErr != nil {
				return preparedPayload{}, sbErr
			}
		}
		if srcPath == "" {
			return preparedPayload{}, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "raw_file webhook mode requires a file", nil, nil)
		}
		info, err := os.Stat(srcPath)
		if err != nil {
			return preparedPayload{}, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "source file could not be inspected", err, nil)
		}
		if info.Size() > d.maxRequestBytes {
			return preparedPayload{}, domain.PermanentDeliveryError(
				domain.ErrCodeAttachmentTooLarge,
				fmt.Sprintf("raw file (%s) exceeds max webhook size (%s)", domain.FormatBytes(info.Size()), domain.FormatBytes(d.maxRequestBytes)),
				nil,
				map[string]any{"max_bytes": d.maxRequestBytes},
			)
		}
		ct := "application/octet-stream"
		if selectedAtt != nil && selectedAtt.ContentType != "" {
			ct = selectedAtt.ContentType
		}
		preview := fmt.Sprintf("[raw_file %s, %s]", info.Name(), domain.FormatBytes(info.Size()))
		return preparedPayload{
			contentType: ct,
			size:        info.Size(),
			preview:     preview,
			filePath:    srcPath,
		}, nil

	case domain.WebhookPayloadMultipart:
		var totalAttBytes int64
		binaryCount := 0
		for i := range req.Attachments {
			if req.Attachments[i].LinkOnly {
				continue
			}
			src, sbErr := d.resolveSourcePath(&req.Attachments[i], "")
			if sbErr != nil {
				return preparedPayload{}, sbErr
			}
			info, err := os.Stat(src)
			if err != nil {
				return preparedPayload{}, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to locate attachment for multipart", err, map[string]any{"file": req.Attachments[i].DeliveredName})
			}
			totalAttBytes += info.Size()
			binaryCount++
		}
		if totalAttBytes > d.maxRequestBytes {
			return preparedPayload{}, domain.PermanentDeliveryError(
				domain.ErrCodeAttachmentTooLarge,
				fmt.Sprintf("multipart attachments (%s) exceed max webhook size (%s)", domain.FormatBytes(totalAttBytes), domain.FormatBytes(d.maxRequestBytes)),
				nil,
				map[string]any{"max_bytes": d.maxRequestBytes},
			)
		}
		preview := fmt.Sprintf("[multipart payload + %d attachment(s)]", binaryCount)

		// Defer spooling until after req.DryRun check.
		if authType == domain.WebhookAuthHMAC || authType == domain.WebhookAuthOAuth2 {
			return preparedPayload{
				size:       totalAttBytes,
				preview:    preview,
				needsSpool: true,
			}, nil
		}

		// Without HMAC/OAuth2, stream directly via io.Pipe with zero disk spooling.
		return preparedPayload{
			size:          -1,
			preview:       preview,
			pipeMultipart: true,
			multipartReq:  req,
		}, nil

	default: // Envelope
		env := buildEnvelope(req, d.clock.Now())
		b, err := json.Marshal(env)
		if err != nil {
			return preparedPayload{}, err
		}
		return preparedPayload{
			contentType: "application/json",
			size:        int64(len(b)),
			preview:     string(b),
			inlineBytes: b,
		}, nil
	}
}

func (d *Driver) resolveSourcePath(att *domain.AttachmentRecord, fallbackPath string) (string, error) {
	if att != nil && att.SnapshotPath != "" {
		return att.SnapshotPath, nil
	}
	src := fallbackPath
	if att != nil && att.SourcePath != "" {
		src = att.SourcePath
	}
	if src != "" && d.sandbox != nil {
		return d.sandbox.Resolve(src)
	}
	return src, nil
}

func attachTriggeredEnabled(targetCfg map[string]any) bool {
	if targetCfg == nil {
		return true
	}
	if v, ok := targetCfg["attach_triggered_file"].(bool); ok {
		return v
	}
	return true
}

func (d *Driver) spoolMultipartToTempFile(req channels.SendRequest) (string, string, int64, error) {
	if d.spoolDir != "" {
		_ = os.MkdirAll(d.spoolDir, 0o750)
	}
	tmpFile, err := os.CreateTemp(d.spoolDir, "watchpost-wh-mp-*")
	if err != nil {
		return "", "", 0, fmt.Errorf("create webhook multipart spool: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		_ = tmpFile.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	mw := multipart.NewWriter(tmpFile)
	if err := d.writeMultipartBody(mw, req); err != nil {
		return "", "", 0, err
	}
	if err := mw.Close(); err != nil {
		return "", "", 0, err
	}
	info, err := tmpFile.Stat()
	if err != nil {
		return "", "", 0, err
	}
	cleanup = false
	return tmpPath, mw.FormDataContentType(), info.Size(), nil
}

func (d *Driver) writeMultipartBody(mw *multipart.Writer, req channels.SendRequest) error {
	metaJSON, err := json.Marshal(buildEnvelope(req, d.clock.Now()))
	if err != nil {
		return err
	}
	if err := mw.WriteField("payload", string(metaJSON)); err != nil {
		return err
	}
	buf := make([]byte, streamBufSize)
	for i := range req.Attachments {
		att := req.Attachments[i]
		if att.LinkOnly {
			continue
		}
		src, sbErr := d.resolveSourcePath(&att, "")
		if sbErr != nil {
			return sbErr
		}
		f, err := os.Open(src) //nolint:gosec // CAS blob or sandbox-validated path
		if err != nil {
			return domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to open attachment for multipart", err, map[string]any{"file": att.DeliveredName})
		}
		fw, err := mw.CreateFormFile("files", att.DeliveredName)
		if err != nil {
			_ = f.Close()
			return err
		}
		_, copyErr := io.CopyBuffer(fw, f, buf)
		_ = f.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

// buildEnvelope constructs the sanitized webhook JSON envelope.
// Host absolute paths (file.path, file.root, attachment.source_path, attachment.snapshot_path) are
// strictly stripped so host filesystem paths never leak, while download_url and blob_sha256 are exposed cleanly.
func buildEnvelope(req channels.SendRequest, now time.Time) map[string]any {
	plan := req.Delivery.Plan

	var safeFile map[string]any
	if plan.File != nil {
		safeFile = map[string]any{
			"relative_path": plan.File.RelativePath,
			"name":          plan.File.Name,
			"stem":          plan.File.Stem,
			"ext":           plan.File.Ext,
			"size":          plan.File.Size,
			"size_human":    plan.File.SizeHuman,
			"sha256":        plan.File.SHA256,
			"mod_time":      plan.File.ModTime.UTC().Format(time.RFC3339),
			"event":         plan.File.Event,
		}
	}

	safeAtts := make([]map[string]any, 0, len(req.Attachments))
	firstDownloadURL := ""
	for _, a := range req.Attachments {
		if firstDownloadURL == "" && a.DownloadURL != "" {
			firstDownloadURL = a.DownloadURL
		}
		item := map[string]any{
			"source_name":    a.SourceName,
			"delivered_name": a.DeliveredName,
			"size":           a.Size,
			"sha256":         a.SHA256,
			"content_type":   a.ContentType,
		}
		if a.BlobSHA256 != "" {
			item["blob_sha256"] = a.BlobSHA256
		}
		if a.DownloadURL != "" {
			item["download_url"] = a.DownloadURL
		}
		safeAtts = append(safeAtts, item)
	}

	env := map[string]any{
		"schema_version": SchemaVersion,
		"event":          "delivery.dispatched",
		"timestamp":      now.UTC().Format(time.RFC3339),
		"rule": map[string]any{
			"id":           plan.RuleID,
			"name":         plan.RuleName,
			"trigger_kind": string(plan.TriggerKind),
		},
		"action": map[string]any{
			"id":   plan.ActionID,
			"name": plan.ActionName,
		},
		"delivery": map[string]any{
			"id":      req.Delivery.ID,
			"attempt": req.AttemptNumber,
		},
		"file":        safeFile,
		"attachments": safeAtts,
		"variables":   plan.Variables,
	}
	if firstDownloadURL != "" {
		env["download_url"] = firstDownloadURL
	}
	return env
}

func (d *Driver) dispatchHTTP(
	ctx context.Context,
	channelID string,
	cfg map[string]any,
	targetURL string,
	spec preparedPayload,
	deliveryID string,
	attempt int,
) (channels.SendResult, error) {
	method := strings.ToUpper(strVal(cfg, "method"))
	if method == "" {
		method = http.MethodPost
	}
	respHeaderTimeout := time.Duration(intVal(cfg, "timeout_seconds", 30)) * time.Second
	client := security.NewSafeStreamingHTTPClient(d.ssrfPolicy, respHeaderTimeout)

	authType := domain.WebhookAuthType(strVal(cfg, "auth_type"))
	maxTries := 1
	if authType == domain.WebhookAuthOAuth2 {
		maxTries = 2 // 1 automatic token-refresh retry on 401
	}

	for try := 0; try < maxTries; try++ {
		var bodyReader io.Reader
		var bodyCloser io.Closer
		contentType := spec.contentType

		switch {
		case spec.pipeMultipart:
			pr, pw := io.Pipe()
			mw := multipart.NewWriter(pw)
			contentType = mw.FormDataContentType()
			go func() {
				err := d.writeMultipartBody(mw, spec.multipartReq)
				if closeErr := mw.Close(); closeErr != nil && err == nil {
					err = closeErr
				}
				_ = pw.CloseWithError(err)
			}()
			bodyReader = pr
			bodyCloser = pr

		case spec.filePath != "":
			f, err := os.Open(spec.filePath) //nolint:gosec // CAS blob, sandbox-validated file, or owned spool file
			if err != nil {
				return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to open webhook payload file", err, nil)
			}
			bodyReader = f
			bodyCloser = f

		default:
			bodyReader = bytes.NewReader(spec.inlineBytes)
		}

		httpReq, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
		if err != nil {
			if bodyCloser != nil {
				_ = bodyCloser.Close()
			}
			return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid webhook endpoint; check the configured URL", nil, nil)
		}
		if spec.size >= 0 {
			httpReq.ContentLength = spec.size
		}
		httpReq.Header.Set("Content-Type", contentType)
		httpReq.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
		httpReq.Header.Set("X-Watchpost-Delivery", deliveryID)
		httpReq.Header.Set("X-Watchpost-Attempt", strconv.Itoa(attempt))
		httpReq.Header.Set("Idempotency-Key", deliveryID)

		if customHeaders, ok := cfg["headers"].(map[string]any); ok {
			for hk, hv := range customHeaders {
				if hs, ok := hv.(string); ok {
					httpReq.Header.Set(hk, hs)
				}
			}
		}

		if err := d.applyAuth(ctx, client, httpReq, channelID, cfg, spec, try > 0); err != nil {
			if bodyCloser != nil {
				_ = bodyCloser.Close()
			}
			return channels.SendResult{}, err
		}

		resp, err := client.Do(httpReq)
		if bodyCloser != nil {
			_ = bodyCloser.Close()
		}
		if err != nil {
			if ae, isApp := domain.AsAppError(err); isApp {
				return channels.SendResult{}, &domain.AppError{Code: ae.Code, Retryable: ae.Retryable, HTTPStatus: ae.HTTPStatus, Message: "webhook request blocked by outbound policy; check destination and allowed hosts"}
			}
			return channels.SendResult{}, domain.TransientDeliveryError("webhook network or timeout error; check DNS, TLS and endpoint reachability", nil, nil)
		}
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, responseBodyLimit))
		_ = resp.Body.Close()

		// OAuth2 401 token rotation: invalidate cached token and retry once.
		if resp.StatusCode == http.StatusUnauthorized && authType == domain.WebhookAuthOAuth2 && try == 0 {
			d.invalidateToken(channelID)
			continue
		}

		summary := map[string]any{
			"status_code": resp.StatusCode,
			"body":        truncate(strings.TrimSpace(string(respBytes)), responseBodyLimit),
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return channels.SendResult{
				ExternalID:      fmt.Sprintf("http-%d", resp.StatusCode),
				ResponseSummary: summary,
			}, nil
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return channels.SendResult{}, domain.PermanentDeliveryError(
				domain.ErrCodeDeliveryPermanent,
				fmt.Sprintf("webhook received HTTP %d redirect; redirects are disabled to prevent credential leakage — configure the final URL", resp.StatusCode),
				nil,
				summary,
			)
		}
		if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooEarly ||
			resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			return channels.SendResult{}, domain.TransientDeliveryError(
				fmt.Sprintf("webhook returned retryable HTTP %d", resp.StatusCode),
				nil,
				summary,
			)
		}
		return channels.SendResult{}, domain.PermanentDeliveryError(
			domain.ErrCodeDeliveryPermanent,
			fmt.Sprintf("webhook rejected request with HTTP %d; retrying will only consume quota", resp.StatusCode),
			nil,
			summary,
		)
	}

	return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeDeliveryPermanent, "webhook authorization failed after token refresh", nil, nil)
}

func (d *Driver) applyAuth(ctx context.Context, client *http.Client, req *http.Request, channelID string, cfg map[string]any, spec preparedPayload, forceRefresh bool) error {
	switch domain.WebhookAuthType(strVal(cfg, "auth_type")) {
	case domain.WebhookAuthBearer:
		if tok := strVal(cfg, "bearer_token"); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	case domain.WebhookAuthBasic:
		user := strVal(cfg, "basic_username")
		pass := strVal(cfg, "basic_password")
		req.SetBasicAuth(user, pass)
	case domain.WebhookAuthHeader:
		name := strVal(cfg, "header_name")
		val := strVal(cfg, "header_value")
		if name != "" && val != "" {
			req.Header.Set(name, val)
		}
	case domain.WebhookAuthHMAC:
		secret := strVal(cfg, "hmac_secret")
		ts := strconv.FormatInt(d.clock.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(ts))
		_, _ = mac.Write([]byte("."))
		if spec.filePath != "" {
			f, err := os.Open(spec.filePath) //nolint:gosec // CAS blob, sandbox-validated file, or owned spool file
			if err != nil {
				return domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to open payload for HMAC signing", err, nil)
			}
			buf := make([]byte, streamBufSize)
			_, copyErr := io.CopyBuffer(mac, f, buf)
			_ = f.Close()
			if copyErr != nil {
				return domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to hash payload for HMAC signing", copyErr, nil)
			}
		} else {
			_, _ = mac.Write(spec.inlineBytes)
		}
		sig := hex.EncodeToString(mac.Sum(nil))
		req.Header.Set("X-Watchpost-Timestamp", ts)
		req.Header.Set("X-Watchpost-Signature", "sha256="+sig)
	case domain.WebhookAuthOAuth2:
		tok, err := d.fetchOAuth2Token(ctx, client, channelID, cfg, forceRefresh)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	case domain.WebhookAuthNone, "":
		// No authentication headers required.
	}
	return nil
}

func (d *Driver) fetchOAuth2Token(ctx context.Context, client *http.Client, channelID string, cfg map[string]any, forceRefresh bool) (string, error) {
	now := d.clock.Now()
	if !forceRefresh {
		d.tokenMu.Lock()
		entry, ok := d.tokenCache[channelID]
		d.tokenMu.Unlock()
		if ok && entry.expiresAt.After(now.Add(oauthRefreshMargin)) {
			return entry.token, nil
		}
	}

	tokenURL := strVal(cfg, "oauth2_token_url")
	clientID := strVal(cfg, "oauth2_client_id")
	clientSecret := strVal(cfg, "oauth2_client_secret")
	scopes := strVal(cfg, "oauth2_scopes")
	style := strVal(cfg, "oauth2_auth_style") // basic | body

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	if scopes != "" {
		form.Set("scope", scopes)
	}
	if style == "body" {
		form.Set("client_id", clientID)
		form.Set("client_secret", clientSecret)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid oauth2_token_url", err, nil)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if style != "body" {
		basic := base64.StdEncoding.EncodeToString([]byte(clientID + ":" + clientSecret))
		req.Header.Set("Authorization", "Basic "+basic)
	}

	resp, err := client.Do(req)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return "", err
		}
		return "", domain.TransientDeliveryError("OAuth2 token endpoint unreachable", err, nil)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return "", domain.TransientDeliveryError(fmt.Sprintf("OAuth2 token endpoint returned HTTP %d", resp.StatusCode), nil, nil)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", domain.PermanentDeliveryError(domain.ErrCodeDeliveryPermanent,
			fmt.Sprintf("OAuth2 client credentials rejected with HTTP %d", resp.StatusCode), nil, nil)
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &tokenResp); err != nil || tokenResp.AccessToken == "" {
		return "", domain.PermanentDeliveryError(domain.ErrCodeDeliveryPermanent, "OAuth2 token response missing access_token", err, nil)
	}
	exp := time.Duration(tokenResp.ExpiresIn) * time.Second
	if exp <= 0 {
		exp = 1 * time.Hour
	}

	d.tokenMu.Lock()
	d.tokenCache[channelID] = oauthTokenEntry{
		token:     tokenResp.AccessToken,
		expiresAt: now.Add(exp),
	}
	d.tokenMu.Unlock()
	return tokenResp.AccessToken, nil
}

func (d *Driver) invalidateToken(channelID string) {
	d.tokenMu.Lock()
	delete(d.tokenCache, channelID)
	d.tokenMu.Unlock()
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
	case float64:
		return int(n)
	case string:
		if parsed, err := strconv.Atoi(n); err == nil {
			return parsed
		}
	}
	return def
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
