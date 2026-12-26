package api

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

type SharePolicy struct {
	Apply        bool   `json:"apply,omitempty"`
	TTL          int    `json:"ttl_seconds,omitempty" default:"900" minimum:"60" maximum:"604800"`
	MaxDownloads int    `json:"max_downloads,omitempty" minimum:"0" maximum:"1000000"`
	Password     string `json:"password,omitempty" maxLength:"128" writeOnly:"true"`
	Label        string `json:"label,omitempty" maxLength:"160"`
	Notify       bool   `json:"notify_on_first_download,omitempty"`
}
type issueRequest struct {
	SharePolicy
	DeliveryID string `json:"delivery_id" minLength:"1"`
	Indices    []int  `json:"attachment_indices" minItems:"1" maxItems:"64"`
}

func (s *Server) issueShare(ctx context.Context, id string, indices []int, policy SharePolicy) (*shareOutput, error) {
	p := principalFromCtx(ctx)
	if p.Anonymous || p.IngestOnly {
		return nil, mapError(domain.ForbiddenError("an authenticated operator is required"))
	}
	if s.deps.BlobStore == nil {
		return nil, mapError(domain.ConflictError("artifact storage is unavailable", nil))
	}
	if e := s.enforceAPIKeyScope(ctx, p, "POST", "/api/v1/deliveries/"+id+"/attachments/0/share"); e != nil {
		return nil, mapError(e)
	}
	dlv, e := s.deps.Store.GetDelivery(ctx, id)
	if e != nil {
		return nil, mapError(e)
	}
	if len(indices) == 0 || len(indices) > 64 {
		return nil, mapError(domain.ValidationError("select 1–64 attachments", nil))
	}
	seen := map[int]bool{}
	files := make([]domain.ShareFile, 0, len(indices))
	for _, i := range indices {
		if i < 0 || i >= len(dlv.Attachments) || seen[i] {
			return nil, mapError(domain.ValidationError("invalid or duplicate attachment index", nil))
		}
		seen[i] = true
		a := dlv.Attachments[i]
		if a.BlobSHA256 == "" {
			return nil, mapError(domain.ConflictError("a retained CAS attachment is required", nil))
		}
		f, size, e := s.deps.BlobStore.Open(a.BlobSHA256)
		if e != nil {
			return nil, mapError(domain.NotFoundError("retained artifact", ""))
		}
		_ = f.Close()
		n := a.DeliveredName
		if n == "" {
			n = a.SourceName
		}
		files = append(files, domain.ShareFile{Name: n, SHA256: a.BlobSHA256, Size: size, ContentType: a.ContentType})
	}
	return s.mintShare(ctx, &id, files, policy, p.Username)
}
func (p *SharePolicy) validate() error {
	if p.TTL == 0 {
		p.TTL = 900
	}
	if p.TTL < 60 || p.TTL > 604800 || p.MaxDownloads < 0 || p.MaxDownloads > 1000000 || utf8.RuneCountInString(p.Label) > 160 || utf8.RuneCountInString(p.Password) > 128 || (p.Password != "" && utf8.RuneCountInString(p.Password) < 8) {
		return errors.New("invalid share policy: use a TTL of 60–604800 seconds and passwords of 8–128 characters")
	}
	return nil
}
func (s *Server) mintShare(ctx context.Context, delivery *string, files []domain.ShareFile, p SharePolicy, actor string) (*shareOutput, error) {
	return s.mintShareToken(ctx, delivery, files, p, actor, "")
}
func (s *Server) mintShareToken(ctx context.Context, delivery *string, files []domain.ShareFile, p SharePolicy, actor, token string) (*shareOutput, error) {
	if e := p.validate(); e != nil {
		return nil, mapError(domain.ValidationError(e.Error(), nil))
	}
	out := &shareOutput{CacheControl: "private, no-store"}
	out.Body.Filename = files[0].Name
	out.Body.Expires = s.deps.Store.Clock().Now().Add(time.Duration(p.TTL) * time.Second)
	if !p.Apply {
		return out, nil
	}
	hash := ""
	if p.Password != "" {
		select {
		case s.unlock.slots <- struct{}{}:
			defer func() { <-s.unlock.slots }()
		default:
			return nil, huma.Error429TooManyRequests("Password verification is busy; retry shortly.")
		}
		var e error
		hash, e = security.HashPassword(p.Password)
		if e != nil {
			return nil, mapError(e)
		}
	}
	if token != "" {
		if old, e := s.deps.Store.GetSignedDownloadByTokenHash(ctx, security.HashToken(token)); e == nil {
			out.Body.Applied = true
			out.Body.ID = old.ID
			out.Body.Filename = old.Filename
			out.Body.Expires = old.ExpiresAt
			out.Body.ShareURL = strings.TrimRight(s.deps.Config.WebOrigin, "/") + "/share/" + url.PathEscape(token)
			return out, nil
		}
	}
	var e error
	if token == "" {
		token, e = security.GenerateOpaqueToken("wpd_")
	}
	if e != nil {
		return nil, mapError(e)
	}
	a := files[0]
	sd, e := s.deps.Store.CreateSignedDownload(ctx, domain.SignedDownload{DeliveryID: delivery, TokenHash: security.HashToken(token), Filename: a.Name, BlobSHA256: a.SHA256, Size: a.Size, ContentType: a.ContentType, Label: p.Label, PasswordHash: hash, Files: files, CreatedBy: actor, MaxDownloads: p.MaxDownloads, NotifyFirst: p.Notify, ExpiresAt: out.Body.Expires})
	if e != nil {
		return nil, mapError(e)
	}
	_ = s.deps.Store.RecordAudit(ctx, actor, "share.issue", "signed_download", sd.ID, map[string]any{"files": len(files), "protected": hash != ""})
	out.Body.Applied = true
	out.Body.ID = sd.ID
	out.Body.ShareURL = strings.TrimRight(s.deps.Config.WebOrigin, "/") + "/share/" + url.PathEscape(token)
	return out, nil
}

