package domain

import "time"

// WatchSource defines a monitored filesystem directory and coarse matching rules.
type WatchSource struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Path             string     `json:"path"`
	Recursive        bool       `json:"recursive"`
	IncludeGlobs     []string   `json:"include_globs"`
	ExcludeGlobs     []string   `json:"exclude_globs"`
	Events           []string   `json:"events"`
	IgnoreHidden     bool       `json:"ignore_hidden"`
	SettleSeconds    int        `json:"settle_seconds"`
	Enabled          bool       `json:"enabled"`
	LastReconciledAt *time.Time `json:"last_reconciled_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// WatchFileState stores the last-observed fingerprint of a file inside a WatchSource.
type WatchFileState struct {
	WatchSourceID string    `json:"watch_source_id"`
	RelPath       string    `json:"rel_path"`
	Size          int64     `json:"size"`
	MtimeUnixNS   int64     `json:"mtime_unix_ns"`
	SHA256        string    `json:"sha256,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// Channel is the unified outbound destination entity across email, webhook, IM, and storage.
type Channel struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name"`
	Category            ChannelCategory `json:"category"`
	Driver              ChannelDriver   `json:"driver"`
	Enabled             bool            `json:"enabled"`
	IsDefault           bool            `json:"is_default"`
	Config              map[string]any  `json:"config"`
	RateLimitPerMinute  int             `json:"rate_limit_per_minute"`
	ConsecutiveFailures int             `json:"consecutive_failures"`
	LastSuccessAt       *time.Time      `json:"last_success_at,omitempty"`
	LastFailureAt       *time.Time      `json:"last_failure_at,omitempty"`
	LastErrorCode       string          `json:"last_error_code,omitempty"`
	LastErrorMessage    string          `json:"last_error_message,omitempty"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
}

// ContentBlock represents one structured building block inside a visual email template.
type ContentBlock struct {
	ID    string         `json:"id"`
	Type  string         `json:"type"` // header | markdown | key_value | attachments | callout | button | divider | footer
	Props map[string]any `json:"props"`
}

// ContentTemplate stores reusable content definitions for email, IM, or webhook channels.
type ContentTemplate struct {
	ID           string          `json:"id,omitempty"`
	Key          string          `json:"key"`
	Name         string          `json:"name"`
	Category     ChannelCategory `json:"category"`
	Mode         TemplateMode    `json:"mode"`
	Theme        string          `json:"theme,omitempty"` // clean | technical | branded
	SubjectTpl   string          `json:"subject_tpl,omitempty"`
	Blocks       []ContentBlock  `json:"blocks,omitempty"`
	MarkdownTpl  string          `json:"markdown_tpl,omitempty"`
	HTMLTpl      string          `json:"html_tpl,omitempty"`
	TextTpl      string          `json:"text_tpl,omitempty"`
	JSONTpl      string          `json:"json_tpl,omitempty"`
	FormatConfig map[string]any  `json:"format_config,omitempty"`
	IsBuiltin    bool            `json:"is_builtin,omitempty"`
	Enabled      bool            `json:"enabled,omitempty"`
	Version      int             `json:"version,omitempty"`
	CreatedAt    time.Time       `json:"created_at,omitempty"`
	UpdatedAt    time.Time       `json:"updated_at,omitempty"`
}

// AttachmentRule controls file selection, freshness checks, and non-destructive rename mapping.
type AttachmentRule struct {
	Pattern       string `json:"pattern"`
	RenamePattern string `json:"rename_pattern,omitempty"`
	RenameReplace string `json:"rename_replace,omitempty"`
	Required      bool   `json:"required,omitempty"`
	LatestOnly    bool   `json:"latest_only,omitempty"`
	MaxAgeMinutes int    `json:"max_age_minutes,omitempty"`
}

// RetryPolicy controls exponential backoff for a delivery.
type RetryPolicy struct {
	MaxAttempts   int     `json:"max_attempts,omitempty"`
	BaseSeconds   float64 `json:"base_seconds,omitempty"`
	Multiplier    float64 `json:"multiplier,omitempty"`
	MaxSeconds    float64 `json:"max_seconds,omitempty"`
	Jitter        float64 `json:"jitter,omitempty"`
	FallbackAfter int     `json:"fallback_after,omitempty"`
}

// Rule is a trigger specification that fans out to 1..N RuleActions.
type Rule struct {
	ID                  string         `json:"id,omitempty"`
	Name                string         `json:"name"`
	Description         string         `json:"description,omitempty"`
	Enabled             bool           `json:"enabled,omitempty"`
	TriggerKind         TriggerKind    `json:"trigger_kind"`
	WatchSourceID       *string        `json:"watch_source_id,omitempty"`
	PathPattern         string         `json:"path_pattern,omitempty"`
	CronExpression      string         `json:"cron_expression,omitempty"`
	Timezone            string         `json:"timezone,omitempty"`
	Variables           map[string]any `json:"variables,omitempty"`
	Priority            int            `json:"priority,omitempty"`
	AutoPauseEnabled    bool           `json:"auto_pause_enabled,omitempty"`
	AutoPauseThreshold  int            `json:"auto_pause_threshold,omitempty"`
	AutoPausedAt        *time.Time     `json:"auto_paused_at,omitempty"`
	AutoPauseReason     string         `json:"auto_pause_reason,omitempty"`
	ConsecutiveFailures int            `json:"consecutive_failures,omitempty"`
	TotalDeliveries     int            `json:"total_deliveries,omitempty"`
	LastRunAt           *time.Time     `json:"last_run_at,omitempty"`
	NextRunAt           *time.Time     `json:"next_run_at,omitempty"`
	Actions             []RuleAction   `json:"actions,omitempty"`
	CreatedAt           time.Time      `json:"created_at,omitempty"`
	UpdatedAt           time.Time      `json:"updated_at,omitempty"`
}

// RuleAction defines one delivery target fanned out by a Rule.
type RuleAction struct {
	ID                string           `json:"id,omitempty"`
	RuleID            string           `json:"rule_id,omitempty"`
	Position          int              `json:"position,omitempty"`
	Name              string           `json:"name,omitempty"`
	Enabled           bool             `json:"enabled,omitempty"`
	ChannelID         string           `json:"channel_id"`
	FallbackChannelID *string          `json:"fallback_channel_id,omitempty"`
	TemplateID        *string          `json:"template_id,omitempty"`
	TargetConfig      map[string]any   `json:"target_config,omitempty"`
	AttachmentRules   []AttachmentRule `json:"attachment_rules,omitempty"`
	RetryPolicy       *RetryPolicy     `json:"retry_policy,omitempty"`
	CreatedAt         time.Time        `json:"created_at,omitempty"`
	UpdatedAt         time.Time        `json:"updated_at,omitempty"`
}

// FileContext is an immutable snapshot of a triggering file at plan time.
type FileContext struct {
	Path         string    `json:"path"`
	Root         string    `json:"root,omitempty"`
	RelativePath string    `json:"relative_path"`
	Name         string    `json:"name"`
	Stem         string    `json:"stem"`
	Ext          string    `json:"ext"`
	Size         int64     `json:"size"`
	SizeHuman    string    `json:"size_human"`
	SHA256       string    `json:"sha256,omitempty"`
	ModTime      time.Time `json:"mod_time"`
	Event        string    `json:"event"`
}

// AttachmentRecord records source-to-delivered rename mapping and snapshot metadata.
type AttachmentRecord struct {
	SourcePath    string `json:"source_path"`
	SourceName    string `json:"source_name"`
	DeliveredName string `json:"delivered_name"`
	SnapshotPath  string `json:"snapshot_path,omitempty"`
	BlobSHA256    string `json:"blob_sha256,omitempty"`
	DownloadURL   string `json:"download_url,omitempty"`
	LinkOnly      bool   `json:"link_only,omitempty"`
	Size          int64  `json:"size"`
	SHA256        string `json:"sha256,omitempty"`
	ContentType   string `json:"content_type"`
}

// DeliveryPlan is frozen into Delivery.PlanJSON at enqueue time (no secrets stored).
type DeliveryPlan struct {
	SchemaVersion     int              `json:"schema_version"`
	RuleID            string           `json:"rule_id"`
	RuleName          string           `json:"rule_name"`
	ActionID          string           `json:"action_id"`
	ActionName        string           `json:"action_name"`
	TriggerKind       TriggerKind      `json:"trigger_kind"`
	Timezone          string           `json:"timezone"`
	ChannelID         string           `json:"channel_id"`
	ChannelName       string           `json:"channel_name"`
	ChannelCategory   ChannelCategory  `json:"channel_category"`
	ChannelDriver     ChannelDriver    `json:"channel_driver"`
	FallbackChannelID *string          `json:"fallback_channel_id,omitempty"`
	TemplateSnapshot  *ContentTemplate `json:"template_snapshot,omitempty"`
	TargetConfig      map[string]any   `json:"target_config"`
	AttachmentRules   []AttachmentRule `json:"attachment_rules"`
	Variables         map[string]any   `json:"variables"`
	File              *FileContext     `json:"file,omitempty"`
	RetryPolicy       RetryPolicy      `json:"retry_policy"`
	PlannedAt         time.Time        `json:"planned_at"`
}

// Delivery represents one concrete queued execution for a single RuleAction.
type Delivery struct {
	ID              string             `json:"id"`
	RuleID          *string            `json:"rule_id,omitempty"`
	ActionID        *string            `json:"action_id,omitempty"`
	ChannelID       *string            `json:"channel_id,omitempty"`
	ChannelCategory ChannelCategory    `json:"channel_category"`
	ChannelDriver   ChannelDriver      `json:"channel_driver"`
	ChannelName     string             `json:"channel_name"`
	TriggerKind     TriggerKind        `json:"trigger_kind"`
	IdempotencyKey  string             `json:"idempotency_key"`
	Status          DeliveryStatus     `json:"status"`
	Stage           int                `json:"stage,omitempty"`
	PipelineGroupID string             `json:"pipeline_group_id,omitempty"`
	DependsOnID     *string            `json:"depends_on_id,omitempty"`
	Priority        int                `json:"priority"`
	DryRun          bool               `json:"dry_run"`
	Plan            DeliveryPlan       `json:"plan"`
	AttemptCount    int                `json:"attempt_count"`
	MaxAttempts     int                `json:"max_attempts"`
	NextAttemptAt   time.Time          `json:"next_attempt_at"`
	LeaseOwner      string             `json:"lease_owner,omitempty"`
	LeaseExpiresAt  *time.Time         `json:"lease_expires_at,omitempty"`
	HeartbeatAt     *time.Time         `json:"heartbeat_at,omitempty"`
	RenderedSubject string             `json:"rendered_subject,omitempty"`
	RenderedBody    string             `json:"rendered_body,omitempty"`
	Attachments     []AttachmentRecord `json:"attachments,omitempty"`
	LastErrorCode   string             `json:"last_error_code,omitempty"`
	LastErrorMsg    string             `json:"last_error_message,omitempty"`
	ExternalID      string             `json:"external_id,omitempty"`
	CreatedAt       time.Time          `json:"created_at"`
	UpdatedAt       time.Time          `json:"updated_at"`
	CompletedAt     *time.Time         `json:"completed_at,omitempty"`
}

// DeliveryAttempt stores the immutable audit trail for one execution attempt.
type DeliveryAttempt struct {
	ID              string         `json:"id"`
	DeliveryID      string         `json:"delivery_id"`
	AttemptNumber   int            `json:"attempt_number"`
	ChannelID       string         `json:"channel_id"`
	ChannelName     string         `json:"channel_name"`
	ChannelDriver   ChannelDriver  `json:"channel_driver"`
	Status          string         `json:"status"` // succeeded | failed
	Retryable       bool           `json:"retryable"`
	DurationMS      int64          `json:"duration_ms"`
	ErrorCode       string         `json:"error_code,omitempty"`
	ErrorMessage    string         `json:"error_message,omitempty"`
	RequestPreview  string         `json:"request_preview,omitempty"`
	ResponseSummary map[string]any `json:"response_summary,omitempty"`
	StartedAt       time.Time      `json:"started_at"`
	FinishedAt      time.Time      `json:"finished_at"`
}

// FileEvent records every observed filesystem event even if no rule matched.
type FileEvent struct {
	ID                string    `json:"id"`
	WatchSourceID     string    `json:"watch_source_id"`
	EventType         string    `json:"event_type"`
	Path              string    `json:"path"`
	RelativePath      string    `json:"relative_path"`
	Size              int64     `json:"size"`
	SHA256            string    `json:"sha256,omitempty"`
	MatchedRuleIDs    []string  `json:"matched_rule_ids"`
	DeliveriesCreated int       `json:"deliveries_created"`
	CreatedAt         time.Time `json:"created_at"`
}

// AuditLog records administrative and automated state transitions.
type AuditLog struct {
	ID         string         `json:"id"`
	Actor      string         `json:"actor"`
	Action     string         `json:"action"`
	EntityType string         `json:"entity_type"`
	EntityID   string         `json:"entity_id"`
	Detail     map[string]any `json:"detail,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
}

