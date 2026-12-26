package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/T4HD3R/watchpost/internal/domain"
)

type recoveryRequest struct {
	Body struct {
		IDs     []string `json:"ids,omitempty" maxItems:"100"`
		Status  string   `json:"status,omitempty"`
		Rule    string   `json:"rule_id,omitempty"`
		Channel string   `json:"channel_id,omitempty"`
		Error   string   `json:"error_code,omitempty"`
		Apply   bool     `json:"apply,omitempty"`
		Hash    string   `json:"plan_hash,omitempty"`
	}
}
type recoveryResult struct {
	Body struct {
		IDs     []string `json:"ids"`
		Hash    string   `json:"plan_hash"`
		Applied bool     `json:"applied"`
		Changed []string `json:"changed"`
		Skipped []string `json:"skipped"`
	}
}
type resumeInput struct {
	ID   string `path:"id"`
	Body struct {
		Apply   bool   `json:"apply,omitempty"`
		Probe   bool   `json:"probe,omitempty"`
		ProbeID string `json:"probe_id,omitempty"`
	}
}
type resumeResult struct {
	Body struct {
		Resumed bool   `json:"resumed"`
		Paused  bool   `json:"paused"`
		ProbeID string `json:"probe_id,omitempty"`
		Status  string `json:"status"`
	}
}
type diagnosis struct {
	Body struct {
		ID              string                `json:"id"`
		Status          domain.DeliveryStatus `json:"status"`
		Error           string                `json:"error_code"`
		Advice          string                `json:"action"`
		Attempts        []map[string]any      `json:"attempts"`
		ChannelFailures int                   `json:"channel_consecutive_failures"`
		Paused          bool                  `json:"rule_paused"`
		Next            string                `json:"next_attempt_at,omitempty"`
		Retained        int                   `json:"retained_files"`
		Missing         int                   `json:"missing_files"`
	}
}

