package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config holds all runtime configuration for Watchpost.
// Precedence: CLI flags > Environment variables (WATCHPOST_*) > Optional YAML file > Defaults.
type Config struct {
	Environment string   `yaml:"environment"` // development | production
	DataDir     string   `yaml:"data_dir"`
	WatchRoots  []string `yaml:"watch_roots"`

	HTTPAddr    string   `yaml:"http_addr"`
	CORSOrigins []string `yaml:"cors_origins"`
	DocsEnabled bool     `yaml:"docs_enabled"`
	WebOrigin   string   `yaml:"web_origin"`

	LogLevel  string `yaml:"log_level"`  // debug | info | warn | error
	LogFormat string `yaml:"log_format"` // auto | json | text

	SQLiteBusyTimeoutMS int `yaml:"sqlite_busy_timeout_ms"`
	SQLiteReadConns     int `yaml:"sqlite_read_conns"`

	QueueConcurrency       int           `yaml:"queue_concurrency"`
	QueueBatchSize         int           `yaml:"queue_batch_size"`
	QueuePollInterval      time.Duration `yaml:"queue_poll_interval"`
	QueueLeaseDuration     time.Duration `yaml:"queue_lease_duration"`
	QueueHeartbeatInterval time.Duration `yaml:"queue_heartbeat_interval"`
	QueueMaxAttempts       int           `yaml:"queue_max_attempts"`

	WatcherBackend           string        `yaml:"watcher_backend"` // auto | native | polling
	WatcherSettleSeconds     int           `yaml:"watcher_settle_seconds"`
	WatcherReconcileInterval time.Duration `yaml:"watcher_reconcile_interval"`
	WatcherReconcileLookback time.Duration `yaml:"watcher_reconcile_lookback"`

	MaxAttachmentBytes   int64         `yaml:"max_attachment_bytes"`
	MaxWebhookBytes      int64         `yaml:"max_webhook_bytes"`
	MaxBlobDiskBytes     int64         `yaml:"max_blob_disk_bytes"`
	MaxIngestBytes       int64         `yaml:"max_ingest_bytes"`
	SignedDownloadTTL    time.Duration `yaml:"signed_download_ttl"`
	StorageRetentionDays int           `yaml:"storage_retention_days"`

	MailFromAddress string `yaml:"mail_from_address"`
	MailFromName    string `yaml:"mail_from_name"`
	DefaultTimezone string `yaml:"default_timezone"`
	DryRun          bool   `yaml:"dry_run"`

	WebhookAllowPrivate   bool     `yaml:"webhook_allow_private"`
	WebhookAllowedHosts   []string `yaml:"webhook_allowed_hosts"`
	OutboundAllowEnvProxy bool     `yaml:"outbound_allow_env_proxy"`

	MasterKey        string        `yaml:"master_key"`
	APIToken         string        `yaml:"api_token"`
	SetupToken       string        `yaml:"setup_token"`
	TrustedProxies   []string      `yaml:"trusted_proxies"`
	MetricsPublic    bool          `yaml:"metrics_public"`
	RequireAuth      bool          `yaml:"require_auth"`
	SessionTTL       time.Duration `yaml:"session_ttl"`
	LoginMaxFailures int           `yaml:"login_max_failures"`
	LoginLockout     time.Duration `yaml:"login_lockout"`
}

// Default returns zero-config single-machine defaults.
func Default() Config {
	return Config{
		Environment:              "development",
		DataDir:                  "./data",
		WatchRoots:               []string{"./watch"},
		HTTPAddr:                 "0.0.0.0:8080",
		CORSOrigins:              []string{"http://localhost:5173"},
		DocsEnabled:              true,
		LogLevel:                 "info",
		LogFormat:                "auto",
		SQLiteBusyTimeoutMS:      15000,
		SQLiteReadConns:          4,
		QueueConcurrency:         4,
		QueueBatchSize:           16,
		QueuePollInterval:        2 * time.Second,
		QueueLeaseDuration:       120 * time.Second,
		QueueHeartbeatInterval:   20 * time.Second,
		QueueMaxAttempts:         5,
		WatcherBackend:           "auto",
		WatcherSettleSeconds:     5,
		WatcherReconcileInterval: 60 * time.Second,
		WatcherReconcileLookback: 5 * time.Minute,
		MaxAttachmentBytes:       25 << 20, // 25 MiB
		MaxWebhookBytes:          2 << 30,  // 2 GiB
		MaxBlobDiskBytes:         10 << 30, // 10 GiB
		MaxIngestBytes:           2 << 30,  // 2 GiB
		SignedDownloadTTL:        168 * time.Hour,
		StorageRetentionDays:     30,
		MailFromAddress:          "watchpost@localhost",
		MailFromName:             "Watchpost",
		DefaultTimezone:          "UTC",
		DryRun:                   false,
		WebhookAllowPrivate:      false,
		OutboundAllowEnvProxy:    false,
		MetricsPublic:            false,
		RequireAuth:              false,
		SessionTTL:               72 * time.Hour,
		LoginMaxFailures:         5,
		LoginLockout:             15 * time.Minute,
	}
}