// User represents a local or OIDC-linked account.
type User struct {
	ID           string     `json:"id"`
	Username     string     `json:"username"`
	Email        string     `json:"email,omitempty"`
	DisplayName  string     `json:"display_name,omitempty"`
	AvatarURL    string     `json:"avatar_url,omitempty"`
	PasswordHash string     `json:"-"`
	Role         UserRole   `json:"role"`
	Enabled      bool       `json:"enabled"`
	LastLoginAt  *time.Time `json:"last_login_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// UserSession stores a hashed opaque bearer session token.
type UserSession struct {
	ID         string    `json:"id"`
	UserID     string    `json:"user_id"`
	TokenHash  string    `json:"-"`
	UserAgent  string    `json:"user_agent,omitempty"`
	IPAddress  string    `json:"ip_address,omitempty"`
	ExpiresAt  time.Time `json:"expires_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	CreatedAt  time.Time `json:"created_at"`
}

// TemplateRevision captures an immutable versioned snapshot of a ContentTemplate.
type TemplateRevision struct {
	ID         string          `json:"id"`
	TemplateID string          `json:"template_id"`
	Version    int             `json:"version"`
	Snapshot   ContentTemplate `json:"snapshot"`
	CreatedBy  string          `json:"created_by"`
	CreatedAt  time.Time       `json:"created_at"`
}

