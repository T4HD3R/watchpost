package webui

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embeddedDist embed.FS

// Handler returns an HTTP handler that serves the embedded React console SPA.
// Unknown /api/* routes return a 404 JSON error rather than index.html so API callers never receive HTML.
func Handler() http.Handler {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		return fallbackHandler("embedded web UI filesystem could not be initialized")
	}
	return NewHandler(sub)
}

// NewHandler constructs a SPA handler backed by any fs.FS (used by Handler and unit tests).
func NewHandler(distFS fs.FS) http.Handler {
	indexBytes, err := fs.ReadFile(distFS, "index.html")
	if err != nil || len(indexBytes) == 0 {
		return fallbackHandler("Web console assets are not embedded in this build. Run `pnpm --dir web build` before compiling watchpost.")
	}

	fileServer := http.FileServer(http.FS(distFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeNotFoundJSON(w, r.URL.Path)
			return
		}

		// Never return index.html for API or infrastructure paths.
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			writeNotFoundJSON(w, r.URL.Path)
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			serveIndex(w, r, indexBytes)
			return
		}

		if info, statErr := fs.Stat(distFS, cleanPath); statErr == nil && !info.IsDir() {
			if strings.HasPrefix(cleanPath, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// Missing asset files with explicit static extensions should return 404 instead of HTML.
		if ext := path.Ext(cleanPath); ext != "" && ext != ".html" {
			http.NotFound(w, r)
			return
		}

		serveIndex(w, r, indexBytes)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request, indexBytes []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(indexBytes)
}

func writeNotFoundJSON(w http.ResponseWriter, reqPath string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusNotFound,
		"title":  "ERR_NOT_FOUND",
		"detail": "route not found: " + reqPath,
	})
}

func fallbackHandler(message string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			writeNotFoundJSON(w, r.URL.Path)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(message + "\n"))
	})
}
