package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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

	TransferConcurrency  int           `yaml:"transfer_concurrency"`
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
		HTTPAddr:                 "127.0.0.1:8080",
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
		TransferConcurrency:      32,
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
	cfg, e := LoadSources()
	if e != nil {
		return cfg, e
	}
	return cfg, cfg.Validate()
}

// LoadSources decodes and type-checks inputs; a CLI caller applies flags before final validation.
func LoadSources() (Config, error) {
	cfg := Default()

	if path := strings.TrimSpace(os.Getenv("WATCHPOST_CONFIG")); path != "" {
		cleanPath := filepath.Clean(path)
		raw, err := os.ReadFile(cleanPath) //nolint:gosec // explicit operator-supplied config path
		if err != nil {
			return cfg, fmt.Errorf("read config file %q: %w", path, err)
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		dec.KnownFields(true)
		if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
			return cfg, fmt.Errorf("invalid YAML in %q; check field names, types and indentation", path)
		}
		var more any
		if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
			return cfg, fmt.Errorf("expected one YAML document in %q", path)
		}
	}

	if err := applyEnv(&cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// The YAML field is the canonical key for both file and environment input.
// Never echo a rejected value; it may have been injected by a secrets manager.
func applyEnv(c *Config) error {
	v := reflect.ValueOf(c).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		k := "WATCHPOST_" + strings.ToUpper(v.Type().Field(i).Tag.Get("yaml"))
		raw, ok := os.LookupEnv(k)
		if !ok {
			continue
		}
		raw = strings.TrimSpace(raw)
		if f.Type() == reflect.TypeFor[time.Duration]() {
			d, e := time.ParseDuration(raw)
			if e != nil {
				return fmt.Errorf("%s: expected a duration, e.g. 30s", k)
			}
			f.SetInt(int64(d))
			continue
		}
		switch f.Kind() {
		case reflect.String:
			f.SetString(raw)
		case reflect.Bool:
			b, e := strconv.ParseBool(raw)
			if e != nil {
				return fmt.Errorf("%s: expected true or false", k)
			}
			f.SetBool(b)
		case reflect.Int, reflect.Int64:
			n, e := strconv.ParseInt(raw, 10, f.Type().Bits())
			if e != nil {
				return fmt.Errorf("%s: expected an integer", k)
			}
			f.SetInt(n)
		case reflect.Slice:
			var items []string
			for _, p := range strings.Split(raw, ",") {
				if x := strings.TrimSpace(p); x != "" {
					items = append(items, x)
				}
			}
			f.Set(reflect.ValueOf(items))
		default:
			return fmt.Errorf("unsupported configuration type for %s", k)
		}
	}
	return nil
}

func (c Config) Validate() error {
	if !slices.Contains([]string{"development", "production"}, c.Environment) {
		return fmt.Errorf("environment must be development or production")
	}
	if !slices.Contains([]string{"debug", "info", "warn", "warning", "error"}, c.LogLevel) || !slices.Contains([]string{"auto", "json", "text"}, c.LogFormat) {
		return fmt.Errorf("invalid log_level or log_format")
	}
	if !slices.Contains([]string{"auto", "native", "polling"}, c.WatcherBackend) {
		return fmt.Errorf("watcher_backend must be auto, native or polling")
	}
	_, port, err := net.SplitHostPort(c.HTTPAddr)
	pn, pe := strconv.Atoi(port)
	if err != nil || pe != nil || pn < 0 || pn > 65535 {
		return fmt.Errorf("http_addr must be host:port (0–65535)")
	}
	if c.WebOrigin != "" {
		u, e := url.Parse(c.WebOrigin)
		if e != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return fmt.Errorf("web_origin must be an absolute HTTP(S) origin without path or credentials")
		}
	}
	for _, cidr := range c.TrustedProxies {
		if net.ParseIP(cidr) == nil {
			if _, _, e := net.ParseCIDR(cidr); e != nil {
				return fmt.Errorf("trusted_proxies expects IP addresses or CIDRs")
			}
		}
	}
	if c.QueuePollInterval <= 0 || c.QueueHeartbeatInterval <= 0 || c.QueueLeaseDuration <= 0 || c.WatcherReconcileInterval <= 0 || c.WatcherReconcileLookback <= 0 || c.SignedDownloadTTL <= 0 || c.SessionTTL <= 0 || c.LoginLockout <= 0 {
		return fmt.Errorf("intervals, lease duration, lockout and TTLs must be positive")
	}
	if c.SQLiteBusyTimeoutMS < 1 || c.SQLiteReadConns < 1 || c.LoginMaxFailures < 1 || c.WatcherSettleSeconds < 0 || c.StorageRetentionDays < 0 {
		return fmt.Errorf("invalid SQLite, login, watcher or retention bounds")
	}
	if c.DataDir == "" {
		return fmt.Errorf("data_dir must not be empty")
	}
	if len(c.WatchRoots) == 0 {
		return fmt.Errorf("watch_roots must contain at least one directory (or '*' to disable sandbox)")
	}
	if c.TransferConcurrency < 1 || c.TransferConcurrency > 65536 {
		return fmt.Errorf("transfer_concurrency must be between 1 and 65536")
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
