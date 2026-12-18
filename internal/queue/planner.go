package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"mime"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/blob"
	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/metrics"
	"github.com/T4HD3R/watchpost/internal/notify"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
	"github.com/T4HD3R/watchpost/internal/watcher"
)

// ManualOverrides allows operators and HTTP ingest callers to override target parameters for a run.
type ManualOverrides struct {
	Recipients           []string
	URLOverride          string
	Variables            map[string]any
	DryRun               bool
	IdempotencyKey       string
	RequestOrigin        string
	PreloadedAttachments []domain.AttachmentRecord
}

// Planner expands a triggered Rule into 1..N frozen DeliveryPlan records, materializes CAS blobs
// at enqueue time, partitions Two-Stage Store -> Notify pipelines, and mints built-in /d/{token} links.
type Planner struct {
	store              *store.Store
	registry           *channels.Registry
	metrics            *metrics.Metrics
	blobStore          *blob.Store
	attachments        *watcher.AttachmentResolver
	sandbox            *security.PathSandbox
	webOrigin          string
	signedDownloadTTL  time.Duration
	maxAttachmentBytes int64
	defaultMaxAttempt  int
	defaultTimezone    string
	clock              domain.Clock
	onEnqueued         func()
	onDeliveryTerminal func(ctx context.Context, ev notify.TerminalEvent)
}

func NewPlanner(st *store.Store, reg *channels.Registry, defaultMaxAttempts int, clock domain.Clock, onEnqueued func()) *Planner {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	if defaultMaxAttempts <= 0 {
		defaultMaxAttempts = 5
	}
	return &Planner{
		store:              st,
		registry:           reg,
		defaultMaxAttempt:  defaultMaxAttempts,
		defaultTimezone:    "UTC",
		signedDownloadTTL:  168 * time.Hour,
		maxAttachmentBytes: 25 << 20,
		clock:              clock,
		onEnqueued:         onEnqueued,
	}
}

func (p *Planner) SetMetrics(m *metrics.Metrics) {
	p.metrics = m
}

// SetDefaultTimezone configures the fallback IANA timezone used when a rule does not specify one.
func (p *Planner) SetDefaultTimezone(tz string) {
	if trimmed := strings.TrimSpace(tz); trimmed != "" {
		p.defaultTimezone = trimmed
	}
}

// SetOnDeliveryTerminal registers the callback invoked when a delivery settles terminally at enqueue time
// (such as a scheduled rule failing permanent attachment resolution).
func (p *Planner) SetOnDeliveryTerminal(fn func(ctx context.Context, ev notify.TerminalEvent)) {
	p.onDeliveryTerminal = fn
}

func (p *Planner) effectiveRuleTimezone(ruleTZ string) string {
	if trimmed := strings.TrimSpace(ruleTZ); trimmed != "" {
		return trimmed
	}
	if p.defaultTimezone != "" {
		return p.defaultTimezone
	}
	return "UTC"
}

// SetBlobVault wires the CAS Blob Vault, AttachmentResolver, PathSandbox, and signed-download settings
// for enqueue-time snapshot materialization and built-in /d/{token} link minting.
func (p *Planner) SetBlobVault(
	blobStore *blob.Store,
	attachments *watcher.AttachmentResolver,
	sandbox *security.PathSandbox,
	webOrigin string,
	signedDownloadTTL time.Duration,
	maxAttachmentBytes int64,
) {
	p.blobStore = blobStore
	p.attachments = attachments
	p.sandbox = sandbox
	p.webOrigin = strings.TrimRight(strings.TrimSpace(webOrigin), "/")
	if signedDownloadTTL > 0 {
		p.signedDownloadTTL = signedDownloadTTL
	}
	if maxAttachmentBytes > 0 {
		p.maxAttachmentBytes = maxAttachmentBytes
	}
}

// PlanForFile matches all enabled file_change rules bound to src and fans out deliveries.
func (p *Planner) PlanForFile(ctx context.Context, src domain.WatchSource, fileCtx domain.FileContext) ([]string, int, error) {
	rules, err := p.store.ListEnabledRulesByWatchSource(ctx, src.ID)
	if err != nil {
		return nil, 0, err
	}

	var matchedIDs []string
	totalCreated := 0
	now := p.clock.Now()

	for _, rule := range rules {
		tz := p.effectiveRuleTimezone(rule.Timezone)
		ok, matchErr := watcher.MatchRulePatternAt(rule.PathPattern, fileCtx.RelativePath, now, tz)
		if matchErr != nil || !ok {
			continue
		}
		matchedIDs = append(matchedIDs, rule.ID)
		deliveries, err := p.EnqueueRule(ctx, rule, domain.TriggerFileChange, &fileCtx, nil, time.Time{})
		if err != nil {
			return matchedIDs, totalCreated, err
		}
		totalCreated += len(deliveries)
	}
	return matchedIDs, totalCreated, nil
}

