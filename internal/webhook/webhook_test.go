package webhook_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dermaga/internal/crypto"
	"dermaga/internal/store"
	"dermaga/internal/webhook"
)

func signPayload(secret, body []byte) string {
	m := hmac.New(sha256.New, secret)
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func setupWebhookTest(t *testing.T, onPush ...func(context.Context, webhook.Push)) (*webhook.Handler, *store.Store, []byte, *bytes.Buffer) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "wh.db"))
	if err != nil {
		t.Fatalf("store.Open failed: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	masterKey, _ := crypto.GenerateRandomKey()
	whSecret := []byte("super-secret-webhook-key-32bytes")
	enc, err := crypto.Encrypt(masterKey, "github_webhook_secret_encrypted", whSecret)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	_ = s.SetSetting(context.Background(), "github_webhook_secret_encrypted", enc)

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	h := webhook.New(webhook.Config{
		Store:              s,
		MasterKey:          masterKey,
		Logger:             logger,
		BurstCoalesceDelay: 20 * time.Millisecond,
	})
	if len(onPush) > 0 {
		h = webhook.New(webhook.Config{
			Store:              s,
			MasterKey:          masterKey,
			Logger:             logger,
			BurstCoalesceDelay: 20 * time.Millisecond,
			OnPush:             onPush[0],
		})
	}
	return h, s, whSecret, &logBuf
}

func TestWebhookSecurity_SEC11_SEC12_SEC13_SEC14_GHA8(t *testing.T) {
	h, s, secret, logBuf := setupWebhookTest(t)
	srv := h.Handler()

	// Non-POST rejected (GHA-8)
	reqGet := httptest.NewRequest(http.MethodGet, "/hooks/github-app", nil)
	rrGet := httptest.NewRecorder()
	srv.ServeHTTP(rrGet, reqGet)
	if rrGet.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on GET, got %d", rrGet.Code)
	}

	// SEC-11: invalid signature returns 401 BEFORE JSON parsing, and logs no secret/sig/payload
	malformedJSON := []byte(`{"not-valid-json":`)
	reqBadSig := httptest.NewRequest(http.MethodPost, "/hooks/github-app", bytes.NewReader(malformedJSON))
	reqBadSig.Header.Set("X-GitHub-Delivery", "deliv-bad-1")
	reqBadSig.Header.Set("X-GitHub-Event", "push")
	reqBadSig.Header.Set("X-Hub-Signature-256", "sha256=deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef")
	rrBadSig := httptest.NewRecorder()
	srv.ServeHTTP(rrBadSig, reqBadSig)
	if rrBadSig.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad signature, got %d", rrBadSig.Code)
	}
	logOut := logBuf.String()
	if !strings.Contains(logOut, "signature mismatch") || !strings.Contains(logOut, "deliv-bad-1") {
		t.Errorf("expected signature mismatch + delivery_id in log, got %q", logOut)
	}
	for _, forbidden := range []string{string(secret), "deadbeef", "not-valid-json"} {
		if strings.Contains(logOut, forbidden) {
			t.Errorf("SEC-11 oracle leak: log contained %q", forbidden)
		}
	}

	// SEC-11 / GHA-8: >25 MiB body returns 413
	oversized := bytes.Repeat([]byte("a"), webhook.MaxBodyBytes+1)
	reqBig := httptest.NewRequest(http.MethodPost, "/hooks/github-app", bytes.NewReader(oversized))
	rrBig := httptest.NewRecorder()
	srv.ServeHTTP(rrBig, reqBig)
	if rrBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on >25 MiB body, got %d", rrBig.Code)
	}

	// SEC-14: unknown repo push gets 202; duplicate X-GitHub-Delivery deduped with same 202 (SEC-13)
	pushBody := []byte(`{"ref":"refs/heads/main","after":"abc123","repository":{"full_name":"unknown/repo"}}`)
	sig := signPayload(secret, pushBody)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/hooks/github-app", bytes.NewReader(pushBody))
		req.Header.Set("X-GitHub-Delivery", "deliv-push-1")
		req.Header.Set("X-GitHub-Event", "push")
		req.Header.Set("X-Hub-Signature-256", sig)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusAccepted {
			t.Fatalf("push %d expected 202, got %d", i, rr.Code)
		}
	}
	last, err := s.GetLastWebhookDelivery(context.Background())
	if err != nil || last == nil || last.DeliveryID != "deliv-push-1" || last.Status != "accepted" {
		t.Fatalf("unexpected last delivery: %+v (err=%v)", last, err)
	}

	// SEC-12 / GHA-8: unknown event (e.g. star) returns 202 and is marked ignored
	starBody := []byte(`{"action":"created","repository":{"full_name":"r3p-dev/dermaga-test-app"}}`)
	reqStar := httptest.NewRequest(http.MethodPost, "/hooks/github-app", bytes.NewReader(starBody))
	reqStar.Header.Set("X-GitHub-Delivery", "deliv-star-1")
	reqStar.Header.Set("X-GitHub-Event", "star")
	reqStar.Header.Set("X-Hub-Signature-256", signPayload(secret, starBody))
	rrStar := httptest.NewRecorder()
	srv.ServeHTTP(rrStar, reqStar)
	if rrStar.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on ignored event, got %d", rrStar.Code)
	}
	last, _ = s.GetLastWebhookDelivery(context.Background())
	if last == nil || last.Status != "ignored" {
		t.Fatalf("expected ignored status for star event, got %+v", last)
	}

	// SEC-13: per-repo rate limit returns 429 after burst
	rateHit := false
	for i := 0; i < 15; i++ {
		req := httptest.NewRequest(http.MethodPost, "/hooks/github-app", bytes.NewReader(pushBody))
		req.Header.Set("X-GitHub-Delivery", "deliv-rate-"+strconv.Itoa(i))
		req.Header.Set("X-GitHub-Event", "push")
		req.Header.Set("X-Hub-Signature-256", sig)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code == http.StatusTooManyRequests {
			rateHit = true
			break
		}
	}
	if !rateHit {
		t.Error("expected 429 rate limit after burst")
	}
}

