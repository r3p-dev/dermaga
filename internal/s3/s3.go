// Package s3 is a small standard-library S3-compatible client using AWS SigV4.
// It supports AWS S3, Cloudflare R2 (region "auto"), Backblaze B2, and MinIO
// using path-style URLs, 8 MiB streaming multipart uploads, and abort-on-failure.
package s3

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// PartSize is the multipart upload part size (8 MiB, >= S3's 5 MiB minimum).
	PartSize = 8 << 20
	// serviceName is the SigV4 signing service.
	serviceName = "s3"
	// unsignedPayload tells S3-compatible endpoints we stream without buffering the body twice.
	unsignedPayload = "UNSIGNED-PAYLOAD"
	// abortTimeout bounds AbortMultipartUpload cleanup after a failed upload.
	abortTimeout = 15 * time.Second
)

// Config configures an S3-compatible client.
type Config struct {
	Endpoint   string // e.g. https://s3.us-east-1.amazonaws.com, https://<acct>.r2.cloudflarestorage.com, https://s3.us-west-004.backblazeb2.com, http://127.0.0.1:9000
	Region     string // e.g. us-east-1, auto (R2), us-west-004 (B2)
	Bucket     string
	Prefix     string // optional key prefix, normalized without leading/trailing slashes
	AccessKey  string
	SecretKey  string
	RequestSSE bool         // request SSE-S3 (AES256) where the provider supports it
	HTTPClient *http.Client // optional override for tests
	Now        func() time.Time
}

// Client talks to a single S3-compatible bucket.
type Client struct {
	endpoint   *url.URL
	region     string
	bucket     string
	prefix     string
	accessKey  string
	secretKey  string
	requestSSE bool
	http       *http.Client
	now        func() time.Time
}

// PutResult reports the result of a streaming upload.
type PutResult struct {
	Key        string
	SizeBytes  int64
	SHA256Hex  string
	Multipart  bool
	PartCount  int
	SSERequest bool
}

// TestResult reports the outcome of TestConnection.
type TestResult struct {
	OK             bool   `json:"ok"`
	PublicWarning  bool   `json:"public_warning"`
	WarningMessage string `json:"warning_message,omitempty"`
}

// New validates cfg and returns a Client. Error messages never include keys.
func New(cfg Config) (*Client, error) {
	ep := strings.TrimSpace(cfg.Endpoint)
	if ep == "" {
		return nil, errors.New("S3 endpoint is required")
	}
	u, err := url.Parse(ep)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("S3 endpoint must be an http:// or https:// URL")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""

	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "us-east-1"
	}
	bucket := strings.Trim(strings.TrimSpace(cfg.Bucket), "/")
	if bucket == "" {
		return nil, errors.New("S3 bucket is required")
	}
	if strings.TrimSpace(cfg.AccessKey) == "" || cfg.SecretKey == "" {
		return nil, errors.New("S3 access key and secret key are required")
	}
	prefix := NormalizePrefix(cfg.Prefix)

	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{}
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Client{
		endpoint:   u,
		region:     region,
		bucket:     bucket,
		prefix:     prefix,
		accessKey:  cfg.AccessKey,
		secretKey:  cfg.SecretKey,
		requestSSE: cfg.RequestSSE,
		http:       hc,
		now:        now,
	}, nil
}

// NormalizePrefix cleans a key prefix without leading or trailing slashes.
func NormalizePrefix(p string) string {
	p = strings.TrimSpace(p)
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.Trim(p, "/")
	if p == "" || p == "." {
		return ""
	}
	return path.Clean(p)
}

// FullKey joins the client's prefix with relKey (using forward slashes).
func (c *Client) FullKey(relKey string) string {
	rel := strings.TrimLeft(relKey, "/")
	if c.prefix == "" {
		return rel
	}
	if rel == "" {
		return c.prefix
	}
	return c.prefix + "/" + rel
}

