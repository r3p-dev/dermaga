package s3

import (
	"encoding/hex"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestSigV4_OfficialAWSVectors verifies our signing helpers and Client.sign()
// against the published AWS Signature Version 4 test suite vectors.
func TestSigV4_OfficialAWSVectors(t *testing.T) {
	// 1. Official AWS SigV4 IAM ListUsers example vector (published in AWS SigV4 docs).
	const (
		ak        = "AKIDEXAMPLE"
		sk        = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
		dateStamp = "20150830"
		amzDate   = "20150830T123600Z"
		region    = "us-east-1"
		service   = "iam"
	)

	wantCanonical := "GET\n/\nAction=ListUsers&Version=2010-05-08\ncontent-type:application/x-www-form-urlencoded; charset=utf-8\nhost:iam.amazonaws.com\nx-amz-date:20150830T123600Z\n\ncontent-type;host;x-amz-date\n" + emptyPayloadHash
	req, err := http.NewRequest(http.MethodGet, "https://iam.amazonaws.com/?Action=ListUsers&Version=2010-05-08", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	req.Header.Set("X-Amz-Date", amzDate)
	ch, sh := buildCanonicalHeaders(req)
	gotCanonical := strings.Join([]string{
		req.Method,
		encodeURIPath(req.URL.Path),
		encodeQuery(req.URL.Query()),
		ch,
		sh,
		emptyPayloadHash,
	}, "\n")
	if gotCanonical != wantCanonical {
		t.Fatalf("canonical request mismatch:\n got:\n%q\nwant:\n%q", gotCanonical, wantCanonical)
	}

	scope := dateStamp + "/" + region + "/" + service + "/aws4_request"
	gotSTS := strings.Join([]string{"AWS4-HMAC-SHA256", amzDate, scope, sha256Hex(gotCanonical)}, "\n")
	wantSTS := "AWS4-HMAC-SHA256\n20150830T123600Z\n20150830/us-east-1/iam/aws4_request\nf536975d06c0309214f805bb90ccff089219ecd68b2577efef23edd43b7e1a59"
	if gotSTS != wantSTS {
		t.Fatalf("string to sign mismatch:\n got:\n%q\nwant:\n%q", gotSTS, wantSTS)
	}

	sigKey := deriveSigningKey(sk, dateStamp, region, service)
	gotSig := hex.EncodeToString(hmacSHA256(sigKey, gotSTS))
	const wantSig = "5d672d79c15b13162d9279b0855cfba6789a8edb4c82c400e06b5924a6f2b5d7"
	if gotSig != wantSig {
		t.Fatalf("signature mismatch:\n got: %s\nwant: %s", gotSig, wantSig)
	}

	// 2. AWS S3 path-style GET Object vector via Client.sign() directly:
	//    Host: s3.amazonaws.com, path: /examplebucket/test.txt, region: us-east-1, service: s3.
	fixed := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	c, err := New(Config{
		Endpoint:  "https://s3.amazonaws.com",
		Region:    "us-east-1",
		Bucket:    "examplebucket",
		AccessKey: "AKIAIOSFODNN7EXAMPLE",
		SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		Now:       func() time.Time { return fixed },
	})
	if err != nil {
		t.Fatal(err)
	}
	s3Req, err := http.NewRequest(http.MethodGet, c.objectURL("test.txt", nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	c.sign(s3Req, emptyPayloadHash)

	s3CH, s3SH := buildCanonicalHeaders(s3Req)
	s3Canonical := strings.Join([]string{
		s3Req.Method,
		encodeURIPath(s3Req.URL.Path),
		encodeQuery(s3Req.URL.Query()),
		s3CH,
		s3SH,
		emptyPayloadHash,
	}, "\n")
	wantS3Canonical := "GET\n/examplebucket/test.txt\n\nhost:s3.amazonaws.com\nx-amz-content-sha256:" + emptyPayloadHash + "\nx-amz-date:20130524T000000Z\n\nhost;x-amz-content-sha256;x-amz-date\n" + emptyPayloadHash
	if s3Canonical != wantS3Canonical {
		t.Fatalf("S3 canonical request mismatch:\n got:\n%q\nwant:\n%q", s3Canonical, wantS3Canonical)
	}

	s3Scope := "20130524/us-east-1/s3/aws4_request"
	s3STS := strings.Join([]string{"AWS4-HMAC-SHA256", "20130524T000000Z", s3Scope, sha256Hex(s3Canonical)}, "\n")
	s3Key := deriveSigningKey("wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "20130524", "us-east-1", "s3")
	wantS3Sig := hex.EncodeToString(hmacSHA256(s3Key, s3STS))
	wantAuth := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/" + s3Scope + ", SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=" + wantS3Sig
	if got := s3Req.Header.Get("Authorization"); got != wantAuth {
		t.Fatalf("Authorization mismatch:\n got: %s\nwant: %s", got, wantAuth)
	}
	if s3Req.Header.Get("X-Amz-Date") != "20130524T000000Z" {
		t.Fatalf("unexpected X-Amz-Date: %s", s3Req.Header.Get("X-Amz-Date"))
	}
	if s3Req.Header.Get("X-Amz-Content-Sha256") != emptyPayloadHash {
		t.Fatalf("unexpected X-Amz-Content-Sha256: %s", s3Req.Header.Get("X-Amz-Content-Sha256"))
	}
}
