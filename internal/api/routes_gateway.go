package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/T4HD3R/watchpost/internal/auth"
	"github.com/T4HD3R/watchpost/internal/blob"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/metrics"
	"github.com/T4HD3R/watchpost/internal/queue"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/watcher"
	"github.com/T4HD3R/watchpost/skills"
)

func (s *Server) registerGatewayRoutes() {
	// 1. Public Signed Downloads (GET / HEAD /d/{token}) — Range streaming, O(1) RAM, strict security headers.
	admit := transferGate(s.deps.Config.TransferConcurrency, s.deps.Metrics)
	s.admit = admit
	s.registerUploads()
	s.registerStreamingContract()
	s.router.Get("/d/{token}", admit(s.handleSignedDownload))
	s.router.Head("/d/{token}", s.handleSignedDownload)
	s.router.Get("/share/{token}", s.handleSharePage)
	s.router.Post("/share/{token}/unlock", s.handleUnlock)
	s.router.Get("/d/{token}/archive.zip", admit(s.handleSignedDownload))
	s.router.Head("/d/{token}/archive.zip", s.handleSignedDownload)
	s.router.Get("/share-assets/portal.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		_, _ = w.Write(portalScript)
	})

	// These two fixed, version-matched resources are public documentation, never executable tools.
	for _, spec := range []struct{ name, body string }{{"ops", skills.Ops}, {"integrate", skills.Integrate}} {
		s.router.Get("/share-assets/skills/"+spec.name+".md", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			w.Header().Set("Content-Disposition", "attachment; filename=watchpost-"+spec.name+"-SKILL.md")
			_, _ = io.WriteString(w, spec.body)
		})
	}
	// 2. Operator Retained Snapshot Download (GET /api/v1/deliveries/{id}/attachments/{index}/download).
	s.router.Get("/api/v1/deliveries/{id}/attachments/{index}/download", admit(s.handleDeliveryAttachmentDownload))

	// 3. Streaming Artifact HTTP Ingest (POST /api/v1/rules/{id}/ingest).
	s.router.Post("/api/v1/rules/{id}/ingest", admit(s.handleRuleIngest))
	s.router.Put("/api/v1/rules/{id}/upload/{filename}", admit(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Filename", chi.URLParam(r, "filename"))
		r.Header.Set("Content-Type", "application/octet-stream")
		s.handleRuleIngest(w, r)
	}))

	// 4. Huma JSON endpoints for API Keys, Download Tickets, Audit Logs, Storage Stats/GC, and Live Disk Match Preview.
	s.registerAPIKeyRoutes()
	s.registerDownloadTicketRoute()
	s.registerShareRoute()
	s.registerShareLifecycle()
	s.registerOpsRoutes()
	s.registerPreviewMatchRoute()
}

// ---------------------------------------------------------------------------
// Built-in Signed Download Endpoint: GET/HEAD /d/{token}
// ---------------------------------------------------------------------------

func (s *Server) handleSignedDownload(w http.ResponseWriter, r *http.Request) {
	if s.deps.BlobStore == nil {
		writeAPIErrorHTTP(w, domain.NotFoundError("signed_download", ""))
		return
	}
	rawToken := strings.TrimSpace(chi.URLParam(r, "token"))
	if rawToken == "" {
		writeAPIErrorHTTP(w, domain.NotFoundError("signed_download", ""))
		return
	}

	sd, err := s.deps.Store.GetSignedDownloadByTokenHash(r.Context(), security.HashToken(rawToken))
	if err != nil {
		writeAPIErrorHTTP(w, domain.NotFoundError("signed_download", ""))
		return
	}

	now := s.deps.Store.Clock().Now()
	if !now.Before(sd.ExpiresAt) || sd.RevokedAt != nil {
		writeAPIErrorHTTP(w, domain.NewError(domain.ErrCodeNotFound, http.StatusGone, "download link has expired or reached its download limit"))
		return
	}

	if !s.unlocked(r, sd) {
		w.Header().Set("Cache-Control", "private, no-store")
		http.Error(w, "Open the recipient page to unlock this delivery.", http.StatusUnauthorized)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/archive.zip") {
		if shareState(sd, now) != "ready" {
			http.Error(w, "Link unavailable", http.StatusGone)
			return
		}
		s.streamShareZIP(w, r, sd)
		return
	}
	if index := r.URL.Query().Get("file"); index != "" {
		i, e := strconv.Atoi(index)
		if e != nil || i < 0 || i >= len(sd.Files) {
			http.NotFound(w, r)
			return
		}
		a := sd.Files[i]
		sd.BlobSHA256 = a.SHA256
		sd.Filename = a.Name
		sd.ContentType = a.ContentType
	}
	// Capped links distinguish an already-admitted transfer from a new request.
	// A continuation lease is bound to the share and file and never overrides revocation.
	rangeHdr := r.Header.Get("Range")
	continuationSubject := "range/" + sd.ID + "/" + sd.BlobSHA256
	isContinuationRange := r.Method == http.MethodGet && !shouldCountSignedDownload(rangeHdr) && (sd.MaxDownloads == 0 || s.validShareCookie(r, "wp_resume", continuationSubject))
	if sd.MaxDownloads > 0 && !isContinuationRange && sd.DownloadCount >= sd.MaxDownloads {
		writeAPIErrorHTTP(w, domain.NewError(domain.ErrCodeNotFound, http.StatusGone, "download limit reached"))
		return
	}

	f, _, err := s.deps.BlobStore.Open(sd.BlobSHA256)
	if err != nil {
		writeAPIErrorHTTP(w, domain.NewError(domain.ErrCodeNotFound, http.StatusGone, "artifact blob is no longer retained"))
		return
	}
	defer func() { _ = f.Close() }()

	if r.Method == http.MethodGet && !isContinuationRange {
		ok, hitErr := s.deps.Store.RecordSignedDownloadHit(r.Context(), sd.ID, sd.BlobSHA256)
		if hitErr != nil {
			writeAPIErrorHTTP(w, hitErr)
			return
		}
		if !ok {
			writeAPIErrorHTTP(w, domain.NewError(domain.ErrCodeNotFound, http.StatusGone, "download link has expired or reached its download limit"))
			return
		}
	}

	if r.Method == http.MethodGet && sd.MaxDownloads > 0 && !isContinuationRange {
		until := now.Add(15 * time.Minute)
		if until.After(sd.ExpiresAt) {
			until = sd.ExpiresAt
		}
		exp := strconv.FormatInt(until.Unix(), 10)
		http.SetCookie(w, &http.Cookie{Name: "wp_resume", Value: exp + "." + s.unlock.signature(continuationSubject, exp), Path: "/d/" + url.PathEscape(rawToken), Expires: until, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || strings.HasPrefix(s.deps.Config.WebOrigin, "https://")}) //nolint:gosec // HTTPS uses Secure; loopback HTTP is supported.
	}
	setSafeDownloadHeaders(w, sd.Filename, sd.ContentType)
	http.ServeContent(w, r, sd.Filename, sd.CreatedAt, f)
}

