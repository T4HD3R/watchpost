package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/composer"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

const (
	emptySHA256           = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	responseBodyLimit     = 2048
	multipartThreshold    = 32 << 20 // 32 MiB
	multipartPartSize     = 16 << 20 // 16 MiB
	hashStreamBufSize     = 64 * 1024
	defaultPresignTTLSecs = 604800 // 7 days (SigV4 maximum)
	maxPresignTTLSecs     = 604800
	minPresignTTLSecs     = 60
)

// S3Driver uploads artifacts to any S3-compatible object store (AWS S3, Cloudflare R2, MinIO, Aliyun OSS)
// using pure-Go AWS Signature Version 4 (AWS4-HMAC-SHA256) with O(1)-memory streaming (Single PUT <= 32 MiB,
// Multipart Upload with 16 MiB parts > 32 MiB) and SigV4 Presigned GET URLs for Stage 2 notifications.
type S3Driver struct {
	ssrf    security.SSRFPolicy
	sandbox *security.PathSandbox
	clock   domain.Clock
	version string
}

func NewS3Driver(ssrf security.SSRFPolicy, clock domain.Clock, version string) *S3Driver {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	return &S3Driver{ssrf: ssrf, clock: clock, version: version}
}

func (d *S3Driver) SetSandbox(sb *security.PathSandbox) {
	d.sandbox = sb
}

func RegisterAll(reg *channels.Registry, ssrf security.SSRFPolicy, clock domain.Clock, version string) {
	reg.Register(NewS3Driver(ssrf, clock, version))
}

func RegisterAllWithSandbox(reg *channels.Registry, ssrf security.SSRFPolicy, sandbox *security.PathSandbox, clock domain.Clock, version string) {
	drv := NewS3Driver(ssrf, clock, version)
	drv.SetSandbox(sandbox)
	reg.Register(drv)
}

func (d *S3Driver) Kind() domain.ChannelDriver       { return domain.DriverS3 }
func (d *S3Driver) Category() domain.ChannelCategory { return domain.CategoryStorage }
func (d *S3Driver) SecretFields() []string {
	return []string{"access_key_id", "secret_access_key", "session_token"}
}

func (d *S3Driver) ValidateConfig(cfg map[string]any) error {
	if strVal(cfg, "bucket") == "" {
		return domain.ValidationError("s3 bucket is required", map[string]any{"field": "bucket"})
	}
	if strVal(cfg, "region") == "" {
		return domain.ValidationError("s3 region is required (use 'auto' for R2 or 'us-east-1' for MinIO)", map[string]any{"field": "region"})
	}
	if strVal(cfg, "access_key_id") == "" || strVal(cfg, "secret_access_key") == "" {
		return domain.ValidationError("s3 access_key_id and secret_access_key are required", map[string]any{"field": "access_key_id"})
	}
	if ep := strVal(cfg, "endpoint"); ep != "" && !strings.HasPrefix(ep, "http://") && !strings.HasPrefix(ep, "https://") {
		return domain.ValidationError("s3 endpoint must start with http:// or https://", map[string]any{"field": "endpoint"})
	}
	if pub := strVal(cfg, "public_base_url"); pub != "" && !strings.HasPrefix(pub, "http://") && !strings.HasPrefix(pub, "https://") {
		return domain.ValidationError("s3 public_base_url must start with http:// or https://", map[string]any{"field": "public_base_url"})
	}
	return nil
}

// Test verifies credentials and bucket reachability via signed HeadBucket.
func (d *S3Driver) Test(ctx context.Context, _ domain.Channel, cfg map[string]any) (map[string]any, error) {
	if err := d.ValidateConfig(cfg); err != nil {
		return nil, err
	}
	targetURL, err := buildObjectURL(cfg, "")
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(intVal(cfg, "timeout_seconds", 20)) * time.Second
	client := security.NewSafeHTTPClient(d.ssrf, timeout)

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, targetURL, nil)
	if err != nil {
		return nil, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid s3 bucket URL", err, nil)
	}
	req.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
	signV4(req, cfg, emptySHA256, d.clock.Now())

	resp, err := client.Do(req)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return nil, err
		}
		return nil, domain.TransientDeliveryError("s3 endpoint unreachable", err, nil)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, responseBodyLimit))
	_ = resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return map[string]any{
			"status":      "ok",
			"status_code": resp.StatusCode,
			"bucket":      strVal(cfg, "bucket"),
			"region":      strVal(cfg, "region"),
		}, nil
	}
	return nil, classifyS3Status(resp.StatusCode, raw)
}