// PlanForSchedule enqueues deliveries for a due cron rule slot.
func (p *Planner) PlanForSchedule(ctx context.Context, rule domain.Rule, slot time.Time) ([]domain.Delivery, error) {
	return p.EnqueueRule(ctx, rule, domain.TriggerSchedule, nil, nil, slot)
}

type preparedAction struct {
	action domain.RuleAction
	ch     domain.Channel
}

// EnqueueRule fans out across every enabled action on rule, materializes CAS blobs at enqueue time,
// partitions Stage 1 Storage -> Stage 2 Notification when both exist, and atomically freezes
// deliveries + delivery_blobs + signed_downloads in SQLite.
func (p *Planner) EnqueueRule(
	ctx context.Context,
	rule domain.Rule,
	trigger domain.TriggerKind,
	fileCtx *domain.FileContext,
	overrides *ManualOverrides,
	scheduleSlot time.Time,
) ([]domain.Delivery, error) {
	now := p.clock.Now()

	// For schedule rules bound to a WatchSource, expose its root path so relative attachment patterns resolve cleanly.
	resolveFileCtx := fileCtx
	if resolveFileCtx == nil && rule.WatchSourceID != nil && *rule.WatchSourceID != "" {
		if src, err := p.store.GetWatchSource(ctx, *rule.WatchSourceID); err == nil && src.Path != "" {
			resolveFileCtx = &domain.FileContext{Root: src.Path}
		}
	}

	// Collect enabled actions and detect whether Two-Stage Store -> Notify applies.
	var storageActions []preparedAction
	var notifyActions []preparedAction
	for _, action := range rule.Actions {
		if !action.Enabled {
			continue
		}
		ch, err := p.store.GetChannel(ctx, action.ChannelID)
		if err != nil {
			return nil, err
		}
		pa := preparedAction{action: action, ch: ch}
		if ch.Category == domain.CategoryStorage {
			storageActions = append(storageActions, pa)
		} else {
			notifyActions = append(notifyActions, pa)
		}
	}

	if len(storageActions) == 0 && len(notifyActions) == 0 {
		return nil, nil
	}

	twoStage := len(storageActions) > 0 && len(notifyActions) > 0
	pipelineGroupID := ""
	if twoStage {
		pipelineGroupID = domain.NewID("grp")
	}

	// Order Stage 1 (Storage) before Stage 2 (Notification) so Stage 2 can reference primaryStage1ID.
	ordered := make([]preparedAction, 0, len(storageActions)+len(notifyActions))
	ordered = append(ordered, storageActions...)
	ordered = append(ordered, notifyActions...)

	// Deduplicate triggering file materialization across all actions in this fan-out (1 physical CAS blob).
	var triggeredBlobRecord *domain.AttachmentRecord
	materializeTriggeredFile := func() (*domain.AttachmentRecord, error) {
		if triggeredBlobRecord != nil {
			cp := *triggeredBlobRecord
			return &cp, nil
		}
		if fileCtx == nil || fileCtx.Path == "" || p.blobStore == nil {
			return nil, nil
		}
		meta, err := p.blobStore.PutFile(ctx, p.sandbox, fileCtx.Path)
		if err != nil {
			return nil, err
		}
		ct := mime.TypeByExtension(filepath.Ext(fileCtx.Name))
		if ct == "" {
			ct = "application/octet-stream"
		}
		rec := domain.AttachmentRecord{
			SourcePath:    fileCtx.Path,
			SourceName:    fileCtx.Name,
			DeliveredName: fileCtx.Name,
			SnapshotPath:  meta.AbsPath,
			BlobSHA256:    meta.SHA256,
			Size:          meta.Size,
			SHA256:        meta.SHA256,
			ContentType:   ct,
		}
		triggeredBlobRecord = &rec
		cp := rec
		return &cp, nil
	}

	// Deduplicate ResolveToBlobs across actions sharing identical frozen AttachmentRules within one EnqueueRule.
	type resolvedAttachmentsEntry struct {
		records []domain.AttachmentRecord
		err     error
	}
	resolvedRulesCache := make(map[string]resolvedAttachmentsEntry)

	effectiveOrigin := p.webOrigin
	if effectiveOrigin == "" && overrides != nil && isValidHTTPOrigin(overrides.RequestOrigin) {
		effectiveOrigin = strings.TrimRight(strings.TrimSpace(overrides.RequestOrigin), "/")
	}

	ruleTZ := p.effectiveRuleTimezone(rule.Timezone)

	created := make([]domain.Delivery, 0, len(ordered))
	var primaryStage1ID string
	var primaryStage1Status domain.DeliveryStatus
	var primaryStage1Atts []domain.AttachmentRecord
	hasPendingReady := false

	for _, pa := range ordered {
		action := pa.action
		ch := pa.ch

		var tplSnap *domain.ContentTemplate
		if action.TemplateID != nil && *action.TemplateID != "" {
			tpl, tplErr := p.store.GetTemplate(ctx, *action.TemplateID)
			if tplErr == nil {
				tplSnap = &tpl
			}
		}

		targetCfg := maps.Clone(action.TargetConfig)
		if targetCfg == nil {
			targetCfg = map[string]any{}
		}
		vars := maps.Clone(rule.Variables)
		if vars == nil {
			vars = map[string]any{}
		}
		if overrides != nil {
			if len(overrides.Recipients) > 0 {
				targetCfg["to"] = overrides.Recipients
			}
			if overrides.URLOverride != "" {
				targetCfg["url_override"] = overrides.URLOverride
			}
			for k, v := range overrides.Variables {
				vars[k] = v
			}
		}

		// Freeze date placeholders inside attachment patterns at enqueue time (in the rule's timezone).
		frozenRules := make([]domain.AttachmentRule, 0, len(action.AttachmentRules))
		var permanentAttachErr *domain.AppError
		for _, ar := range action.AttachmentRules {
			expanded, expErr := watcher.ExpandDatePlaceholders(ar.Pattern, now, ruleTZ)
			if expErr != nil {
				if trigger == domain.TriggerSchedule {
					if appErr, isApp := domain.AsAppError(expErr); isApp && !appErr.Retryable {
						permanentAttachErr = appErr
						break
					}
				}
				return created, expErr
			}
			ar.Pattern = expanded
			frozenRules = append(frozenRules, ar)
		}

		// Materialize attachments into CAS Blob Vault at enqueue time.
		var materializedAtts []domain.AttachmentRecord
		if permanentAttachErr == nil {
			switch {
			case overrides != nil && len(overrides.PreloadedAttachments) > 0:
				// Respect attach_triggered_file: false on /ingest, and apply action rename rules when present.
				if shouldAttachTriggeredFile(targetCfg) || len(frozenRules) > 0 {
					materializedAtts = applyPreloadedRenames(overrides.PreloadedAttachments, frozenRules, now, ruleTZ)
				}
			case len(frozenRules) > 0 && p.attachments != nil && p.blobStore != nil:
				cacheKeyBytes, _ := json.Marshal(frozenRules)
				cacheKey := string(cacheKeyBytes)
				entry, ok := resolvedRulesCache[cacheKey]
				if !ok {
					resOut, attErr := p.attachments.ResolveToBlobs(ctx, p.blobStore, frozenRules, resolveFileCtx, ruleTZ, 0)
					entry = resolvedAttachmentsEntry{records: resOut.Records, err: attErr}
					resolvedRulesCache[cacheKey] = entry
				}
				if entry.err != nil {
					if trigger == domain.TriggerSchedule {
						if appErr, isApp := domain.AsAppError(entry.err); isApp && !appErr.Retryable {
							permanentAttachErr = appErr
						} else {
							return created, entry.err
						}
					} else {
						return created, entry.err
					}
				} else {
					materializedAtts = append([]domain.AttachmentRecord(nil), entry.records...)
				}
			case len(frozenRules) == 0 && fileCtx != nil && fileCtx.Path != "" && shouldAttachTriggeredFile(targetCfg):
				rec, matErr := materializeTriggeredFile()
				if matErr != nil {
					return created, matErr
				}
				if rec != nil {
					materializedAtts = []domain.AttachmentRecord{*rec}
				}
			}
		}

		// Stage partitioning:
		// - Case A (twoStage): Storage = Stage 1 (pending), Notification = Stage 2 (staged, depends_on_id = primaryStage1ID).
		//   If Stage 1 already succeeded on an idempotent retry, release Stage 2 directly as pending with Stage 1 links.
		//   If Stage 1 already failed/canceled on an idempotent retry (or failed attachment resolution), mark Stage 2 failed with ERR_STAGE_DEPENDENCY_FAILED.
		// - Case B (no Storage): Stage 1 (pending); mint built-in /d/{token} download URLs when applicable.
		stage := 1
		status := domain.DeliveryPending
		var dependsOnID *string
		lastErrCode := ""
		lastErrMsg := ""
		var completedAt *time.Time

		if permanentAttachErr != nil {
			status = domain.DeliveryFailed
			lastErrCode = permanentAttachErr.Code
			lastErrMsg = permanentAttachErr.Message
			doneAt := now
			completedAt = &doneAt
			if twoStage && ch.Category != domain.CategoryStorage {
				stage = 2
				if primaryStage1ID != "" {
					dep := primaryStage1ID
					dependsOnID = &dep
				}
			}
		} else if twoStage && ch.Category != domain.CategoryStorage {
			stage = 2
			if primaryStage1ID != "" {
				dep := primaryStage1ID
				dependsOnID = &dep
			}
			switch primaryStage1Status {
			case domain.DeliverySucceeded:
				status = domain.DeliveryPending
				materializedAtts = injectStage1Links(materializedAtts, primaryStage1Atts)
			case domain.DeliveryFailed, domain.DeliveryCanceled:
				status = domain.DeliveryFailed
				lastErrCode = domain.ErrCodeStageDependencyFailed
				lastErrMsg = "Upstream stage 1 storage delivery failed"
				doneAt := now
				completedAt = &doneAt
			case domain.DeliveryPending, domain.DeliveryRunning, domain.DeliveryStaged, "":
				status = domain.DeliveryStaged
			}
		}

		var signedDownloads []domain.SignedDownload
		if status == domain.DeliveryPending && !twoStage && len(materializedAtts) > 0 {
			var totalBytes int64
			for _, a := range materializedAtts {
				totalBytes += a.Size
			}
			chMaxEmailBytes := resolveChannelMaxAttachmentBytes(ch, p.maxAttachmentBytes)
			if shouldMintBuiltInDownloadLink(ch, targetCfg, totalBytes, chMaxEmailBytes) {
				ttl := p.signedDownloadTTL
				if ttl <= 0 {
					ttl = 168 * time.Hour
				}
				exp := now.Add(ttl)
				for i := range materializedAtts {
					if materializedAtts[i].BlobSHA256 == "" || materializedAtts[i].DownloadURL != "" {
						continue
					}
					rawTok, tokErr := security.GenerateOpaqueToken("wpd_")
					if tokErr != nil {
						return created, tokErr
					}
					materializedAtts[i].DownloadURL = buildSignedDownloadURL(effectiveOrigin, rawTok)
					signedDownloads = append(signedDownloads, domain.SignedDownload{
						TokenHash:   security.HashToken(rawTok),
						BlobSHA256:  materializedAtts[i].BlobSHA256,
						Filename:    materializedAtts[i].DeliveredName,
						ContentType: materializedAtts[i].ContentType,
						Size:        materializedAtts[i].Size,
						ExpiresAt:   exp,
					})
				}
			}
		}

		var deliveryBlobs []domain.DeliveryBlob
		for _, a := range materializedAtts {
			if a.BlobSHA256 == "" {
				continue
			}
			deliveryBlobs = append(deliveryBlobs, domain.DeliveryBlob{
				SHA256:        a.BlobSHA256,
				SourceName:    a.SourceName,
				DeliveredName: a.DeliveredName,
				ContentType:   a.ContentType,
				Size:          a.Size,
			})
		}

		rp := defaultRetryPolicy(p.defaultMaxAttempt)
		if action.RetryPolicy != nil {
			rp = mergeRetryPolicy(rp, *action.RetryPolicy)
		}

		plan := domain.DeliveryPlan{
			SchemaVersion:     1,
			RuleID:            rule.ID,
			RuleName:          rule.Name,
			ActionID:          action.ID,
			ActionName:        action.Name,
			TriggerKind:       trigger,
			Timezone:          ruleTZ,
			ChannelID:         ch.ID,
			ChannelName:       ch.Name,
			ChannelCategory:   ch.Category,
			ChannelDriver:     ch.Driver,
			FallbackChannelID: action.FallbackChannelID,
			TemplateSnapshot:  tplSnap,
			TargetConfig:      targetCfg,
			AttachmentRules:   frozenRules,
			Variables:         vars,
			File:              fileCtx,
			RetryPolicy:       rp,
			PlannedAt:         now,
		}

		idemKey := buildIdempotencyKey(rule.ID, action.ID, trigger, fileCtx, scheduleSlot, overrides)
		ruleID := rule.ID
		actionID := action.ID
		chID := ch.ID
		dryRun := overrides != nil && overrides.DryRun

		dlv, wasCreated, err := p.store.EnqueueDeliveryWithBlobs(ctx, domain.Delivery{
			RuleID:          &ruleID,
			ActionID:        &actionID,
			ChannelID:       &chID,
			ChannelCategory: ch.Category,
			ChannelDriver:   ch.Driver,
			ChannelName:     ch.Name,
			TriggerKind:     trigger,
			IdempotencyKey:  idemKey,
			Status:          status,
			Stage:           stage,
			PipelineGroupID: pipelineGroupID,
			DependsOnID:     dependsOnID,
			Priority:        rule.Priority,
			DryRun:          dryRun,
			Plan:            plan,
			Attachments:     materializedAtts,
			LastErrorCode:   lastErrCode,
			LastErrorMsg:    lastErrMsg,
			MaxAttempts:     rp.MaxAttempts,
			NextAttemptAt:   now,
			CompletedAt:     completedAt,
		}, deliveryBlobs, signedDownloads)
		if err != nil {
			return created, err
		}

		if twoStage && ch.Category == domain.CategoryStorage && primaryStage1ID == "" {
			primaryStage1ID = dlv.ID
			primaryStage1Status = dlv.Status
			primaryStage1Atts = dlv.Attachments
		}

		if wasCreated {
			created = append(created, dlv)
			if status == domain.DeliveryPending {
				hasPendingReady = true
			}
			p.metrics.RecordEnqueued(string(trigger), string(ch.Category), string(ch.Driver))
			if status == domain.DeliveryFailed {
				p.metrics.RecordCompleted("failed", string(ch.Category), string(ch.Driver), dryRun, 0)
				if p.onDeliveryTerminal != nil {
					p.onDeliveryTerminal(ctx, notify.TerminalEvent{
						Delivery:      dlv,
						ChannelID:     ch.ID,
						ChannelName:   ch.Name,
						ChannelDriver: ch.Driver,
						Status:        domain.DeliveryFailed,
						ErrorCode:     lastErrCode,
						ErrorMessage:  lastErrMsg,
						DryRun:        dryRun,
					})
				}
			}
		}
	}

	if hasPendingReady && p.onEnqueued != nil {
		p.onEnqueued()
	}
	return created, nil
}

