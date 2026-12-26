package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"

	"github.com/T4HD3R/watchpost/internal/domain"
)

// Streaming multipart is dispatched before Huma's JSON decoder. Both content
// types pass through the same authentication, RBAC and global transfer gate.
func (s *Server) shareMultipart(ctx huma.Context, next func(huma.Context)) {
	t, _, _ := mime.ParseMediaType(ctx.Header("Content-Type"))
	if t != "multipart/form-data" {
		next(ctx)
		return
	}
	r, w := humachi.Unwrap(ctx)
	s.admit(s.quickShare)(w, r.WithContext(ctx.Context()))
}
func (s *Server) quickShare(w http.ResponseWriter, r *http.Request) {
	p := principalFromCtx(r.Context())
	if p.Anonymous || p.IngestOnly || len(p.AllowedRuleIDs) > 0 {
		writeAPIErrorHTTP(w, domain.ForbiddenError("unscoped operator required"))
		return
	}
	if s.deps.BlobStore == nil {
		http.Error(w, "Storage unavailable", http.StatusServiceUnavailable)
		return
	}
	maxBytes := s.deps.Config.MaxIngestBytes
	if maxBytes <= 0 {
		maxBytes = 2 << 30
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(64<<10))
	mr, e := r.MultipartReader()
	if e != nil {
		http.Error(w, "Expected a multipart request.", http.StatusBadRequest)
		return
	}
	policy := SharePolicy{}
	var files []domain.ShareFile
	var total int64
	seenPolicy := false
	for {
		part, e := mr.NextPart()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			http.Error(w, "Invalid or oversized multipart request.", http.StatusBadRequest)
			return
		}
		if part.FormName() == "policy" && !seenPolicy && len(files) == 0 {
			seenPolicy = true
			raw, e := io.ReadAll(io.LimitReader(part, 4097))
			if e != nil || len(raw) > 4096 || json.Unmarshal(raw, &policy) != nil {
				http.Error(w, "Invalid JSON policy (maximum 4 KiB).", http.StatusBadRequest)
				return
			}
			if e := policy.validate(); e != nil {
				http.Error(w, e.Error(), http.StatusUnprocessableEntity)
				return
			}
			continue
		}
		if part.FormName() != "file" || part.FileName() == "" || len(files) >= 64 {
			http.Error(w, "Send an optional policy first, then 1–64 file parts.", http.StatusBadRequest)
			return
		}
		name := path.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
		if name == "" || name == "." || name == ".." || len(name) > 255 {
			http.Error(w, "Invalid filename.", http.StatusBadRequest)
			return
		}
		f := domain.ShareFile{Name: name, ContentType: part.Header.Get("Content-Type")}
		remaining := maxBytes - total
		if remaining <= 0 {
			http.Error(w, "Maximum upload size exceeded.", http.StatusRequestEntityTooLarge)
			return
		}
		if policy.Apply {
			meta, e := s.deps.BlobStore.PutReader(r.Context(), part, remaining)
			if e != nil {
				writeAPIErrorHTTP(w, e)
				return
			}
			f.SHA256 = meta.SHA256
			f.Size = meta.Size
		} else {
			hash := sha256.New()
			n, e := io.Copy(hash, io.LimitReader(part, remaining+1))
			if e != nil || n > remaining {
				http.Error(w, "Maximum upload size exceeded.", http.StatusRequestEntityTooLarge)
				return
			}
			f.Size = n
			f.SHA256 = hex.EncodeToString(hash.Sum(nil))
		}
		total += f.Size
		files = append(files, f)
	}
	if len(files) == 0 {
		http.Error(w, "At least one file is required.", http.StatusUnprocessableEntity)
		return
	}
	out, e := s.mintShare(r.Context(), nil, files, policy, p.Username)
	if e != nil {
		var st huma.StatusError
		if errors.As(e, &st) {
			http.Error(w, st.Error(), st.GetStatus())
		} else {
			http.Error(w, "Unable to issue link.", http.StatusInternalServerError)
		}
		return
	}
	w.Header().Set("Cache-Control", out.CacheControl)
	writeJSON(w, 200, out.Body)
}