type uploadItem struct {
	key         string
	contentType string
	filePath    string
	size        int64
	sha256      string
	inlineData  []byte // used only for small rendered-template fallback when no file exists
	artifactKey string // primary key in SendResult.ArtifactURLs (BlobSHA256 or filename)
	altKeys     []string
}

func (d *S3Driver) Send(ctx context.Context, req channels.SendRequest) (channels.SendResult, error) {
	cfg := req.DecryptedConfig
	if err := d.ValidateConfig(cfg); err != nil {
		return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, err.Error(), err, nil)
	}

	now := d.clock.Now()
	plan := req.Delivery.Plan
	keyTpl := strVal(plan.TargetConfig, "key_template")
	prefix := strVal(plan.TargetConfig, "prefix_override")
	if prefix == "" {
		prefix = strVal(cfg, "prefix")
	}

	tplCtx := composer.BuildContext(plan, req.Delivery.ID, req.AttemptNumber, req.Attachments, now, req.DetailURL, composer.DefaultBrand())
	items, err := d.collectUploadItems(req, keyTpl, prefix, tplCtx, now)
	if err != nil {
		return channels.SendResult{}, err
	}

	keys := make([]string, 0, len(items))
	var totalBytes int64
	for _, it := range items {
		keys = append(keys, it.key)
		totalBytes += it.size
	}
	preview := fmt.Sprintf("S3 PUT bucket=%s objects=%d keys=%s (%s)",
		strVal(cfg, "bucket"), len(items), strings.Join(keys, ", "), domain.FormatBytes(totalBytes))

	if req.DryRun {
		return channels.SendResult{
			ExternalID:     "dry-run-" + req.Delivery.ID,
			RequestPreview: preview,
			ResponseSummary: map[string]any{
				"dry_run":     true,
				"bucket":      strVal(cfg, "bucket"),
				"keys":        keys,
				"total_bytes": totalBytes,
			},
		}, nil
	}

	// Render optional custom object metadata (x-amz-meta-*).
	metaHeaders := map[string]string{}
	if rawMeta, ok := plan.TargetConfig["metadata"].(map[string]any); ok {
		for mk, mv := range rawMeta {
			if ms, ok := mv.(string); ok {
				rendered, rErr := composer.RenderString(ms, tplCtx)
				if rErr != nil {
					return channels.SendResult{}, domain.PermanentDeliveryError(domain.ErrCodeTemplateSyntax, rErr.Error(), rErr, nil)
				}
				cleanKey := strings.ToLower(strings.TrimSpace(mk))
				if cleanKey != "" {
					metaHeaders["x-amz-meta-"+cleanKey] = rendered
				}
			}
		}
	}

	storageClass := strVal(plan.TargetConfig, "storage_class")
	if storageClass == "" {
		storageClass = strVal(cfg, "storage_class")
	}
	acl := strVal(plan.TargetConfig, "acl")
	if acl == "" {
		acl = strVal(cfg, "acl")
	}

	presignTTL := resolvePresignTTL(plan.TargetConfig, cfg)
	respHeaderTimeout := time.Duration(intVal(cfg, "timeout_seconds", 30)) * time.Second
	client := security.NewSafeStreamingHTTPClient(d.ssrf, respHeaderTimeout)

	uploaded := make([]map[string]any, 0, len(items))
	artifactURLs := make(map[string]string, len(items))
	lastETag := ""

	for _, it := range items {
		objURL, uErr := buildObjectURL(cfg, it.key)
		if uErr != nil {
			return channels.SendResult{}, uErr
		}

		var etag string
		var upErr error
		if it.filePath != "" && it.size > multipartThreshold {
			etag, upErr = d.uploadMultipart(ctx, client, cfg, objURL, it, storageClass, acl, metaHeaders)
		} else {
			etag, upErr = d.uploadSinglePut(ctx, client, cfg, objURL, it, storageClass, acl, metaHeaders)
		}
		if upErr != nil {
			return channels.SendResult{}, upErr
		}

		lastETag = etag
		dlURL, urlErr := d.buildArtifactURL(cfg, it.key, presignTTL, d.clock.Now())
		if urlErr == nil && dlURL != "" {
			if it.artifactKey != "" {
				artifactURLs[it.artifactKey] = dlURL
			}
			for _, ak := range it.altKeys {
				if ak != "" {
					if _, exists := artifactURLs[ak]; !exists {
						artifactURLs[ak] = dlURL
					}
				}
			}
		}

		uploaded = append(uploaded, map[string]any{
			"key":          it.key,
			"size":         it.size,
			"content_type": it.contentType,
			"etag":         etag,
			"download_url": dlURL,
			"multipart":    it.filePath != "" && it.size > multipartThreshold,
		})
	}

	extID := lastETag
	if extID == "" && len(keys) > 0 {
		extID = fmt.Sprintf("s3://%s/%s", strVal(cfg, "bucket"), keys[0])
	}
	return channels.SendResult{
		ExternalID:     extID,
		RequestPreview: preview,
		ResponseSummary: map[string]any{
			"bucket":      strVal(cfg, "bucket"),
			"objects":     uploaded,
			"total_bytes": totalBytes,
		},
		ArtifactURLs: artifactURLs,
	}, nil
}

