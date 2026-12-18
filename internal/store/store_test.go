package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

func openTestStore(t *testing.T, clock domain.Clock) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.sqlite3")
	st, err := Open(context.Background(), Options{
		Path:          dbPath,
		BusyTimeoutMS: 5000,
		ReadConns:     2,
		Clock:         clock,
	})
	if err != nil {
		t.Fatalf("Open store failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestQueueLifecycleIdempotencyLeaseAndAutoPause(t *testing.T) {
	ctx := context.Background()
	clk := domain.NewFakeClock(time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC))
	st := openTestStore(t, clk)

	ch, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "Primary SMTP",
		Category: domain.CategoryEmail,
		Driver:   domain.DriverSMTP,
		Enabled:  true,
		Config:   map[string]any{"host": "smtp.example.com"},
	})
	if err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}

	rule, err := st.CreateRule(ctx, domain.Rule{
		Name:               "Daily Report",
		Enabled:            true,
		TriggerKind:        domain.TriggerManual,
		AutoPauseEnabled:   true,
		AutoPauseThreshold: 2,
		Actions: []domain.RuleAction{
			{
				Name:      "Send Email",
				Enabled:   true,
				ChannelID: ch.ID,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRule failed: %v", err)
	}
	actionID := rule.Actions[0].ID

	// 1. Enqueue with idempotency dedupe.
	dlv1, created, err := st.EnqueueDelivery(ctx, domain.Delivery{
		RuleID:          &rule.ID,
		ActionID:        &actionID,
		ChannelID:       &ch.ID,
		ChannelCategory: ch.Category,
		ChannelDriver:   ch.Driver,
		ChannelName:     ch.Name,
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  "rule:key-1",
		MaxAttempts:     3,
	})
	if err != nil || !created {
		t.Fatalf("expected delivery created, created=%v err=%v", created, err)
	}
	dup, createdDup, err := st.EnqueueDelivery(ctx, domain.Delivery{
		RuleID:          &rule.ID,
		ActionID:        &actionID,
		ChannelID:       &ch.ID,
		ChannelCategory: ch.Category,
		ChannelDriver:   ch.Driver,
		ChannelName:     ch.Name,
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  "rule:key-1",
		MaxAttempts:     3,
	})
	if err != nil || createdDup || dup.ID != dlv1.ID {
		t.Fatalf("expected idempotent dedupe returning %s, got id=%s created=%v err=%v", dlv1.ID, dup.ID, createdDup, err)
	}

	// 2. Claim & lease expiry reap.
	batch, err := st.ClaimNextBatch(ctx, "worker-1", 4, 30*time.Second)
	if err != nil || len(batch) != 1 || batch[0].ID != dlv1.ID {
		t.Fatalf("expected 1 claimed delivery, got %d err=%v", len(batch), err)
	}
	okRenew, err := st.RenewLease(ctx, dlv1.ID, "worker-1", 30*time.Second)
	if err != nil || !okRenew {
		t.Fatalf("expected lease renewal to succeed")
	}
	okWrongOwner, _ := st.RenewLease(ctx, dlv1.ID, "worker-other", 30*time.Second)
	if okWrongOwner {
		t.Fatalf("expected foreign lease renewal to fail")
	}

	// Advance past lease expiry and reap.
	clk.Advance(35 * time.Second)
	reaped, err := st.ReapExpiredLeases(ctx)
	if err != nil || reaped != 1 {
		t.Fatalf("expected 1 reaped delivery, got %d err=%v", reaped, err)
	}

	// 3. Enqueue two more deliveries so auto-pause can cancel the 3rd pending delivery.
	dlv2, _, _ := st.EnqueueDelivery(ctx, domain.Delivery{
		RuleID: &rule.ID, ActionID: &actionID, ChannelID: &ch.ID,
		ChannelCategory: ch.Category, ChannelDriver: ch.Driver, ChannelName: ch.Name,
		TriggerKind: domain.TriggerManual, IdempotencyKey: "rule:key-2", MaxAttempts: 1,
	})
	dlv3, _, _ := st.EnqueueDelivery(ctx, domain.Delivery{
		RuleID: &rule.ID, ActionID: &actionID, ChannelID: &ch.ID,
		ChannelCategory: ch.Category, ChannelDriver: ch.Driver, ChannelName: ch.Name,
		TriggerKind: domain.TriggerManual, IdempotencyKey: "rule:key-3", MaxAttempts: 1,
	})

	// Claim and fail dlv1 (failure #1 -> below threshold 2)
	b1, _ := st.ClaimNextBatch(ctx, "worker-2", 1, 30*time.Second)
	if len(b1) != 1 {
		t.Fatalf("expected 1 claimed, got %d", len(b1))
	}
	_, pause1, err := st.MarkFailed(ctx, b1[0].ID, "worker-2", domain.DeliveryAttempt{
		DeliveryID: b1[0].ID, AttemptNumber: 1, Status: "failed",
		ErrorCode: domain.ErrCodeDeliveryPermanent, ErrorMessage: "mailbox unavailable",
		StartedAt: clk.Now(), FinishedAt: clk.Now(),
	})
	if err != nil || pause1.Triggered {
		t.Fatalf("expected no auto-pause on failure #1, got %+v err=%v", pause1, err)
	}

	// Claim and fail dlv2 (failure #2 -> trips auto-pause threshold 2 and cancels dlv3!)
	b2, _ := st.ClaimNextBatch(ctx, "worker-2", 1, 30*time.Second)
	if len(b2) != 1 || b2[0].ID != dlv2.ID {
		t.Fatalf("expected dlv2 claimed, got %+v", b2)
	}
	_, pause2, err := st.MarkFailed(ctx, dlv2.ID, "worker-2", domain.DeliveryAttempt{
		DeliveryID: dlv2.ID, AttemptNumber: 1, Status: "failed",
		ErrorCode: domain.ErrCodeDeliveryPermanent, ErrorMessage: "invalid recipient",
		StartedAt: clk.Now(), FinishedAt: clk.Now(),
	})
	if err != nil || !pause2.Triggered || pause2.CanceledDeliveries != 1 {
		t.Fatalf("expected auto-pause triggered & 1 canceled, got %+v err=%v", pause2, err)
	}

	reloadedRule, _ := st.GetRule(ctx, rule.ID)
	if reloadedRule.Enabled || reloadedRule.AutoPausedAt == nil {
		t.Fatalf("expected rule to be disabled with auto_paused_at set")
	}
	reloadedDlv3, _ := st.GetDelivery(ctx, dlv3.ID)
	if reloadedDlv3.Status != domain.DeliveryCanceled {
		t.Fatalf("expected dlv3 canceled by auto-pause, got %s", reloadedDlv3.Status)
	}
}

func TestTemplateRevisionsRollbackAndOIDCProviders(t *testing.T) {
	ctx := context.Background()
	clk := domain.NewFakeClock(time.Date(2026, 11, 23, 11, 0, 0, 0, time.UTC))
	st := openTestStore(t, clk)

	tpl, err := st.CreateTemplate(ctx, domain.ContentTemplate{
		Key:         "ops-notice",
		Name:        "Ops Notice",
		Category:    domain.CategoryIM,
		Mode:        domain.TemplateModeMarkdown,
		MarkdownTpl: "v1 body",
		Enabled:     true,
	}, "alice")
	if err != nil {
		t.Fatalf("CreateTemplate failed: %v", err)
	}
	tpl.MarkdownTpl = "v2 body"
	tpl, err = st.UpdateTemplate(ctx, tpl, "bob")
	if err != nil || tpl.Version != 2 {
		t.Fatalf("UpdateTemplate failed: v=%d err=%v", tpl.Version, err)
	}

	revs, err := st.ListTemplateRevisions(ctx, tpl.ID)
	if err != nil || len(revs) != 2 || revs[0].Version != 2 || revs[1].Version != 1 {
		t.Fatalf("unexpected revisions: %+v err=%v", revs, err)
	}

	rolled, err := st.RollbackTemplate(ctx, tpl.ID, 1, "alice")
	if err != nil || rolled.Version != 3 || rolled.MarkdownTpl != "v1 body" {
		t.Fatalf("RollbackTemplate failed: %+v err=%v", rolled, err)
	}

	prov, err := st.CreateOIDCProvider(ctx, domain.OIDCProvider{
		Slug:            "github-oidc",
		Name:            "GitHub OIDC",
		IssuerURL:       "https://idp.example.com",
		ClientID:        "cid_1",
		ClientSecret:    "enc:v1:abc",
		DefaultRole:     domain.RoleViewer,
		AutoCreateUsers: true,
		AllowedDomains:  []string{"example.com"},
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("CreateOIDCProvider failed: %v", err)
	}
	fetched, err := st.GetOIDCProviderBySlug(ctx, "github-oidc")
	if err != nil || fetched.ID != prov.ID || len(fetched.AllowedDomains) != 1 {
		t.Fatalf("GetOIDCProviderBySlug failed: %+v err=%v", fetched, err)
	}
}

func TestV1TwoStagePipelineRetryAndSearch(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)
	st := openTestStore(t, clk)

	// 1. Stage 1 (Storage) -> Stage 2 (Notify) atomic completion + DownloadURL injection.
	s1, created, err := st.EnqueueDelivery(ctx, domain.Delivery{
		ChannelCategory: domain.CategoryStorage,
		ChannelDriver:   domain.DriverS3,
		ChannelName:     "Archive S3",
		TriggerKind:     domain.TriggerFileChange,
		IdempotencyKey:  "pipe-s1",
		Status:          domain.DeliveryPending,
		Stage:           1,
		PipelineGroupID: "grp_1",
	})
	if err != nil || !created {
		t.Fatalf("enqueue s1: %v", err)
	}
	s2, created, err := st.EnqueueDelivery(ctx, domain.Delivery{
		ChannelCategory: domain.CategoryIM,
		ChannelDriver:   domain.DriverFeishu,
		ChannelName:     "Ops Feishu",
		TriggerKind:     domain.TriggerFileChange,
		IdempotencyKey:  "pipe-s2",
		Status:          domain.DeliveryStaged,
		Stage:           2,
		PipelineGroupID: "grp_1",
		DependsOnID:     &s1.ID,
		Attachments: []domain.AttachmentRecord{{
			SourceName:    "report.pdf",
			DeliveredName: "report.pdf",
			BlobSHA256:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			Size:          1024,
		}},
	})
	if err != nil || !created {
		t.Fatalf("enqueue s2: %v", err)
	}

	// Claim should only pick up s1 (not staged s2).
	batch, err := st.ClaimNextBatch(ctx, "w1", 10, time.Minute)
	if err != nil || len(batch) != 1 || batch[0].ID != s1.ID {
		t.Fatalf("expected only s1 claimed, got %+v err=%v", batch, err)
	}

	ok, err := st.CompleteDelivery(ctx, s1.ID, "w1", CompletionPayload{
		ExternalID: "s3://bucket/report.pdf",
		ArtifactURLs: map[string]string{
			"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa": "https://cdn.example/presigned/report.pdf",
		},
		Attempt: domain.DeliveryAttempt{
			DeliveryID:    s1.ID,
			AttemptNumber: 1,
			ChannelDriver: domain.DriverS3,
			Status:        "succeeded",
			StartedAt:     now,
			FinishedAt:    now,
		},
	})
	if err != nil || !ok {
		t.Fatalf("CompleteDelivery s1 failed: ok=%v err=%v", ok, err)
	}

	gotS2, err := st.GetDelivery(ctx, s2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotS2.Status != domain.DeliveryPending {
		t.Fatalf("expected s2 flipped to pending, got %s", gotS2.Status)
	}
	if len(gotS2.Attachments) != 1 || gotS2.Attachments[0].DownloadURL != "https://cdn.example/presigned/report.pdf" {
		t.Fatalf("expected DownloadURL injected into s2 attachments, got %+v", gotS2.Attachments)
	}

	// 2. Stage 1 MarkFailed cascades ERR_STAGE_DEPENDENCY_FAILED to Stage 2.
	f1, _, _ := st.EnqueueDelivery(ctx, domain.Delivery{
		ChannelCategory: domain.CategoryStorage,
		ChannelDriver:   domain.DriverS3,
		ChannelName:     "Archive S3",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  "fail-s1",
		Status:          domain.DeliveryPending,
		Stage:           1,
	})
	f2, _, _ := st.EnqueueDelivery(ctx, domain.Delivery{
		ChannelCategory: domain.CategoryEmail,
		ChannelDriver:   domain.DriverSMTP,
		ChannelName:     "SMTP",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  "fail-s2",
		Status:          domain.DeliveryStaged,
		Stage:           2,
		DependsOnID:     &f1.ID,
	})
	// Claim f1 and fail it.
	_, _ = st.ClaimNextBatch(ctx, "w2", 10, time.Minute)
	if ok, _, err := st.MarkFailed(ctx, f1.ID, "w2", domain.DeliveryAttempt{
		DeliveryID:    f1.ID,
		AttemptNumber: 1,
		ChannelDriver: domain.DriverS3,
		Status:        "failed",
		ErrorCode:     domain.ErrCodeDeliveryPermanent,
		ErrorMessage:  "access denied",
		StartedAt:     now,
		FinishedAt:    now,
	}); err != nil || !ok {
		t.Fatalf("MarkFailed f1 failed: ok=%v err=%v", ok, err)
	}
	gotF2, _ := st.GetDelivery(ctx, f2.ID)
	if gotF2.Status != domain.DeliveryFailed || gotF2.LastErrorCode != domain.ErrCodeStageDependencyFailed {
		t.Fatalf("expected f2 failed with ERR_STAGE_DEPENDENCY_FAILED, got status=%s code=%s", gotF2.Status, gotF2.LastErrorCode)
	}

	// 3. RetryDeliveryNow resets attempt_count = 0 while keeping delivery_attempts.attempt_number monotonic.
	if ok, err := st.RetryDeliveryNow(ctx, f1.ID); err != nil || !ok {
		t.Fatalf("RetryDeliveryNow failed: ok=%v err=%v", ok, err)
	}
	retried, _ := st.GetDelivery(ctx, f1.ID)
	if retried.Status != domain.DeliveryPending || retried.AttemptCount != 0 {
		t.Fatalf("expected attempt_count reset to 0, got status=%s attempts=%d", retried.Status, retried.AttemptCount)
	}
	_, _ = st.ClaimNextBatch(ctx, "w3", 10, time.Minute)
	if ok, err := st.CompleteDelivery(ctx, f1.ID, "w3", CompletionPayload{
		Attempt: domain.DeliveryAttempt{
			DeliveryID:    f1.ID,
			AttemptNumber: 1, // deliberately pass 1; store must bump to monotonic 2
			ChannelDriver: domain.DriverS3,
			Status:        "succeeded",
			StartedAt:     now,
			FinishedAt:    now,
		},
	}); err != nil || !ok {
		t.Fatalf("CompleteDelivery after retry failed: ok=%v err=%v", ok, err)
	}
	attempts, err := st.ListDeliveryAttempts(ctx, f1.ID)
	if err != nil || len(attempts) != 2 || attempts[0].AttemptNumber != 1 || attempts[1].AttemptNumber != 2 {
		t.Fatalf("expected monotonic attempts [1, 2], got %+v err=%v", attempts, err)
	}

	// 4. Server-side search (q) on deliveries, file events, and audit logs.
	foundDlv, totalDlv, err := st.ListDeliveriesSearch(ctx, "", "", "Ops Feishu", 20, 0)
	if err != nil || totalDlv != 1 || len(foundDlv) != 1 {
		t.Fatalf("ListDeliveriesSearch failed: total=%d len=%d err=%v", totalDlv, len(foundDlv), err)
	}
	_ = st.RecordAudit(ctx, "admin", "api_key.create", "api_key", "key_1", map[string]any{"name": "CI"})
	audits, totalAud, err := st.ListAuditLogs(ctx, "api_key", "CI", 20, 0)
	if err != nil || totalAud != 1 || len(audits) != 1 || audits[0].Action != "api_key.create" {
		t.Fatalf("ListAuditLogs failed: total=%d items=%+v err=%v", totalAud, audits, err)
	}

	// 5. Template FormatConfig persistence + RunImportTx.
	tpl, err := st.CreateTemplate(ctx, domain.ContentTemplate{
		Key:          "feishu-alert",
		Name:         "Feishu Alert",
		Category:     domain.CategoryIM,
		Mode:         domain.TemplateModeStructured,
		FormatConfig: map[string]any{"tone": "warning", "summary_fields": []string{"file.name"}},
		Enabled:      true,
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	fetchedTpl, err := st.GetTemplate(ctx, tpl.ID)
	if err != nil || fetchedTpl.FormatConfig["tone"] != "warning" {
		t.Fatalf("expected FormatConfig persisted, got %+v err=%v", fetchedTpl.FormatConfig, err)
	}

	// 6. SignedDownload atomic hit counter + max_downloads enforcement.
	_ = st.UpsertCASBlob(ctx, domain.CASBlob{
		SHA256:  "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Size:    10,
		RelPath: "bb/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	})
	sd, err := st.CreateSignedDownload(ctx, domain.SignedDownload{
		TokenHash:    "hash_1",
		BlobSHA256:   "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Filename:     "a.bin",
		Size:         10,
		MaxDownloads: 1,
		ExpiresAt:    now.Add(1 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := st.RecordSignedDownloadHit(ctx, sd.ID, sd.BlobSHA256); err != nil || !ok {
		t.Fatalf("first download hit should succeed: ok=%v err=%v", ok, err)
	}
	if ok, err := st.RecordSignedDownloadHit(ctx, sd.ID, sd.BlobSHA256); err != nil || ok {
		t.Fatalf("second download hit should be rejected by max_downloads=1: ok=%v err=%v", ok, err)
	}
}

func TestTwoStageQueueAtomicBlobsAndConflictGuards(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)
	st := openTestStore(t, clk)

	// Single-transaction EnqueueDeliveryWithBlobs atomically inserts delivery + delivery_blobs + signed_downloads.
	shaA := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := st.UpsertCASBlob(ctx, domain.CASBlob{SHA256: shaA, Size: 512, RelPath: "aa/" + shaA}); err != nil {
		t.Fatal(err)
	}
	d1, created, err := st.EnqueueDeliveryWithBlobs(ctx, domain.Delivery{
		ChannelCategory: domain.CategoryStorage,
		ChannelDriver:   domain.DriverS3,
		ChannelName:     "S3",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  "r03-s1",
		Status:          domain.DeliveryPending,
		Stage:           1,
		PipelineGroupID: "grp_r04",
	}, []domain.DeliveryBlob{{
		SHA256:        shaA,
		SourceName:    "dup1.csv",
		DeliveredName: "dup1.csv",
		Size:          512,
	}}, []domain.SignedDownload{{
		TokenHash:  "r03_tok_hash",
		BlobSHA256: shaA,
		Filename:   "dup1.csv",
		Size:       512,
		ExpiresAt:  now.Add(24 * time.Hour),
	}})
	if err != nil || !created {
		t.Fatalf("EnqueueDeliveryWithBlobs failed: created=%v err=%v", created, err)
	}
	linked, err := st.ListDeliveryBlobs(ctx, d1.ID)
	if err != nil || len(linked) != 1 || linked[0].SHA256 != shaA {
		t.Fatalf("expected 1 delivery_blob linked atomically, got %+v err=%v", linked, err)
	}
	if sd, err := st.GetSignedDownloadByTokenHash(ctx, "r03_tok_hash"); err != nil || sd.DeliveryID == nil || *sd.DeliveryID != d1.ID {
		t.Fatalf("expected signed_download linked to %s, got %+v err=%v", d1.ID, sd, err)
	}

	// Stage 2 delivery with 2 duplicate-SHA attachments + Stage 2 delivery with 0 attachments (LinkOnly synthesis).
	d2Dup, _, err := st.EnqueueDelivery(ctx, domain.Delivery{
		ChannelCategory: domain.CategoryEmail,
		ChannelDriver:   domain.DriverSMTP,
		ChannelName:     "Email",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  "r04-s2-dup",
		Status:          domain.DeliveryStaged,
		Stage:           2,
		PipelineGroupID: "grp_r04",
		DependsOnID:     &d1.ID,
		Attachments: []domain.AttachmentRecord{
			{SourceName: "a.csv", DeliveredName: "a.csv", BlobSHA256: shaA, Size: 512},
			{SourceName: "b.csv", DeliveredName: "b.csv", BlobSHA256: shaA, Size: 512},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	d2Empty, _, err := st.EnqueueDelivery(ctx, domain.Delivery{
		ChannelCategory: domain.CategoryIM,
		ChannelDriver:   domain.DriverFeishu,
		ChannelName:     "Feishu",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  "r04-s2-empty",
		Status:          domain.DeliveryStaged,
		Stage:           2,
		PipelineGroupID: "grp_r04",
		DependsOnID:     &d1.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Fail d1 -> cascades to d2Dup and d2Empty.
	_, _ = st.ClaimNextBatch(ctx, "w-r04", 10, time.Minute)
	if ok, _, err := st.MarkFailed(ctx, d1.ID, "w-r04", domain.DeliveryAttempt{
		DeliveryID: d1.ID, ChannelDriver: domain.DriverS3, Status: "failed",
		ErrorCode: domain.ErrCodeDeliveryPermanent, ErrorMessage: "boom", StartedAt: now, FinishedAt: now,
	}); err != nil || !ok {
		t.Fatalf("MarkFailed d1: ok=%v err=%v", ok, err)
	}

	// Direct retry of Stage 2 while Stage 1 != succeeded MUST fail with 409 Conflict.
	if _, err := st.RetryDeliveryNow(ctx, d2Dup.ID); err == nil {
		t.Fatal("expected 409 Conflict when retrying Stage 2 before Stage 1 succeeds")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodeConflict {
		t.Fatalf("expected ERR_CONFLICT, got %v", err)
	}

	// Retrying Stage 1 resets cascaded Stage 2 dependents back to staged.
	if ok, err := st.RetryDeliveryNow(ctx, d1.ID); err != nil || !ok {
		t.Fatalf("RetryDeliveryNow d1 failed: ok=%v err=%v", ok, err)
	}
	gotD2Dup, _ := st.GetDelivery(ctx, d2Dup.ID)
	gotD2Empty, _ := st.GetDelivery(ctx, d2Empty.ID)
	if gotD2Dup.Status != domain.DeliveryStaged || gotD2Empty.Status != domain.DeliveryStaged {
		t.Fatalf("expected cascaded Stage 2 rows reset to staged, got %s and %s", gotD2Dup.Status, gotD2Empty.Status)
	}

	// Complete d1 -> increments attempt_count, clears heartbeat_at, injects distinct URLs for duplicate SHA & synthesizes LinkOnly.
	_, _ = st.ClaimNextBatch(ctx, "w-r01", 10, time.Minute)
	if ok, err := st.CompleteDelivery(ctx, d1.ID, "w-r01", CompletionPayload{
		ExternalID: "s3://ok",
		ArtifactURLs: map[string]string{
			"a.csv": "https://s3.example/a.csv",
			"b.csv": "https://s3.example/b.csv",
			shaA:    "https://s3.example/a.csv",
		},
		Attempt: domain.DeliveryAttempt{
			DeliveryID: d1.ID, ChannelDriver: domain.DriverS3, Status: "succeeded", StartedAt: now, FinishedAt: now,
		},
	}); err != nil || !ok {
		t.Fatalf("CompleteDelivery d1: ok=%v err=%v", ok, err)
	}
	gotD1, _ := st.GetDelivery(ctx, d1.ID)
	if gotD1.AttemptCount != 1 || gotD1.HeartbeatAt != nil {
		t.Fatalf("expected attempt_count=1 and heartbeat_at=nil, got count=%d hb=%v", gotD1.AttemptCount, gotD1.HeartbeatAt)
	}
	gotD2Dup, _ = st.GetDelivery(ctx, d2Dup.ID)
	if gotD2Dup.Status != domain.DeliveryPending || len(gotD2Dup.Attachments) != 2 ||
		gotD2Dup.Attachments[0].DownloadURL != "https://s3.example/a.csv" ||
		gotD2Dup.Attachments[1].DownloadURL != "https://s3.example/b.csv" {
		t.Fatalf("duplicate-SHA filename match failed: %+v", gotD2Dup.Attachments)
	}
	gotD2Empty, _ = st.GetDelivery(ctx, d2Empty.ID)
	if gotD2Empty.Status != domain.DeliveryPending || len(gotD2Empty.Attachments) != 2 || !gotD2Empty.Attachments[0].LinkOnly {
		t.Fatalf("LinkOnly synthesis failed: status=%s atts=%+v", gotD2Empty.Status, gotD2Empty.Attachments)
	}

	// Duplicate non-empty email in CreateUser / UpdateUser / UpdateUserProfile maps to 409 ERR_CONFLICT (field: email).
	u1, err := st.CreateUser(ctx, domain.User{Username: "u1", Email: "dup@example.com", Role: domain.RoleViewer, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	u2, err := st.CreateUser(ctx, domain.User{Username: "u2", Email: "", Role: domain.RoleViewer, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(ctx, domain.User{Username: "u3", Email: "DUP@example.com", Role: domain.RoleViewer, Enabled: true}); err == nil {
		t.Fatal("expected duplicate email error on CreateUser")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodeConflict || appErr.Params["field"] != "email" {
		t.Fatalf("expected 409 ERR_CONFLICT field=email on CreateUser, got %v", err)
	}
	u2.Email = "dup@example.com"
	if _, err := st.UpdateUser(ctx, u2); err == nil {
		t.Fatal("expected duplicate email error on UpdateUser")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodeConflict || appErr.Params["field"] != "email" {
		t.Fatalf("expected 409 ERR_CONFLICT field=email on UpdateUser, got %v", err)
	}
	if _, err := st.UpdateUserProfile(ctx, u2.ID, "U2", "dup@example.com", ""); err == nil {
		t.Fatal("expected duplicate email error on UpdateUserProfile")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodeConflict || appErr.Params["field"] != "email" {
		t.Fatalf("expected 409 ERR_CONFLICT field=email on UpdateUserProfile, got %v", err)
	}
	_ = u1
}

func TestListDeliveriesByRuleAndIdempotencySuffix(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)
	st := openTestStore(t, clk)

	ch, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "Hook",
		Category: domain.CategoryWebhook,
		Driver:   domain.DriverWebhook,
		Enabled:  true,
		Config:   map[string]any{"url": "https://example.invalid/hook"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ruleA, err := st.CreateRule(ctx, domain.Rule{
		Name:        "Rule A",
		Enabled:     true,
		TriggerKind: domain.TriggerManual,
		Actions:     []domain.RuleAction{{Name: "A1", Enabled: true, ChannelID: ch.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ruleB, err := st.CreateRule(ctx, domain.Rule{
		Name:        "Rule B",
		Enabled:     true,
		TriggerKind: domain.TriggerManual,
		Actions:     []domain.RuleAction{{Name: "B1", Enabled: true, ChannelID: ch.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}

	dStage2, _, err := st.EnqueueDelivery(ctx, domain.Delivery{
		RuleID:          &ruleA.ID,
		ChannelCategory: domain.CategoryIM,
		ChannelDriver:   domain.DriverFeishu,
		ChannelName:     "Feishu",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  ruleA.ID + ":act_2:idem:ci_100%_run",
		Status:          domain.DeliveryStaged,
		Stage:           2,
	})
	if err != nil {
		t.Fatal(err)
	}
	dStage1, _, err := st.EnqueueDelivery(ctx, domain.Delivery{
		RuleID:          &ruleA.ID,
		ChannelCategory: domain.CategoryStorage,
		ChannelDriver:   domain.DriverS3,
		ChannelName:     "S3",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  ruleA.ID + ":act_1:idem:ci_100%_run",
		Status:          domain.DeliveryPending,
		Stage:           1,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Noise records that must NOT match.
	_, _, _ = st.EnqueueDelivery(ctx, domain.Delivery{
		RuleID:          &ruleA.ID,
		ChannelCategory: domain.CategoryWebhook,
		ChannelDriver:   domain.DriverWebhook,
		ChannelName:     "Hook",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  ruleA.ID + ":act_1:idem:ciX100YY_run",
		Status:          domain.DeliveryPending,
		Stage:           1,
	})
	_, _, _ = st.EnqueueDelivery(ctx, domain.Delivery{
		RuleID:          &ruleB.ID,
		ChannelCategory: domain.CategoryWebhook,
		ChannelDriver:   domain.DriverWebhook,
		ChannelName:     "Hook",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  ruleB.ID + ":act_1:idem:ci_100%_run",
		Status:          domain.DeliveryPending,
		Stage:           1,
	})

	got, err := st.ListDeliveriesByRuleAndIdempotencySuffix(ctx, ruleA.ID, "idem:ci_100%_run")
	if err != nil {
		t.Fatalf("ListDeliveriesByRuleAndIdempotencySuffix failed: %v", err)
	}
	if len(got) != 2 || got[0].ID != dStage1.ID || got[1].ID != dStage2.ID {
		t.Fatalf("expected [stage1=%s stage2=%s], got %+v", dStage1.ID, dStage2.ID, got)
	}
}

func TestEnqueueFailedDeliveryPersistsCompletedAtAndAutoPauses(t *testing.T) {
	ctx := context.Background()
	clk := domain.NewFakeClock(time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC))
	st, err := Open(ctx, Options{Path: filepath.Join(t.TempDir(), "autopause.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	ch, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "Hook",
		Category: domain.CategoryWebhook,
		Driver:   domain.DriverWebhook,
		Enabled:  true,
		Config:   map[string]any{"url": "https://example.invalid/hook"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := st.CreateRule(ctx, domain.Rule{
		Name:               "Strict Schedule",
		Enabled:            true,
		TriggerKind:        domain.TriggerSchedule,
		CronExpression:     "0 9 * * *",
		Timezone:           "UTC",
		AutoPauseEnabled:   true,
		AutoPauseThreshold: 2,
		Actions:            []domain.RuleAction{{Name: "Notify", Enabled: true, ChannelID: ch.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}

	doneAt := clk.Now()
	d1, created, err := st.EnqueueDelivery(ctx, domain.Delivery{
		RuleID:          &rule.ID,
		ChannelCategory: domain.CategoryWebhook,
		ChannelDriver:   domain.DriverWebhook,
		ChannelName:     ch.Name,
		TriggerKind:     domain.TriggerSchedule,
		IdempotencyKey:  rule.ID + ":slot:1",
		Status:          domain.DeliveryFailed,
		LastErrorCode:   domain.ErrCodeAttachmentMissing,
		LastErrorMsg:    "required attachment missing",
		CompletedAt:     &doneAt,
	})
	if err != nil || !created {
		t.Fatalf("enqueue d1 failed: created=%v err=%v", created, err)
	}
	persisted, err := st.GetDelivery(ctx, d1.ID)
	if err != nil || persisted.CompletedAt == nil {
		t.Fatalf("expected persisted completed_at != nil, got %+v err=%v", persisted.CompletedAt, err)
	}

	_, _, err = st.EnqueueDelivery(ctx, domain.Delivery{
		RuleID:          &rule.ID,
		ChannelCategory: domain.CategoryWebhook,
		ChannelDriver:   domain.DriverWebhook,
		ChannelName:     ch.Name,
		TriggerKind:     domain.TriggerSchedule,
		IdempotencyKey:  rule.ID + ":slot:2",
		Status:          domain.DeliveryFailed,
		LastErrorCode:   domain.ErrCodeAttachmentMissing,
		LastErrorMsg:    "required attachment missing",
		CompletedAt:     &doneAt,
	})
	if err != nil {
		t.Fatalf("enqueue d2 failed: %v", err)
	}

	updated, err := st.GetRule(ctx, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled || updated.AutoPausedAt == nil || updated.ConsecutiveFailures != 2 {
		t.Fatalf("expected rule auto-paused at 2 failures, got enabled=%v pausedAt=%v failures=%d",
			updated.Enabled, updated.AutoPausedAt, updated.ConsecutiveFailures)
	}
}
