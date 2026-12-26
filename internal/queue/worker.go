package queue

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"math"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/metrics"
	"github.com/T4HD3R/watchpost/internal/notify"
	"github.com/T4HD3R/watchpost/internal/store"
	"github.com/T4HD3R/watchpost/internal/watcher"
)

// WorkerOptions configures the delivery worker pool.
type WorkerOptions struct {
	Store              *store.Store
	Registry           *channels.Registry
	Attachments        *watcher.AttachmentResolver
	Metrics            *metrics.Metrics
	Clock              domain.Clock
	Logger             *slog.Logger
	Concurrency        int
	BatchSize          int
	PollInterval       time.Duration
	LeaseDuration      time.Duration
	HeartbeatInterval  time.Duration
	DefaultFromAddr    string
	DefaultFromName    string
	WebOrigin          string
	EnvDryRun          bool
	OnAutoPause        func(ctx context.Context, tr store.AutoPauseTransition)
	OnDeliveryTerminal func(ctx context.Context, ev notify.TerminalEvent)
}

// WorkerPool claims due deliveries from SQLite, maintains leases, executes channel drivers,
// and settles retries, terminal failures, and rule auto-pause transitions.
type WorkerPool struct {
	opts    WorkerOptions
	ownerID string
	wakeCh  chan struct{}
	sem     chan struct{}
	wg      sync.WaitGroup
}