func (d *S3Driver) uploadSinglePut(
	ctx context.Context,
	client *http.Client,
	cfg map[string]any,
	objURL string,
	it uploadItem,
	storageClass, acl string,
	metaHeaders map[string]string,
) (string, error) {
	var body io.Reader
	var payloadHash string
	var closer io.Closer

	if it.size == 0 {
		payloadHash = emptySHA256
		body = http.NoBody
	} else if it.filePath != "" {
		f, err := os.Open(it.filePath) //nolint:gosec // CAS blob or sandbox-validated file path
		if err != nil {
			return "", domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to open file for S3 upload", err, map[string]any{"key": it.key})
		}
		closer = f
		defer func() { _ = closer.Close() }()

		payloadHash = it.sha256
		if payloadHash == "" {
			h, hErr := hashReaderStream(io.NewSectionReader(f, 0, it.size))
			if hErr != nil {
				return "", domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to hash file for S3 upload", hErr, map[string]any{"key": it.key})
			}
			payloadHash = h
		}
		body = io.NewSectionReader(f, 0, it.size)
	} else {
		sum := sha256.Sum256(it.inlineData)
		payloadHash = hex.EncodeToString(sum[:])
		body = bytes.NewReader(it.inlineData)
	}

	httpReq, reqErr := http.NewRequestWithContext(ctx, http.MethodPut, objURL, body)
	if reqErr != nil {
		return "", domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid s3 object URL", reqErr, nil)
	}
	httpReq.ContentLength = it.size
	httpReq.Header.Set("Content-Type", it.contentType)
	httpReq.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
	if storageClass != "" {
		httpReq.Header.Set("x-amz-storage-class", storageClass)
	}
	if acl != "" {
		httpReq.Header.Set("x-amz-acl", acl)
	}
	for hk, hv := range metaHeaders {
		httpReq.Header.Set(hk, hv)
	}
	signV4(httpReq, cfg, payloadHash, d.clock.Now())

	resp, doErr := client.Do(httpReq)
	if doErr != nil {
		if _, isApp := domain.AsAppError(doErr); isApp {
			return "", doErr
		}
		return "", domain.TransientDeliveryError("s3 upload network error", doErr, map[string]any{"key": it.key})
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, responseBodyLimit))
	_ = resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", classifyS3Status(resp.StatusCode, raw)
	}
	return strings.Trim(resp.Header.Get("ETag"), `"`), nil
}

type initiateMultipartResult struct {
	UploadID string `xml:"UploadId"`
}

type completeMultipartUpload struct {
	XMLName xml.Name        `xml:"CompleteMultipartUpload"`
	Parts   []completedPart `xml:"Part"`
}

type completedPart struct {
	PartNumber int    `xml:"PartNumber"`
	ETag       string `xml:"ETag"`
}

