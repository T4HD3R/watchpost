package app_test

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"testing"

	"github.com/T4HD3R/watchpost/internal/app"
	"github.com/T4HD3R/watchpost/internal/config"
)

type fillReader byte

func (v fillReader) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = byte(v)
	}
	return len(b), nil
}

// Total allocations during an isolated transfer bound its peak additional Go heap,
// including both sides of the real loopback HTTP request, not total daemon RSS.
func TestStreamingHeapBudget(t *testing.T) {
	fileSize := int64(32 << 20)
	// The normal gate always runs; opt in to the full default ingest limit on a volume with 5 GiB free.
	if os.Getenv("WATCHPOST_TEST_2GIB") == "1" {
		fileSize = 1 << 30
	}
	ctx := context.Background()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.WatchRoots = []string{t.TempDir()}
	a, e := app.Build(ctx, app.BuildOptions{Config: cfg})
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = a.Store.Close() }()
	api := httptest.NewServer(a.API.Handler())
	defer api.Close()
	auth := doJSON(t, api.URL+"/api/v1/auth/setup", "POST", "", map[string]string{"username": "bench", "email": "bench@example.test", "password": "isolated-fixture-pass"})
	if auth.StatusCode != 200 {
		t.Fatal("fixture login failed")
	}
	token := auth.JSON["token"].(string)
	measure := func(name string, work func()) {
		runtime.GC()
		var x, y runtime.MemStats
		runtime.ReadMemStats(&x)
		work()
		runtime.ReadMemStats(&y)
		delta := y.TotalAlloc - x.TotalAlloc
		t.Logf("%s: %d payload bytes, %d cumulative additional Go-heap bytes", name, 2*fileSize, delta)
		if delta > 16<<20 {
			t.Errorf("%s exceeded the 16 MiB transfer budget: %d", name, delta)
		}
	}
	var result struct {
		URL string `json:"share_url"`
	}
	measure("multipart -> CAS", func() {
		rd, wr := io.Pipe()
		mw := multipart.NewWriter(wr)
		defer func() { _ = rd.Close() }()
		go func() {
			e := mw.WriteField("policy", `{"apply":true,"ttl_seconds":300}`)
			for i := 0; i < 2 && e == nil; i++ {
				var entry io.Writer
				entry, e = mw.CreateFormFile("file", fmt.Sprintf("artifact-%d.bin", i))
				if e == nil {
					_, e = io.CopyN(entry, fillReader(i+1), fileSize)
				}
			}
			if e == nil {
				e = mw.Close()
			}
			_ = wr.CloseWithError(e)
		}()
		req, e := http.NewRequestWithContext(ctx, "POST", api.URL+"/api/v1/shares", rd)
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		r, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer func() { _ = r.Body.Close() }()
		if r.StatusCode != 200 {
			t.Fatalf("upload status %d", r.StatusCode)
		}
		if e = json.NewDecoder(r.Body).Decode(&result); e != nil {
			t.Fatal(e)
		}
	})
	part, e := url.Parse(result.URL)
	if e != nil || part.Path == "" {
		t.Fatal("receipt missing")
	}
	zipPath := "/d/" + part.Path[len("/share/"):] + "/archive.zip"
	f, e := os.CreateTemp(t.TempDir(), "receive-*.zip")
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = f.Close() }()
	measure("CAS -> streaming ZIP", func() {
		req, e := http.NewRequestWithContext(ctx, "GET", api.URL+zipPath, nil)
		if e != nil {
			t.Fatal(e)
		}
		r, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer func() { _ = r.Body.Close() }()
		if r.StatusCode != 200 {
			t.Fatalf("ZIP status %d", r.StatusCode)
		}
		if _, e = io.Copy(f, r.Body); e != nil {
			t.Fatal(e)
		}
	})
	info, e := f.Stat()
	if e != nil {
		t.Fatal(e)
	}
	bundle, e := zip.NewReader(f, info.Size())
	if e != nil || len(bundle.File) != 2 {
		t.Fatal("bad ZIP central directory")
	}
	for i, entry := range bundle.File {
		if entry.Name != fmt.Sprintf("%02d-artifact-%d.bin", i+1, i) || entry.UncompressedSize64 != uint64(fileSize) {
			t.Fatal("wrong archived file")
		}
		rc, e := entry.Open()
		if e != nil {
			t.Fatal(e)
		}
		n, e := io.Copy(io.Discard, rc)
		_ = rc.Close()
		if e != nil || n != fileSize {
			t.Fatal("archive CRC/length check failed")
		}
	}
}