// OIDCProvider configures an external OIDC / OAuth2 identity provider for web login.
type OIDCProvider struct {
	ID                    string    `json:"id,omitempty"`
	Slug                  string    `json:"slug"`
	Name                  string    `json:"name"`
	IssuerURL             string    `json:"issuer_url"`
	ClientID              string    `json:"client_id"`
	ClientSecret          string    `json:"client_secret,omitempty"`
	Scopes                string    `json:"scopes,omitempty"`
	AuthorizationEndpoint string    `json:"authorization_endpoint,omitempty"`
	TokenEndpoint         string    `json:"token_endpoint,omitempty"`
	UserInfoEndpoint      string    `json:"userinfo_endpoint,omitempty"`
	JWKSURI               string    `json:"jwks_uri,omitempty"`
	UsernameClaim         string    `json:"username_claim,omitempty"`
	EmailClaim            string    `json:"email_claim,omitempty"`
	NameClaim             string    `json:"name_claim,omitempty"`
	DefaultRole           UserRole  `json:"default_role,omitempty"`
	AutoCreateUsers       bool      `json:"auto_create_users,omitempty"`
	AllowedDomains        []string  `json:"allowed_domains,omitempty"`
	Enabled               bool      `json:"enabled,omitempty"`
	CreatedAt             time.Time `json:"created_at,omitempty"`
	UpdatedAt             time.Time `json:"updated_at,omitempty"`
}

