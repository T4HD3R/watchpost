package api

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"github.com/T4HD3R/watchpost/internal/domain"
)

type ruleDetail struct {
	domain.Rule
	Enabled bool `json:"enabled"`
}

func (s *Server) registerRuleEnabled() {
	huma.Get(s.huma, "/api/v1/rules/{id}", func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct{ Body ruleDetail }, error) {
		r, e := s.deps.Store.GetRule(ctx, in.ID)
		if e != nil {
			return nil, mapError(e)
		}
		return &struct{ Body ruleDetail }{ruleDetail{r, r.Enabled}}, nil
	})
	huma.Post(s.huma, "/api/v1/rules/{id}/enabled", func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Enabled bool `json:"enabled"`
			Apply   bool `json:"apply,omitempty"`
		}
	}) (*changeResult, error) {
		r, e := s.deps.Store.GetRule(ctx, in.ID)
		if e != nil {
			return nil, mapError(e)
		}
		if in.Body.Enabled && r.AutoPausedAt != nil {
			return nil, mapError(domain.ConflictError("use the resume/probe operation for a circuit-breaker pause", nil))
		}
		out := &changeResult{}
		if in.Body.Apply {
			if e = s.deps.Store.SetRuleEnabled(ctx, r.ID, in.Body.Enabled); e != nil {
				return nil, mapError(e)
			}
			if s.deps.Watcher != nil {
				s.deps.Watcher.RequestReload()
			}
			_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "rule.enabled", "rule", r.ID, map[string]any{"enabled": in.Body.Enabled})
			out.Body.Applied = true
		}
		return out, nil
	})
}