func shouldCountSignedDownload(rangeHdr string) bool {
	trimmed := strings.TrimSpace(rangeHdr)
	if trimmed == "" {
		return true
	}
	return strings.HasPrefix(strings.ToLower(trimmed), "bytes=0-")
}

// ---------------------------------------------------------------------------
// Operator Retained Attachment Download & Short-Lived Ticket
// ---------------------------------------------------------------------------

const downloadTicketTTL = 60 * time.Second

func (s *Server) ticketHMACKey() []byte {
	if len(s.deps.TicketSecret) > 0 {
		sum := sha256.Sum256(append([]byte("watchpost-dl-ticket-v1:"), s.deps.TicketSecret...))
		return sum[:]
	}
	sum := sha256.Sum256([]byte("watchpost-dl-ticket-fallback:" + s.deps.Config.DataDir))
	return sum[:]
}

func (s *Server) signDownloadTicket(deliveryID string, index int, expiresAt time.Time) string {
	payload := fmt.Sprintf("%s|%d|%d", deliveryID, index, expiresAt.Unix())
	mac := hmac.New(sha256.New, s.ticketHMACKey())
	_, _ = mac.Write([]byte(payload))
	sig := mac.Sum(nil)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (s *Server) verifyDownloadTicket(ticket, deliveryID string, index int, now time.Time) bool {
	dot := strings.IndexByte(ticket, '.')
	if dot <= 0 || dot >= len(ticket)-1 {
		return false
	}
	rawPayload, err := base64.RawURLEncoding.DecodeString(ticket[:dot])
	if err != nil {
		return false
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(ticket[dot+1:])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, s.ticketHMACKey())
	_, _ = mac.Write(rawPayload)
	if !hmac.Equal(gotSig, mac.Sum(nil)) {
		return false
	}
	parts := strings.Split(string(rawPayload), "|")
	if len(parts) != 3 {
		return false
	}
	if parts[0] != deliveryID || parts[1] != strconv.Itoa(index) {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return false
	}
	return now.Unix() <= expUnix
}

func (s *Server) registerDownloadTicketRoute() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "deliveries-attachment-ticket",
		Method:      http.MethodPost,
		Path:        "/api/v1/deliveries/{id}/attachments/{index}/ticket",
		Summary:     "Issue a short-lived signed download ticket for native browser streaming",
		Tags:        []string{"Deliveries"},
	}, func(ctx context.Context, in *struct {
		ID    string `path:"id"`
		Index int    `path:"index" minimum:"0"`
	}) (*struct {
		Body struct {
			Ticket      string    `json:"ticket"`
			DownloadURL string    `json:"download_url"`
			ExpiresAt   time.Time `json:"expires_at"`
		}
	}, error) {
		dlv, err := s.deps.Store.GetDelivery(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		if in.Index < 0 || in.Index >= len(dlv.Attachments) {
			return nil, mapError(domain.NotFoundError("attachment", strconv.Itoa(in.Index)))
		}
		exp := s.deps.Store.Clock().Now().Add(downloadTicketTTL)
		ticket := s.signDownloadTicket(in.ID, in.Index, exp)
		resp := &struct {
			Body struct {
				Ticket      string    `json:"ticket"`
				DownloadURL string    `json:"download_url"`
				ExpiresAt   time.Time `json:"expires_at"`
			}
		}{}
		resp.Body.Ticket = ticket
		resp.Body.DownloadURL = fmt.Sprintf("/api/v1/deliveries/%s/attachments/%d/download?ticket=%s",
			url.PathEscape(in.ID), in.Index, url.QueryEscape(ticket))
		resp.Body.ExpiresAt = exp
		return resp, nil
	})
}

