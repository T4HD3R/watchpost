package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestNewHandler_ServesSPAAndAssets(t *testing.T) {
	memFS := fstest.MapFS{
		"index.html":         {Data: []byte("<!doctype html><html><body>watchpost-ui</body></html>")},
		"assets/app-1234.js": {Data: []byte("console.log('ok');")},
		"favicon.svg":        {Data: []byte("<svg></svg>")},
	}
	h := NewHandler(memFS)

	t.Run("root returns index.html with no-cache", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "watchpost-ui") {
			t.Fatalf("unexpected body: %q", rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("expected no-cache, got %q", cc)
		}
	})

	t.Run("client route falls back to index.html", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/deliveries/dlv_abc123", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "watchpost-ui") {
			t.Fatalf("expected SPA index fallback, got %q", rec.Body.String())
		}
	})

	t.Run("hashed asset receives immutable cache header", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app-1234.js", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
			t.Fatalf("expected immutable cache-control, got %q", cc)
		}
	})

	t.Run("unknown api path returns 404 json not html", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/does-not-exist", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("expected application/json, got %q", ct)
		}
	})

	t.Run("missing static file extension returns 404", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", rec.Code)
		}
	})
}

func TestNewHandler_MissingIndexFallback(t *testing.T) {
	h := NewHandler(fstest.MapFS{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when index.html missing, got %d", rec.Code)
	}
}
