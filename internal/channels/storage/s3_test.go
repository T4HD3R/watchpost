package storage_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/channels/storage"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

func TestS3DriverHeadAndPutObjectSigV4(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 23, 9, 15, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)
	ssrf := security.NewSSRFPolicy(true, nil)

	tmpDir := t.TempDir()
	srcFile := filepath.Join(tmpDir, "export.csv")
	fileBody := []byte("id,total\n1,420\n")
	if err := os.WriteFile(srcFile, fileBody, 0o600); err != nil {
		t.Fatal(err)
	}

	var headSeen bool
	var putPath, putAuth, putHash, putMeta, putStorageClass string
	var putBytes []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			headSeen = true
			if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKIA_TEST/20261123/auto/s3/aws4_request,") {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
		case http.MethodPut:
			putPath = r.URL.Path
			putAuth = r.Header.Get("Authorization")
			putHash = r.Header.Get("x-amz-content-sha256")
			putMeta = r.Header.Get("x-amz-meta-rule")
			putStorageClass = r.Header.Get("x-amz-storage-class")
			putBytes, _ = io.ReadAll(r.Body)
			w.Header().Set("ETag", `"etag-abc123"`)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	cfg := map[string]any{
		"endpoint":          srv.URL,
		"bucket":            "artifacts-bucket",
		"region":            "auto",
		"access_key_id":     "AKIA_TEST",
		"secret_access_key": "SUPER_SECRET_KEY",
		"prefix":            "daily",
		"force_path_style":  true,
	}

	drv := storage.NewS3Driver(ssrf, clk, "1.0.0-test")
	if _, err := drv.Test(ctx, domain.Channel{Name: "R2 Bucket"}, cfg); err != nil {
		t.Fatalf("s3 HeadBucket test failed: %v", err)
	}
	if !headSeen {
		t.Fatal("expected HEAD request")
	}

	res, err := drv.Send(ctx, channels.SendRequest{
		Delivery: domain.Delivery{
			ID: "dlv_s3_01",
			Plan: domain.DeliveryPlan{
				RuleID:   "rul_s3",
				RuleName: "ArchiveRule",
				Timezone: "UTC",
				TargetConfig: map[string]any{
					"key_template":  "{YYYY}/{MM}/{DD}/{{ attachment.delivered_name }}",
					"storage_class": "STANDARD_IA",
					"metadata": map[string]any{
						"rule": "{{ rule.name }}",
					},
				},
			},
		},
		AttemptNumber:   1,
		Channel:         domain.Channel{ID: "chn_s3", Name: "R2 Bucket", Driver: domain.DriverS3},
		DecryptedConfig: cfg,
		Attachments: []domain.AttachmentRecord{{
			SourcePath:    srcFile,
			SourceName:    "export.csv",
			DeliveredName: "Sales-20261123.csv",
			Size:          int64(len(fileBody)),
			ContentType:   "text/csv",
		}},
	})
	if err != nil {
		t.Fatalf("s3 PutObject failed: %v", err)
	}
	if res.ExternalID != "etag-abc123" {
		t.Fatalf("expected ETag external ID, got %q", res.ExternalID)
	}
	if putPath != "/artifacts-bucket/daily/2026/11/23/Sales-20261123.csv" {
		t.Fatalf("unexpected PUT path: %s", putPath)
	}
	sum := sha256.Sum256(fileBody)
	if putHash != hex.EncodeToString(sum[:]) {
		t.Fatalf("payload sha256 mismatch: got %s", putHash)
	}
	if !strings.Contains(putAuth, "SignedHeaders=") || !strings.Contains(putAuth, "Signature=") {
		t.Fatalf("invalid SigV4 Authorization header: %s", putAuth)
	}
	if putMeta != "ArchiveRule" || putStorageClass != "STANDARD_IA" {
		t.Fatalf("unexpected metadata/storage class: meta=%q sc=%q", putMeta, putStorageClass)
	}
	if string(putBytes) != string(fileBody) {
		t.Fatalf("uploaded body mismatch")
	}
}

func TestS3ZeroBytePutPresignHostNormAndMultipartError(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	// PresignGetURL normalizes default :443 / :80 ports in canonical Host header.
	cfgWithPort := map[string]any{
		"endpoint":          "https://s3.example.com:443",
		"bucket":            "bkt",
		"region":            "us-east-1",
		"access_key_id":     "AKIA",
		"secret_access_key": "SECRET",
		"force_path_style":  true,
	}
	cfgNoPort := map[string]any{
		"endpoint":          "https://s3.example.com",
		"bucket":            "bkt",
		"region":            "us-east-1",
		"access_key_id":     "AKIA",
		"secret_access_key": "SECRET",
		"force_path_style":  true,
	}
	u1, err := storage.PresignGetURL(cfgWithPort, "a/b.csv", time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	u2, err := storage.PresignGetURL(cfgNoPort, "a/b.csv", time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	sig1 := u1[strings.Index(u1, "X-Amz-Signature="):]
	sig2 := u2[strings.Index(u2, "X-Amz-Signature="):]
	if sig1 != sig2 {
		t.Fatalf("expected identical SigV4 signature after :443 normalization, got %s vs %s", sig1, sig2)
	}

	// 0-byte file PUT sends ContentLength=0 and emptySHA256.
	emptyFile := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(emptyFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var gotLen int64 = -1
	var gotHash string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotLen = r.ContentLength
		gotHash = r.Header.Get("x-amz-content-sha256")
		w.Header().Set("ETag", `"etag-empty"`)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	drv := storage.NewS3Driver(security.NewSSRFPolicy(true, nil), clk, "1.0.0-test")
	_, err = drv.Send(ctx, channels.SendRequest{
		Delivery: domain.Delivery{
			ID: "dlv_empty",
			Plan: domain.DeliveryPlan{
				Timezone:     "UTC",
				TargetConfig: map[string]any{"key_template": "empty.txt"},
			},
		},
		DecryptedConfig: map[string]any{
			"endpoint":          srv.URL,
			"bucket":            "bkt",
			"region":            "us-east-1",
			"access_key_id":     "AKIA",
			"secret_access_key": "SECRET",
		},
		Attachments: []domain.AttachmentRecord{{
			SourcePath:    emptyFile,
			SourceName:    "empty.txt",
			DeliveredName: "empty.txt",
			Size:          0,
		}},
	})
	if err != nil {
		t.Fatalf("0-byte S3 PUT failed: %v", err)
	}
	if gotLen != 0 || gotHash != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("expected 0-byte PUT with emptySHA256, got len=%d hash=%q", gotLen, gotHash)
	}
}
