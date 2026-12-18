package notify

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/metrics"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

const (
	SettingKey         = "notifications"
	DefaultDedupeSec   = 300
	dispatchTimeoutSec = 15
)

// TerminalEvent describes a terminal delivery outcome emitted by the WorkerPool.
type TerminalEvent struct {
	Delivery      domain.Delivery
	ChannelID     string
	ChannelName   string
	ChannelDriver domain.ChannelDriver
	Status        domain.DeliveryStatus // succeeded | failed
	ErrorCode     string
	ErrorMessage  string
	DryRun        bool
}

// Service fans out bypass status notifications directly to selected channels (never re-enqueuing
// into the delivery queue) with a configurable deduplication window (default 300s).
type Service struct {
	store           *store.Store
	registry        *channels.Registry
	cipher          *security.Cipher
	clock           domain.Clock
	logger          *slog.Logger
	metrics         *metrics.Metrics
	webOrigin       string
	defaultFromAddr string
	defaultFromName string

	mu     sync.Mutex
	dedupe map[string]time.Time
}

type Options struct {
	Store           *store.Store
	Registry        *channels.Registry
	Cipher          *security.Cipher
	Clock           domain.Clock
	Logger          *slog.Logger
	Metrics         *metrics.Metrics
	WebOrigin       string
	DefaultFromAddr string
	DefaultFromName string
}