func NewWorkerPool(opts WorkerOptions) *WorkerPool {
	if opts.Clock == nil {
		opts.Clock = domain.SystemClock{}
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Concurrency < 1 {
		opts.Concurrency = 4
	}
	if opts.BatchSize < 1 {
		opts.BatchSize = 16
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = 2 * time.Second
	}
	if opts.LeaseDuration <= 0 {
		opts.LeaseDuration = 120 * time.Second
	}
	if opts.HeartbeatInterval <= 0 {
		opts.HeartbeatInterval = 20 * time.Second
	}
	return &WorkerPool{
		opts:    opts,
		ownerID: domain.NewID("wrk"),
		wakeCh:  make(chan struct{}, 1),
		sem:     make(chan struct{}, opts.Concurrency),
	}
}

// Notify wakes the poll loop immediately after new work is enqueued.
func (w *WorkerPool) Notify() {
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

// Run polls and dispatches deliveries until ctx is canceled, then waits for in-flight jobs to drain.
func (w *WorkerPool) Run(ctx context.Context) error {
	pollTicker := time.NewTicker(w.opts.PollInterval)
	defer pollTicker.Stop()
	reapTicker := time.NewTicker(w.opts.HeartbeatInterval)
	defer reapTicker.Stop()

	// Reclaim any stale leases left behind by a prior crash.
	if reaped, err := w.opts.Store.ReapExpiredLeases(ctx); err == nil && reaped > 0 {
		w.opts.Logger.Info("reclaimed expired delivery leases on startup", "count", reaped)
	}

	w.dispatchBatch(ctx)

	for {
		select {
		case <-ctx.Done():
			w.opts.Logger.Info("worker pool shutting down; waiting for in-flight deliveries")
			w.wg.Wait()
			return nil
		case <-w.wakeCh:
			w.dispatchBatch(ctx)
		case <-pollTicker.C:
			w.dispatchBatch(ctx)
		case <-reapTicker.C:
			if reaped, err := w.opts.Store.ReapExpiredLeases(ctx); err == nil && reaped > 0 {
				w.opts.Logger.Warn("reclaimed expired delivery leases", "count", reaped)
			}
		}
	}
}

// ProcessOnce claims and synchronously executes one batch (used by tests and CLI run-once).
func (w *WorkerPool) ProcessOnce(ctx context.Context) (int, error) {
	batch, err := w.opts.Store.ClaimNextBatch(ctx, w.ownerID, w.opts.BatchSize, w.opts.LeaseDuration)
	if err != nil {
		return 0, err
	}
	for _, d := range batch {
		w.executeDelivery(ctx, d)
	}
	return len(batch), nil
}

func (w *WorkerPool) dispatchBatch(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	avail := cap(w.sem) - len(w.sem)
	if avail <= 0 {
		return
	}
	limit := min(avail, w.opts.BatchSize)
	batch, err := w.opts.Store.ClaimNextBatch(ctx, w.ownerID, limit, w.opts.LeaseDuration)
	if err != nil {
		w.opts.Logger.Warn("failed to claim delivery batch", "err", err)
		return
	}
	for _, dlv := range batch {
		select {
		case w.sem <- struct{}{}:
			w.wg.Add(1)
			go func(d domain.Delivery) {
				var shouldNotify bool
				defer func() {
					<-w.sem
					w.wg.Done()
					// Wake worker loop AFTER releasing semaphore slot so Stage 2 claims immediately.
					if shouldNotify {
						w.Notify()
					}
				}()
				shouldNotify = w.executeDelivery(ctx, d)
			}(dlv)
		case <-ctx.Done():
			_ = w.opts.Store.ReleaseLease(context.WithoutCancel(ctx), dlv.ID, w.ownerID)
			return
		}
	}
}

func (w *WorkerPool) executeDelivery(parentCtx context.Context, dlv domain.Delivery) bool {
	started := w.opts.Clock.Now()
	attemptNum := dlv.AttemptCount + 1

	execCtx, cancel := context.WithCancel(parentCtx)
	defer cancel()

	// Lease heartbeat goroutine: if renewal fails, cancel execution to prevent duplicate send.
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		ticker := time.NewTicker(w.opts.HeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-execCtx.Done():
				return
			case <-ticker.C:
				ok, err := w.opts.Store.RenewLease(execCtx, dlv.ID, w.ownerID, w.opts.LeaseDuration)
				if err != nil || !ok {
					w.opts.Logger.Warn("lost delivery lease; cancelling execution", "delivery_id", dlv.ID)
					cancel()
					return
				}
			}
		}
	}()

	res, ch, sendErr := w.runPipeline(execCtx, dlv, attemptNum)
	cancel()
	<-hbDone

	// If parent context was canceled for graceful shutdown before send finished, release lease back to pending.
	if parentCtx.Err() != nil && sendErr != nil {
		_ = w.opts.Store.ReleaseLease(context.WithoutCancel(parentCtx), dlv.ID, w.ownerID)
		return false
	}

	finished := w.opts.Clock.Now()
	duration := finished.Sub(started)
	durationMS := duration.Milliseconds()

	driverLabel := string(ch.Driver)
	if driverLabel == "" {
		driverLabel = string(dlv.ChannelDriver)
	}
	catLabel := string(ch.Category)
	if catLabel == "" {
		catLabel = string(dlv.ChannelCategory)
	}

	attempt := domain.DeliveryAttempt{
		DeliveryID:      dlv.ID,
		AttemptNumber:   attemptNum,
		ChannelID:       ch.ID,
		ChannelName:     ch.Name,
		ChannelDriver:   ch.Driver,
		DurationMS:      durationMS,
		RequestPreview:  res.sendRes.RequestPreview,
		ResponseSummary: res.sendRes.ResponseSummary,
		StartedAt:       started,
		FinishedAt:      finished,
	}

	settleCtx := context.WithoutCancel(parentCtx)
	if sendErr == nil {
		attempt.Status = "succeeded"
		_, err := w.opts.Store.CompleteDelivery(settleCtx, dlv.ID, w.ownerID, store.CompletionPayload{
			RenderedSubject: res.rendered.Subject,
			RenderedBody:    res.renderedBody,
			Attachments:     res.attachments,
			ArtifactURLs:    res.sendRes.ArtifactURLs,
			ExternalID:      res.sendRes.ExternalID,
			DryRun:          res.dryRun,
			Attempt:         attempt,
		})
		if err != nil {
			w.opts.Logger.Error("failed to settle completed delivery", "delivery_id", dlv.ID, "err", err)
			return false
		}
		w.opts.Metrics.RecordAttempt(driverLabel, "succeeded", "")
		w.opts.Metrics.RecordCompleted("succeeded", catLabel, driverLabel, res.dryRun, duration)
		if w.opts.OnDeliveryTerminal != nil {
			w.opts.OnDeliveryTerminal(settleCtx, notify.TerminalEvent{
				Delivery:      dlv,
				ChannelID:     ch.ID,
				ChannelName:   ch.Name,
				ChannelDriver: ch.Driver,
				Status:        domain.DeliverySucceeded,
				DryRun:        res.dryRun,
			})
		}
		return len(res.sendRes.ArtifactURLs) > 0 || dlv.ChannelCategory == domain.CategoryStorage
	}

	attempt.Status = "failed"
	attempt.Retryable = domain.IsRetryable(sendErr)
	attempt.ErrorCode = domain.ErrCodeDeliveryPermanent
	if appErr, ok := domain.AsAppError(sendErr); ok {
		attempt.ErrorCode = appErr.Code
		attempt.ErrorMessage = appErr.Message
	} else {
		attempt.ErrorMessage = sendErr.Error()
	}

	w.opts.Metrics.RecordAttempt(driverLabel, "failed", attempt.ErrorCode)

	if attempt.Retryable && attemptNum < dlv.MaxAttempts {
		delay := computeBackoff(dlv.Plan.RetryPolicy, attemptNum)
		nextAt := finished.Add(delay)
		_, err := w.opts.Store.ScheduleRetry(settleCtx, dlv.ID, w.ownerID, nextAt, attempt)
		if err != nil {
			w.opts.Logger.Error("failed to schedule delivery retry", "delivery_id", dlv.ID, "err", err)
			return false
		}
		w.opts.Metrics.RecordCompleted("retried", catLabel, driverLabel, res.dryRun, duration)
		return false
	}

	_, pause, err := w.opts.Store.MarkFailed(settleCtx, dlv.ID, w.ownerID, attempt)
	if err != nil {
		w.opts.Logger.Error("failed to mark delivery terminal failure", "delivery_id", dlv.ID, "err", err)
		return false
	}
	w.opts.Metrics.RecordCompleted("failed", catLabel, driverLabel, res.dryRun, duration)
	if w.opts.OnDeliveryTerminal != nil {
		w.opts.OnDeliveryTerminal(settleCtx, notify.TerminalEvent{
			Delivery:      dlv,
			ChannelID:     ch.ID,
			ChannelName:   ch.Name,
			ChannelDriver: ch.Driver,
			Status:        domain.DeliveryFailed,
			ErrorCode:     attempt.ErrorCode,
			ErrorMessage:  attempt.ErrorMessage,
			DryRun:        res.dryRun,
		})
		// Emit bypass alerts for any Stage 2 deliveries cascaded to failed by this Stage 1 failure.
		if dlv.ChannelCategory == domain.CategoryStorage && dlv.PipelineGroupID != "" && dlv.RuleID != nil {
			if failedList, _, listErr := w.opts.Store.ListDeliveries(settleCtx, string(domain.DeliveryFailed), *dlv.RuleID, 100, 0); listErr == nil {
				for _, dep := range failedList {
					if dep.DependsOnID != nil && *dep.DependsOnID == dlv.ID && dep.LastErrorCode == domain.ErrCodeStageDependencyFailed {
						depChID := ""
						if dep.ChannelID != nil {
							depChID = *dep.ChannelID
						}
						w.opts.OnDeliveryTerminal(settleCtx, notify.TerminalEvent{
							Delivery:      dep,
							ChannelID:     depChID,
							ChannelName:   dep.ChannelName,
							ChannelDriver: dep.ChannelDriver,
							Status:        domain.DeliveryFailed,
							ErrorCode:     dep.LastErrorCode,
							ErrorMessage:  dep.LastErrorMsg,
							DryRun:        dep.DryRun,
						})
					}
				}
			}
		}
	}
	if pause.Triggered {
		w.opts.Metrics.RecordAutoPause()
		if w.opts.OnAutoPause != nil {
			w.opts.OnAutoPause(settleCtx, pause)
		}
	}
	return false
}