type completeMultipartResult struct {
	XMLName xml.Name
	ETag    string `xml:"ETag"`
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

func computeMultipartPartSize(size int64) int64 {
	const maxS3Parts = 10000
	partSize := int64(multipartPartSize) // 16 MiB default
	if size > partSize*maxS3Parts {
		partSize = (size + maxS3Parts - 1) / maxS3Parts
		const miB = 1 << 20
		partSize = ((partSize + miB - 1) / miB) * miB
	}
	return partSize
}

func (d *S3Driver) uploadMultipart(
	ctx context.Context,
	client *http.Client,
	cfg map[string]any,
	objURL string,
	it uploadItem,
	storageClass, acl string,
	metaHeaders map[string]string,
) (string, error) {
	f, err := os.Open(it.filePath) //nolint:gosec // CAS blob or sandbox-validated file path
	if err != nil {
		return "", domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to open file for S3 multipart upload", err, map[string]any{"key": it.key})
	}
	defer func() { _ = f.Close() }()

	// 1. CreateMultipartUpload: POST <objURL>?uploads=
	initURL, err := appendQueryParam(objURL, "uploads", "")
	if err != nil {
		return "", domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid s3 object URL", err, nil)
	}
	initReq, err := http.NewRequestWithContext(ctx, http.MethodPost, initURL, nil)
	if err != nil {
		return "", domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid s3 multipart init URL", err, nil)
	}
	initReq.Header.Set("Content-Type", it.contentType)
	initReq.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
	if storageClass != "" {
		initReq.Header.Set("x-amz-storage-class", storageClass)
	}
	if acl != "" {
		initReq.Header.Set("x-amz-acl", acl)
	}
	for hk, hv := range metaHeaders {
		initReq.Header.Set(hk, hv)
	}
	signV4(initReq, cfg, emptySHA256, d.clock.Now())

	initResp, err := client.Do(initReq)
	if err != nil {
		if _, isApp := domain.AsAppError(err); isApp {
			return "", err
		}
		return "", domain.TransientDeliveryError("s3 initiate multipart network error", err, map[string]any{"key": it.key})
	}
	initRaw, _ := io.ReadAll(io.LimitReader(initResp.Body, 16*1024))
	_ = initResp.Body.Close()
	if initResp.StatusCode < 200 || initResp.StatusCode >= 300 {
		return "", classifyS3Status(initResp.StatusCode, initRaw)
	}
	var initParsed initiateMultipartResult
	if err := xml.Unmarshal(initRaw, &initParsed); err != nil || strings.TrimSpace(initParsed.UploadID) == "" {
		return "", domain.PermanentDeliveryError(domain.ErrCodeDeliveryPermanent, "s3 initiate multipart response missing UploadId", err, map[string]any{"key": it.key})
	}
	uploadID := strings.TrimSpace(initParsed.UploadID)

	abort := func() {
		abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		abortURL, uErr := appendQueryParam(objURL, "uploadId", uploadID)
		if uErr != nil {
			return
		}
		abortReq, rErr := http.NewRequestWithContext(abortCtx, http.MethodDelete, abortURL, nil)
		if rErr != nil {
			return
		}
		abortReq.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
		signV4(abortReq, cfg, emptySHA256, d.clock.Now())
		if aResp, aErr := client.Do(abortReq); aErr == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(aResp.Body, responseBodyLimit))
			_ = aResp.Body.Close()
		}
	}

	// 2. Upload parts (16 MiB default, auto-scaled for >160 GiB so part count <= 10,000)
	// using two-pass io.SectionReader with transient 5xx/network retry before aborting.
	partSize := computeMultipartPartSize(it.size)
	var parts []completedPart
	partNum := 1
	for offset := int64(0); offset < it.size; offset += partSize {
		partLen := min(partSize, it.size-offset)

		partHash, hErr := hashReaderStream(io.NewSectionReader(f, offset, partLen))
		if hErr != nil {
			abort()
			return "", domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to hash multipart chunk", hErr, map[string]any{"key": it.key, "part": partNum})
		}

		partURL, uErr := appendQueryParams(objURL, map[string]string{
			"partNumber": strconv.Itoa(partNum),
			"uploadId":   uploadID,
		})
		if uErr != nil {
			abort()
			return "", domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid s3 part URL", uErr, nil)
		}

		var etag string
		var lastPartErr error
		const maxPartAttempts = 3
		for attempt := 0; attempt < maxPartAttempts; attempt++ {
			if attempt > 0 {
				select {
				case <-ctx.Done():
					abort()
					return "", ctx.Err()
				case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
				}
			}
			partBody := io.NewSectionReader(f, offset, partLen)
			partReq, rErr := http.NewRequestWithContext(ctx, http.MethodPut, partURL, partBody)
			if rErr != nil {
				abort()
				return "", domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid s3 part request", rErr, nil)
			}
			partReq.ContentLength = partLen
			partReq.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
			signV4(partReq, cfg, partHash, d.clock.Now())

			pResp, pErr := client.Do(partReq)
			if pErr != nil {
				if _, isApp := domain.AsAppError(pErr); isApp {
					abort()
					return "", pErr
				}
				lastPartErr = domain.TransientDeliveryError("s3 upload part network error", pErr, map[string]any{"key": it.key, "part": partNum})
				continue
			}
			pRaw, _ := io.ReadAll(io.LimitReader(pResp.Body, responseBodyLimit))
			_ = pResp.Body.Close()
			if pResp.StatusCode >= 200 && pResp.StatusCode < 300 {
				etag = strings.TrimSpace(pResp.Header.Get("ETag"))
				if etag == "" {
					etag = `"` + partHash[:32] + `"`
				}
				lastPartErr = nil
				break
			}
			lastPartErr = classifyS3Status(pResp.StatusCode, pRaw)
			if !domain.IsRetryable(lastPartErr) {
				abort()
				return "", lastPartErr
			}
		}
		if lastPartErr != nil {
			abort()
			return "", lastPartErr
		}
		parts = append(parts, completedPart{PartNumber: partNum, ETag: etag})
		partNum++
	}

	// 3. CompleteMultipartUpload: POST <objURL>?uploadId=<id>
	completeBody, err := xml.Marshal(completeMultipartUpload{Parts: parts})
	if err != nil {
		abort()
		return "", err
	}
	completeHashSum := sha256.Sum256(completeBody)
	completeHash := hex.EncodeToString(completeHashSum[:])

	completeURL, err := appendQueryParam(objURL, "uploadId", uploadID)
	if err != nil {
		abort()
		return "", err
	}
	compReq, err := http.NewRequestWithContext(ctx, http.MethodPost, completeURL, bytes.NewReader(completeBody))
	if err != nil {
		abort()
		return "", err
	}
	compReq.ContentLength = int64(len(completeBody))
	compReq.Header.Set("Content-Type", "application/xml")
	compReq.Header.Set("User-Agent", fmt.Sprintf("watchpost/%s", d.version))
	signV4(compReq, cfg, completeHash, d.clock.Now())

	cResp, err := client.Do(compReq)
	if err != nil {
		abort()
		if _, isApp := domain.AsAppError(err); isApp {
			return "", err
		}
		return "", domain.TransientDeliveryError("s3 complete multipart network error", err, map[string]any{"key": it.key})
	}
	cRaw, _ := io.ReadAll(io.LimitReader(cResp.Body, 16*1024))
	_ = cResp.Body.Close()
	if cResp.StatusCode < 200 || cResp.StatusCode >= 300 {
		abort()
		return "", classifyS3Status(cResp.StatusCode, cRaw)
	}
	var compRes completeMultipartResult
	if xmlErr := xml.Unmarshal(cRaw, &compRes); xmlErr != nil {
		abort()
		return "", domain.TransientDeliveryError("s3 complete multipart returned malformed XML", xmlErr, map[string]any{"key": it.key})
	}
	// S3 can return HTTP 200 OK with an <Error> XML body during CompleteMultipartUpload.
	if compRes.XMLName.Local == "Error" || compRes.Code != "" {
		abort()
		return "", domain.TransientDeliveryError(fmt.Sprintf("s3 complete multipart error %s: %s", compRes.Code, compRes.Message), nil, map[string]any{"key": it.key, "code": compRes.Code})
	}
	etag := strings.Trim(compRes.ETag, `"`)
	if etag == "" {
		etag = strings.Trim(cResp.Header.Get("ETag"), `"`)
	}
	if etag == "" {
		abort()
		return "", domain.TransientDeliveryError("s3 complete multipart response missing ETag", nil, map[string]any{"key": it.key})
	}
	return etag, nil
}

