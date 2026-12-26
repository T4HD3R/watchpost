package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Exercise actual multipart streaming, migration, scoped cookies, ZIP and
// revocation through the assembled server. The test app uses an injected clock.
func verifyShareLifecycle(t *testing.T, ctx context.Context, base, admin string) {
	t.Helper()
	issue := func(apply bool) map[string]any {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		raw, e := json.Marshal(map[string]any{"label": "Review package", "password": "test-only-passphrase", "apply": apply, "max_downloads": 2, "notify_on_first_download": true})
		if e != nil {
			t.Fatal(e)
		}
		_ = mw.WriteField("policy", string(raw))
		for _, n := range []string{"alpha.txt", "beta.txt"} {
			part, e := mw.CreateFormFile("file", n)
			if e != nil {
				t.Fatal(e)
			}
			_, _ = io.WriteString(part, n)
		}
		_ = mw.Close()
		req, _ := http.NewRequestWithContext(ctx, "POST", base+"/api/v1/shares", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+admin)
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer func() { _ = res.Body.Close() }()
		var got map[string]any
		if e = json.NewDecoder(res.Body).Decode(&got); e != nil || res.StatusCode != 200 {
			t.Fatalf("issue: %d %v %v", res.StatusCode, got, e)
		}
		return got
	}
	preview := issue(false)
	if preview["applied"] != false || preview["share_url"] != nil {
		t.Fatalf("preview minted a link: %v", preview)
	}
	issued := issue(true)
	link, _ := url.Parse(issued["share_url"].(string))
	portal := base + link.Path
	raw := strings.Replace(portal, "/share/", "/d/", 1)
	for _, target := range []string{portal, raw, raw + "/archive.zip"} {
		res, e := http.Get(target)
		if e != nil {
			t.Fatal(e)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 401 || bytes.Contains(body, []byte("alpha.txt")) {
			t.Fatalf("locked response leaked artifact at %s (%d)", target, res.StatusCode)
		}
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	unlock, e := client.PostForm(portal+"/unlock", url.Values{"password": {"test-only-passphrase"}})
	if e != nil {
		t.Fatal(e)
	}
	_ = unlock.Body.Close()
	if unlock.StatusCode != 303 || len(unlock.Cookies()) != 2 {
		t.Fatalf("unlock: status=%d cookies=%d", unlock.StatusCode, len(unlock.Cookies()))
	}
	c := unlock.Cookies()[0]
	if !c.HttpOnly || c.Path == "/" {
		t.Fatal("unlock cookies must be scoped and HttpOnly")
	}
	get := func(method, target string) (int, []byte) {
		req, _ := http.NewRequestWithContext(ctx, method, target, nil)
		req.AddCookie(c)
		res, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if e != nil {
			t.Fatal(e)
		}
		return res.StatusCode, b
	}
	if status, b := get("GET", portal+"?lang=zh"); status != 200 || !bytes.Contains(b, []byte("Review package")) || !bytes.Contains(b, []byte("下载文件")) {
		t.Fatalf("recipient portal %d", status)
	}
	if status, _ := get("HEAD", raw+"/archive.zip"); status != 200 {
		t.Fatalf("zip HEAD: %d", status)
	}
	st, b := get("GET", raw+"/archive.zip")
	if st != 200 {
		t.Fatalf("zip: %d", st)
	}
	zr, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil || len(zr.File) != 2 {
		t.Fatalf("zip invalid: %v", e)
	}
	for _, f := range zr.File {
		rc, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(rc)
		_ = rc.Close()
		if e != nil || !strings.HasSuffix(f.Name, string(b)) {
			t.Fatal("zip file corrupted")
		}
	}
	ls := doJSONContext(t, ctx, base+"/api/v1/shares?q=Review&status=active", http.MethodGet, admin, nil)
	if ls.StatusCode != 200 || strings.Contains(ls.Body, "test-only-passphrase") || strings.Contains(ls.Body, "argon2") {
		t.Fatal("unsafe listing")
	}
	id := issued["id"].(string)
	for _, apply := range []bool{false, true} {
		out := doJSONContext(t, ctx, base+"/api/v1/shares/"+id+"/revoke", "POST", admin, map[string]any{"apply": apply})
		if out.StatusCode != 200 || out.JSON["applied"] != apply {
			t.Fatalf("revoke %v %s", apply, out.Body)
		}
	}
	if status, _ := get("GET", raw); status != 410 {
		t.Fatalf("revoked raw download: %d", status)
	}
}