// UserOIDCIdentity links a local Watchpost User to an external OIDC provider subject.
type UserOIDCIdentity struct {
	ID         string    `json:"id"`
	UserID     string    `json:"user_id"`
	ProviderID string    `json:"provider_id"`
	Subject    string    `json:"subject"`
	Email      string    `json:"email,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// NotificationSettings configures bypass status notifications for terminal deliveries and auto-pause events.
type NotificationSettings struct {
	Enabled             bool     `json:"enabled,omitempty"`
	ChannelIDs          []string `json:"channel_ids,omitempty"`
	EmailRecipients     []string `json:"email_recipients,omitempty"`
	OnDeliverySucceeded bool     `json:"on_delivery_succeeded,omitempty"`
	OnDeliveryFailed    bool     `json:"on_delivery_failed,omitempty"`
	OnRuleAutoPaused    bool     `json:"on_rule_auto_paused,omitempty"`
	DedupeWindowSeconds int      `json:"dedupe_window_seconds,omitempty"`
}

// CASBlob represents an immutable content-addressed artifact stored under <DataDir>/blobs/.
type CASBlob struct {
	SHA256       string    `json:"sha256"`
	Size         int64     `json:"size"`
	RelPath      string    `json:"rel_path"`
	CreatedAt    time.Time `json:"created_at"`
	LastAccessed time.Time `json:"last_accessed"`
}

// DeliveryBlob links a Delivery to a retained CASBlob for declarative pin-based GC.
type DeliveryBlob struct {
	DeliveryID    string `json:"delivery_id"`
	SHA256        string `json:"sha256"`
	SourceName    string `json:"source_name"`
	DeliveredName string `json:"delivered_name"`
	ContentType   string `json:"content_type"`
	Size          int64  `json:"size"`
}

// SignedDownload represents a time- and count-bounded public download token for a CAS blob.
type ShareFile struct {
	Name        string `json:"name"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
}

