package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigRejectsInvalidOverrides(t *testing.T) {
	for _, tt := range []struct{ k, v string }{{"WATCHPOST_QUEUE_CONCURRENCY", "not-an-integer"}, {"WATCHPOST_REQUIRE_AUTH", "sensitive-invalid-value"}, {"WATCHPOST_QUEUE_POLL_INTERVAL", "invalid-duration"}, {"WATCHPOST_TRANSFER_CONCURRENCY", "0"}} {
		t.Run(tt.k, func(t *testing.T) {
			t.Setenv(tt.k, tt.v)
			_, err := Load()
			if err == nil {
				t.Fatal("invalid override accepted")
			}
			if strings.Contains(err.Error(), "sensitive-invalid-value") {
				t.Fatal("configuration value leaked")
			}
		})
	}
}
func TestConfigRejectsUnknownAndSecondDocument(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yml")
	t.Setenv("WATCHPOST_CONFIG", p)
	for _, body := range []string{"queue_concurency: 4\n", "log_level: info\n---\nlog_level: warn\n"} {
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Fatal("accepted invalid YAML")
		}
	}
}