func (d *S3Driver) buildArtifactURL(cfg map[string]any, objectKey string, ttl time.Duration, now time.Time) (string, error) {
	if pubBase := strings.TrimRight(strVal(cfg, "public_base_url"), "/"); pubBase != "" {
		encodedKey := strings.TrimLeft(awsEncodePath(objectKey), "/")
		return pubBase + "/" + encodedKey, nil
	}
	return PresignGetURL(cfg, objectKey, ttl, now)
}

// PresignGetURL builds a pure-Go AWS Signature Version 4 pre-signed GET URL for an S3 object.
// TTL is clamped to [60s, 604800s] (SigV4 maximum of 7 days).
func PresignGetURL(cfg map[string]any, objectKey string, ttl time.Duration, now time.Time) (string, error) {
	rawURL, err := buildObjectURL(cfg, objectKey)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid s3 object URL for presign", err, nil)
	}

	secs := int(ttl.Seconds())
	if secs <= 0 {
		secs = defaultPresignTTLSecs
	}
	if secs < minPresignTTLSecs {
		secs = minPresignTTLSecs
	}
	if secs > maxPresignTTLSecs {
		secs = maxPresignTTLSecs
	}

	utcNow := now.UTC()
	amzDate := utcNow.Format("20060102T150405Z")
	dateStamp := utcNow.Format("20060102")
	region := strVal(cfg, "region")
	accessKey := strVal(cfg, "access_key_id")
	secretKey := strVal(cfg, "secret_access_key")
	sessionToken := strVal(cfg, "session_token")
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, region)

	q := u.Query()
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", accessKey+"/"+scope)
	q.Set("X-Amz-Date", amzDate)
	q.Set("X-Amz-Expires", strconv.Itoa(secs))
	q.Set("X-Amz-SignedHeaders", "host")
	if sessionToken != "" {
		q.Set("X-Amz-Security-Token", sessionToken)
	}

	canonURI := awsEncodePath(u.Path)
	canonQuery := awsEncodeQuery(q)
	canonHost := normalizeSigV4Host(u.Scheme, u.Host)
	canonHeaders := "host:" + canonHost + "\n"

	canonicalRequest := strings.Join([]string{
		http.MethodGet,
		canonURI,
		canonQuery,
		canonHeaders,
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")

	crHash := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hex.EncodeToString(crHash[:]),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	u.RawQuery = canonQuery + "&X-Amz-Signature=" + signature
	return u.String(), nil
}

func resolvePresignTTL(targetCfg, channelCfg map[string]any) time.Duration {
	secs := intVal(targetCfg, "presign_ttl_seconds", 0)
	if secs <= 0 {
		secs = intVal(channelCfg, "presign_ttl_seconds", defaultPresignTTLSecs)
	}
	if secs < minPresignTTLSecs {
		secs = minPresignTTLSecs
	}
	if secs > maxPresignTTLSecs {
		secs = maxPresignTTLSecs
	}
	return time.Duration(secs) * time.Second
}

func normalizeSigV4Host(scheme, host string) string {
	switch strings.ToLower(scheme) {
	case "https":
		return strings.TrimSuffix(host, ":443")
	case "http":
		return strings.TrimSuffix(host, ":80")
	default:
		return host
	}
}

func (d *S3Driver) resolveSourcePath(att *domain.AttachmentRecord, fallbackPath string) (string, error) {
	if att != nil && att.SnapshotPath != "" {
		return att.SnapshotPath, nil
	}
	src := fallbackPath
	if att != nil && att.SourcePath != "" {
		src = att.SourcePath
	}
	if src != "" && d.sandbox != nil {
		return d.sandbox.Resolve(src)
	}
	return src, nil
}

func attachTriggeredFileEnabled(targetCfg map[string]any) bool {
	if targetCfg == nil {
		return true
	}
	if v, ok := targetCfg["attach_triggered_file"].(bool); ok {
		return v
	}
	return true
}

func (d *S3Driver) collectUploadItems(req channels.SendRequest, keyTpl, prefix string, tplCtx map[string]any, now time.Time) ([]uploadItem, error) {
	plan := req.Delivery.Plan
	tz := plan.Timezone

	if len(req.Attachments) > 0 {
		items := make([]uploadItem, 0, len(req.Attachments))
		for i := range req.Attachments {
			att := req.Attachments[i]
			if att.LinkOnly {
				continue
			}
			src, sbErr := d.resolveSourcePath(&att, "")
			if sbErr != nil {
				return nil, sbErr
			}
			info, err := os.Stat(src)
			if err != nil {
				return nil, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to inspect attachment for S3 upload", err, map[string]any{"file": att.SourceName})
			}
			key, err := composer.RenderS3Key(keyTpl, tplCtx, &att, prefix, now, tz)
			if err != nil {
				return nil, domain.PermanentDeliveryError(domain.ErrCodeTemplateSyntax, err.Error(), err, nil)
			}
			ct := att.ContentType
			if ct == "" {
				ct = "application/octet-stream"
			}
			sha := att.BlobSHA256
			if sha == "" {
				sha = att.SHA256
			}
			artKey := sha
			if artKey == "" {
				artKey = att.DeliveredName
			}
			items = append(items, uploadItem{
				key:         key,
				contentType: ct,
				filePath:    src,
				size:        info.Size(),
				sha256:      sha,
				artifactKey: artKey,
				altKeys:     []string{att.SHA256, att.DeliveredName, att.SourceName},
			})
		}
		if len(items) > 0 {
			return items, nil
		}
	}

	if plan.File != nil && plan.File.Path != "" && attachTriggeredFileEnabled(plan.TargetConfig) {
		safePath, sbErr := d.resolveSourcePath(nil, plan.File.Path)
		if sbErr != nil {
			return nil, sbErr
		}
		info, err := os.Stat(safePath)
		if err != nil {
			return nil, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "failed to inspect triggering file for S3 upload", err, nil)
		}
		att := domain.AttachmentRecord{
			SourcePath:    safePath,
			SourceName:    plan.File.Name,
			DeliveredName: plan.File.Name,
			Size:          info.Size(),
			SHA256:        plan.File.SHA256,
			ContentType:   "application/octet-stream",
		}
		key, err := composer.RenderS3Key(keyTpl, tplCtx, &att, prefix, now, tz)
		if err != nil {
			return nil, domain.PermanentDeliveryError(domain.ErrCodeTemplateSyntax, err.Error(), err, nil)
		}
		artKey := plan.File.SHA256
		if artKey == "" {
			artKey = plan.File.Name
		}
		return []uploadItem{{
			key:         key,
			contentType: att.ContentType,
			filePath:    safePath,
			size:        info.Size(),
			sha256:      plan.File.SHA256,
			artifactKey: artKey,
			altKeys:     []string{plan.File.Name},
		}}, nil
	}

	// Fallback: upload rendered template content if no file/attachment is attached.
	var payload []byte
	var ct string
	defaultName := req.Delivery.ID + ".txt"
	switch {
	case req.Rendered.JSON != "":
		payload = []byte(req.Rendered.JSON)
		ct = "application/json"
		defaultName = req.Delivery.ID + ".json"
	case req.Rendered.HTML != "":
		payload = []byte(req.Rendered.HTML)
		ct = "text/html; charset=utf-8"
		defaultName = req.Delivery.ID + ".html"
	case req.Rendered.Text != "":
		payload = []byte(req.Rendered.Text)
		ct = "text/plain; charset=utf-8"
	default:
		return nil, domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "s3 delivery has no attachments, file, or rendered content to upload", nil, nil)
	}
	if strings.TrimSpace(keyTpl) == "" {
		keyTpl = defaultName
	}
	key, err := composer.RenderS3Key(keyTpl, tplCtx, nil, prefix, now, tz)
	if err != nil {
		return nil, domain.PermanentDeliveryError(domain.ErrCodeTemplateSyntax, err.Error(), err, nil)
	}
	return []uploadItem{{
		key:         key,
		contentType: ct,
		size:        int64(len(payload)),
		inlineData:  payload,
		artifactKey: key,
	}}, nil
}