func (s *Server) handleDeliveryAttachmentDownload(w http.ResponseWriter, r *http.Request) {
	dlvID := chi.URLParam(r, "id")
	idxStr := chi.URLParam(r, "index")
	idx, convErr := strconv.Atoi(idxStr)
	if convErr != nil || idx < 0 {
		writeAPIErrorHTTP(w, domain.ValidationError("invalid attachment index", map[string]any{"field": "index"}))
		return
	}

	// Authenticate either via short-lived HMAC ticket query param (native browser download) or Bearer header.
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	if ticket != "" {
		if !s.verifyDownloadTicket(ticket, dlvID, idx, s.deps.Store.Clock().Now()) {
			writeAPIErrorHTTP(w, domain.UnauthorizedError("invalid or expired download ticket"))
			return
		}
	} else {
		principal, err := s.deps.Auth.Authenticate(r.Context(), r.Header.Get("Authorization"))
		if err != nil {
			writeAPIErrorHTTP(w, err)
			return
		}
		if principal.Role.Rank() < domain.RoleViewer.Rank() {
			writeAPIErrorHTTP(w, domain.ForbiddenError("insufficient role for this operation"))
			return
		}
		if err := s.enforceAPIKeyScope(r.Context(), principal, r.Method, r.URL.Path); err != nil {
			writeAPIErrorHTTP(w, err)
			return
		}
	}

	dlv, err := s.deps.Store.GetDelivery(r.Context(), dlvID)
	if err != nil {
		writeAPIErrorHTTP(w, err)
		return
	}
	if idx >= len(dlv.Attachments) {
		writeAPIErrorHTTP(w, domain.NotFoundError("attachment", idxStr))
		return
	}
	att := dlv.Attachments[idx]

	var f *os.File
	if att.BlobSHA256 != "" && s.deps.BlobStore != nil {
		f, _, err = s.deps.BlobStore.Open(att.BlobSHA256)
	} else if att.SnapshotPath != "" {
		f, err = os.Open(att.SnapshotPath) //nolint:gosec // retained server-side snapshot path
	} else {
		err = domain.NotFoundError("attachment", idxStr)
	}
	if err != nil {
		writeAPIErrorHTTP(w, domain.NewError(domain.ErrCodeNotFound, http.StatusGone, "retained attachment blob is no longer available"))
		return
	}
	defer func() { _ = f.Close() }()

	filename := att.DeliveredName
	if filename == "" {
		filename = att.SourceName
	}
	if filename == "" {
		filename = fmt.Sprintf("attachment-%d", idx)
	}
	setSafeDownloadHeaders(w, filename, att.ContentType)
	http.ServeContent(w, r, filename, dlv.CreatedAt, f)
}

func setSafeDownloadHeaders(w http.ResponseWriter, filename, contentType string) {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	safeASCII := sanitizeDownloadFilename(filename)
	encodedUTF8 := url.PathEscape(filename)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, safeASCII, encodedUTF8))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
}

func sanitizeDownloadFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == "/" {
		base = "artifact"
	}
	var b strings.Builder
	for i := 0; i < len(base); i++ {
		c := base[i]
		if c >= 0x20 && c <= 0x7e && c != '"' && c != '\\' && c != ';' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// Streaming Artifact HTTP Ingest: POST /api/v1/rules/{id}/ingest
// ---------------------------------------------------------------------------

func (s *Server) handleRuleIngest(w http.ResponseWriter, r *http.Request) {
	principal, err := s.deps.Auth.Authenticate(r.Context(), r.Header.Get("Authorization"))
	if err != nil {
		writeAPIErrorHTTP(w, err)
		return
	}
	if principal.Role.Rank() < domain.RoleOperator.Rank() {
		writeAPIErrorHTTP(w, domain.ForbiddenError("insufficient role for this operation"))
		return
	}
	if err := s.enforceAPIKeyScope(r.Context(), principal, r.Method, r.URL.Path); err != nil {
		writeAPIErrorHTTP(w, err)
		return
	}
	if s.deps.BlobStore == nil {
		writeAPIErrorHTTP(w, domain.NewError(domain.ErrCodeInternal, http.StatusInternalServerError, "blob store is not initialized"))
		return
	}

	ruleID := chi.URLParam(r, "id")
	rule, err := s.deps.Store.GetRule(r.Context(), ruleID)
	if err != nil {
		writeAPIErrorHTTP(w, err)
		return
	}
	// Reject disabled or auto-paused rules on /ingest.
	if !rule.Enabled || rule.AutoPausedAt != nil {
		writeAPIErrorHTTP(w, domain.ConflictError("rule is disabled or auto-paused and cannot accept ingest uploads", map[string]any{"rule_id": rule.ID}))
		return
	}

	maxIngest := s.deps.Config.MaxIngestBytes
	if maxIngest <= 0 {
		maxIngest = 2 << 30
	}

	ct := r.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(ct)

	// Reject accidental JSON bodies on binary/multipart /ingest endpoint.
	if mediaType == "application/json" || strings.HasSuffix(mediaType, "+json") {
		writeAPIErrorHTTP(w, domain.ValidationError("ingest expects multipart/form-data or application/octet-stream, not JSON", map[string]any{"field": "content_type"}))
		return
	}

	// Enforce hard request size cap via http.MaxBytesReader.
	const multipartOverhead = 1 << 20
	if strings.HasPrefix(mediaType, "multipart/") {
		r.Body = http.MaxBytesReader(w, r.Body, maxIngest+multipartOverhead)
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, maxIngest+1)
	}

	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(r.URL.Query().Get("idempotency_key"))
	}
	dryRun := parseBoolFlag(r.URL.Query().Get("dry_run"))
	urlOverride := strings.TrimSpace(r.URL.Query().Get("url_override"))
	var recipients []string
	var variables map[string]any
	var preloaded []domain.AttachmentRecord

	switch {
	case strings.HasPrefix(mediaType, "multipart/"):
		mr, mrErr := r.MultipartReader()
		if mrErr != nil {
			writeAPIErrorHTTP(w, domain.ValidationError("invalid multipart/form-data request", map[string]any{"field": "body"}))
			return
		}
		var totalIngested int64
		for {
			part, pErr := mr.NextPart()
			if errors.Is(pErr, io.EOF) {
				break
			}
			if pErr != nil {
				var maxErr *http.MaxBytesError
				if errors.As(pErr, &maxErr) {
					writeAPIErrorHTTP(w, domain.PermanentDeliveryError(domain.ErrCodeAttachmentTooLarge, "ingest payload exceeds max_ingest_bytes", pErr, map[string]any{"max_bytes": maxIngest}))
					return
				}
				writeAPIErrorHTTP(w, domain.ValidationError("failed to read multipart stream", nil).WithCause(pErr))
				return
			}
			formName := part.FormName()
			fileName := strings.TrimSpace(part.FileName())

			if fileName != "" || formName == "file" || formName == "files" {
				remaining := maxIngest - totalIngested
				if remaining <= 0 {
					_ = part.Close()
					writeAPIErrorHTTP(w, domain.PermanentDeliveryError(domain.ErrCodeAttachmentTooLarge, "ingest payload exceeds max_ingest_bytes", nil, map[string]any{"max_bytes": maxIngest}))
					return
				}
				meta, putErr := s.deps.BlobStore.PutReader(r.Context(), part, remaining)
				_ = part.Close()
				if putErr != nil {
					var maxErr *http.MaxBytesError
					if errors.As(putErr, &maxErr) {
						writeAPIErrorHTTP(w, domain.PermanentDeliveryError(domain.ErrCodeAttachmentTooLarge, "ingest payload exceeds max_ingest_bytes", putErr, map[string]any{"max_bytes": maxIngest}))
						return
					}
					writeAPIErrorHTTP(w, putErr)
					return
				}
				totalIngested += meta.Size
				if fileName == "" {
					fileName = "artifact-" + strconv.Itoa(len(preloaded)+1)
				}
				cleanName := filepath.Base(fileName)
				partCT := part.Header.Get("Content-Type")
				if partCT == "" || partCT == "application/octet-stream" {
					if guessed := mime.TypeByExtension(filepath.Ext(cleanName)); guessed != "" {
						partCT = guessed
					} else {
						partCT = "application/octet-stream"
					}
				}
				preloaded = append(preloaded, domain.AttachmentRecord{
					SourceName:    cleanName,
					DeliveredName: cleanName,
					SnapshotPath:  meta.AbsPath,
					BlobSHA256:    meta.SHA256,
					Size:          meta.Size,
					SHA256:        meta.SHA256,
					ContentType:   partCT,
				})
				continue
			}

			fieldRaw, _ := io.ReadAll(io.LimitReader(part, 1<<20))
			_ = part.Close()
			fieldVal := strings.TrimSpace(string(fieldRaw))
			switch formName {
			case "variables":
				if fieldVal != "" {
					var m map[string]any
					if uErr := json.Unmarshal([]byte(fieldVal), &m); uErr != nil {
						writeAPIErrorHTTP(w, domain.ValidationError("variables field must be a valid JSON object", map[string]any{"field": "variables"}))
						return
					}
					variables = m
				}
			case "recipients":
				if fieldVal != "" {
					if strings.HasPrefix(fieldVal, "[") {
						_ = json.Unmarshal([]byte(fieldVal), &recipients)
					} else {
						for _, seg := range strings.Split(fieldVal, ",") {
							if s := strings.TrimSpace(seg); s != "" {
								recipients = append(recipients, s)
							}
						}
					}
				}
			case "url_override":
				if fieldVal != "" {
					urlOverride = fieldVal
				}
			case "dry_run":
				dryRun = parseBoolFlag(fieldVal)
			case "idempotency_key":
				if idemKey == "" {
					idemKey = fieldVal
				}
			}
		}

	default:
		// Raw application/octet-stream (or generic binary body) with X-Filename header.
		fileName := strings.TrimSpace(r.Header.Get("X-Filename"))
		if fileName == "" {
			fileName = strings.TrimSpace(r.URL.Query().Get("filename"))
		}
		if r.ContentLength == 0 && fileName == "" {
			writeAPIErrorHTTP(w, domain.ValidationError("empty request body: provide a multipart file or binary body with X-Filename", map[string]any{"field": "file"}))
			return
		}
		meta, putErr := s.deps.BlobStore.PutReader(r.Context(), r.Body, maxIngest)
		if putErr != nil {
			var maxErr *http.MaxBytesError
			if errors.As(putErr, &maxErr) {
				writeAPIErrorHTTP(w, domain.PermanentDeliveryError(domain.ErrCodeAttachmentTooLarge, "ingest payload exceeds max_ingest_bytes", putErr, map[string]any{"max_bytes": maxIngest}))
				return
			}
			writeAPIErrorHTTP(w, putErr)
			return
		}
		if meta.Size == 0 && fileName == "" {
			writeAPIErrorHTTP(w, domain.ValidationError("empty request body: provide a multipart file or binary body with X-Filename", map[string]any{"field": "file"}))
			return
		}
		if fileName == "" {
			fileName = "artifact.bin"
		}
		cleanName := filepath.Base(fileName)
		partCT := mediaType
		if partCT == "" || partCT == "application/octet-stream" {
			if guessed := mime.TypeByExtension(filepath.Ext(cleanName)); guessed != "" {
				partCT = guessed
			} else {
				partCT = "application/octet-stream"
			}
		}
		preloaded = append(preloaded, domain.AttachmentRecord{
			SourceName:    cleanName,
			DeliveredName: cleanName,
			SnapshotPath:  meta.AbsPath,
			BlobSHA256:    meta.SHA256,
			Size:          meta.Size,
			SHA256:        meta.SHA256,
			ContentType:   partCT,
		})
	}

	if len(preloaded) == 0 {
		writeAPIErrorHTTP(w, domain.ValidationError("at least one file must be uploaded to ingest", map[string]any{"field": "file"}))
		return
	}

	res, err := s.enqueueIngest(r.Context(), rule, principal.Username, queue.ManualOverrides{Recipients: recipients, URLOverride: urlOverride, Variables: variables, DryRun: dryRun, IdempotencyKey: idemKey, RequestOrigin: requestOriginFromHTTP(r), PreloadedAttachments: preloaded})
	if err != nil {
		writeAPIErrorHTTP(w, err)
		return
	}
	writeJSON(w, 200, res)
}
func (s *Server) enqueueIngest(ctx context.Context, rule domain.Rule, actor string, overrides queue.ManualOverrides) (map[string]any, error) {
	preloaded := overrides.PreloadedAttachments
	idemKey := overrides.IdempotencyKey
	first := preloaded[0]
	ext := filepath.Ext(first.DeliveredName)
	fileCtx := &domain.FileContext{
		RelativePath: first.DeliveredName,
		Name:         first.DeliveredName,
		Stem:         strings.TrimSuffix(first.DeliveredName, ext),
		Ext:          ext,
		Size:         first.Size,
		SizeHuman:    domain.FormatBytes(first.Size),
		SHA256:       first.BlobSHA256,
		ModTime:      s.deps.Store.Clock().Now(),
		Event:        "ingest",
	}

	dlvs, err := s.deps.Planner.EnqueueRule(ctx, rule, domain.TriggerManual, fileCtx, &overrides, time.Time{})
	if err != nil {
		return nil, err
	}

	deliveriesCreated := len(dlvs)
	idempotentReplay := false
	respDeliveries := dlvs
	if idemKey != "" && deliveriesCreated == 0 {
		existing, lookupErr := s.deps.Store.ListDeliveriesByRuleAndIdempotencySuffix(ctx, rule.ID, "idem:"+idemKey)
		if lookupErr != nil {
			return nil, lookupErr
		}
		if len(existing) > 0 {
			idempotentReplay = true
			respDeliveries = existing
		}
	}

	_ = s.deps.Store.RecordAudit(ctx, actor, "rule.ingest", "rule", rule.ID, map[string]any{
		"files":              len(preloaded),
		"deliveries_created": deliveriesCreated,
		"idempotent_replay":  idempotentReplay,
		"dry_run":            overrides.DryRun,
	})

	return map[string]any{
		"rule_id":            rule.ID,
		"deliveries_created": deliveriesCreated,
		"idempotent_replay":  idempotentReplay,
		"deliveries":         sanitizeDeliveriesForAPI(respDeliveries),
	}, nil
}

