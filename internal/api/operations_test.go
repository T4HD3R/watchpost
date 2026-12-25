package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTransferAdmissionAndRelease(t *testing.T) {
	enter := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	wrap := transferGate(1, nil)
	slow := wrap(func(w http.ResponseWriter, r *http.Request) { close(enter); <-release; w.WriteHeader(204) })
	go func() { defer close(done); slow(httptest.NewRecorder(), httptest.NewRequest("GET", "/d/example", nil)) }()
	<-enter
	fast := wrap(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	w := httptest.NewRecorder()
	fast(w, httptest.NewRequest("GET", "/d/other", nil))
	if w.Code != 429 || w.Header().Get("Retry-After") != "2" {
		t.Errorf("saturation: %d %v", w.Code, w.Header())
	}
	close(release)
	<-done
	w = httptest.NewRecorder()
	fast(w, httptest.NewRequest("GET", "/d/other", nil))
	if w.Code != 204 {
		t.Fatalf("did not release: %d", w.Code)
	}
}
func TestPublicBearerPathsNeverLogged(t *testing.T) {
	var b bytes.Buffer
	handler := accessLogMiddleware(slog.New(slog.NewJSONHandler(&b, nil)))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	for _, prefix := range []string{"/share/", "/d/"} {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", prefix+"test-private-value", nil))
	}
	if strings.Contains(b.String(), "test-private-value") || strings.Count(b.String(), "[redacted]") != 2 {
		t.Fatalf("logs not redacted")
	}
}
