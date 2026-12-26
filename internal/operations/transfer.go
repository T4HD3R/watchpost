package operations

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type TransferOptions struct {
	Rule, Name, Filename, Password, Label, ResumeID string
	Quick, DryRun                                   bool
	TTL, Limit                                      int
	Progress                                        func(int64, int64)
}

func (c Client) transferHTTP(ctx context.Context, method, path, ct string, r io.Reader, headers map[string]string) (*http.Response, error) {
	req, e := http.NewRequestWithContext(ctx, method, c.origin+path, r)
	if e != nil {
		return nil, e
	}
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Watchpost-Client", c.via)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := *c.transport
	client.Timeout = 0
	return client.Do(req)
}
func transferResult(res *http.Response) (map[string]any, error) {

	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, fmt.Errorf("transfer returned HTTP %d; inspect the configured quota, access scope and upload offset", res.StatusCode)
	}
	var out map[string]any
	e := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
	return out, e
}
func (c Client) Transfer(ctx context.Context, o TransferOptions, stdin io.Reader) (map[string]any, error) {
	if !o.Quick && (o.Rule == "" || strings.ContainsAny(o.Rule, "/\\?#%")) {
		return nil, errors.New("push requires a valid --rule ID")
	}
	if o.Filename == "" {
		o.Filename = "-"
	}
	input := stdin
	var f *os.File
	var size int64 = -1
	if o.Filename != "-" {
		var e error
		f, e = os.Open(o.Filename)
		if e != nil {
			return nil, e
		}
		defer func() { _ = f.Close() }()
		stat, e := f.Stat()
		if e != nil {
			return nil, e
		}
		if !stat.Mode().IsRegular() {
			return nil, errors.New("expected a regular file; use - for piped input")
		}
		size = stat.Size()
		input = f
		if o.Name == "" {
			o.Name = filepath.Base(o.Filename)
		}
	}
	if o.Name == "" || strings.ContainsAny(o.Name, "/\\\r\n") {
		return nil, errors.New("provide --name for standard input, without directory components")
	}
	if o.DryRun {
		return map[string]any{"applied": false, "filename": o.Name, "size": size, "resumable": f != nil && (size > 16<<20 || o.ResumeID != ""), "rule_id": o.Rule}, nil
	}
	if c.token == "" {
		return nil, errors.New("set WATCHPOST_CLIENT_TOKEN to an operator credential")
	}
	policy := map[string]any{"ttl_seconds": o.TTL, "max_downloads": o.Limit, "password": o.Password, "label": o.Label, "apply": true}
	if f != nil && (size > 16<<20 || o.ResumeID != "") {
		return c.sendChunks(ctx, o, f, size, policy)
	}
	if !o.Quick {
		res, e := c.transferHTTP(ctx, "PUT", "/api/v1/rules/"+url.PathEscape(o.Rule)+"/upload/"+url.PathEscape(o.Name), "application/octet-stream", input, nil)
		if e != nil {
			return nil, e
		}
		defer func() { _ = res.Body.Close() }()
		return transferResult(res)
	}
	rd, wr := io.Pipe()
	mw := multipart.NewWriter(wr)
	go func() {
		var err error
		defer func() { _ = wr.CloseWithError(err) }()
		raw, e := json.Marshal(policy)
		if e != nil {
			err = e
			return
		}
		if err = mw.WriteField("policy", string(raw)); err != nil {
			return
		}
		part, e := mw.CreateFormFile("file", o.Name)
		if e != nil {
			err = e
			return
		}
		if _, err = io.Copy(part, input); err == nil {
			err = mw.Close()
		}
	}()
	res, e := c.transferHTTP(ctx, "POST", "/api/v1/shares", mw.FormDataContentType(), rd, nil)
	_ = rd.Close()
	if e != nil {
		return nil, e
	}
	defer func() { _ = res.Body.Close() }()
	return transferResult(res)
}
func (c Client) sendChunks(ctx context.Context, o TransferOptions, f *os.File, size int64, policy map[string]any) (map[string]any, error) {
	id := o.ResumeID
	if id == "" {
		digest := sha256.New()
		if _, e := io.Copy(digest, f); e != nil {
			return nil, e
		}
		payload := map[string]any{"filename": o.Name, "size": size, "sha256": hex.EncodeToString(digest.Sum(nil)), "rule_id": o.Rule, "quick_share": o.Quick}
		created, e := c.request(ctx, "POST", "/api/v1/uploads", payload, true)
		if e != nil {
			return nil, e
		}
		id, _ = created["upload_id"].(string)
	}
	if len(id) != 24 || !strings.HasPrefix(id, "upl_") {
		return nil, errors.New("invalid upload session")
	}
	if _, e := hex.DecodeString(id[4:]); e != nil {
		return nil, errors.New("invalid upload session")
	}
	base := "/api/v1/uploads/" + id
	head := func() (int64, error) {
		res, e := c.transferHTTP(ctx, "HEAD", base, "", nil, nil)
		if e != nil {
			return 0, e
		}
		_ = res.Body.Close()
		n, e := strconv.ParseInt(res.Header.Get("Upload-Offset"), 10, 64)
		total, te := strconv.ParseInt(res.Header.Get("Upload-Length"), 10, 64)
		if res.StatusCode != 204 || e != nil || te != nil || total != size || n < 0 || n > size {
			return 0, errors.New("server rejected session or local file length changed")
		}
		return n, nil
	}
	off, e := head()
	if e != nil {
		return nil, e
	}
	failures := 0
	for off < size {
		n := min(int64(8<<20), size-off)
		res, e := c.transferHTTP(ctx, "PATCH", base, "application/offset+octet-stream", io.NewSectionReader(f, off, n), map[string]string{"Upload-Offset": strconv.FormatInt(off, 10)})
		ok := false
		if e == nil {
			_ = res.Body.Close()
			reported, er := strconv.ParseInt(res.Header.Get("Upload-Offset"), 10, 64)
			ok = res.StatusCode == 204 && er == nil && reported == off+n
			if !ok && res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != 409 && res.StatusCode != 429 {
				return nil, fmt.Errorf("upload rejected: HTTP %d", res.StatusCode)
			}
		}
		if !ok {
			failures++
			if failures > 3 {
				return nil, fmt.Errorf("upload interrupted; resume this same file with --resume %s", id)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(failures) * 200 * time.Millisecond):
			}
			off, e = head()
			if e != nil {
				return nil, fmt.Errorf("resume with --resume %s: %w", id, e)
			}
			continue
		}
		off += n
		failures = 0
		if o.Progress != nil {
			o.Progress(off, size)
		}
	}
	data, _ := json.Marshal(policy)
	res, e := c.transferHTTP(ctx, "POST", base+"/complete", "application/json", bytes.NewReader(data), nil)
	if e != nil {
		return nil, fmt.Errorf("retry completion with --resume %s: %w", id, e)
	}
	defer func() { _ = res.Body.Close() }()
	return transferResult(res)
}
