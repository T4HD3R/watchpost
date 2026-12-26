package api

import (
	"context"
	_ "embed"
	"html/template"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

//go:embed share.html
var shareHTML string
var shareTemplate = template.Must(template.New("share").Parse(shareHTML))

type shareInput struct {
	ID    string `path:"id"`
	Index int    `path:"index" minimum:"0"`
	Body  SharePolicy
}
type shareOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		ID       string    `json:"id,omitempty"`
		Applied  bool      `json:"applied"`
		Filename string    `json:"filename"`
		Expires  time.Time `json:"expires_at"`
		ShareURL string    `json:"share_url,omitempty"`
	}
}

func (s *Server) registerShareRoute() {
	huma.Register(s.huma, huma.Operation{OperationID: "deliveries-attachment-share", Method: http.MethodPost, Path: "/api/v1/deliveries/{id}/attachments/{index}/share", Summary: "Preview or issue an expiring recipient link", Tags: []string{"Deliveries"}}, func(ctx context.Context, in *shareInput) (*shareOutput, error) {
		return s.issueShare(ctx, in.ID, []int{in.Index}, in.Body)
	})
}
