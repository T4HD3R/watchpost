package channels

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

// SendRequest contains all resolved inputs needed by a ChannelDriver to perform one delivery attempt.
type SendRequest struct {
	Delivery        domain.Delivery
	AttemptNumber   int
	Channel         domain.Channel
	DecryptedConfig map[string]any
	Rendered        composer.RenderOutput
	Attachments     []domain.AttachmentRecord
	DryRun          bool
	FromAddress     string
	FromName        string
	DetailURL       string
}

// SendResult captures external receipts and safe audit previews returned by a ChannelDriver.
type SendResult struct {
	ExternalID      string
	RequestPreview  string
	ResponseSummary map[string]any
	ArtifactURLs    map[string]string
	RenderedBody    string // Optional override when driver modifies body (e.g. >25 MiB download-link callout)
}

// Driver is the unified plugin contract implemented by every outbound channel (Email, Webhook, IM, S3).
type Driver interface {
	Kind() domain.ChannelDriver
	Category() domain.ChannelCategory
	SecretFields() []string
	ValidateConfig(cfg map[string]any) error
	Test(ctx context.Context, ch domain.Channel, decryptedCfg map[string]any) (map[string]any, error)
	Send(ctx context.Context, req SendRequest) (SendResult, error)
}

// Registry owns registered drivers, secret decryption, per-channel sliding-window rate limits, and health recording.
type Registry struct {
	mu      sync.RWMutex
	drivers map[domain.ChannelDriver]Driver
	store   *store.Store
	cipher  *security.Cipher
	clock   domain.Clock
	limiter *slidingWindowLimiter
}

func NewRegistry(st *store.Store, cipher *security.Cipher, clock domain.Clock) *Registry {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	return &Registry{
		drivers: make(map[domain.ChannelDriver]Driver),
		store:   st,
		cipher:  cipher,
		clock:   clock,
		limiter: newSlidingWindowLimiter(clock),
	}
}

func (r *Registry) Register(d Driver) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drivers[d.Kind()] = d
}

func (r *Registry) Get(kind domain.ChannelDriver) (Driver, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.drivers[kind]
	return d, ok
}

func (r *Registry) SecretFields(kind domain.ChannelDriver) []string {
	if d, ok := r.Get(kind); ok {
		return d.SecretFields()
	}
	return nil
}

func (r *Registry) RegisteredDrivers() []domain.ChannelDriver {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.ChannelDriver, 0, len(r.drivers))
	for k := range r.drivers {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ResolveForAttempt selects primary or fallback channel based on attempt count, verifies enabled status,
// decrypts secrets just-in-time, and enforces per-channel rate limiting.
func (r *Registry) ResolveForAttempt(ctx context.Context, plan domain.DeliveryPlan, attemptNumber int) (domain.Channel, Driver, map[string]any, error) {
	channelID := plan.ChannelID
	if plan.FallbackChannelID != nil && *plan.FallbackChannelID != "" &&
		plan.RetryPolicy.FallbackAfter > 0 && attemptNumber > plan.RetryPolicy.FallbackAfter {
		channelID = *plan.FallbackChannelID
	}

	ch, err := r.store.GetChannel(ctx, channelID)
	if err != nil {
		return ch, nil, nil, domain.PermanentDeliveryError(
			domain.ErrCodeChannelNotFound,
			fmt.Sprintf("channel %q no longer exists; update rule action and retry", channelID),
			err,
			map[string]any{"channel_id": channelID},
		)
	}
	if !ch.Enabled {
		return ch, nil, nil, domain.PermanentDeliveryError(
			domain.ErrCodeChannelDisabled,
			fmt.Sprintf("channel %q is disabled; re-enable it before retrying", ch.Name),
			nil,
			map[string]any{"channel_id": ch.ID, "channel_name": ch.Name},
		)
	}

	drv, ok := r.Get(ch.Driver)
	if !ok {
		return ch, nil, nil, domain.PermanentDeliveryError(
			domain.ErrCodeChannelConfig,
			fmt.Sprintf("channel driver %q is not registered in this build", ch.Driver),
			nil,
			map[string]any{"driver": string(ch.Driver)},
		)
	}

	if ch.RateLimitPerMinute > 0 && !r.limiter.Allow(ch.ID, ch.RateLimitPerMinute) {
		return ch, drv, nil, domain.TransientDeliveryError(
			fmt.Sprintf("channel %q exceeded local rate limit (%d/min); backing off", ch.Name, ch.RateLimitPerMinute),
			nil,
			map[string]any{"channel_id": ch.ID, "rate_limit_per_minute": ch.RateLimitPerMinute},
		)
	}

	dec, err := r.cipher.DecryptConfig(ch.Config, drv.SecretFields())
	if err != nil {
		return ch, drv, nil, domain.PermanentDeliveryError(
			domain.ErrCodeChannelConfig,
			fmt.Sprintf("failed to decrypt credentials for channel %q", ch.Name),
			err,
			map[string]any{"channel_id": ch.ID},
		)
	}
	return ch, drv, dec, nil
}

// RecordHealth updates channel health indicators (skipped on dry-run and local rate-limit denials).
func (r *Registry) RecordHealth(ctx context.Context, channelID string, dryRun bool, sendErr error) {
	if dryRun || channelID == "" {
		return
	}
	if sendErr == nil {
		_ = r.store.RecordChannelHealth(ctx, channelID, true, "", "")
		return
	}
	code := domain.ErrCodeDeliveryPermanent
	if appErr, ok := domain.AsAppError(sendErr); ok {
		if appErr.Code == domain.ErrCodeRateLimited {
			return
		}
		code = appErr.Code
	}
	_ = r.store.RecordChannelHealth(ctx, channelID, false, code, sendErr.Error())
}

// slidingWindowLimiter enforces per-channel requests-per-minute limits in memory.
type slidingWindowLimiter struct {
	mu      sync.Mutex
	clock   domain.Clock
	history map[string][]time.Time
}

func newSlidingWindowLimiter(clock domain.Clock) *slidingWindowLimiter {
	return &slidingWindowLimiter{
		clock:   clock,
		history: make(map[string][]time.Time),
	}
}

func (l *slidingWindowLimiter) Allow(key string, limitPerMinute int) bool {
	if limitPerMinute <= 0 {
		return true
	}
	now := l.clock.Now()
	cutoff := now.Add(-1 * time.Minute)

	l.mu.Lock()
	defer l.mu.Unlock()

	hits := l.history[key]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= limitPerMinute {
		l.history[key] = kept
		return false
	}
	l.history[key] = append(kept, now)
	return true
}