type pipelineOutcome struct {
	rendered     composer.RenderOutput
	renderedBody string
	attachments  []domain.AttachmentRecord
	sendRes      channels.SendResult
	dryRun       bool
}

func (w *WorkerPool) runPipeline(ctx context.Context, dlv domain.Delivery, attemptNum int) (pipelineOutcome, domain.Channel, error) {
	var out pipelineOutcome
	if dlv.DryRun && dlv.RuleID == nil && dlv.ChannelID == nil && strings.HasPrefix(dlv.IdempotencyKey, "local-rehearsal:") {
		out.attachments = dlv.Attachments
		out.dryRun = true
		out.renderedBody = "Local rehearsal: retained sample is ready for a recipient link."
		out.sendRes = channels.SendResult{RequestPreview: "Local rehearsal (no network request)", ResponseSummary: map[string]any{"dry_run": true, "external_send": false}}
		return out, domain.Channel{Name: "Local rehearsal", Category: domain.CategoryWebhook, Driver: domain.DriverWebhook}, nil
	}

	ch, drv, decCfg, err := w.opts.Registry.ResolveForAttempt(ctx, dlv.Plan, attemptNum)
	if err != nil {
		return out, ch, err
	}

	// Strictly use enqueue-time CAS blobs (never re-read live source paths inside workers).
	out.attachments = dlv.Attachments
	if len(out.attachments) == 0 {
		for _, ar := range dlv.Plan.AttachmentRules {
			if ar.Required {
				return out, ch, domain.PermanentDeliveryError(
					domain.ErrCodeAttachmentMissing,
					"required attachment snapshot is missing for this delivery; trigger a new rule run",
					nil,
					map[string]any{"pattern": ar.Pattern},
				)
			}
		}
	}

	brand := w.loadBrandSettings(ctx)
	dryRun := dlv.DryRun || w.resolveDryRun(ctx)
	out.dryRun = dryRun

	detailURL := ""
	if w.opts.WebOrigin != "" {
		detailURL = fmt.Sprintf("%s/deliveries/%s", w.opts.WebOrigin, dlv.ID)
	}

	if dlv.Plan.TemplateSnapshot != nil {
		tplCtx := composer.BuildContext(dlv.Plan, dlv.ID, attemptNum, out.attachments, w.opts.Clock.Now(), detailURL, brand)
		rendered, renderErr := composer.Render(composer.RenderInput{
			Template:    *dlv.Plan.TemplateSnapshot,
			Context:     tplCtx,
			Attachments: out.attachments,
			Brand:       brand,
		})
		if renderErr != nil {
			return out, ch, domain.PermanentDeliveryError(domain.ErrCodeTemplateSyntax, renderErr.Error(), renderErr, nil)
		}
		out.rendered = rendered
		if rendered.HTML != "" {
			out.renderedBody = rendered.HTML
		} else {
			out.renderedBody = rendered.Text
		}
	} else if ch.Category == domain.CategoryEmail {
		out.rendered = buildDefaultEmailRenderOutput(dlv.Plan, dlv.ID, out.attachments, w.opts.Clock.Now(), detailURL, brand)
		out.renderedBody = out.rendered.HTML
	}

	fromName := brand.FromName
	if fromName == "" {
		fromName = w.opts.DefaultFromName
	}

	sendRes, sendErr := drv.Send(ctx, channels.SendRequest{
		Delivery:        dlv,
		AttemptNumber:   attemptNum,
		Channel:         ch,
		DecryptedConfig: decCfg,
		Rendered:        out.rendered,
		Attachments:     out.attachments,
		DryRun:          dryRun,
		FromAddress:     w.opts.DefaultFromAddr,
		FromName:        fromName,
		DetailURL:       detailURL,
	})
	w.opts.Registry.RecordHealth(ctx, ch.ID, dryRun, sendErr)
	out.sendRes = sendRes
	// Persist driver-modified rendered body (e.g. >25 MiB email download-link callout).
	if sendRes.RenderedBody != "" {
		out.renderedBody = sendRes.RenderedBody
	}
	return out, ch, sendErr
}