func applyPreloadedRenames(preloaded []domain.AttachmentRecord, rules []domain.AttachmentRule, now time.Time, tz string) []domain.AttachmentRecord {
	out := make([]domain.AttachmentRecord, len(preloaded))
	for i, a := range preloaded {
		cp := a
		for _, r := range rules {
			if r.RenamePattern != "" {
				if renamed, err := watcher.RenameFilename(cp.SourceName, r.RenamePattern, r.RenameReplace, now, tz); err == nil && renamed != "" {
					cp.DeliveredName = renamed
					break
				}
			}
		}
		out[i] = cp
	}
	return out
}

func injectStage1Links(stage2Atts, stage1Atts []domain.AttachmentRecord) []domain.AttachmentRecord {
	if len(stage1Atts) == 0 {
		return stage2Atts
	}
	if len(stage2Atts) == 0 {
		out := make([]domain.AttachmentRecord, 0, len(stage1Atts))
		for _, s1 := range stage1Atts {
			if s1.DownloadURL == "" {
				continue
			}
			out = append(out, domain.AttachmentRecord{
				SourceName:    s1.SourceName,
				DeliveredName: s1.DeliveredName,
				Size:          s1.Size,
				SHA256:        s1.SHA256,
				BlobSHA256:    s1.BlobSHA256,
				ContentType:   s1.ContentType,
				DownloadURL:   s1.DownloadURL,
				LinkOnly:      true,
			})
		}
		return out
	}
	for i := range stage2Atts {
		if stage2Atts[i].DownloadURL != "" {
			continue
		}
		for _, s1 := range stage1Atts {
			if s1.DownloadURL == "" {
				continue
			}
			if (stage2Atts[i].DeliveredName != "" && stage2Atts[i].DeliveredName == s1.DeliveredName) ||
				(stage2Atts[i].BlobSHA256 != "" && stage2Atts[i].BlobSHA256 == s1.BlobSHA256) ||
				(stage2Atts[i].SourceName != "" && stage2Atts[i].SourceName == s1.SourceName) {
				stage2Atts[i].DownloadURL = s1.DownloadURL
				break
			}
		}
	}
	return stage2Atts
}