func NewService(opts Options) *Service {
	if opts.Clock == nil {
		opts.Clock = domain.SystemClock{}
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Service{
		store:           opts.Store,
		registry:        opts.Registry,
		cipher:          opts.Cipher,
		clock:           opts.Clock,
		logger:          opts.Logger,
		metrics:         opts.Metrics,
		webOrigin:       strings.TrimRight(opts.WebOrigin, "/"),
		defaultFromAddr: opts.DefaultFromAddr,
		defaultFromName: opts.DefaultFromName,
		dedupe:          make(map[string]time.Time),
	}
}

func DefaultSettings() domain.NotificationSettings {
	return domain.NotificationSettings{
		Enabled:             false,
		ChannelIDs:          []string{},
		EmailRecipients:     []string{},
		OnDeliverySucceeded: false,
		OnDeliveryFailed:    true,
		OnRuleAutoPaused:    true,
		DedupeWindowSeconds: DefaultDedupeSec,
	}
}

func (s *Service) GetSettings(ctx context.Context) (domain.NotificationSettings, error) {
	def := DefaultSettings()
	raw, ok, err := s.store.GetAppSetting(ctx, SettingKey)
	if err != nil || !ok {
		return def, err
	}
	if b, ok := raw["enabled"].(bool); ok {
		def.Enabled = b
	}
	if list := toStrSlice(raw["channel_ids"]); list != nil {
		def.ChannelIDs = list
	}
	if list := toStrSlice(raw["email_recipients"]); list != nil {
		def.EmailRecipients = list
	}
	if b, ok := raw["on_delivery_succeeded"].(bool); ok {
		def.OnDeliverySucceeded = b
	}
	if b, ok := raw["on_delivery_failed"].(bool); ok {
		def.OnDeliveryFailed = b
	}
	if b, ok := raw["on_rule_auto_paused"].(bool); ok {
		def.OnRuleAutoPaused = b
	}
	if n, ok := raw["dedupe_window_seconds"].(float64); ok && int(n) >= 0 {
		def.DedupeWindowSeconds = int(n)
	}
	return def, nil
}

func (s *Service) SaveSettings(ctx context.Context, cfg domain.NotificationSettings) (domain.NotificationSettings, error) {
	if cfg.ChannelIDs == nil {
		cfg.ChannelIDs = []string{}
	}
	if cfg.EmailRecipients == nil {
		cfg.EmailRecipients = []string{}
	}
	if cfg.DedupeWindowSeconds < 0 {
		cfg.DedupeWindowSeconds = DefaultDedupeSec
	}
	err := s.store.SetAppSetting(ctx, SettingKey, map[string]any{
		"enabled":               cfg.Enabled,
		"channel_ids":           cfg.ChannelIDs,
		"email_recipients":      cfg.EmailRecipients,
		"on_delivery_succeeded": cfg.OnDeliverySucceeded,
		"on_delivery_failed":    cfg.OnDeliveryFailed,
		"on_rule_auto_paused":   cfg.OnRuleAutoPaused,
		"dedupe_window_seconds": cfg.DedupeWindowSeconds,
	})
	return cfg, err
}

// NotifyDeliveryTerminal dispatches a bypass alert when a delivery reaches succeeded or failed.
func (s *Service) NotifyDeliveryTerminal(ctx context.Context, ev TerminalEvent) {
	if ev.DryRun {
		return
	}
	cfg, err := s.GetSettings(ctx)
	if err != nil || !cfg.Enabled || len(cfg.ChannelIDs) == 0 {
		return
	}

	var eventName, tone, subject, body string
	switch ev.Status {
	case domain.DeliverySucceeded:
		if !cfg.OnDeliverySucceeded {
			return
		}
		eventName = "delivery.succeeded"
		tone = "success"
		subject = fmt.Sprintf("[Watchpost] Delivery Succeeded: %s", ev.Delivery.Plan.RuleName)
		body = fmt.Sprintf("Delivery `%s` succeeded via channel **%s** (%s).", ev.Delivery.ID, ev.ChannelName, ev.ChannelDriver)
	case domain.DeliveryFailed:
		if !cfg.OnDeliveryFailed {
			return
		}
		eventName = "delivery.failed"
		tone = "danger"
		subject = fmt.Sprintf("[Watchpost] Delivery Failed: %s", ev.Delivery.Plan.RuleName)
		body = fmt.Sprintf("Delivery `%s` failed terminally on channel **%s** (`%s`): %s",
			ev.Delivery.ID, ev.ChannelName, ev.ErrorCode, ev.ErrorMessage)
	default:
		return
	}

	detailURL := ""
	if s.webOrigin != "" {
		detailURL = fmt.Sprintf("%s/deliveries/%s", s.webOrigin, ev.Delivery.ID)
	}
	ruleID := ev.Delivery.Plan.RuleID
	dedupeBase := fmt.Sprintf("%s|%s|%s|%s", eventName, ruleID, ev.ChannelID, ev.ErrorCode)
	skipChID := ""
	if ev.Status == domain.DeliveryFailed {
		// Do not attempt to alert via the exact same channel that just failed.
		skipChID = ev.ChannelID
	}

	s.fanOut(ctx, cfg, eventName, dedupeBase, skipChID, tone, subject, body, detailURL, ev.Delivery.Plan.RuleID, ev.Delivery.Plan.RuleName)
}

// NotifyAutoPause dispatches a bypass alert when a rule trips auto-pause.
func (s *Service) NotifyAutoPause(ctx context.Context, tr store.AutoPauseTransition) {
	if !tr.Triggered {
		return
	}
	cfg, err := s.GetSettings(ctx)
	if err != nil || !cfg.Enabled || !cfg.OnRuleAutoPaused || len(cfg.ChannelIDs) == 0 {
		return
	}
	subject := fmt.Sprintf("[Watchpost] Rule Auto-Paused: %s", tr.RuleName)
	body := fmt.Sprintf("Rule **%s** was automatically paused after **%d/%d** consecutive failures. Pending deliveries canceled: **%d**. Last error: %s",
		tr.RuleName, tr.ConsecutiveFailures, tr.Threshold, tr.CanceledDeliveries, tr.Reason)
	detailURL := ""
	if s.webOrigin != "" {
		detailURL = fmt.Sprintf("%s/rules", s.webOrigin)
	}
	dedupeBase := fmt.Sprintf("rule.auto_paused|%s", tr.RuleID)
	s.fanOut(ctx, cfg, "rule.auto_paused", dedupeBase, "", "warning", subject, body, detailURL, tr.RuleID, tr.RuleName)
}

func (s *Service) fanOut(
	ctx context.Context,
	cfg domain.NotificationSettings,
	eventName string,
	dedupeBase string,
	skipChannelID string,
	tone string,
	subject string,
	body string,
	detailURL string,
	ruleID string,
	ruleName string,
) {
	window := time.Duration(cfg.DedupeWindowSeconds) * time.Second
	now := s.clock.Now()

	for _, targetChID := range cfg.ChannelIDs {
		if targetChID == "" || targetChID == skipChannelID {
			continue
		}
		ch, err := s.store.GetChannel(ctx, targetChID)
		if err != nil || !ch.Enabled {
			continue
		}
		drv, ok := s.registry.Get(ch.Driver)
		if !ok {
			continue
		}
		// Storage channels (S3) are not status notification sinks.
		if ch.Category == domain.CategoryStorage {
			continue
		}

		dedupeKey := dedupeBase + "|" + ch.ID
		if !s.allowAndMark(dedupeKey, now, window) {
			s.metrics.RecordStatusNotification(eventName, string(ch.Driver), "deduped")
			continue
		}

		decCfg, decErr := s.cipher.DecryptConfig(ch.Config, drv.SecretFields())
		if decErr != nil {
			s.logger.Warn("bypass status notification failed to decrypt channel", "channel_id", ch.ID, "err", decErr)
			s.metrics.RecordStatusNotification(eventName, string(ch.Driver), "failed")
			continue
		}

		targetCfg := map[string]any{
			"tone":           tone,
			"summary_fields": []string{"rule", "run_at"},
		}
		if ch.Category == domain.CategoryEmail && len(cfg.EmailRecipients) > 0 {
			targetCfg["to"] = cfg.EmailRecipients
		}

		syntheticID := domain.NewID("ntf")
		sendCtx, cancel := context.WithTimeout(ctx, dispatchTimeoutSec*time.Second)
		_, sendErr := drv.Send(sendCtx, channels.SendRequest{
			Delivery: domain.Delivery{
				ID: syntheticID,
				Plan: domain.DeliveryPlan{
					SchemaVersion:   1,
					RuleID:          ruleID,
					RuleName:        ruleName,
					ActionID:        "status_notify",
					ActionName:      eventName,
					TriggerKind:     domain.TriggerManual,
					Timezone:        "UTC",
					ChannelID:       ch.ID,
					ChannelName:     ch.Name,
					ChannelCategory: ch.Category,
					ChannelDriver:   ch.Driver,
					TargetConfig:    targetCfg,
					Variables:       map[string]any{"event": eventName},
					PlannedAt:       now,
				},
			},
			AttemptNumber:   1,
			Channel:         ch,
			DecryptedConfig: decCfg,
			Rendered: composer.RenderOutput{
				Subject: subject,
				Text:    body,
				HTML:    fmt.Sprintf("<p>%s</p>", body),
			},
			DetailURL:   detailURL,
			FromAddress: s.defaultFromAddr,
			FromName:    s.defaultFromName,
		})
		cancel()

		if sendErr != nil {
			s.logger.Warn("bypass status notification send failed",
				"event", eventName, "channel_id", ch.ID, "driver", ch.Driver, "err", sendErr)
			s.metrics.RecordStatusNotification(eventName, string(ch.Driver), "failed")
			continue
		}
		s.metrics.RecordStatusNotification(eventName, string(ch.Driver), "sent")
	}
}

func (s *Service) allowAndMark(key string, now time.Time, window time.Duration) bool {
	if window <= 0 {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	// Prune stale entries opportunistically to keep memory bounded.
	if len(s.dedupe) > 512 {
		for k, ts := range s.dedupe {
			if now.Sub(ts) >= window {
				delete(s.dedupe, k)
			}
		}
	}

	if last, exists := s.dedupe[key]; exists && now.Sub(last) < window {
		return false
	}
	s.dedupe[key] = now
	return true
}

func toStrSlice(v any) []string {
	if v == nil {
		return nil
	}
	switch arr := v.(type) {
	case []string:
		return arr
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}