func (w *WorkerPool) loadBrandSettings(ctx context.Context) composer.BrandSettings {
	brand := composer.DefaultBrand()
	m, ok, err := w.opts.Store.GetAppSetting(ctx, "brand")
	if err != nil || !ok {
		return brand
	}
	if s, ok := m["product_name"].(string); ok && s != "" {
		brand.ProductName = s
	}
	if s, ok := m["logo_url"].(string); ok {
		brand.LogoURL = s
	}
	if s, ok := m["accent_color"].(string); ok && s != "" {
		brand.AccentColor = s
	}
	if s, ok := m["footer_text"].(string); ok && s != "" {
		brand.FooterText = s
	}
	if s, ok := m["from_name"].(string); ok {
		brand.FromName = s
	}
	return brand
}

func (w *WorkerPool) resolveDryRun(ctx context.Context) bool {
	if w.opts.EnvDryRun {
		return true
	}
	m, ok, err := w.opts.Store.GetAppSetting(ctx, "delivery")
	if err != nil || !ok {
		return false
	}
	if b, ok := m["dry_run"].(bool); ok {
		return b
	}
	return false
}

func buildDefaultEmailRenderOutput(
	plan domain.DeliveryPlan,
	deliveryID string,
	attachments []domain.AttachmentRecord,
	runAt time.Time,
	detailURL string,
	brand composer.BrandSettings,
) composer.RenderOutput {
	productName := strings.TrimSpace(brand.ProductName)
	if productName == "" {
		productName = "Watchpost"
	}
	ruleName := strings.TrimSpace(plan.RuleName)
	if ruleName == "" {
		ruleName = "Artifact Delivery"
	}

	primaryFile := ""
	if len(attachments) == 1 {
		primaryFile = strings.TrimSpace(attachments[0].DeliveredName)
		if primaryFile == "" {
			primaryFile = strings.TrimSpace(attachments[0].SourceName)
		}
	}
	if primaryFile == "" && plan.File != nil {
		primaryFile = strings.TrimSpace(plan.File.Name)
	}

	subject := fmt.Sprintf("[%s] %s", productName, ruleName)
	if primaryFile != "" {
		subject = fmt.Sprintf("[%s] %s — %s", productName, ruleName, primaryFile)
	}

	loc := time.UTC
	if tz := strings.TrimSpace(plan.Timezone); tz != "" {
		if loaded, err := time.LoadLocation(tz); err == nil {
			loc = loaded
		}
	}
	runAtDisplay := runAt.In(loc).Format("2006-01-02 15:04:05 MST")

	triggerLabel := strings.TrimSpace(string(plan.TriggerKind))
	if triggerLabel == "" {
		triggerLabel = string(domain.TriggerManual)
	}

	type summaryField struct {
		label string
		value string
	}
	fields := []summaryField{
		{label: "Rule", value: ruleName},
	}
	if actName := strings.TrimSpace(plan.ActionName); actName != "" {
		fields = append(fields, summaryField{label: "Action", value: actName})
	}
	fields = append(fields, summaryField{label: "Trigger", value: triggerLabel})
	if plan.File != nil && strings.TrimSpace(plan.File.Name) != "" {
		fileVal := strings.TrimSpace(plan.File.Name)
		sizeHuman := strings.TrimSpace(plan.File.SizeHuman)
		if sizeHuman == "" && plan.File.Size > 0 {
			sizeHuman = domain.FormatBytes(plan.File.Size)
		}
		if sizeHuman != "" {
			fileVal = fmt.Sprintf("%s (%s)", fileVal, sizeHuman)
		}
		fields = append(fields, summaryField{label: "Source File", value: fileVal})
	}
	fields = append(fields, summaryField{label: "Time", value: runAtDisplay})
	if strings.TrimSpace(deliveryID) != "" {
		fields = append(fields, summaryField{label: "Delivery ID", value: deliveryID})
	}

	var tb strings.Builder
	fmt.Fprintf(&tb, "%s\n", subject)
	for _, f := range fields {
		fmt.Fprintf(&tb, "%s: %s\n", f.label, f.value)
	}
	if len(attachments) > 0 {
		tb.WriteString("\nAttachments:\n")
		for _, a := range attachments {
			name := strings.TrimSpace(a.DeliveredName)
			if name == "" {
				name = strings.TrimSpace(a.SourceName)
			}
			if name == "" {
				name = "attachment"
			}
			dl := strings.TrimSpace(a.DownloadURL)
			if dl != "" {
				fmt.Fprintf(&tb, "- %s (%s): %s\n", name, domain.FormatBytes(a.Size), dl)
			} else {
				fmt.Fprintf(&tb, "- %s (%s)\n", name, domain.FormatBytes(a.Size))
			}
		}
	}
	if strings.TrimSpace(detailURL) != "" {
		fmt.Fprintf(&tb, "\nInspect Delivery: %s\n", strings.TrimSpace(detailURL))
	}

	accent := strings.TrimSpace(brand.AccentColor)
	if accent == "" {
		accent = "#18181b"
	}
	footer := strings.TrimSpace(brand.FooterText)
	if footer == "" {
		footer = "Delivered by " + productName
	}

	var hb strings.Builder
	fmt.Fprintf(&hb, `<div style="margin-bottom:20px;"><h1 style="margin:0;font-size:20px;line-height:1.35;font-weight:600;color:#09090b;">%s</h1><p style="margin:6px 0 0;font-size:13px;color:#71717a;">Triggered via %s at %s</p></div>`,
		html.EscapeString(ruleName),
		html.EscapeString(triggerLabel),
		html.EscapeString(runAtDisplay),
	)
	hb.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="margin:16px 0;border-collapse:collapse;border:1px solid #e4e4e7;border-radius:8px;overflow:hidden;">`)
	for _, f := range fields {
		fmt.Fprintf(&hb,
			`<tr><td style="padding:10px 14px;border-bottom:1px solid #f4f4f5;font-size:13px;color:#71717a;width:36%%;vertical-align:top;">%s</td><td style="padding:10px 14px;border-bottom:1px solid #f4f4f5;font-size:13px;color:#09090b;font-weight:500;">%s</td></tr>`,
			html.EscapeString(f.label),
			html.EscapeString(f.value),
		)
	}
	hb.WriteString(`</table>`)

	if len(attachments) > 0 {
		hb.WriteString(`<div style="margin:18px 0;"><div style="font-size:12px;font-weight:600;text-transform:uppercase;letter-spacing:0.04em;color:#71717a;margin-bottom:8px;">Attachments</div>`)
		hb.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="border-collapse:collapse;border:1px solid #e4e4e7;">`)
		for _, a := range attachments {
			name := strings.TrimSpace(a.DeliveredName)
			if name == "" {
				name = strings.TrimSpace(a.SourceName)
			}
			if name == "" {
				name = "attachment"
			}
			linkHTML := ""
			if dl := strings.TrimSpace(a.DownloadURL); isSafeEmailHref(dl) {
				linkHTML = fmt.Sprintf(` &middot; <a href="%s" style="color:%s;text-decoration:underline;font-weight:500;">Download</a>`,
					html.EscapeString(dl),
					html.EscapeString(accent),
				)
			}
			fmt.Fprintf(&hb,
				`<tr><td style="padding:9px 14px;border-bottom:1px solid #f4f4f5;font-size:13px;color:#09090b;font-weight:500;">%s</td><td align="right" style="padding:9px 14px;border-bottom:1px solid #f4f4f5;font-size:12px;color:#71717a;white-space:nowrap;">%s%s</td></tr>`,
				html.EscapeString(name),
				html.EscapeString(domain.FormatBytes(a.Size)),
				linkHTML,
			)
		}
		hb.WriteString(`</table></div>`)
	}

	if safeDetail := strings.TrimSpace(detailURL); isSafeEmailHref(safeDetail) {
		fmt.Fprintf(&hb,
			`<div style="margin:20px 0 0;"><a href="%s" style="display:inline-block;padding:9px 16px;border-radius:8px;background:%s;color:#ffffff;font-size:13px;font-weight:500;text-decoration:none;">Inspect Delivery</a></div>`,
			html.EscapeString(safeDetail),
			html.EscapeString(accent),
		)
	}

	fullHTML := fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>%s</title>