func resolveChannelMaxAttachmentBytes(ch domain.Channel, fallback int64) int64 {
	if ch.Config != nil {
		if raw, ok := ch.Config["max_attachment_bytes"]; ok && raw != nil {
			switch n := raw.(type) {
			case int:
				if n > 0 {
					return int64(n)
				}
			case int64:
				if n > 0 {
					return n
				}
			case float64:
				if n > 0 {
					return int64(n)
				}
			case string:
				if parsed, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil && parsed > 0 {
					return parsed
				}
			}
		}
	}
	return fallback
}

// shouldAttachTriggeredFile defaults to true for file/API rules unless target_config["attach_triggered_file"] == false.
func shouldAttachTriggeredFile(targetCfg map[string]any) bool {
	if targetCfg == nil {
		return true
	}
	if v, ok := targetCfg["attach_triggered_file"]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return true
}

// shouldMintBuiltInDownloadLink decides whether to mint a built-in /d/{token} download URL:
// default true for Slack/Feishu/DingTalk, for Email when total attachment bytes > maxEmailBytes,
// or whenever target_config["include_download_link"] == true (unless explicitly set to false).
func shouldMintBuiltInDownloadLink(ch domain.Channel, targetCfg map[string]any, totalBytes, maxEmailBytes int64) bool {
	if ch.Category == domain.CategoryStorage {
		return false
	}
	if targetCfg != nil {
		if v, ok := targetCfg["include_download_link"]; ok {
			switch val := v.(type) {
			case bool:
				return val
			case string:
				if parsed, err := strconv.ParseBool(strings.TrimSpace(val)); err == nil {
					return parsed
				}
			}
		}
	}
	switch ch.Driver {
	case domain.DriverSlack, domain.DriverFeishu, domain.DriverDingTalk:
		return true
	default:
	}
	if ch.Category == domain.CategoryEmail && maxEmailBytes > 0 && totalBytes > maxEmailBytes {
		return true
	}
	return false
}