func TestWebhookInstallationEvents_GHA7(t *testing.T) {
	h, s, secret, _ := setupWebhookTest(t)
	srv := h.Handler()
	ctx := context.Background()

	_ = s.ReplaceGitHubInstallationsAndRepos(ctx,
		[]store.GitHubInstallation{{ID: 55, AccountLogin: "r3p-dev", AccountType: "User"}},
		[]store.GitHubRepository{
			{ID: 101, InstallationID: 55, FullName: "r3p-dev/repo-a", Owner: "r3p-dev", Name: "repo-a"},
			{ID: 102, InstallationID: 55, FullName: "r3p-dev/repo-b", Owner: "r3p-dev", Name: "repo-b"},
		},
	)

	// Remove repo-a via installation_repositories
	remBody := []byte(`{"action":"removed","installation":{"id":55},"repositories_removed":[{"id":101}]}`)
	reqRem := httptest.NewRequest(http.MethodPost, "/hooks/github-app", bytes.NewReader(remBody))
	reqRem.Header.Set("X-GitHub-Delivery", "deliv-rem-1")
	reqRem.Header.Set("X-GitHub-Event", "installation_repositories")
	reqRem.Header.Set("X-Hub-Signature-256", signPayload(secret, remBody))
	rrRem := httptest.NewRecorder()
	srv.ServeHTTP(rrRem, reqRem)
	if rrRem.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", rrRem.Code)
	}
	repos, _ := s.ListGitHubRepositories(ctx)
	if len(repos) != 1 || repos[0].ID != 102 {
		t.Fatalf("expected only repo-b remaining, got %+v", repos)
	}

	// Suspend installation
	suspBody := []byte(`{"action":"suspend","installation":{"id":55,"account":{"login":"r3p-dev","type":"User"}}}`)
	reqSusp := httptest.NewRequest(http.MethodPost, "/hooks/github-app", bytes.NewReader(suspBody))
	reqSusp.Header.Set("X-GitHub-Delivery", "deliv-susp-1")
	reqSusp.Header.Set("X-GitHub-Event", "installation")
	reqSusp.Header.Set("X-Hub-Signature-256", signPayload(secret, suspBody))
	rrSusp := httptest.NewRecorder()
	srv.ServeHTTP(rrSusp, reqSusp)
	if rrSusp.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", rrSusp.Code)
	}
	insts, _ := s.ListGitHubInstallations(ctx)
	if len(insts) != 1 || insts[0].SuspendedAt == nil {
		t.Fatalf("expected installation suspended, got %+v", insts)
	}

	// Delete installation cascades repos
	delBody := []byte(`{"action":"deleted","installation":{"id":55,"account":{"login":"r3p-dev","type":"User"}}}`)
	reqDel := httptest.NewRequest(http.MethodPost, "/hooks/github-app", bytes.NewReader(delBody))
	reqDel.Header.Set("X-GitHub-Delivery", "deliv-del-1")
	reqDel.Header.Set("X-GitHub-Event", "installation")
	reqDel.Header.Set("X-Hub-Signature-256", signPayload(secret, delBody))
	rrDel := httptest.NewRecorder()
	srv.ServeHTTP(rrDel, reqDel)
	if rrDel.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", rrDel.Code)
	}
	insts, _ = s.ListGitHubInstallations(ctx)
	repos, _ = s.ListGitHubRepositories(ctx)
	if len(insts) != 0 || len(repos) != 0 {
		t.Fatalf("expected 0 installations and 0 repos after uninstall, got %d/%d", len(insts), len(repos))
	}
}