func requestOriginFromHTTP(r *http.Request) string {
	if r == nil || strings.TrimSpace(r.Host) == "" {
		return ""
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		scheme = "https"
	}
	return scheme + "://" + strings.TrimSpace(r.Host)
}

func parseBoolFlag(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// ---------------------------------------------------------------------------
// Scoped API Keys CRUD (RoleAdmin)
// ---------------------------------------------------------------------------

func (s *Server) registerAPIKeyRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "api-keys-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/api-keys",
		Summary:     "List database-managed scoped API keys",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Items []domain.APIKey `json:"items"`
		}
	}, error) {
		items, err := s.deps.Store.ListAPIKeys(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Items []domain.APIKey `json:"items"`
			}
		}{}
		resp.Body.Items = items
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "api-keys-create",
		Method:      http.MethodPost,
		Path:        "/api/v1/api-keys",
		Summary:     "Create a scoped API key (raw token is returned once)",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			Name           string          `json:"name" minLength:"1" maxLength:"100"`
			Role           domain.UserRole `json:"role,omitempty"`
			IngestOnly     bool            `json:"ingest_only,omitempty"`
			AllowedRuleIDs []string        `json:"allowed_rule_ids,omitempty"`
			ExpiresAt      *time.Time      `json:"expires_at,omitempty"`
		}
	}) (*struct {
		Body struct {
			APIKey domain.APIKey `json:"api_key"`
			Token  string        `json:"token"`
		}
	}, error) {
		role := in.Body.Role
		if role == "" {
			role = domain.RoleOperator
		}
		if !role.Valid() {
			return nil, mapError(domain.ValidationError("invalid role (viewer | operator | admin)", map[string]any{"field": "role"}))
		}
		rawToken, err := security.GenerateOpaqueToken("wpk_")
		if err != nil {
			return nil, mapError(err)
		}
		prefix := rawToken
		if len(prefix) > 12 {
			prefix = prefix[:12]
		}
		p := principalFromCtx(ctx)
		created, err := s.deps.Store.CreateAPIKey(ctx, domain.APIKey{
			Name:           strings.TrimSpace(in.Body.Name),
			KeyPrefix:      prefix,
			TokenHash:      security.HashToken(rawToken),
			Role:           role,
			IngestOnly:     in.Body.IngestOnly,
			AllowedRuleIDs: in.Body.AllowedRuleIDs,
			ExpiresAt:      in.Body.ExpiresAt,
			CreatedBy:      p.Username,
		})
		if err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, p.Username, "api_key.create", "api_key", created.ID, map[string]any{
			"name":             created.Name,
			"role":             created.Role,
			"ingest_only":      created.IngestOnly,
			"allowed_rule_ids": created.AllowedRuleIDs,
		})
		resp := &struct {
			Body struct {
				APIKey domain.APIKey `json:"api_key"`
				Token  string        `json:"token"`
			}
		}{}
		resp.Body.APIKey = created
		resp.Body.Token = rawToken
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "api-keys-delete",
		Method:      http.MethodDelete,
		Path:        "/api/v1/api-keys/{id}",
		Summary:     "Revoke an API key",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Deleted bool `json:"deleted"`
		}
	}, error) {
		if err := s.deps.Store.DeleteAPIKey(ctx, in.ID); err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "api_key.delete", "api_key", in.ID, nil)
		resp := &struct {
			Body struct {
				Deleted bool `json:"deleted"`
			}
		}{}
		resp.Body.Deleted = true
		return resp, nil
	})
}