type SignedDownload struct {
	Label        string      `json:"label"`
	PasswordHash string      `json:"-"`
	Protected    bool        `json:"protected"`
	CreatedBy    string      `json:"created_by,omitempty"`
	RevokedAt    *time.Time  `json:"revoked_at,omitempty"`
	NotifyFirst  bool        `json:"notify_on_first_download"`
	Files        []ShareFile `json:"files,omitempty"`

	ID             string     `json:"id"`
	TokenHash      string     `json:"-"`
	DeliveryID     *string    `json:"delivery_id,omitempty"`
	BlobSHA256     string     `json:"blob_sha256"`
	Filename       string     `json:"filename"`
	ContentType    string     `json:"content_type"`
	Size           int64      `json:"size"`
	MaxDownloads   int        `json:"max_downloads"`
	DownloadCount  int        `json:"download_count"`
	ExpiresAt      time.Time  `json:"expires_at"`
	CreatedAt      time.Time  `json:"created_at"`
	LastDownloadAt *time.Time `json:"last_download_at,omitempty"`
}

// APIKey represents a database-managed scoped machine credential (prefix wpk_).
type APIKey struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	KeyPrefix      string     `json:"key_prefix"`
	TokenHash      string     `json:"-"`
	Role           UserRole   `json:"role"`
	IngestOnly     bool       `json:"ingest_only"`
	AllowedRuleIDs []string   `json:"allowed_rule_ids"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	CreatedBy      string     `json:"created_by,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// StorageStats summarizes CAS blob vault disk usage, pinning, and configured quota.
type StorageStats struct {
	BlobCount           int   `json:"blob_count"`
	PinnedBlobCount     int   `json:"pinned_blob_count"`
	TotalDiskBytes      int64 `json:"total_disk_bytes"`
	PinnedDiskBytes     int64 `json:"pinned_disk_bytes"`
	MaxBlobDiskBytes    int64 `json:"max_blob_disk_bytes"`
	SignedDownloadCount int   `json:"signed_download_count"`
}
