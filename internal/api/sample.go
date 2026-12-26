package api

import (
	"context"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/T4HD3R/watchpost/internal/domain"
)

type sampleResult struct {
	Body struct {
		Applied  bool   `json:"applied"`
		ID       string `json:"delivery_id,omitempty"`
		External bool   `json:"external_send"`
	}
}

func (s *Server) registerSample() {
	type capacity struct {
		Body struct {
			Transfers     int64 `json:"transfers"`
			TransferLimit int   `json:"transfer_limit"`
			Bytes         int64 `json:"bytes"`
			ByteLimit     int64 `json:"byte_limit"`
		}
	}
	huma.Get(s.huma, "/api/v1/operations/capacity", func(ctx context.Context, _ *struct{}) (*capacity, error) {
		if principalFromCtx(ctx).Anonymous {
			return nil, huma.Error403Forbidden("authentication required")
		}
		st, e := s.deps.Store.GetStorageStats(ctx, s.deps.Config.MaxBlobDiskBytes)
		if e != nil {
			return nil, mapError(e)
		}
		o := &capacity{}
		o.Body.Transfers = s.deps.Metrics.ActiveTransfers()
		o.Body.TransferLimit = s.deps.Config.TransferConcurrency
		o.Body.Bytes = st.TotalDiskBytes
		o.Body.ByteLimit = s.deps.Config.MaxBlobDiskBytes
		return o, nil
	})

	huma.Register(s.huma, huma.Operation{OperationID: "demo-local-delivery", Method: "POST", Path: "/api/v1/demo/delivery", Tags: []string{"Deliveries"}}, func(ctx context.Context, in *struct {
		Body struct {
			Apply bool `json:"apply,omitempty"`
		}
	}) (*sampleResult, error) {
		out := &sampleResult{}
		if !in.Body.Apply {
			return out, nil
		}
		p := principalFromCtx(ctx)
		if p.Anonymous || p.IngestOnly {
			return nil, huma.Error403Forbidden("an authenticated operator is required")
		}
		if s.deps.BlobStore == nil {
			return nil, huma.Error503ServiceUnavailable("CAS unavailable")
		}
		const name = "watchpost-sample.txt"
		meta, e := s.deps.BlobStore.PutReader(ctx, strings.NewReader("Watchpost delivery rehearsal\nThis retained artifact was generated locally. Nothing was sent to an external recipient.\n"), 1024)
		if e != nil {
			return nil, mapError(e)
		}
		id := domain.NewID("dlv")
		n := s.deps.Store.Clock().Now()
		a := domain.AttachmentRecord{BlobSHA256: meta.SHA256, SHA256: meta.SHA256, SourceName: name, DeliveredName: name, Size: meta.Size, ContentType: "text/plain"}
		key := "local-rehearsal:" + p.Username + ":" + n.UTC().Format("20060102")
		d, created, e := s.deps.Store.EnqueueDeliveryWithBlobs(ctx, domain.Delivery{ID: id, TriggerKind: domain.TriggerManual, DryRun: true, MaxAttempts: 1, IdempotencyKey: key, ChannelName: "Local rehearsal", ChannelDriver: domain.DriverWebhook, ChannelCategory: domain.CategoryWebhook, Attachments: []domain.AttachmentRecord{a}, Plan: domain.DeliveryPlan{SchemaVersion: 1, RuleName: "Local rehearsal", ActionName: "Receive retained sample", PlannedAt: n}}, []domain.DeliveryBlob{{SHA256: meta.SHA256, DeliveredName: name, SourceName: name, Size: meta.Size, ContentType: "text/plain"}}, nil)
		if e != nil {
			return nil, mapError(e)
		}
		if !created {
			d, e = s.deps.Store.GetDeliveryByIdempotencyKey(ctx, key)
			if e != nil {
				return nil, mapError(e)
			}
		}
		out.Body.ID = d.ID
		out.Body.Applied = true
		if s.deps.Worker != nil {
			s.deps.Worker.Notify()
		}
		return out, nil
	})
}