// ---------------------------------------------------------------------------
// Audit Logs, Storage Stats & Garbage Collection (RoleAdmin)
// ---------------------------------------------------------------------------

func (s *Server) registerOpsRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "audit-logs-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/audit-logs",
		Summary:     "List administrative and system audit logs",
		Tags:        []string{"System"},
	}, func(ctx context.Context, in *struct {
		EntityType string `query:"entity_type"`
		Q          string `query:"q"`
		Limit      int    `query:"limit"`
		Offset     int    `query:"offset"`
	}) (*struct {
		Body struct {
			Items  []domain.AuditLog `json:"items"`
			Total  int               `json:"total"`
			Limit  int               `json:"limit"`
			Offset int               `json:"offset"`
		}
	}, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		items, total, err := s.deps.Store.ListAuditLogs(ctx, in.EntityType, in.Q, limit, in.Offset)
		if err != nil {
			return nil, mapError(err)
		}
		resp := &struct {
			Body struct {
				Items  []domain.AuditLog `json:"items"`
				Total  int               `json:"total"`
				Limit  int               `json:"limit"`
				Offset int               `json:"offset"`
			}
		}{}
		resp.Body.Items = items
		resp.Body.Total = total
		resp.Body.Limit = limit
		resp.Body.Offset = in.Offset
		return resp, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "storage-stats-get",
		Method:      http.MethodGet,
		Path:        "/api/v1/storage/stats",
		Summary:     "Inspect CAS Blob Vault disk usage, pinned blobs, and quota",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body domain.StorageStats
	}, error) {
		if s.deps.BlobStore == nil {
			st, err := s.deps.Store.GetStorageStats(ctx, s.deps.Config.MaxBlobDiskBytes)
			if err != nil {
				return nil, mapError(err)
			}
			return &struct{ Body domain.StorageStats }{Body: st}, nil
		}
		st, err := s.deps.BlobStore.DiskUsage(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		return &struct{ Body domain.StorageStats }{Body: st}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "storage-gc-run",
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/gc",
		Summary:     "Run on-demand CAS Blob Vault and retention garbage collection",
		Tags:        []string{"Settings"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Report blob.GCReport       `json:"report"`
			Stats  domain.StorageStats `json:"stats"`
		}
	}, error) {
		if s.deps.BlobStore == nil {
			return nil, mapError(domain.ValidationError("blob store is not initialized", nil))
		}
		rep, err := s.deps.BlobStore.RunGC(ctx, s.deps.Config.StorageRetentionDays, s.deps.Config.MaxBlobDiskBytes)
		if err != nil {
			return nil, mapError(err)
		}
		stats, err := s.deps.BlobStore.DiskUsage(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "storage.gc", "storage", "blobs", map[string]any{
			"pruned_db_rows":  rep.PrunedDBRows,
			"evicted_blobs":   rep.EvictedBlobs,
			"reclaimed_bytes": rep.ReclaimedBytes,
		})
		resp := &struct {
			Body struct {
				Report blob.GCReport       `json:"report"`
				Stats  domain.StorageStats `json:"stats"`
			}
		}{}
		resp.Body.Report = rep
		resp.Body.Stats = stats
		return resp, nil
	})
}