func hashReaderStream(r io.Reader) (string, error) {
	h := sha256.New()
	buf := make([]byte, hashStreamBufSize)
	if _, err := io.CopyBuffer(h, r, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func appendQueryParam(rawURL, k, v string) (string, error) {
	return appendQueryParams(rawURL, map[string]string{k: v})
}

func appendQueryParams(rawURL string, params map[string]string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// buildObjectURL builds either path-style or virtual-hosted-style URL for S3-compatible providers.
func buildObjectURL(cfg map[string]any, objectKey string) (string, error) {
	bucket := strVal(cfg, "bucket")
	region := strVal(cfg, "region")
	endpoint := strings.TrimRight(strVal(cfg, "endpoint"), "/")
	forcePath, hasForcePath := cfg["force_path_style"].(bool)

	if endpoint == "" {
		if forcePath {
			endpoint = fmt.Sprintf("https://s3.%s.amazonaws.com", region)
		} else {
			endpoint = fmt.Sprintf("https://%s.s3.%s.amazonaws.com", bucket, region)
		}
	} else if !hasForcePath {
		// Custom endpoints (MinIO, R2, local mocks) default to path-style unless explicitly overridden.
		forcePath = true
	}

	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", domain.PermanentDeliveryError(domain.ErrCodeChannelConfig, "invalid s3 endpoint URL", err, nil)
	}

	basePath := strings.TrimRight(u.Path, "/")
	if forcePath {
		if objectKey == "" {
			u.Path = basePath + "/" + bucket
		} else {
			u.Path = basePath + "/" + bucket + "/" + strings.TrimLeft(objectKey, "/")
		}
	} else {
		if !strings.HasPrefix(u.Host, bucket+".") {
			u.Host = bucket + "." + u.Host
		}
		if objectKey == "" {
			u.Path = basePath + "/"
		} else {
			u.Path = basePath + "/" + strings.TrimLeft(objectKey, "/")
		}
	}
	return u.String(), nil
}

// signV4 signs an HTTP request using AWS Signature Version 4 (AWS4-HMAC-SHA256).
func signV4(req *http.Request, cfg map[string]any, payloadHash string, now time.Time) {
	utcNow := now.UTC()
	amzDate := utcNow.Format("20060102T150405Z")
	dateStamp := utcNow.Format("20060102")
	region := strVal(cfg, "region")
	accessKey := strVal(cfg, "access_key_id")
	secretKey := strVal(cfg, "secret_access_key")
	sessionToken := strVal(cfg, "session_token")

	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	if sessionToken != "" {
		req.Header.Set("x-amz-security-token", sessionToken)
	}

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	host = normalizeSigV4Host(req.URL.Scheme, host)

	headerMap := map[string]string{
		"host": host,
	}
	for k, vals := range req.Header {
		lk := strings.ToLower(k)
		if lk == "content-type" || strings.HasPrefix(lk, "x-amz-") {
			trimmed := make([]string, len(vals))
			for i, v := range vals {
				trimmed[i] = strings.TrimSpace(v)
			}
			headerMap[lk] = strings.Join(trimmed, ",")
		}
	}

	headerKeys := make([]string, 0, len(headerMap))
	for k := range headerMap {
		headerKeys = append(headerKeys, k)
	}
	sort.Strings(headerKeys)

	var canonHeaders strings.Builder
	for _, k := range headerKeys {
		canonHeaders.WriteString(k)
		canonHeaders.WriteByte(':')
		canonHeaders.WriteString(headerMap[k])
		canonHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(headerKeys, ";")

	canonURI := awsEncodePath(req.URL.Path)
	canonQuery := awsEncodeQuery(req.URL.Query())

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonURI,
		canonQuery,
		canonHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	crHash := sha256.Sum256([]byte(canonicalRequest))
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hex.EncodeToString(crHash[:]),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, scope, signedHeaders, signature)
	req.Header.Set("Authorization", authHeader)
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func awsEncodePath(p string) string {
	if p == "" {
		return "/"
	}
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = awsURIEncode(s)
	}
	encoded := strings.Join(segs, "/")
	if !strings.HasPrefix(encoded, "/") {
		encoded = "/" + encoded
	}
	return encoded
}

func awsEncodeQuery(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, awsURIEncode(k)+"="+awsURIEncode(v))
		}
	}
	return strings.Join(parts, "&")
}

func awsURIEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func classifyS3Status(code int, raw []byte) error {
	summary := map[string]any{
		"status_code": code,
		"body":        strings.TrimSpace(string(raw)),
	}
	if code == http.StatusTooManyRequests || code == http.StatusRequestTimeout || code >= 500 {
		return domain.TransientDeliveryError(fmt.Sprintf("s3 returned retryable HTTP %d", code), nil, summary)
	}
	return domain.PermanentDeliveryError(domain.ErrCodeDeliveryPermanent, fmt.Sprintf("s3 rejected request with HTTP %d", code), nil, summary)
}

func strVal(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[k]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func intVal(m map[string]any, k string, def int) int {
	if m == nil {
		return def
	}
	v, ok := m[k]
	if !ok || v == nil {
		return def
	}
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return parsed
		}
	}
	return def
}