// Load reads configuration from optional YAML file and WATCHPOST_* environment variables.
func Load() (Config, error) {
	cfg := Default()

	if path := strings.TrimSpace(os.Getenv("WATCHPOST_CONFIG")); path != "" {
		cleanPath := filepath.Clean(path)
		raw, err := os.ReadFile(cleanPath) //nolint:gosec // explicit operator-supplied config path
		if err != nil {
			return cfg, fmt.Errorf("read config file %q: %w", path, err)
		}
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			return cfg, fmt.Errorf("parse config file %q: %w", path, err)
		}
	}

	applyEnv(&cfg)
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func applyEnv(cfg *Config) {
	setStr("WATCHPOST_ENVIRONMENT", &cfg.Environment)
	setStr("WATCHPOST_DATA_DIR", &cfg.DataDir)
	setList("WATCHPOST_WATCH_ROOTS", &cfg.WatchRoots)
	setStr("WATCHPOST_HTTP_ADDR", &cfg.HTTPAddr)
	setList("WATCHPOST_CORS_ORIGINS", &cfg.CORSOrigins)
	setBool("WATCHPOST_DOCS_ENABLED", &cfg.DocsEnabled)
	setStr("WATCHPOST_WEB_ORIGIN", &cfg.WebOrigin)
	setStr("WATCHPOST_LOG_LEVEL", &cfg.LogLevel)
	setStr("WATCHPOST_LOG_FORMAT", &cfg.LogFormat)
	setInt("WATCHPOST_SQLITE_BUSY_TIMEOUT_MS", &cfg.SQLiteBusyTimeoutMS)
	setInt("WATCHPOST_SQLITE_READ_CONNS", &cfg.SQLiteReadConns)
	setInt("WATCHPOST_QUEUE_CONCURRENCY", &cfg.QueueConcurrency)
	setInt("WATCHPOST_QUEUE_BATCH_SIZE", &cfg.QueueBatchSize)
	setDur("WATCHPOST_QUEUE_POLL_INTERVAL", &cfg.QueuePollInterval)
	setDur("WATCHPOST_QUEUE_LEASE_DURATION", &cfg.QueueLeaseDuration)
	setDur("WATCHPOST_QUEUE_HEARTBEAT_INTERVAL", &cfg.QueueHeartbeatInterval)
	setInt("WATCHPOST_QUEUE_MAX_ATTEMPTS", &cfg.QueueMaxAttempts)
	setStr("WATCHPOST_WATCHER_BACKEND", &cfg.WatcherBackend)
	setInt("WATCHPOST_WATCHER_SETTLE_SECONDS", &cfg.WatcherSettleSeconds)
	setDur("WATCHPOST_WATCHER_RECONCILE_INTERVAL", &cfg.WatcherReconcileInterval)
	setDur("WATCHPOST_WATCHER_RECONCILE_LOOKBACK", &cfg.WatcherReconcileLookback)
	setInt64("WATCHPOST_MAX_ATTACHMENT_BYTES", &cfg.MaxAttachmentBytes)
	setInt64("WATCHPOST_MAX_WEBHOOK_BYTES", &cfg.MaxWebhookBytes)
	setInt64("WATCHPOST_MAX_BLOB_DISK_BYTES", &cfg.MaxBlobDiskBytes)
	setInt64("WATCHPOST_MAX_INGEST_BYTES", &cfg.MaxIngestBytes)
	setDur("WATCHPOST_SIGNED_DOWNLOAD_TTL", &cfg.SignedDownloadTTL)
	setInt("WATCHPOST_STORAGE_RETENTION_DAYS", &cfg.StorageRetentionDays)
	setStr("WATCHPOST_MAIL_FROM_ADDRESS", &cfg.MailFromAddress)
	setStr("WATCHPOST_MAIL_FROM_NAME", &cfg.MailFromName)
	setStr("WATCHPOST_DEFAULT_TIMEZONE", &cfg.DefaultTimezone)
	setBool("WATCHPOST_DRY_RUN", &cfg.DryRun)
	setBool("WATCHPOST_WEBHOOK_ALLOW_PRIVATE", &cfg.WebhookAllowPrivate)
	setList("WATCHPOST_WEBHOOK_ALLOWED_HOSTS", &cfg.WebhookAllowedHosts)
	setBool("WATCHPOST_OUTBOUND_ALLOW_ENV_PROXY", &cfg.OutboundAllowEnvProxy)
	setStr("WATCHPOST_MASTER_KEY", &cfg.MasterKey)
	setStr("WATCHPOST_API_TOKEN", &cfg.APIToken)
	setStr("WATCHPOST_SETUP_TOKEN", &cfg.SetupToken)
	setList("WATCHPOST_TRUSTED_PROXIES", &cfg.TrustedProxies)
	setBool("WATCHPOST_METRICS_PUBLIC", &cfg.MetricsPublic)
	setBool("WATCHPOST_REQUIRE_AUTH", &cfg.RequireAuth)
	setDur("WATCHPOST_SESSION_TTL", &cfg.SessionTTL)
	setInt("WATCHPOST_LOGIN_MAX_FAILURES", &cfg.LoginMaxFailures)
	setDur("WATCHPOST_LOGIN_LOCKOUT", &cfg.LoginLockout)
}