func postSigned(t *testing.T, h *webhook.Handler, secret []byte, sig, delivery, event, body string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/hooks/github-app", strings.NewReader(body))
	req.Header.Set("X-GitHub-Delivery", delivery)
	req.Header.Set("X-GitHub-Event", event)
	if sig == "" {
		sig = signPayload(secret, []byte(body))
	}
	req.Header.Set("X-Hub-Signature-256", sig)
	rr := httptest.NewRecorder()
	h.Handler().ServeHTTP(rr, req)
	return rr.Code
}

// APP-8: a signed push reaches OnPush once with its ref, commit and changed files; a bad signature
// or a repeated delivery ID never does (SEC-11, SEC-13).
func TestWebhookPush_OnPush_APP8(t *testing.T) {
	var got []webhook.Push
	h, _, secret, _ := setupWebhookTest(t, func(_ context.Context, p webhook.Push) { got = append(got, p) })
	body := `{"ref":"refs/heads/main","after":"abc123","deleted":false,
		"head_commit":{"message":"fix: thing"},"repository":{"full_name":"octo/web"},"sender":{"login":"acme-dev"},
		"commits":[{"added":["web/new.ts"],"modified":["README.md"],"removed":[]},{"added":[],"modified":[],"removed":["old.txt"]}]}`

	if code := postSigned(t, h, secret, "sha256="+strings.Repeat("0", 64), "p-1", "push", body); code != http.StatusUnauthorized || len(got) != 0 {
		t.Fatalf("bad signature: code %d, calls %d", code, len(got))
	}
	if code := postSigned(t, h, secret, "", "p-1", "push", body); code != http.StatusAccepted || len(got) != 1 {
		t.Fatalf("signed push: code %d, calls %d", code, len(got))
	}
	// GitHub's Redeliver keeps the delivery ID ("the X-GitHub-Delivery header will be the same as in
	// the original delivery"): accepted, not processed again.
	if code := postSigned(t, h, secret, "", "p-1", "push", body); code != http.StatusAccepted || len(got) != 1 {
		t.Fatalf("repeated delivery: code %d, calls %d", code, len(got))
	}
	p := got[0]
	if p.DeliveryID != "p-1" || p.Repo != "octo/web" || p.Ref != "refs/heads/main" || p.SHA != "abc123" || p.Message != "fix: thing" || p.Sender != "acme-dev" || p.Deleted {
		t.Fatalf("push fields: %+v", p)
	}
	if strings.Join(p.Files, ",") != "web/new.ts,README.md,old.txt" {
		t.Fatalf("files: %v", p.Files)
	}
}