// ---------------------------------------------------------------------------
// Live Disk Match Preview: POST /api/v1/watch-sources/preview-match (RoleViewer)
// ---------------------------------------------------------------------------

type PreviewMatchedFile struct {
	RelativePath  string    `json:"relative_path"`
	Size          int64     `json:"size"`
	ModTime       time.Time `json:"mod_time"`
	Fresh         bool      `json:"fresh"`
	DeliveredName string    `json:"delivered_name"`
}

func (s *Server) registerPreviewMatchRoute() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "watch-sources-preview-match",
		Method:      http.MethodPost,
		Path:        "/api/v1/watch-sources/preview-match",
		Summary:     "Preview matching files on disk for a watch folder or rule pattern",
		Tags:        []string{"Watch Sources"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			WatchSourceID   string                  `json:"watch_source_id,omitempty"`
			Path            string                  `json:"path,omitempty"`
			Recursive       *bool                   `json:"recursive,omitempty"`
			IncludeGlobs    []string                `json:"include_globs,omitempty"`
			ExcludeGlobs    []string                `json:"exclude_globs,omitempty"`
			IgnoreHidden    *bool                   `json:"ignore_hidden,omitempty"`
			PathPattern     string                  `json:"path_pattern,omitempty"`
			AttachmentRules []domain.AttachmentRule `json:"attachment_rules,omitempty"`
			Timezone        string                  `json:"timezone,omitempty"`
		}
	}) (*struct {
		Body struct {
			BasePath     string               `json:"base_path"`
			ScannedCount int                  `json:"scanned_count"`
			TotalMatched int                  `json:"total_matched"`
			Truncated    bool                 `json:"truncated"`
			Files        []PreviewMatchedFile `json:"files"`
		}
	}, error) {
		const maxScanEntries = 500
		const maxReturnFiles = 50

		targetPath := strings.TrimSpace(in.Body.Path)
		recursive := true
		ignoreHidden := true
		includeGlobs := in.Body.IncludeGlobs
		excludeGlobs := in.Body.ExcludeGlobs

		if strings.TrimSpace(in.Body.WatchSourceID) != "" {
			ws, err := s.deps.Store.GetWatchSource(ctx, in.Body.WatchSourceID)
			if err != nil {
				return nil, mapError(err)
			}
			if targetPath == "" {
				targetPath = ws.Path
			}
			recursive = ws.Recursive
			ignoreHidden = ws.IgnoreHidden
			if len(includeGlobs) == 0 {
				includeGlobs = ws.IncludeGlobs
			}
			if len(excludeGlobs) == 0 {
				excludeGlobs = ws.ExcludeGlobs
			}
		}
		if in.Body.Recursive != nil {
			recursive = *in.Body.Recursive
		}
		if in.Body.IgnoreHidden != nil {
			ignoreHidden = *in.Body.IgnoreHidden
		}
		if targetPath == "" {
			return nil, mapError(domain.ValidationError("either watch_source_id or path is required", map[string]any{"field": "path"}))
		}
		safeBase, err := s.deps.Sandbox.Resolve(targetPath)
		if err != nil {
			return nil, mapError(err)
		}
		info, statErr := os.Stat(safeBase)
		if statErr != nil || !info.IsDir() {
			return nil, mapError(domain.ValidationError("preview directory does not exist", map[string]any{"field": "path"}))
		}

		tz := strings.TrimSpace(in.Body.Timezone)
		if tz == "" {
			tz = s.deps.Config.DefaultTimezone
		}
		now := s.deps.Store.Clock().Now()

		// Expand date placeholders in include_globs, exclude_globs, and path_pattern before matching.
		expandedIncludes := make([]string, 0, len(includeGlobs))
		for _, g := range includeGlobs {
			exp, expErr := watcher.ExpandDatePlaceholders(g, now, tz)
			if expErr != nil {
				return nil, mapError(expErr)
			}
			expandedIncludes = append(expandedIncludes, exp)
		}
		expandedExcludes := make([]string, 0, len(excludeGlobs))
		for _, g := range excludeGlobs {
			exp, expErr := watcher.ExpandDatePlaceholders(g, now, tz)
			if expErr != nil {
				return nil, mapError(expErr)
			}
			expandedExcludes = append(expandedExcludes, exp)
		}
		expandedPathPattern := strings.TrimSpace(in.Body.PathPattern)
		if expandedPathPattern != "" {
			var expErr error
			expandedPathPattern, expErr = watcher.ExpandDatePlaceholders(expandedPathPattern, now, tz)
			if expErr != nil {
				return nil, mapError(expErr)
			}
			if _, pErr := watcher.MatchRulePattern(expandedPathPattern, ""); pErr != nil {
				return nil, mapError(pErr)
			}
		}

		var scanned int
		var matched []PreviewMatchedFile
		truncated := false

		walkErr := filepath.WalkDir(safeBase, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return nil //nolint:nilerr // skip unreadable subdirectories
			}
			if p == safeBase {
				return nil
			}
			if scanned >= maxScanEntries {
				truncated = true
				return fs.SkipAll
			}
			name := d.Name()
			if ignoreHidden && strings.HasPrefix(name, ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if !recursive {
					return filepath.SkipDir
				}
				return nil
			}
			scanned++

			rel, relErr := filepath.Rel(safeBase, p)
			if relErr != nil {
				return nil //nolint:nilerr // skip outside entries
			}
			normRel := filepath.ToSlash(rel)

			if !matchesGlobLists(normRel, expandedIncludes, expandedExcludes) {
				return nil
			}
			if expandedPathPattern != "" {
				ok, mErr := watcher.MatchRulePattern(expandedPathPattern, normRel)
				if mErr != nil || !ok {
					return nil //nolint:nilerr // non-matching files are skipped during preview walk
				}
			}

			// Re-resolve every matched file through PathSandbox to block symlink escapes.
			if _, sbErr := s.deps.Sandbox.Resolve(p); sbErr != nil {
				return nil //nolint:nilerr // skip files whose symlinks escape PathSandbox
			}
			fInfo, iErr := d.Info()
			if iErr != nil {
				return nil //nolint:nilerr // skip vanished files
			}

			fresh := true
			deliveredName := name
			if len(in.Body.AttachmentRules) > 0 {
				ruleMatched := false
				for _, ar := range in.Body.AttachmentRules {
					pat, expErr := watcher.ExpandDatePlaceholders(strings.TrimSpace(ar.Pattern), now, tz)
					if expErr != nil {
						continue
					}
					if pat == "" || pat == "{file}" || pat == "*" || pat == "**" || watcher.MatchGlob(pat, normRel) {
						ruleMatched = true
						if ar.MaxAgeMinutes > 0 {
							cutoff := now.Add(-time.Duration(ar.MaxAgeMinutes) * time.Minute)
							if fInfo.ModTime().UTC().Before(cutoff) {
								fresh = false
							}
						}
						if renamed, rErr := watcher.RenameFilename(name, ar.RenamePattern, ar.RenameReplace, now, tz); rErr == nil && renamed != "" {
							deliveredName = renamed
						}
						break
					}
				}
				if !ruleMatched {
					return nil
				}
			}

			matched = append(matched, PreviewMatchedFile{
				RelativePath:  normRel,
				Size:          fInfo.Size(),
				ModTime:       fInfo.ModTime().UTC(),
				Fresh:         fresh,
				DeliveredName: deliveredName,
			})
			return nil
		})
		if walkErr != nil && !errors.Is(walkErr, fs.SkipAll) {
			return nil, mapError(walkErr)
		}

		// Sort newest first for operator clarity.
		sort.Slice(matched, func(i, j int) bool {
			if !matched[i].ModTime.Equal(matched[j].ModTime) {
				return matched[i].ModTime.After(matched[j].ModTime)
			}
			return matched[i].RelativePath < matched[j].RelativePath
		})

		totalMatched := len(matched)
		if len(matched) > maxReturnFiles {
			matched = matched[:maxReturnFiles]
			truncated = true
		}
		if matched == nil {
			matched = []PreviewMatchedFile{}
		}

		resp := &struct {
			Body struct {
				BasePath     string               `json:"base_path"`
				ScannedCount int                  `json:"scanned_count"`
				TotalMatched int                  `json:"total_matched"`
				Truncated    bool                 `json:"truncated"`
				Files        []PreviewMatchedFile `json:"files"`
			}
		}{}
		resp.Body.BasePath = safeBase
		resp.Body.ScannedCount = scanned
		resp.Body.TotalMatched = totalMatched
		resp.Body.Truncated = truncated
		resp.Body.Files = matched
		return resp, nil
	})
}

func matchesGlobLists(relPath string, includes, excludes []string) bool {
	if len(includes) > 0 {
		ok := false
		for _, pat := range includes {
			if watcher.MatchGlob(pat, relPath) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	for _, pat := range excludes {
		if watcher.MatchGlob(pat, relPath) {
			return false
		}
	}
	return true
}

var _ = auth.Principal{}

// Reject excess transfers promptly without queuing goroutines or buffering files.
func transferGate(limit int, m *metrics.Metrics) func(http.HandlerFunc) http.HandlerFunc {
	if limit < 1 {
		limit = 32
	}
	slots := make(chan struct{}, limit)
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			select {
			case slots <- struct{}{}:
				m.EnterTransfer()
				defer func() { m.LeaveTransfer(); <-slots }()
				next(w, r)
			default:
				m.RejectTransfer()
				w.Header().Set("Retry-After", "2")
				writeAPIErrorHTTP(w, domain.NewError(domain.ErrCodeTransferBusy, http.StatusTooManyRequests, "transfer capacity exhausted; retry after the indicated delay"))
			}
		}
	}
}