func (c Config) Validate() error {
	if c.DataDir == "" {
		return fmt.Errorf("data_dir must not be empty")
	}
	if len(c.WatchRoots) == 0 {
		return fmt.Errorf("watch_roots must contain at least one directory (or '*' to disable sandbox)")
	}
	if c.QueueConcurrency < 1 {
		return fmt.Errorf("queue_concurrency must be >= 1")
	}
	if c.QueueBatchSize < 1 {
		return fmt.Errorf("queue_batch_size must be >= 1")
	}
	if c.QueueHeartbeatInterval >= c.QueueLeaseDuration {
		return fmt.Errorf("queue_heartbeat_interval (%s) must be less than queue_lease_duration (%s)",
			c.QueueHeartbeatInterval, c.QueueLeaseDuration)
	}
	if c.QueueMaxAttempts < 1 {
		return fmt.Errorf("queue_max_attempts must be >= 1")
	}
	if c.MaxAttachmentBytes <= 0 || c.MaxWebhookBytes <= 0 {
		return fmt.Errorf("max_attachment_bytes and max_webhook_bytes must be > 0")
	}
	if c.MaxBlobDiskBytes <= 0 || c.MaxIngestBytes <= 0 {
		return fmt.Errorf("max_blob_disk_bytes and max_ingest_bytes must be > 0")
	}
	if _, err := time.LoadLocation(c.DefaultTimezone); err != nil {
		return fmt.Errorf("invalid default_timezone %q: %w", c.DefaultTimezone, err)
	}
	if strings.EqualFold(c.Environment, "production") && c.DryRun {
		return fmt.Errorf("dry_run environment switch cannot be enabled in production")
	}
	return nil
}

func (c Config) DBPath() string {
	return filepath.Join(c.DataDir, "watchpost.sqlite3")
}

func (c Config) SnapshotsDir() string {
	return filepath.Join(c.DataDir, "snapshots")
}

func (c Config) UploadsDir() string {
	return filepath.Join(c.DataDir, "uploads")
}

func (c Config) BlobsDir() string {
	return filepath.Join(c.DataDir, "blobs")
}

func (c Config) EnsureDirs() error {
	dirs := []string{c.DataDir, c.SnapshotsDir(), c.UploadsDir(), c.BlobsDir(), filepath.Join(c.BlobsDir(), "tmp")}
	for _, root := range c.WatchRoots {
		if root != "*" && !filepath.IsAbs(root) {
			dirs = append(dirs, root)
		}
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create directory %q: %w", dir, err)
		}
	}
	return nil
}

func setStr(key string, dst *string) {
	if v, ok := os.LookupEnv(key); ok {
		*dst = strings.TrimSpace(v)
	}
}

func setList(key string, dst *[]string) {
	if v, ok := os.LookupEnv(key); ok {
		parts := strings.Split(v, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		*dst = out
	}
}

func setBool(key string, dst *bool) {
	if v, ok := os.LookupEnv(key); ok {
		if parsed, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			*dst = parsed
		}
	}
}

func setInt(key string, dst *int) {
	if v, ok := os.LookupEnv(key); ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			*dst = parsed
		}
	}
}

func setInt64(key string, dst *int64) {
	if v, ok := os.LookupEnv(key); ok {
		if parsed, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			*dst = parsed
		}
	}
}

func setDur(key string, dst *time.Duration) {
	if v, ok := os.LookupEnv(key); ok {
		if parsed, err := time.ParseDuration(strings.TrimSpace(v)); err == nil {
			*dst = parsed
		}
	}
}
