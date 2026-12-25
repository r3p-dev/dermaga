package s3

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeS3 struct {
	mu           sync.Mutex
	objects      map[string][]byte
	uploads      map[string]map[int][]byte
	aborted      []string
	failPart     int
	publicBucket bool
	sawAuth      bool
	sawSSE       bool
	sawRegion    string
	uploadSeq    int
}

func newFakeS3() *fakeS3 {
	return &fakeS3{
		objects: make(map[string][]byte),
		uploads: make(map[string]map[int][]byte),
	}
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	key := strings.TrimPrefix(r.URL.Path, "/")
	auth := r.Header.Get("Authorization")
	if auth != "" {
		f.sawAuth = true
		if idx := strings.Index(auth, "Credential="); idx >= 0 {
			rest := auth[idx+len("Credential="):]
			parts := strings.Split(rest, "/")
			if len(parts) >= 3 {
				f.sawRegion = parts[2]
			}
		}
	}
	if r.Header.Get("x-amz-server-side-encryption") == "AES256" {
		f.sawSSE = true
	}

	q := r.URL.Query()
	switch r.Method {
	case http.MethodPost:
		if q.Has("uploads") {
			f.uploadSeq++
			uid := fmt.Sprintf("up-%d", f.uploadSeq)
			f.uploads[uid] = make(map[int][]byte)
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprintf(w, `<InitiateMultipartUploadResult><UploadId>%s</UploadId></InitiateMultipartUploadResult>`, uid)
			return
		}
		if uid := q.Get("uploadId"); uid != "" {
			parts := f.uploads[uid]
			var out []byte
			for i := 1; i <= len(parts); i++ {
				out = append(out, parts[i]...)
			}
			f.objects[key] = out
			delete(f.uploads, uid)
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprint(w, `<CompleteMultipartUploadResult></CompleteMultipartUploadResult>`)
			return
		}
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		if uid := q.Get("uploadId"); uid != "" {
			pn := 0
			_, _ = fmt.Sscanf(q.Get("partNumber"), "%d", &pn)
			if f.failPart > 0 && pn == f.failPart {
				http.Error(w, "injected part failure", http.StatusInternalServerError)
				return
			}
			f.uploads[uid][pn] = body
			w.Header().Set("ETag", fmt.Sprintf(`"etag-%d"`, pn))
			w.WriteHeader(http.StatusOK)
			return
		}
		f.objects[key] = body
		w.WriteHeader(http.StatusOK)
		return
	case http.MethodGet:
		if auth == "" && !f.publicBucket {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		data, ok := f.objects[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
		_, _ = w.Write(data)
		return
	case http.MethodHead:
		data, ok := f.objects[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
		w.WriteHeader(http.StatusOK)
		return
	case http.MethodDelete:
		if uid := q.Get("uploadId"); uid != "" {
			f.aborted = append(f.aborted, uid)
			delete(f.uploads, uid)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Error(w, "bad request", http.StatusBadRequest)
}

func TestPutStream_SingleAndMultipartAndAbortOnFailure(t *testing.T) {
	fs := newFakeS3()
	ts := httptest.NewServer(fs)
	defer ts.Close()

	c, err := New(Config{
		Endpoint:   ts.URL,
		Region:     "auto",
		Bucket:     "my-backups",
		Prefix:     "/dermaga/prod/",
		AccessKey:  "ak-test",
		SecretKey:  "sk-secret-value",
		RequestSSE: true,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Single PutObject
	small := []byte("hello small backup")
	sumSmall := sha256.Sum256(small)
	res, err := c.PutStream(context.Background(), c.FullKey("db/small.dump"), bytes.NewReader(small))
	if err != nil {
		t.Fatalf("PutStream small: %v", err)
	}
	if res.Multipart || res.SizeBytes != int64(len(small)) || res.SHA256Hex != hex.EncodeToString(sumSmall[:]) {
		t.Fatalf("unexpected small result: %+v", res)
	}
	if !fs.sawAuth || !fs.sawSSE || fs.sawRegion != "auto" {
		t.Fatalf("expected SigV4 auth, SSE header, and region auto: auth=%v sse=%v region=%q", fs.sawAuth, fs.sawSSE, fs.sawRegion)
	}

	// Multipart success with small partSize to keep test fast
	big := bytes.Repeat([]byte("0123456789abcdef"), 2000) // 32 KB
	sumBig := sha256.Sum256(big)
	res, err = c.putStreamWithPartSize(context.Background(), c.FullKey("db/big.dump"), bytes.NewReader(big), 10000)
	if err != nil {
		t.Fatalf("multipart PutStream: %v", err)
	}
	if !res.Multipart || res.PartCount != 4 || res.SizeBytes != int64(len(big)) || res.SHA256Hex != hex.EncodeToString(sumBig[:]) {
		t.Fatalf("unexpected multipart result: %+v", res)
	}
	// Stream back and compare
	rc, size, err := c.GetObject(context.Background(), c.FullKey("db/big.dump"))
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if size != int64(len(big)) || !bytes.Equal(got, big) {
		t.Fatalf("GetObject mismatch: size=%d want=%d", size, len(big))
	}

	// Multipart failure must call AbortMultipartUpload so no orphan parts remain
	fs.mu.Lock()
	fs.failPart = 2
	fs.mu.Unlock()
	_, err = c.putStreamWithPartSize(context.Background(), c.FullKey("db/fail.dump"), bytes.NewReader(big), 10000)
	if err == nil {
		t.Fatal("expected multipart failure")
	}
	fs.mu.Lock()
	abortedCount := len(fs.aborted)
	remainingUploads := len(fs.uploads)
	fs.mu.Unlock()
	if abortedCount != 1 || remainingUploads != 0 {
		t.Fatalf("expected AbortMultipartUpload called once and 0 remaining uploads, got aborted=%d remaining=%d", abortedCount, remainingUploads)
	}

	// Reader failure during multipart also aborts
	fs.mu.Lock()
	fs.failPart = 0
	fs.mu.Unlock()
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(bytes.Repeat([]byte("x"), 12000))
		_ = pw.CloseWithError(errors.New("pg_dump died"))
	}()
	_, err = c.putStreamWithPartSize(context.Background(), c.FullKey("db/readerfail.dump"), pr, 10000)
	if err == nil {
		t.Fatal("expected reader failure error")
	}
	fs.mu.Lock()
	abortedCount = len(fs.aborted)
	remainingUploads = len(fs.uploads)
	fs.mu.Unlock()
	if abortedCount != 2 || remainingUploads != 0 {
		t.Fatalf("expected second AbortMultipartUpload on reader failure, got aborted=%d remaining=%d", abortedCount, remainingUploads)
	}
}

func TestTestConnection_WarnsIfBucketPublicAndCleansUp(t *testing.T) {
	fs := newFakeS3()
	ts := httptest.NewServer(fs)
	defer ts.Close()

	c, err := New(Config{
		Endpoint:  ts.URL,
		Region:    "us-west-004",
		Bucket:    "b2-bucket",
		Prefix:    "backups",
		AccessKey: "ak",
		SecretKey: "sk",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Private bucket: no warning, object cleaned up
	res, err := c.TestConnection(context.Background())
	if err != nil {
		t.Fatalf("TestConnection private: %v", err)
	}
	if !res.OK || res.PublicWarning {
		t.Fatalf("unexpected private result: %+v", res)
	}
	fs.mu.Lock()
	left := len(fs.objects)
	fs.mu.Unlock()
	if left != 0 {
		t.Fatalf("expected test object deleted, got %d left", left)
	}

	// Public bucket: warns, still deletes test object
	fs.mu.Lock()
	fs.publicBucket = true
	fs.mu.Unlock()
	res, err = c.TestConnection(context.Background())
	if err != nil {
		t.Fatalf("TestConnection public: %v", err)
	}
	if !res.OK || !res.PublicWarning {
		t.Fatalf("expected PublicWarning on public bucket, got %+v", res)
	}
	fs.mu.Lock()
	left = len(fs.objects)
	fs.mu.Unlock()
	if left != 0 {
		t.Fatalf("expected test object deleted on public bucket, got %d left", left)
	}
}
