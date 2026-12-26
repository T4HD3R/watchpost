package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/T4HD3R/watchpost/internal/auth"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/queue"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

const chunkLimit = 8 << 20

type uploadSpec struct {
	RuleID string `json:"rule_id,omitempty"`
	Quick  bool   `json:"quick_share,omitempty"`
	Name   string `json:"filename"`
	Size   *int64 `json:"size"`
	SHA    string `json:"sha256,omitempty"`
}

func uploadOwner(p auth.Principal) string {
	if p.APIKeyID != "" {
		return "key/" + p.APIKeyID
	}
	if p.UserID != "" {
		return "user/" + p.UserID
	}
	return "principal/" + p.Username
}
func (s *Server) checkUploadTarget(ctx context.Context, p auth.Principal, rule string) error {
	if p.Anonymous || p.Role.Rank() < domain.RoleOperator.Rank() {
		return domain.ForbiddenError("authenticated operator required")
	}
	if rule == "" {
		if p.IngestOnly || len(p.AllowedRuleIDs) > 0 {
			return domain.ForbiddenError("scoped key cannot create an independent share")
		}
		return nil
	}
	if e := s.enforceAPIKeyScope(ctx, p, "POST", "/api/v1/rules/"+rule+"/ingest"); e != nil {
		return e
	}
	v, e := s.deps.Store.GetRule(ctx, rule)
	if e != nil {
		return e
	}
	if !v.Enabled || v.AutoPausedAt != nil {
		return domain.ConflictError("rule disabled or paused", nil)
	}
	return nil
}
func (s *Server) registerUploads() {
	s.router.Post("/api/v1/uploads", s.createUpload)
	s.router.Head("/api/v1/uploads/{upload_id}", s.uploadRequest)
	s.router.Patch("/api/v1/uploads/{upload_id}", s.admit(s.uploadRequest))
	s.router.Post("/api/v1/uploads/{upload_id}/complete", s.admit(s.uploadRequest))
}
func (s *Server) createUpload(w http.ResponseWriter, r *http.Request) {
	p, e := s.deps.Auth.Authenticate(r.Context(), r.Header.Get("Authorization"))
	if e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	if p.Anonymous || p.Role.Rank() < domain.RoleOperator.Rank() {
		writeAPIErrorHTTP(w, domain.ForbiddenError("operator required"))
		return
	}
	var spec uploadSpec
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if e = d.Decode(&spec); e != nil || d.Decode(&struct{}{}) != io.EOF || spec.Name == "" || spec.Name == "." || spec.Name == ".." || strings.ContainsAny(spec.Name, "/\\\x00\r\n") || len(spec.Name) > 255 || spec.Size == nil || *spec.Size < 0 || *spec.Size > s.deps.Config.MaxIngestBytes || ((spec.RuleID == "") == (!spec.Quick)) {
		writeAPIErrorHTTP(w, domain.ValidationError("specify one target, a basename, and an allowed size", nil))
		return
	}
	if spec.SHA != "" {
		v, e := hex.DecodeString(spec.SHA)
		if e != nil || len(v) != 32 {
			writeAPIErrorHTTP(w, domain.ValidationError("invalid SHA-256", nil))
			return
		}
	}
	if e = s.checkUploadTarget(r.Context(), p, spec.RuleID); e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	u := store.UploadSession{ID: domain.NewID("upl"), Owner: uploadOwner(p), RuleID: spec.RuleID, Name: spec.Name, Size: *spec.Size, SHA: strings.ToLower(spec.SHA), Expiry: s.deps.Store.Clock().Now().Add(24 * time.Hour)}
	if spec.Quick {
		token, e := security.GenerateOpaqueToken("wpd_")
		if e != nil {
			writeAPIErrorHTTP(w, e)
			return
		}
		u.Secret, e = s.deps.Cipher.EncryptString(token)
		if e != nil {
			writeAPIErrorHTTP(w, e)
			return
		}
	}
	dir := filepath.Join(s.deps.Config.BlobsDir(), "tmp", "uploads")
	if e = os.MkdirAll(dir, 0700); e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	fp := filepath.Join(dir, u.ID)
	f, e := os.OpenFile(fp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	e = f.Close()
	if e == nil {
		e = s.deps.Store.ReserveUpload(r.Context(), u, s.deps.Config.MaxBlobDiskBytes)
	}
	if e != nil {
		_ = os.Remove(fp)
		writeAPIErrorHTTP(w, e)
		return
	}
	w.Header().Set("Location", "/api/v1/uploads/"+u.ID)
	writeJSON(w, 201, map[string]any{"upload_id": u.ID, "offset": 0, "chunk_size": chunkLimit, "expires_at": u.Expiry})
}
func (s *Server) uploadRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, e := s.deps.Auth.Authenticate(ctx, r.Header.Get("Authorization"))
	if e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	id := chi.URLParam(r, "upload_id")
	if len(id) != 24 || !strings.HasPrefix(id, "upl_") {
		http.NotFound(w, r)
		return
	}
	raw, e := hex.DecodeString(id[4:])
	if e != nil {
		http.NotFound(w, r)
		return
	}
	mu := &s.uploadLocks[int(raw[0])%len(s.uploadLocks)]
	mu.Lock()
	defer mu.Unlock()
	u, e := s.deps.Store.Upload(ctx, id, uploadOwner(p))
	if e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	if e = s.checkUploadTarget(ctx, p, u.RuleID); e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Upload-Offset", strconv.FormatInt(u.Offset, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(u.Size, 10))
	w.Header().Set("Upload-Expires", u.Expiry.UTC().Format(http.TimeFormat))
	if r.Method == "HEAD" {
		w.WriteHeader(204)
		return
	}
	if u.Result != "" {
		if r.Method != "POST" {
			writeAPIErrorHTTP(w, domain.ConflictError("upload already complete", nil))
			return
		}
		res, e := s.deps.Cipher.DecryptString(u.Result)
		if e != nil {
			writeAPIErrorHTTP(w, e)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, res)
		return
	}
	fp := filepath.Join(s.deps.Config.BlobsDir(), "tmp", "uploads", u.ID)
	if r.Method == "PATCH" {
		if r.Header.Get("Content-Type") != "application/offset+octet-stream" {
			http.Error(w, "Expected application/offset+octet-stream.", http.StatusUnsupportedMediaType)
			return
		}
		off, e := strconv.ParseInt(r.Header.Get("Upload-Offset"), 10, 64)
		if e != nil || off != u.Offset {
			writeAPIErrorHTTP(w, domain.ConflictError("offset mismatch; query HEAD", nil))
			return
		}
		nmax := min(int64(chunkLimit), u.Size-u.Offset)
		if r.ContentLength > nmax {
			http.Error(w, "Chunk exceeds remaining length or 8 MiB.", http.StatusRequestEntityTooLarge)
			return
		}
		f, e := os.OpenFile(fp, os.O_WRONLY, 0600)
		if e != nil {
			writeAPIErrorHTTP(w, e)
			return
		}
		defer func() { _ = f.Close() }()
		if e = f.Truncate(off); e != nil {
			writeAPIErrorHTTP(w, e)
			return
		}
		if _, e = f.Seek(off, io.SeekStart); e != nil {
			writeAPIErrorHTTP(w, e)
			return
		}
		n, e := io.Copy(f, http.MaxBytesReader(w, r.Body, nmax))
		if e == nil {
			e = f.Sync()
		}
		if e != nil {
			_ = f.Truncate(off)
			writeAPIErrorHTTP(w, domain.ValidationError("chunk was not committed; query HEAD and retry", nil))
			return
		}
		if e = s.deps.Store.AdvanceUpload(ctx, u.ID, off, off+n, ""); e != nil {
			_ = f.Truncate(off)
			writeAPIErrorHTTP(w, e)
			return
		}
		w.Header().Set("Upload-Offset", fmt.Sprint(off+n))
		w.WriteHeader(204)
		return
	}
	if u.Offset != u.Size {
		writeAPIErrorHTTP(w, domain.ConflictError("upload incomplete; resume at Upload-Offset", nil))
		return
	}
	pol := SharePolicy{}
	if r.ContentLength != 0 {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if e := dec.Decode(&pol); e != nil || dec.Decode(&struct{}{}) != io.EOF {
			writeAPIErrorHTTP(w, domain.ValidationError("invalid completion policy", nil))
			return
		}
	}
	if e = pol.validate(); e != nil {
		writeAPIErrorHTTP(w, domain.ValidationError(e.Error(), nil))
		return
	}
	f, e := os.Open(fp)
	if e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	meta, e := s.deps.BlobStore.PutReader(ctx, f, s.deps.Config.MaxIngestBytes)
	_ = f.Close()
	if e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	if meta.Size != u.Size || (u.SHA != "" && u.SHA != meta.SHA256) {
		writeAPIErrorHTTP(w, domain.NewError(domain.ErrCodeValidation, http.StatusUnprocessableEntity, "checksum or length mismatch; create a new upload"))
		return
	}
	var result any
	if u.RuleID == "" {
		token, e := s.deps.Cipher.DecryptString(u.Secret)
		if e != nil {
			writeAPIErrorHTTP(w, e)
			return
		}
		pol.Apply = true
		share, e := s.mintShareToken(ctx, nil, []domain.ShareFile{{Name: u.Name, SHA256: meta.SHA256, Size: u.Size, ContentType: "application/octet-stream"}}, pol, p.Username, token)
		if e != nil {
			var st huma.StatusError
			if errors.As(e, &st) {
				http.Error(w, st.Error(), st.GetStatus())
			} else {
				writeAPIErrorHTTP(w, e)
			}
			return
		}
		result = share.Body
	} else {
		rule, e := s.deps.Store.GetRule(ctx, u.RuleID)
		if e != nil {
			writeAPIErrorHTTP(w, e)
			return
		}
		at := domain.AttachmentRecord{SourceName: u.Name, DeliveredName: u.Name, SnapshotPath: meta.AbsPath, BlobSHA256: meta.SHA256, Size: meta.Size, SHA256: meta.SHA256, ContentType: "application/octet-stream"}
		result, e = s.enqueueIngest(ctx, rule, p.Username, queue.ManualOverrides{IdempotencyKey: u.ID, RequestOrigin: requestOriginFromHTTP(r), PreloadedAttachments: []domain.AttachmentRecord{at}})
		if e != nil {
			writeAPIErrorHTTP(w, e)
			return
		}
	}
	data, e := json.Marshal(result)
	if e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	cipher, e := s.deps.Cipher.EncryptString(string(data))
	if e == nil {
		e = s.deps.Store.AdvanceUpload(ctx, u.ID, u.Offset, u.Offset, cipher)
	}
	if e != nil {
		writeAPIErrorHTTP(w, e)
		return
	}
	_ = os.Remove(fp)
	writeJSON(w, 200, result)
}