// ObjectURL returns the path-style URL for key (including any query string).
func (c *Client) objectURL(key string, query url.Values) string {
	u := *c.endpoint
	key = strings.TrimLeft(key, "/")
	if key == "" {
		u.Path = c.endpoint.Path + "/" + c.bucket
	} else {
		u.Path = c.endpoint.Path + "/" + c.bucket + "/" + key
	}
	if len(query) > 0 {
		u.RawQuery = encodeQuery(query)
	}
	return u.String()
}

// PutStream uploads r to key while computing size and SHA-256 on the fly.
// Payloads smaller than PartSize use a single PutObject; larger payloads use
// 8 MiB multipart upload and call AbortMultipartUpload on any failure.
func (c *Client) PutStream(ctx context.Context, key string, r io.Reader) (PutResult, error) {
	return c.putStreamWithPartSize(ctx, key, r, PartSize)
}

func (c *Client) putStreamWithPartSize(ctx context.Context, key string, r io.Reader, partSize int) (PutResult, error) {
	if partSize <= 0 {
		partSize = PartSize
	}
	h := sha256.New()
	tr := io.TeeReader(r, h)

	buf := make([]byte, partSize)
	first, firstEOF, err := readFullOrEOF(tr, buf)
	if err != nil {
		return PutResult{}, fmt.Errorf("reading backup stream: %w", err)
	}
	if firstEOF {
		if err := c.putSingle(ctx, key, first); err != nil {
			return PutResult{}, err
		}
		return PutResult{
			Key:        key,
			SizeBytes:  int64(len(first)),
			SHA256Hex:  hex.EncodeToString(h.Sum(nil)),
			Multipart:  false,
			PartCount:  1,
			SSERequest: c.requestSSE,
		}, nil
	}

	uploadID, err := c.createMultipart(ctx, key)
	if err != nil {
		return PutResult{}, err
	}

	var parts []completedPart
	total := int64(0)
	abort := func(cause error) (PutResult, error) {
		actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortTimeout)
		defer cancel()
		if aerr := c.abortMultipart(actx, key, uploadID); aerr != nil {
			return PutResult{}, fmt.Errorf("%w (abort multipart also failed: %v)", cause, aerr)
		}
		return PutResult{}, cause
	}

	partData := first
	eof := false
	for partNum := 1; ; partNum++ {
		if len(partData) > 0 {
			etag, err := c.uploadPart(ctx, key, uploadID, partNum, partData)
			if err != nil {
				return abort(fmt.Errorf("uploading part %d: %w", partNum, err))
			}
			parts = append(parts, completedPart{PartNumber: partNum, ETag: etag})
			total += int64(len(partData))
		}
		if eof {
			break
		}
		partData, eof, err = readFullOrEOF(tr, buf)
		if err != nil {
			return abort(fmt.Errorf("reading backup stream: %w", err))
		}
		if len(partData) == 0 && eof {
			break
		}
	}

	if err := c.completeMultipart(ctx, key, uploadID, parts); err != nil {
		return abort(fmt.Errorf("completing multipart upload: %w", err))
	}
	return PutResult{
		Key:        key,
		SizeBytes:  total,
		SHA256Hex:  hex.EncodeToString(h.Sum(nil)),
		Multipart:  true,
		PartCount:  len(parts),
		SSERequest: c.requestSSE,
	}, nil
}

func readFullOrEOF(r io.Reader, buf []byte) ([]byte, bool, error) {
	n, err := io.ReadFull(r, buf)
	switch {
	case err == nil:
		return buf[:n], false, nil
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return buf[:n], true, nil
	default:
		return nil, false, err
	}
}

func (c *Client) putSingle(ctx context.Context, key string, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.objectURL(key, nil), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(data))
	req.Header.Set("Content-Type", "application/octet-stream")
	if c.requestSSE {
		req.Header.Set("x-amz-server-side-encryption", "AES256")
	}
	sum := sha256.Sum256(data)
	c.sign(req, hex.EncodeToString(sum[:]))

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("S3 PutObject failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return httpError("S3 PutObject", resp)
	}
	return nil
}