func buildSignedDownloadURL(webOrigin, rawToken string) string {
	if webOrigin == "" {
		return "/d/" + rawToken
	}
	return strings.TrimRight(webOrigin, "/") + "/d/" + rawToken
}

func isValidHTTPOrigin(raw string) bool {
	s := strings.TrimSpace(raw)
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

func buildIdempotencyKey(ruleID, actionID string, trigger domain.TriggerKind, fileCtx *domain.FileContext, slot time.Time, overrides *ManualOverrides) string {
	if overrides != nil && strings.TrimSpace(overrides.IdempotencyKey) != "" {
		return fmt.Sprintf("%s:%s:idem:%s", ruleID, actionID, strings.TrimSpace(overrides.IdempotencyKey))
	}
	switch trigger {
	case domain.TriggerFileChange:
		if fileCtx != nil {
			return fmt.Sprintf("%s:%s:file:%s:%d", ruleID, actionID, fileCtx.SHA256, fileCtx.ModTime.Unix())
		}
		return fmt.Sprintf("%s:%s:file:%s", ruleID, actionID, domain.NewID("f"))
	case domain.TriggerSchedule:
		return fmt.Sprintf("%s:%s:cron:%s", ruleID, actionID, slot.UTC().Format("20060102T1504"))
	default:
		return fmt.Sprintf("%s:%s:manual:%s", ruleID, actionID, domain.NewID("m"))
	}
}

func defaultRetryPolicy(maxAttempts int) domain.RetryPolicy {
	return domain.RetryPolicy{
		MaxAttempts: maxAttempts,
		BaseSeconds: 15,
		Multiplier:  2.0,
		MaxSeconds:  1800,
		Jitter:      0.25,
	}
}

func mergeRetryPolicy(base, override domain.RetryPolicy) domain.RetryPolicy {
	if override.MaxAttempts > 0 {
		base.MaxAttempts = override.MaxAttempts
	}
	if override.BaseSeconds > 0 {
		base.BaseSeconds = override.BaseSeconds
	}
	if override.Multiplier > 0 {
		base.Multiplier = override.Multiplier
	}
	if override.MaxSeconds > 0 {
		base.MaxSeconds = override.MaxSeconds
	}
	if override.Jitter > 0 {
		base.Jitter = override.Jitter
	}
	if override.FallbackAfter > 0 {
		base.FallbackAfter = override.FallbackAfter
	}
	return base
}
