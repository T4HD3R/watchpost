package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/robfig/cron/v3"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/store"
)

var standardParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// ValidateCron validates a standard 5-field cron expression and IANA timezone, returning next N run times in UTC.
func ValidateCron(expr, tz string, from time.Time, count int) ([]time.Time, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return nil, domain.ValidationError("cron_expression must not be empty", map[string]any{"field": "cron_expression"})
	}
	sched, err := standardParser.Parse(trimmed)
	if err != nil {
		return nil, domain.ValidationError("invalid 5-field cron expression", map[string]any{"cron_expression": trimmed}).WithCause(err)
	}
	loc, err := loadTimezone(tz)
	if err != nil {
		return nil, err
	}
	if count <= 0 {
		count = 5
	}
	cur := from.In(loc)
	runs := make([]time.Time, 0, count)
	for range count {
		next := sched.Next(cur)
		runs = append(runs, next.UTC())
		cur = next
	}
	return runs, nil
}

// NextRun computes the next UTC fire time strictly after ref in the rule's timezone.
func NextRun(expr, tz string, ref time.Time) (time.Time, error) {
	runs, err := ValidateCron(expr, tz, ref, 1)
	if err != nil {
		return time.Time{}, err
	}
	return runs[0], nil
}

func loadTimezone(tz string) (*time.Location, error) {
	if strings.TrimSpace(tz) == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(strings.TrimSpace(tz))
	if err != nil {
		return nil, domain.ValidationError(fmt.Sprintf("invalid IANA timezone %q", tz), map[string]any{"timezone": tz}).WithCause(err)
	}
	return loc, nil
}

// ScheduleTriggerFunc is invoked when a scheduled rule reaches its due slot.
type ScheduleTriggerFunc func(ctx context.Context, rule domain.Rule, slot time.Time) error

const transientRetryGuard = 15 * time.Second

// Service periodically scans enabled schedule rules and triggers due slots.
// On prolonged downtime, it fires only the most recent missed slot (avoiding report floods).
type Service struct {
	store    *store.Store
	clock    domain.Clock
	logger   *slog.Logger
	onDue    ScheduleTriggerFunc
	interval time.Duration

	retryMu    sync.Mutex
	retryAfter map[string]time.Time
}

func NewService(st *store.Store, clock domain.Clock, logger *slog.Logger, onDue ScheduleTriggerFunc) *Service {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:      st,
		clock:      clock,
		logger:     logger,
		onDue:      onDue,
		interval:   15 * time.Second,
		retryAfter: make(map[string]time.Time),
	}
}

func (s *Service) Run(ctx context.Context) error {
	s.Tick(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.Tick(ctx)
		}
	}
}

func (s *Service) Tick(ctx context.Context) {
	rules, err := s.store.ListRules(ctx, string(domain.TriggerSchedule), true)
	if err != nil {
		s.logger.Warn("scheduler failed to list rules", "err", err)
		return
	}
	now := s.clock.Now()
	for _, rule := range rules {
		if strings.TrimSpace(rule.CronExpression) == "" {
			continue
		}
		if rule.NextRunAt == nil {
			next, calcErr := NextRun(rule.CronExpression, rule.Timezone, now)
			if calcErr != nil {
				s.logger.Warn("invalid schedule rule cron", "rule_id", rule.ID, "err", calcErr)
				continue
			}
			_ = s.store.UpdateRuleNextRun(ctx, rule.ID, &next)
			continue
		}
		if rule.NextRunAt.After(now) {
			continue
		}
		s.retryMu.Lock()
		guardUntil := s.retryAfter[rule.ID]
		s.retryMu.Unlock()
		if !guardUntil.IsZero() && now.Before(guardUntil) {
			continue
		}

		// Catch up at most the latest missed slot, advancing next_run_at past now ONLY after onDue succeeds.
		dueSlot := *rule.NextRunAt
		next, calcErr := NextRun(rule.CronExpression, rule.Timezone, now)
		if calcErr != nil {
			s.logger.Warn("failed to compute next cron slot", "rule_id", rule.ID, "err", calcErr)
			continue
		}
		if s.onDue != nil {
			if triggerErr := s.onDue(ctx, rule, dueSlot); triggerErr != nil {
				if appErr, ok := domain.AsAppError(triggerErr); ok && !appErr.Retryable {
					s.logger.Error("scheduled rule trigger failed permanently; advancing next_run_at",
						"rule_id", rule.ID, "code", appErr.Code, "err", triggerErr)
					s.retryMu.Lock()
					delete(s.retryAfter, rule.ID)
					s.retryMu.Unlock()
					_ = s.store.UpdateRuleNextRun(ctx, rule.ID, &next)
					continue
				}
				s.logger.Error("scheduled rule trigger failed; keeping next_run_at for retry", "rule_id", rule.ID, "err", triggerErr)
				s.retryMu.Lock()
				s.retryAfter[rule.ID] = now.Add(transientRetryGuard)
				s.retryMu.Unlock()
				continue
			}
		}
		s.retryMu.Lock()
		delete(s.retryAfter, rule.ID)
		s.retryMu.Unlock()
		_ = s.store.UpdateRuleNextRun(ctx, rule.ID, &next)
	}
}