type initiateMultipartResult struct {
	UploadID string `xml:"UploadId"`
}

func (c *Client) createMultipart(ctx context.Context, key string) (string, error) {
	q := url.Values{"uploads": {""}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.objectURL(key, q), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	if c.requestSSE {
		req.Header.Set("x-amz-server-side-encryption", "AES256")
	}
	c.sign(req, emptyPayloadHash)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("S3 CreateMultipartUpload failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", httpError("S3 CreateMultipartUpload", resp)
	}
	var out initiateMultipartResult
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", fmt.Errorf("decoding CreateMultipartUpload response: %w", err)
	}
	if out.UploadID == "" {
		return "", errors.New("S3 CreateMultipartUpload returned empty UploadId")
	}
	return out.UploadID, nil
}

func (c *Client) uploadPart(ctx context.Context, key, uploadID string, partNumber int, data []byte) (string, error) {
	q := url.Values{
		"partNumber": {strconv.Itoa(partNumber)},
		"uploadId":   {uploadID},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.objectURL(key, q), bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(len(data))
	c.sign(req, unsignedPayload)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("S3 UploadPart failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", httpError("S3 UploadPart", resp)
	}
	etag := resp.Header.Get("ETag")
	if etag == "" {
		return "", fmt.Errorf("S3 UploadPart %d returned no ETag", partNumber)
	}
	return etag, nil
}

type completedPart struct {
	PartNumber int    `xml:"PartNumber"`
	ETag       string `xml:"ETag"`
}

type completeMultipartUpload struct {
	XMLName xml.Name        `xml:"CompleteMultipartUpload"`
	Parts   []completedPart `xml:"Part"`
}

func (c *Client) completeMultipart(ctx context.Context, key, uploadID string, parts []completedPart) error {
	body, err := xml.Marshal(completeMultipartUpload{Parts: parts})
	if err != nil {
		return err
	}
	q := url.Values{"uploadId": {uploadID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.objectURL(key, q), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(body))
	req.Header.Set("Content-Type", "application/xml")
	sum := sha256.Sum256(body)
	c.sign(req, hex.EncodeToString(sum[:]))

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("S3 CompleteMultipartUpload failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return httpError("S3 CompleteMultipartUpload", resp)
	}
	return nil
}

func (c *Client) abortMultipart(ctx context.Context, key, uploadID string) error {
	q := url.Values{"uploadId": {uploadID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.objectURL(key, q), nil)
	if err != nil {
		return err
	}
	c.sign(req, emptyPayloadHash)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("S3 AbortMultipartUpload failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return httpError("S3 AbortMultipartUpload", resp)
	}
	return nil
}

// GetObject opens a streaming reader for key. The caller must close it.
func (c *Client) GetObject(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.objectURL(key, nil), nil)
	if err != nil {
		return nil, 0, err
	}
	c.sign(req, emptyPayloadHash)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("S3 GetObject failed: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, 0, httpError("S3 GetObject", resp)
	}
	return resp.Body, resp.ContentLength, nil
}

// HeadObject returns the Content-Length of key.
func (c *Client) HeadObject(ctx context.Context, key string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.objectURL(key, nil), nil)
	if err != nil {
		return 0, err
	}
	c.sign(req, emptyPayloadHash)
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("S3 HeadObject failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, httpError("S3 HeadObject", resp)
	}
	return resp.ContentLength, nil
}

// DeleteObject removes key. A 404 is treated as already deleted.
func (c *Client) DeleteObject(ctx context.Context, key string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.objectURL(key, nil), nil)
	if err != nil {
		return err
	}
	c.sign(req, emptyPayloadHash)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("S3 DeleteObject failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return httpError("S3 DeleteObject", resp)
	}
	return nil
}

