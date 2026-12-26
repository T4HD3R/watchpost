package api

import (
	"archive/zip"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

// Sessions authorize this share only. Restarting the process invalidates all unlock cookies.
type unlockWindow struct {
	expires  time.Time
	attempts int
}
type unlockGate struct {
	key     [32]byte
	mu      sync.Mutex
	windows map[string]unlockWindow
	slots   chan struct{}
}

func newUnlockGate() *unlockGate {
	g := &unlockGate{windows: map[string]unlockWindow{}, slots: make(chan struct{}, 1)}
	_, _ = rand.Read(g.key[:])
	return g
}
func (g *unlockGate) allow(ip string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	v := g.windows[ip]
	if !now.Before(v.expires) {
		if len(g.windows) >= 1024 {
			for k, w := range g.windows {
				if !now.Before(w.expires) {
					delete(g.windows, k)
				}
			}
			if len(g.windows) >= 1024 {
				return false
			}
		}
		v = unlockWindow{expires: now.Add(time.Minute)}
	}
	if v.attempts >= 5 {
		return false
	}
	v.attempts++
	g.windows[ip] = v
	return true
}
func (g *unlockGate) signature(id, exp string) string {
	m := hmac.New(sha256.New, g.key[:])
	_, _ = fmt.Fprintf(m, "watchpost-share-v1/%s/%s", id, exp)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
func (s *Server) unlocked(r *http.Request, sd domain.SignedDownload) bool {
	if sd.PasswordHash == "" {
		return true
	}
	return s.validShareCookie(r, "wp_unlock", sd.ID)
}
func (s *Server) validShareCookie(r *http.Request, name, id string) bool {
	c, e := r.Cookie(name)
	if e != nil {
		return false
	}
	exp, tag, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	n, e := strconv.ParseInt(exp, 10, 64)
	return e == nil && s.deps.Store.Clock().Now().Unix() < n && hmac.Equal([]byte(tag), []byte(s.unlock.signature(id, exp)))
}
func shareState(sd domain.SignedDownload, now time.Time) string {
	switch {
	case sd.RevokedAt != nil:
		return "revoked"
	case !now.Before(sd.ExpiresAt):
		return "expired"
	case sd.MaxDownloads > 0 && sd.DownloadCount >= sd.MaxDownloads:
		return "exhausted"
	}
	return "ready"
}
func (s *Server) handleUnlock(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	token := chi.URLParam(r, "token")
	sd, e := s.deps.Store.GetSignedDownloadByTokenHash(r.Context(), security.HashToken(token))
	if e != nil {
		http.NotFound(w, r)
		return
	}
	now := s.deps.Store.Clock().Now()
	if shareState(sd, now) != "ready" {
		s.handleSharePage(w, r)
		return
	}
	if !s.unlock.allow(s.deps.Auth.ExtractClientIP(r), now) {
		w.Header().Set("Retry-After", "60")
		s.renderPortal(w, r, false)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if r.ParseForm() != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	select {
	case s.unlock.slots <- struct{}{}:
		defer func() { <-s.unlock.slots }()
	default:
		w.Header().Set("Retry-After", "2")
		s.renderPortal(w, r, false)
		return
	}
	if !security.VerifyPassword(r.PostForm.Get("password"), sd.PasswordHash) {
		s.renderPortal(w, r, true)
		return
	}
	expires := now.Add(30 * time.Minute)
	if sd.ExpiresAt.Before(expires) {
		expires = sd.ExpiresAt
	}
	exp := strconv.FormatInt(expires.Unix(), 10)
	for _, prefix := range []string{"/share/", "/d/"} {
		http.SetCookie(w, &http.Cookie{Name: "wp_unlock", Value: exp + "." + s.unlock.signature(sd.ID, exp), Path: prefix + url.PathEscape(token), Expires: expires, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || strings.HasPrefix(s.deps.Config.WebOrigin, "https://")}) //nolint:gosec // HTTPS gets Secure; loopback HTTP development remains usable.
	}
	http.Redirect(w, r, "/share/"+url.PathEscape(token), http.StatusSeeOther)
}

type portalFile struct {
	Name, Size, Digest, Href string
	Bytes                    int64
}
type shareView struct {
	Unlock, Language, Brand, Logo, Title, Lead, State, Until, Expiry, Count, Archive, AltLang, Footer, Label string
	ZH, Locked, Available, BadPassword, Protected, Backoff                                                   bool
	Files                                                                                                    []portalFile
}

//go:embed share_portal.js
var portalScript []byte

func (s *Server) handleSharePage(w http.ResponseWriter, r *http.Request) { s.renderPortal(w, r, false) }
func (s *Server) renderPortal(w http.ResponseWriter, r *http.Request, bad bool) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	lang := r.URL.Query().Get("lang")
	if lang != "zh" && lang != "en" {
		if c, e := r.Cookie("wp_recipient_lang"); e == nil {
			lang = c.Value
		}
	} else {
		http.SetCookie(w, &http.Cookie{Name: "wp_recipient_lang", Value: lang, Path: "/share/", MaxAge: 31536000, SameSite: http.SameSiteLaxMode, HttpOnly: true, Secure: r.TLS != nil}) //nolint:gosec // HTTPS gets Secure; loopback HTTP development remains usable.
	}
	zh := lang == "zh" || (lang != "en" && strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "zh"))
	tr := func(en, cn string) string {
		if zh {
			return cn
		}
		return en
	}
	v := shareView{Unlock: "/share/" + url.PathEscape(chi.URLParam(r, "token")) + "/unlock", Language: tr("en", "zh-CN"), ZH: zh, Brand: "Watchpost", Title: tr("File delivery", "文件交付"), State: "missing", AltLang: tr("zh", "en"), BadPassword: bad}
	status := http.StatusNotFound
	token := chi.URLParam(r, "token")
	if s.deps.Store != nil && s.deps.BlobStore != nil {
		brand := s.loadBrandSettings(r.Context())
		v.Brand = brand.ProductName
		v.Footer = brand.FooterText
		if u, e := url.Parse(brand.LogoURL); e == nil && strings.HasPrefix(u.Path, "/") && !strings.HasPrefix(u.Path, "//") && u.Host == "" && u.Scheme == "" {
			v.Logo = u.Path
		}
		sd, e := s.deps.Store.GetSignedDownloadByTokenHash(r.Context(), security.HashToken(token))
		if e == nil {
			now := s.deps.Store.Clock().Now()
			v.State = shareState(sd, now)
			v.Protected = sd.PasswordHash != ""
			status = 410
			if v.State == "ready" {
				if !s.unlocked(r, sd) {
					v.Locked = true
					status = 401
				} else {
					status = 200
					v.Available = true
					v.Label = sd.Label
					v.Expiry = sd.ExpiresAt.UTC().Format(time.RFC3339)
					v.Until = sd.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC")
					if sd.MaxDownloads > 0 {
						v.Count = fmt.Sprintf("%d / %d", sd.MaxDownloads-sd.DownloadCount, sd.MaxDownloads)
					}
					items := sd.Files
					if len(items) == 0 {
						items = []domain.ShareFile{{Name: sd.Filename, Size: sd.Size, SHA256: sd.BlobSHA256}}
					}
					for i, f := range items {
						fp, _, e := s.deps.BlobStore.Open(f.SHA256)
						if e != nil {
							status = 410
							v.State = "removed"
							v.Available = false
							break
						}
						_ = fp.Close()
						href := "/d/" + url.PathEscape(token)
						if i > 0 {
							href += fmt.Sprintf("?file=%d", i)
						}
						v.Files = append(v.Files, portalFile{f.Name, domain.FormatBytes(f.Size), f.SHA256, href, f.Size})
					}
					if len(items) > 1 {
						v.Archive = "/d/" + url.PathEscape(token) + "/archive.zip"
					}
					if v.Label == "" {
						if len(items) == 1 {
							v.Label = sd.Filename
						} else {
							v.Label = tr("File bundle", "文件包")
						}
					}
				}
			}
		}
	}
	switch v.State {
	case "expired":
		v.Lead = tr("This link has expired.", "此链接已过期。")
	case "revoked":
		v.Lead = tr("The sender revoked this link.", "发送者已撤销此链接。")
	case "exhausted":
		v.Lead = tr("The download limit has been reached.", "此链接的下载次数已用完。")
	case "removed":
		v.Lead = tr("The file is no longer retained.", "文件已不再保留。")
	default:
		v.Lead = tr("This link is unavailable.", "此链接不可用。")
	}
	if h.Get("Retry-After") != "" {
		status = http.StatusTooManyRequests
		v.Backoff = true
	}
	w.WriteHeader(status)
	_ = shareTemplate.Execute(w, v)
}
func (s *Server) streamShareZIP(w http.ResponseWriter, r *http.Request, sd domain.SignedDownload) {
	if len(sd.Files) < 2 {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("Range") != "" {
		http.Error(w, "Streaming ZIP files do not support Range; download individual files to resume.", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	for _, file := range sd.Files {
		f, _, err := s.deps.BlobStore.Open(file.SHA256)
		if err != nil {
			http.Error(w, "File no longer retained", http.StatusGone)
			return
		}
		_ = f.Close()
	}
	if r.Method != "HEAD" {
		ok, e := s.deps.Store.RecordSignedDownloadHit(r.Context(), sd.ID, sd.BlobSHA256)
		if e != nil {
			http.Error(w, "Storage unavailable", http.StatusServiceUnavailable)
			return
		}
		if !ok {
			http.Error(w, "Link unavailable", http.StatusGone)
			return
		}
	}
	setSafeDownloadHeaders(w, "delivery.zip", "application/zip")
	if r.Method == "HEAD" {
		return
	}
	zw := zip.NewWriter(w)
	for i, file := range sd.Files {
		if r.Context().Err() != nil {
			return
		}
		f, _, e := s.deps.BlobStore.Open(file.SHA256)
		if e != nil {
			return
		}
		base := path.Base(strings.ReplaceAll(file.Name, "\\", "/"))
		if base == "" || base == "." || base == ".." || base == "/" {
			base = "artifact"
		}
		entry, e := zw.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%02d-%s", i+1, base), Method: zip.Store})
		if e == nil {
			_, e = io.Copy(entry, f)
		}
		_ = f.Close()
		if e != nil {
			return
		}
	}
	_ = zw.Close()
}