// APP-8: when the payload cannot say which files changed, Files is nil ("deploy anyway").
func TestWebhookPush_UnknownFilesAreNil_APP8(t *testing.T) {
	var got []webhook.Push
	h, _, secret, _ := setupWebhookTest(t, func(_ context.Context, p webhook.Push) { got = append(got, p) })
	many := strings.TrimSuffix(strings.Repeat(`{"added":["a"],"modified":[],"removed":[]},`, 2048), ",")
	for i, body := range []string{
		`{"ref":"refs/heads/main","after":"a1","repository":{"full_name":"octo/web"},"commits":[]}`,
		`{"ref":"refs/heads/main","after":"a2","repository":{"full_name":"octo/web"},"commits":[{"added":["x"],"modified":[],"removed":[]},{"id":"no-lists"}]}`,
		`{"ref":"refs/heads/main","after":"a3","repository":{"full_name":"octo/web"},"commits":[` + many + `]}`,
		`{"ref":"refs/heads/main","after":"0000000","deleted":true,"head_commit":null,"repository":{"full_name":"octo/web"},"commits":[]}`,
	} {
		if code := postSigned(t, h, secret, "", "u-"+string(rune('a'+i)), "push", body); code != http.StatusAccepted {
			t.Fatalf("body %d: code %d", i, code)
		}
	}
	if len(got) != 4 {
		t.Fatalf("expected 4 pushes, got %d", len(got))
	}
	for i, p := range got {
		if p.Files != nil {
			t.Errorf("push %d: expected nil files, got %d", i, len(p.Files))
		}
	}
	if !got[3].Deleted {
		t.Error("deleted flag not passed")
	}
	// Negative control: 2047 commits with file lists are all read.
	h2, _, secret2, _ := setupWebhookTest(t, func(_ context.Context, p webhook.Push) { got = append(got, p) })
	few := strings.TrimSuffix(strings.Repeat(`{"added":["a"],"modified":[],"removed":[]},`, 2047), ",")
	_ = postSigned(t, h2, secret2, "", "n-1", "push", `{"ref":"refs/heads/main","after":"a4","repository":{"full_name":"octo/web"},"commits":[`+few+`]}`)
	if len(got) != 5 || len(got[4].Files) != 2047 {
		t.Fatalf("2047 commits: expected 2047 files, got %d", len(got[len(got)-1].Files))
	}
}

// R1: when a push burst exceeds the rate limit, the newest push supersedes older limited ones so the last commit deploys.
func TestWebhookPush_BurstDoesNotDropValidPush_DEP5(t *testing.T) {
	var mu sync.Mutex
	var got []webhook.Push
	h, _, secret, _ := setupWebhookTest(t, func(_ context.Context, p webhook.Push) {
		mu.Lock()
		got = append(got, p)
		mu.Unlock()
	})
	srv := h.Handler()
	saw429 := false
	for i := range 15 {
		body := `{"ref":"refs/heads/main","after":"sha` + strconv.Itoa(i) + `","repository":{"full_name":"octo/web"},"commits":[]}`
		req := httptest.NewRequest(http.MethodPost, "/hooks/github-app", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-GitHub-Delivery", "burst-"+strconv.Itoa(i))
		req.Header.Set("X-GitHub-Event", "push")
		req.Header.Set("X-Hub-Signature-256", signPayload(secret, []byte(body)))
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		code := rr.Code
		if code == http.StatusTooManyRequests {
			saw429 = true
			if !strings.Contains(rr.Body.String(), "coalescing") {
				t.Fatalf("expected 429 body to mention coalescing, got %q", rr.Body.String())
			}
		} else if code != http.StatusAccepted {
			t.Fatalf("push %d: unexpected status %d", i, code)
		}
	}
	if !saw429 {
		t.Fatalf("expected rate limit (429) during burst of 15")
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		last := ""
		if len(got) > 0 {
			last = got[len(got)-1].SHA
		}
		mu.Unlock()
		if last == "sha14" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("expected last push sha14 to be delivered after burst, got %d pushes: %+v", len(got), got)
}

// Condition 3: GitHub may deliver webhooks as application/x-www-form-urlencoded (payload=...).
func TestWebhookPush_FormEncodedPayload(t *testing.T) {
	var got []webhook.Push
	h, _, secret, _ := setupWebhookTest(t, func(_ context.Context, p webhook.Push) { got = append(got, p) })
	jsonBody := `{"ref":"refs/heads/main","after":"form123","repository":{"full_name":"octo/web"},"commits":[]}`
	formBody := "payload=" + url.QueryEscape(jsonBody)
	req := httptest.NewRequest("POST", "/hooks/github-app", strings.NewReader(formBody))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-GitHub-Delivery", "form-1")
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", signPayload(secret, []byte(formBody)))
	rec := httptest.NewRecorder()
	h.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("form-encoded webhook: expected 202, got %d (%s)", rec.Code, rec.Body.String())
	}
	if len(got) != 1 || got[0].SHA != "form123" {
		t.Fatalf("expected parsed form payload push, got %+v", got)
	}
}