type shareChange struct {
	ID   string `path:"id"`
	Body struct {
		Apply bool `json:"apply,omitempty"`
		TTL   int  `json:"ttl_seconds,omitempty" minimum:"60" maximum:"604800" default:"900"`
		Limit *int `json:"max_downloads,omitempty" minimum:"0" maximum:"1000000"`
	}
}
type changeResult struct {
	Body struct {
		Applied bool `json:"applied"`
	}
}

func (s *Server) registerShareLifecycle() {
	huma.Register(s.huma, huma.Operation{OperationID: "shares-issue", Method: "POST", Path: "/api/v1/shares", Summary: "Preview or issue a share from a delivery or streaming multipart files", Tags: []string{"Shares"}, Middlewares: huma.Middlewares{s.shareMultipart}}, func(ctx context.Context, in *struct{ Body issueRequest }) (*shareOutput, error) {
		return s.issueShare(ctx, in.Body.DeliveryID, in.Body.Indices, in.Body.SharePolicy)
	})
	s.huma.OpenAPI().Paths["/api/v1/shares"].Post.RequestBody.Content["multipart/form-data"] = &huma.MediaType{Schema: &huma.Schema{Type: "object", Properties: map[string]*huma.Schema{"policy": {Type: "string", Description: "Optional JSON policy; send first. Defaults to preview."}, "file": {Type: "array", Items: &huma.Schema{Type: "string", Format: "binary"}}}, Required: []string{"file"}}}
	type ls struct {
		Status   string `query:"status" enum:"active,expired,exhausted,revoked"`
		Delivery string `query:"delivery_id"`
		Q        string `query:"q" maxLength:"160"`
		Limit    int    `query:"limit" default:"50" minimum:"1" maximum:"100"`
		Offset   int    `query:"offset" minimum:"0"`
	}
	type listed struct {
		Body struct {
			Items []domain.SignedDownload `json:"items"`
		}
	}
	huma.Get(s.huma, "/api/v1/shares", func(ctx context.Context, in *ls) (*listed, error) {
		if principalFromCtx(ctx).Anonymous {
			return nil, mapError(domain.ForbiddenError("authentication required"))
		}
		items, e := s.deps.Store.ListShares(ctx, in.Status, in.Delivery, in.Q, in.Offset, in.Limit)
		if e != nil {
			return nil, mapError(e)
		}
		out := &listed{}
		out.Body.Items = items
		return out, nil
	})
	for _, op := range []string{"extend", "revoke"} {
		huma.Register(s.huma, huma.Operation{OperationID: "shares-" + op, Method: "POST", Path: "/api/v1/shares/{id}/" + op, Tags: []string{"Shares"}}, func(ctx context.Context, in *shareChange) (*changeResult, error) {
			p := principalFromCtx(ctx)
			if p.Anonymous {
				return nil, mapError(domain.ForbiddenError("authentication required"))
			}
			o := &changeResult{}
			if !in.Body.Apply {
				return o, nil
			}
			var e error
			if op == "revoke" {
				e = s.deps.Store.RevokeShare(ctx, in.ID)
			} else {
				e = s.deps.Store.ExtendShare(ctx, in.ID, s.deps.Store.Clock().Now().Add(time.Duration(in.Body.TTL)*time.Second), in.Body.Limit)
			}
			if e != nil {
				return nil, mapError(e)
			}
			_ = s.deps.Store.RecordAudit(ctx, p.Username, "share."+op, "signed_download", in.ID, nil)
			o.Body.Applied = true
			return o, nil
		})
	}
}
