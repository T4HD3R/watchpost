package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func verifyResumable(t *testing.T, ctx context.Context, base, key string) {
	t.Helper()
	payload := []byte("resumed across two requests")
	sum := fmt.Sprintf("%x", sha256.Sum256(payload))
	create := func(digest string) string {
		x := doJSONContext(t, ctx, base+"/api/v1/uploads", "POST", key, map[string]any{"quick_share": true, "filename": "cli.dat", "size": len(payload), "sha256": digest})
		if x.StatusCode != 201 {
			t.Fatalf("create: %d %s", x.StatusCode, x.Body)
		}
		return base + "/api/v1/uploads/" + x.JSON["upload_id"].(string)
	}
	request := func(target, method, off string, body []byte, want int) http.Header {
		req, _ := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		if method == "PATCH" {
			req.Header.Set("Content-Type", "application/offset+octet-stream")
			req.Header.Set("Upload-Offset", off)
		}
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s: expected %d, got %d %s", method, want, res.StatusCode, b)
		}
		return res.Header
	}
	u := create(sum)
	request(u, "PATCH", "0", payload[:7], 204)
	request(u, "PATCH", "0", payload[7:], 409)
	if h := request(u, "HEAD", "", nil, 204); h.Get("Upload-Offset") != "7" {
		t.Fatal("incorrect persisted offset")
	}
	request(u+"/complete", "POST", "", nil, 409)
	request(u, "PATCH", "7", payload[7:], 204)
	c := doJSONContext(t, ctx, u+"/complete", "POST", key, nil)
	c2 := doJSONContext(t, ctx, u+"/complete", "POST", key, nil)
	if c.StatusCode != 200 || c2.StatusCode != 200 || c.JSON["id"] != c2.JSON["id"] || c.JSON["share_url"] != c2.JSON["share_url"] {
		t.Fatalf("completion replay: %s / %s", c.Body, c2.Body)
	}
	bad := create(strings.Repeat("0", 64))
	request(bad, "PATCH", "0", payload, 204)
	request(bad+"/complete", "POST", "", nil, 422)
}