</head>
<body style="margin:0;padding:0;background-color:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;">
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="background-color:#f4f4f5;padding:32px 16px;">
<tr><td align="center">
<table role="presentation" width="600" cellpadding="0" cellspacing="0" style="max-width:600px;width:100%%;background-color:#ffffff;border:1px solid #e4e4e7;border-radius:12px;overflow:hidden;">
<tr><td style="padding:20px 28px 16px;border-bottom:1px solid #f4f4f5;"><span style="font-size:14px;font-weight:600;color:#09090b;">%s</span></td></tr>
<tr><td style="padding:24px 28px;">%s</td></tr>
<tr><td style="padding:16px 28px;background-color:#fafafa;border-top:1px solid #f4f4f5;font-size:12px;color:#71717a;">%s</td></tr>
</table>
</td></tr>
</table>
</body>
</html>`,
		html.EscapeString(subject),
		html.EscapeString(productName),
		hb.String(),
		html.EscapeString(footer),
	)

	return composer.RenderOutput{
		Subject: subject,
		Text:    strings.TrimSpace(tb.String()),
		HTML:    fullHTML,
	}
}

func isSafeEmailHref(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(s, "/d/")
}

func computeBackoff(rp domain.RetryPolicy, attempt int) time.Duration {
	base := rp.BaseSeconds
	if base <= 0 {
		base = 15
	}
	mult := rp.Multiplier
	if mult <= 1 {
		mult = 2
	}
	maxSec := rp.MaxSeconds
	if maxSec <= 0 {
		maxSec = 1800
	}
	exp := base * math.Pow(mult, float64(max(attempt-1, 0)))
	if exp > maxSec {
		exp = maxSec
	}
	if rp.Jitter > 0 {
		factor := 1.0 - rp.Jitter + (rand.Float64() * 2 * rp.Jitter) //nolint:gosec // backoff jitter does not require CSPRNG
		exp *= factor
	}
	if exp < 1 {
		exp = 1
	}
	return time.Duration(exp * float64(time.Second))
}