func (s *Server) registerRecovery() {
	for _, op := range []string{"retry", "cancel"} {
		huma.Register(s.huma, huma.Operation{OperationID: "deliveries-bulk-" + op, Method: "POST", Path: "/api/v1/deliveries/bulk-" + op, Tags: []string{"Deliveries"}}, func(ctx context.Context, in *recoveryRequest) (*recoveryResult, error) {
			b := in.Body
			if len(b.IDs) == 0 && b.Status == "" && b.Rule == "" && b.Channel == "" && b.Error == "" {
				return nil, huma.Error400BadRequest("supply IDs or one explicit filter")
			}
			ids, e := s.deps.Store.DQLCandidates(ctx, op, b.Status, b.Rule, b.Channel, b.Error, b.IDs)
			if e != nil {
				return nil, mapError(e)
			}
			if len(ids) > 100 {
				return nil, huma.Error422UnprocessableEntity("more than 100 matches; narrow the filter")
			}
			out := &recoveryResult{}
			if ids == nil {
				ids = []string{}
			}
			out.Body.IDs = ids
			out.Body.Changed = []string{}
			out.Body.Skipped = []string{}
			hash := sha256.Sum256([]byte(op + "\x00" + strings.Join(ids, "\x00")))
			out.Body.Hash = hex.EncodeToString(hash[:])
			if !b.Apply {
				return out, nil
			}
			if b.Hash != out.Body.Hash {
				return nil, huma.Error409Conflict("preview changed; submit the current plan_hash")
			}
			for _, id := range ids {
				var ok bool
				if op == "retry" {
					ok, e = s.deps.Store.RetryDeliveryNow(ctx, id)
				} else {
					ok, e = s.deps.Store.CancelDelivery(ctx, id, "Canceled by operator batch")
				}
				if e != nil || !ok {
					out.Body.Skipped = append(out.Body.Skipped, id)
				} else {
					out.Body.Changed = append(out.Body.Changed, id)
				}
			}
			out.Body.Applied = true
			_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "deliveries.bulk_"+op, "delivery", "batch", map[string]any{"changed": out.Body.Changed, "skipped": out.Body.Skipped})
			if s.deps.Worker != nil && op == "retry" {
				s.deps.Worker.Notify()
			}
			return out, nil
		})
	}
	huma.Register(s.huma, huma.Operation{OperationID: "rules-resume", Method: "POST", Path: "/api/v1/rules/{id}/resume", Tags: []string{"Rules"}}, func(ctx context.Context, in *resumeInput) (*resumeResult, error) {
		rule, e := s.deps.Store.GetRule(ctx, in.ID)
		if e != nil {
			return nil, mapError(e)
		}
		out := &resumeResult{}
		out.Body.Paused = rule.AutoPausedAt != nil
		out.Body.Status = "not_paused"
		if !out.Body.Paused {
			return out, nil
		}
		out.Body.Status = "paused"
		if in.Body.Probe {
			list, _, e := s.deps.Store.ListDeliveries(ctx, "failed", in.ID, 1, 0)
			if e != nil {
				return nil, mapError(e)
			}
			if len(list) == 0 {
				return nil, huma.Error409Conflict("no failed delivery available for a probe")
			}
			out.Body.ProbeID = list[0].ID
			if in.Body.Apply {
				ok, e := s.deps.Store.RetryDeliveryNow(ctx, list[0].ID)
				if e != nil {
					return nil, mapError(e)
				}
				if !ok {
					return nil, huma.Error409Conflict("probe changed; preview again")
				}
				out.Body.Status = "probe_queued"
				if s.deps.Worker != nil {
					s.deps.Worker.Notify()
				}
				_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "rule.probe", "rule", in.ID, map[string]any{"delivery_id": list[0].ID})
			}
			return out, nil
		}
		if in.Body.ProbeID != "" {
			p, e := s.deps.Store.GetDelivery(ctx, in.Body.ProbeID)
			if e != nil || p.RuleID == nil || *p.RuleID != in.ID || p.Status != domain.DeliverySucceeded || p.CompletedAt == nil || p.CompletedAt.Before(*rule.AutoPausedAt) {
				return nil, huma.Error409Conflict("probe has not succeeded since this pause")
			}
		}
		if in.Body.Apply {
			if e = s.deps.Store.ResumeRule(ctx, in.ID); e != nil {
				return nil, mapError(e)
			}
			out.Body.Resumed = true
			out.Body.Paused = false
			out.Body.Status = "resumed"
			if s.deps.Watcher != nil {
				s.deps.Watcher.RequestReload()
			}
			_ = s.deps.Store.RecordAudit(ctx, principalFromCtx(ctx).Username, "rule.resume", "rule", in.ID, nil)
		}
		return out, nil
	})
	huma.Register(s.huma, huma.Operation{OperationID: "deliveries-diagnose", Method: "GET", Path: "/api/v1/deliveries/{id}/diagnose", Tags: []string{"Deliveries"}}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*diagnosis, error) {
		d, e := s.deps.Store.GetDelivery(ctx, in.ID)
		if e != nil {
			return nil, mapError(e)
		}
		res := &diagnosis{}
		o := &res.Body
		o.ID = d.ID
		o.Status = d.Status
		o.Error = d.LastErrorCode
		o.Attempts = []map[string]any{}
		atts, e := s.deps.Store.ListDeliveryAttempts(ctx, d.ID)
		if e != nil {
			return nil, mapError(e)
		}
		for _, a := range atts {
			o.Attempts = append(o.Attempts, map[string]any{"attempt": a.AttemptNumber, "code": a.ErrorCode, "retryable": a.Retryable, "duration_ms": a.DurationMS, "finished_at": a.FinishedAt, "status": a.Status})
		}
		if d.Status == domain.DeliveryPending {
			o.Next = d.NextAttemptAt.UTC().Format("2006-01-02T15:04:05Z")
		}
		if d.RuleID != nil {
			if rule, e := s.deps.Store.GetRule(ctx, *d.RuleID); e == nil {
				o.Paused = rule.AutoPausedAt != nil
			}
		}
		if d.ChannelID != nil {
			if ch, e := s.deps.Store.GetChannel(ctx, *d.ChannelID); e == nil {
				o.ChannelFailures = ch.ConsecutiveFailures
			}
		}
		for _, a := range d.Attachments {
			if a.BlobSHA256 != "" && s.deps.BlobStore != nil {
				f, _, e := s.deps.BlobStore.Open(a.BlobSHA256)
				if e == nil {
					_ = f.Close()
					o.Retained++
					continue
				}
			}
			o.Missing++
		}
		o.Advice = "inspect_latest_attempt"
		switch {
		case o.Missing > 0:
			o.Advice = "reingest_missing_artifact"
		case o.Paused:
			o.Advice = "repair_channel_then_probe"
		case o.Error == "":
			o.Advice = "no_recorded_failure"
		case strings.Contains(o.Error, "AUTH"):
			o.Advice = "verify_channel_credential"
		case strings.Contains(o.Error, "RATE"):
			o.Advice = "honor_retry_after"
		case strings.Contains(o.Error, "SSRF") || strings.Contains(o.Error, "SANDBOX"):
			o.Advice = "review_destination_policy_without_widening_defaults"
		}
		return res, nil
	})
}