// TestConnection writes a small object, checks whether an anonymous GET can read it
// (warning if the bucket appears public), and deletes the object.
func (c *Client) TestConnection(ctx context.Context) (TestResult, error) {
	nonce := make([]byte, 8)
	_, _ = rand.Read(nonce)
	key := c.FullKey(".dermaga-test-" + hex.EncodeToString(nonce))
	payload := []byte("dermaga-backup-connection-test")

	if err := c.putSingle(ctx, key, payload); err != nil {
		return TestResult{}, err
	}
	defer func() {
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = c.DeleteObject(dctx, key)
	}()

	res := TestResult{OK: true}
	anonReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.objectURL(key, nil), nil)
	if err == nil {
		if resp, err := c.http.Do(anonReq); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				res.PublicWarning = true
				res.WarningMessage = "Warning: an anonymous GET of the test object succeeded. Make this bucket private immediately."
			}
		}
	}
	return res, nil
}

func httpError(op string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	msg := strings.TrimSpace(string(body))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg != "" {
		return fmt.Errorf("%s returned HTTP %d: %s", op, resp.StatusCode, msg)
	}
	return fmt.Errorf("%s returned HTTP %d", op, resp.StatusCode)
}

// ---- AWS SigV4 signing ----

const emptyPayloadHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func (c *Client) sign(req *http.Request, payloadHash string) {
	t := c.now().UTC()
	amzDate := t.Format("20060102T150405Z")
	dateStamp := t.Format("20060102")

	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	canonicalHeaders, signedHeaders := buildCanonicalHeaders(req)
	canonicalURI := encodeURIPath(req.URL.Path)
	canonicalQuery := encodeQuery(req.URL.Query())
	canonicalReq := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, c.region, serviceName)
	crHash := sha256Hex(canonicalReq)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		crHash,
	}, "\n")

	sigKey := deriveSigningKey(c.secretKey, dateStamp, c.region, serviceName)
	signature := hex.EncodeToString(hmacSHA256(sigKey, stringToSign))
	auth := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.accessKey, scope, signedHeaders, signature)
	req.Header.Set("Authorization", auth)
}

func buildCanonicalHeaders(req *http.Request) (canonical, signed string) {
	hdrs := make(map[string][]string)
	add := func(k, v string) {
		lk := strings.ToLower(k)
		hdrs[lk] = append(hdrs[lk], strings.Join(strings.Fields(strings.TrimSpace(v)), " "))
	}
	add("host", req.URL.Host)
	for k, vals := range req.Header {
		lk := strings.ToLower(k)
		if lk == "host" || lk == "authorization" || lk == "user-agent" || lk == "content-length" {
			continue
		}
		if strings.HasPrefix(lk, "x-amz-") || lk == "content-type" {
			for _, v := range vals {
				add(lk, v)
			}
		}
	}
	keys := make([]string, 0, len(hdrs))
	for k := range hdrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var cb strings.Builder
	for _, k := range keys {
		sort.Strings(hdrs[k])
		cb.WriteString(k)
		cb.WriteByte(':')
		cb.WriteString(strings.Join(hdrs[k], ","))
		cb.WriteByte('\n')
	}
	return cb.String(), strings.Join(keys, ";")
}

func encodeURIPath(p string) string {
	if p == "" {
		return "/"
	}
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = awsPercentEncode(s)
	}
	return strings.Join(segs, "/")
}

func encodeQuery(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	type kv struct{ k, v string }
	var pairs []kv
	for k, vals := range q {
		ek := awsPercentEncode(k)
		for _, v := range vals {
			pairs = append(pairs, kv{ek, awsPercentEncode(v)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k != pairs[j].k {
			return pairs[i].k < pairs[j].k
		}
		return pairs[i].v < pairs[j].v
	})
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.k + "=" + p.v
	}
	return strings.Join(parts, "&")
}

// awsPercentEncode encodes per RFC 3986 (SigV4 rules: space is %20, unreserved stay literal).
func awsPercentEncode(s string) string {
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

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func deriveSigningKey(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}
