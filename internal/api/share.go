package api

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

//go:embed share.html
var shareHTML string
var shareTemplate = template.Must(template.New("share").Parse(shareHTML))

type shareInput struct {
	ID    string `path:"id"`
	Index int    `path:"index" minimum:"0"`
	Body  struct {
		Apply bool `json:"apply,omitempty" doc:"Create a link; omitted or false only previews."`
		TTL   int  `json:"ttl_seconds,omitempty" minimum:"60" maximum:"86400" default:"900"`
	}
}
type shareOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Applied  bool      `json:"applied"`
		Filename string    `json:"filename"`
		Expires  time.Time `json:"expires_at"`
		ShareURL string    `json:"share_url,omitempty"`
	}
}

func (s *Server) registerShareRoute() {
	huma.Register(s.huma, huma.Operation{OperationID: "deliveries-attachment-share", Method: http.MethodPost, Path: "/api/v1/deliveries/{id}/attachments/{index}/share", Summary: "Preview or issue an expiring recipient link", Tags: []string{"Deliveries"}}, func(ctx context.Context, in *shareInput) (*shareOutput, error) {
		if principalFromCtx(ctx).Anonymous {
			return nil, mapError(domain.ForbiddenError("an authenticated operator is required"))
		}
		if s.deps.BlobStore == nil {
			return nil, mapError(domain.ConflictError("artifact storage is unavailable", nil))
		}
		dlv, err := s.deps.Store.GetDelivery(ctx, in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		if in.Index < 0 || in.Index >= len(dlv.Attachments) {
			return nil, mapError(domain.NotFoundError("attachment", ""))
		}
		a := dlv.Attachments[in.Index]
		if a.BlobSHA256 == "" {
			return nil, mapError(domain.ConflictError("a retained CAS attachment is required", nil))
		}
		f, _, err := s.deps.BlobStore.Open(a.BlobSHA256)
		if err != nil {
			return nil, mapError(domain.NotFoundError("retained artifact", ""))
		}
		_ = f.Close()
		out := &shareOutput{CacheControl: "no-store"}
		out.Body.Filename = a.DeliveredName
		if out.Body.Filename == "" {
			out.Body.Filename = a.SourceName
		}
		out.Body.Expires = s.deps.Store.Clock().Now().Add(time.Duration(in.Body.TTL) * time.Second)
		if !in.Body.Apply {
			return out, nil
		}
		token, err := security.GenerateOpaqueToken("wpd_")
		if err != nil {
			return nil, mapError(err)
		}
		sd, err := s.deps.Store.CreateSignedDownload(ctx, domain.SignedDownload{DeliveryID: &dlv.ID, TokenHash: security.HashToken(token), BlobSHA256: a.BlobSHA256, Filename: out.Body.Filename, Size: a.Size, ContentType: a.ContentType, ExpiresAt: out.Body.Expires})
		if err != nil {
			return nil, mapError(err)
		}
		_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "share.issue", "signed_download", sd.ID, map[string]any{"delivery_id": dlv.ID, "index": in.Index})
		out.Body.Applied = true
		out.Body.ShareURL = strings.TrimSuffix(s.deps.Config.WebOrigin, "/") + "/share/" + url.PathEscape(token)
		return out, nil
	})
}

type shareView struct {
	Language, Title, Lead, Action, Href, Expiry, Size, Checksum, Name, Until, Integrity string
	Available                                                                           bool
}

func (s *Server) handleSharePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	token := chi.URLParam(r, "token")
	v := shareView{Language: "en", Title: "File delivery", Lead: "This link is unavailable. Ask the sender for a new link.", Action: "Download file", Expiry: "Expires (UTC)", Size: "File size", Integrity: "SHA-256 checksum"}
	zh := strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "zh")
	if zh {
		v.Language = "zh-CN"
		v.Title = "文件交付"
		v.Lead = "此链接不可用，请联系发送者获取新链接。"
		v.Action = "下载文件"
		v.Expiry = "到期时间（UTC）"
		v.Size = "文件大小"
		v.Integrity = "SHA-256 校验值"
	}
	status := http.StatusNotFound
	if s.deps.BlobStore != nil && s.deps.Store != nil {
		sd, err := s.deps.Store.GetSignedDownloadByTokenHash(r.Context(), security.HashToken(token))
		if err == nil {
			status = http.StatusGone
			if s.deps.Store.Clock().Now().Before(sd.ExpiresAt) && (sd.MaxDownloads == 0 || sd.DownloadCount < sd.MaxDownloads) {
				if f, n, e := s.deps.BlobStore.Open(sd.BlobSHA256); e == nil {
					_ = f.Close()
					status = http.StatusOK
					v.Available = true
					v.Name = sd.Filename
					v.Lead = fmt.Sprintf("%d bytes", n)
					if zh {
						v.Lead = fmt.Sprintf("%d 字节", n)
					}
					v.Checksum = sd.BlobSHA256
					v.Until = sd.ExpiresAt.UTC().Format("2006-01-02 15:04:05")
					v.Href = "/d/" + url.PathEscape(token)
				}
			}
		}
	}
	w.WriteHeader(status)
	_ = shareTemplate.Execute(w, v)
}
