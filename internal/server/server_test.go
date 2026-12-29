package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dermaga/internal/auth"
	"dermaga/internal/server"
	"dermaga/internal/store"
)

func setupTestServer(t *testing.T) (*server.Server, *store.Store, string) {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "server_test.db")
	sockPath := filepath.Join(tmpDir, "daemon.sock")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open failed: %v", err)
	}

	// Pre-seed admin password
	_ = auth.SetAdminPassword(context.Background(), st, "server_command", "correct-password-123")

	srv, err := server.NewServer(server.Config{
		ListenAddr: "127.0.0.1:7070",
		SocketPath: sockPath,
		Store:      st,
		Version:    "0.1.0-test",
		Commit:     "abc1234",
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}

	t.Cleanup(func() {
		_ = srv.Close()
		_ = st.Close()
	})

	return srv, st, sockPath
}

func TestSEC3_DNSRebindingAndOriginProtection(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	handler := srv.Handler()

	// 1. Foreign Host -> 421 Misdirected Request
	req := httptest.NewRequest("GET", "/api/auth/session", nil)
	req.Host = "attacker.example.com"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMisdirectedRequest {
		t.Errorf("expected Host attacker.example.com to return 421, got %d", rec.Code)
	}

	// 2. Valid Host 127.0.0.1:7070 -> allowed
	req = httptest.NewRequest("GET", "/api/auth/session", nil)
	req.Host = "127.0.0.1:7070"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected Host 127.0.0.1:7070 to return 200, got %d", rec.Code)
	}

	// 3. Valid Host localhost:7070 -> allowed
	req = httptest.NewRequest("GET", "/api/auth/session", nil)
	req.Host = "localhost:7070"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected Host localhost:7070 to return 200, got %d", rec.Code)
	}

	// 4. Mutating request without Origin -> 403 Forbidden
	loginBody, _ := json.Marshal(server.LoginRequest{Password: "test"})
	req = httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(loginBody))
	req.Host = "localhost:7070"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected mutating request without Origin to return 403, got %d", rec.Code)
	}

	// 4b. Mutating request with missing Origin but present Referer -> still 403 Forbidden (SEC-3 requires matching Origin)
	req = httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(loginBody))
	req.Host = "localhost:7070"
	req.Header.Set("Referer", "http://localhost:7070/login")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected mutating request with missing Origin (even with Referer) to return 403, got %d", rec.Code)
	}

	// 5. Mutating request with foreign Origin -> 403 Forbidden
	req = httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(loginBody))
	req.Host = "localhost:7070"
	req.Header.Set("Origin", "http://evil-site.com")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected mutating request with foreign Origin to return 403, got %d", rec.Code)
	}

	// 5b. Same host but another port, scheme or host name than the request -> 403: a dev server on
	// localhost:3000 shares the session cookie (SameSite ignores ports) and must not drive the panel.
	for _, origin := range []string{"http://localhost:3000", "https://localhost:7070", "http://127.0.0.1:7070", "http://localhost", "null"} {
		req = httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(loginBody))
		req.Host = "localhost:7070"
		req.Header.Set("Origin", origin)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("Origin %s on Host localhost:7070: expected 403, got %d", origin, rec.Code)
		}
	}

	// 6. Mutating request with valid Origin -> allowed through
	req = httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(loginBody))
	req.Host = "localhost:7070"
	req.Header.Set("Origin", "http://localhost:7070")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	// Invalid password should return 401, NOT 403 Forbidden
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected valid Origin with wrong password to return 401, got %d", rec.Code)
	}
}

func TestAuthFlow_LoginLogoutSession(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	handler := srv.Handler()

	// 1. Initial session check (unauthenticated)
	req := httptest.NewRequest("GET", "/api/auth/session", nil)
	req.Host = "localhost:7070"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var sessInfo server.SessionInfo
	_ = json.NewDecoder(rec.Body).Decode(&sessInfo)
	if sessInfo.Authenticated {
		t.Errorf("expected unauthenticated session initial state")
	}

	// 2. Login with correct password
	loginBody, _ := json.Marshal(server.LoginRequest{Password: "correct-password-123"})
	req = httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(loginBody))
	req.Host = "localhost:7070"
	req.Header.Set("Origin", "http://localhost:7070")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d: %s", rec.Code, rec.Body.String())
	}

	cookies := rec.Result().Cookies()
	var sessionCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == auth.SessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatalf("expected dermaga_session cookie to be set")
	}
	if !sessionCookie.HttpOnly {
		t.Errorf("expected session cookie to have HttpOnly=true (SEC-7)")
	}

	// Verify audit log recorded login
	logs, _ := st.ListAuditLogs(context.Background(), store.AuditFilter{Origin: "panel"})
	if len(logs) == 0 || logs[0].Event != "login" {
		t.Errorf("expected audit log event 'login', got %v", logs)
	}

	// 3. Verify session endpoint returns authenticated
	req = httptest.NewRequest("GET", "/api/auth/session", nil)
	req.Host = "localhost:7070"
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	_ = json.NewDecoder(rec.Body).Decode(&sessInfo)
	if !sessInfo.Authenticated || sessInfo.UserID != "admin" {
		t.Errorf("expected authenticated admin session, got %+v", sessInfo)
	}

	// 4. Access protected server status
	req = httptest.NewRequest("GET", "/api/server/status", nil)
	req.Host = "localhost:7070"
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected server status 200, got %d", rec.Code)
	}
	var status server.ServerStatus
	_ = json.NewDecoder(rec.Body).Decode(&status)
	if status.Version != "0.1.0-test" || !status.DatabaseOK {
		t.Errorf("unexpected status response: %+v", status)
	}

	// 5. Access audit logs with filter
	req = httptest.NewRequest("GET", "/api/audit-logs?origin=panel", nil)
	req.Host = "localhost:7070"
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected audit logs 200, got %d", rec.Code)
	}
	var auditResp server.AuditLogsResponse
	_ = json.NewDecoder(rec.Body).Decode(&auditResp)
	if len(auditResp.Logs) == 0 {
		t.Errorf("expected audit logs in response, got 0")
	}

	// 6. Logout
	req = httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.Host = "localhost:7070"
	req.Header.Set("Origin", "http://localhost:7070")
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("logout failed: %d", rec.Code)
	}

	// Verify session invalidated
	req = httptest.NewRequest("GET", "/api/server/status", nil)
	req.Host = "localhost:7070"
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized after logout, got %d", rec.Code)
	}
}

func TestUnixSocketCommands(t *testing.T) {
	srv, st, sockPath := setupTestServer(t)

	// Start server (starts unix listener)
	go func() {
		_ = srv.Start()
	}()
	time.Sleep(100 * time.Millisecond)

	// Verify socket file permissions (0600)
	info, err := os.Stat(sockPath)
	if err != nil {
		t.Fatalf("failed to stat unix socket: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("expected socket permissions 0600, got %o", info.Mode().Perm())
	}

	// Helper to send recovery command over socket
	sendCmd := func(req server.RecoveryRequest) server.RecoveryResponse {
		conn, err := net.Dial("unix", sockPath)
		if err != nil {
			t.Fatalf("net.Dial unix failed: %v", err)
		}
		defer conn.Close()

		if err := json.NewEncoder(conn).Encode(req); err != nil {
			t.Fatalf("encode failed: %v", err)
		}

		var resp server.RecoveryResponse
		if err := json.NewDecoder(conn).Decode(&resp); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		return resp
	}

	// 1. Status command
	resp := sendCmd(server.RecoveryRequest{Action: "status"})
	if !resp.Success {
		t.Errorf("status command failed: %s", resp.Message)
	}

	// 2. Set password command
	// The daemon applies the same minimum length as the CLI, for any client of the socket.
	if short := sendCmd(server.RecoveryRequest{Action: "set-password", Password: "elevenchars"}); short.Success {
		t.Errorf("set-password accepted an 11-character password (ADM-1: at least 12): %s", short.Message)
	}
	resp = sendCmd(server.RecoveryRequest{Action: "set-password", Password: "recovered-password"})
	if !resp.Success {
		t.Errorf("set-password failed: %s", resp.Message)
	}

	// Verify in DB
	hash, _ := st.GetSetting(context.Background(), auth.SettingAdminPassword)
	valid, _ := auth.VerifyPassword("recovered-password", hash)
	if !valid {
		t.Errorf("password in DB does not match recovered password")
	}

	// 3. Disable TOTP command
	resp = sendCmd(server.RecoveryRequest{Action: "totp-disable"})
	if !resp.Success {
		t.Errorf("totp-disable failed: %s", resp.Message)
	}
	totp, _ := st.GetSetting(context.Background(), auth.SettingTOTPEnabled)
	if totp != "false" {
		t.Errorf("expected totp to be 'false', got %q", totp)
	}
}

func TestAUD2_FilterByTime(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	handler := srv.Handler()

	// 1. Create admin session
	token, _ := auth.GenerateSessionToken()
	tokenHash := auth.HashSessionToken(token)
	_ = st.CreateSession(context.Background(), tokenHash, "admin", time.Now().Add(1*time.Hour))
	sessionCookie := &http.Cookie{Name: auth.SessionCookieName, Value: token}

	// 2. Insert audit logs at distinct times
	t1 := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
	t2 := time.Now().Add(-1 * time.Hour).UTC().Truncate(time.Second)
	t3 := time.Now().UTC().Truncate(time.Second)

	_, err := st.DB().Exec(`
		INSERT INTO audit_logs (origin, event, actor, description, details, created_at)
		VALUES ('panel', 'event_old', 'admin', 'old log', '{}', ?),
		       ('panel', 'event_mid', 'admin', 'mid log', '{}', ?),
		       ('panel', 'event_new', 'admin', 'new log', '{}', ?)
	`, t1.Format(time.RFC3339), t2.Format(time.RFC3339), t3.Format(time.RFC3339))
	if err != nil {
		t.Fatalf("failed to insert test audit logs: %v", err)
	}

	fetchLogs := func(query string) []server.AuditLogEntry {
		req := httptest.NewRequest("GET", "/api/audit-logs"+query, nil)
		req.Host = "localhost:7070"
		req.AddCookie(sessionCookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("fetch audit logs failed with %d: %s", rec.Code, rec.Body.String())
		}
		var resp server.AuditLogsResponse
		_ = json.NewDecoder(rec.Body).Decode(&resp)
		return resp.Logs
	}

	// 3. Filter since t2 -> event_mid and event_new, NOT event_old
	sinceQuery := fmt.Sprintf("?since=%s", url.QueryEscape(t2.Format(time.RFC3339)))
	logsSince := fetchLogs(sinceQuery)
	for _, l := range logsSince {
		if l.Event == "event_old" {
			t.Errorf("TestAUD2: expected event_old to be filtered out with since=%s", t2.Format(time.RFC3339))
		}
	}

	// 4. Filter until t2 -> event_old and event_mid, NOT event_new
	untilQuery := fmt.Sprintf("?until=%s", url.QueryEscape(t2.Format(time.RFC3339)))
	logsUntil := fetchLogs(untilQuery)
	for _, l := range logsUntil {
		if l.Event == "event_new" {
			t.Errorf("TestAUD2: expected event_new to be filtered out with until=%s", t2.Format(time.RFC3339))
		}
	}

	// 5. Filter window (since t2 & until t2) -> only event_mid
	windowQuery := fmt.Sprintf("?since=%s&until=%s", url.QueryEscape(t2.Format(time.RFC3339)), url.QueryEscape(t2.Format(time.RFC3339)))
	logsWindow := fetchLogs(windowQuery)
	foundMid := false
	for _, l := range logsWindow {
		if l.Event == "event_mid" {
			foundMid = true
		}
		if l.Event == "event_old" || l.Event == "event_new" {
			t.Errorf("TestAUD2: unexpected log %s in bounded time window", l.Event)
		}
	}
	if !foundMid {
		t.Errorf("TestAUD2: expected event_mid in time window query, got %+v", logsWindow)
	}
}

// ADM-2: parallel wrong-password logins from one client can't skip the backoff: while one attempt is being
// checked the rest wait, so at most the two free failures plus the one that starts the backoff reach 401.
func TestLoginParallelAttemptsAreRateLimited_ADM2(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	handler := srv.Handler()
	body, _ := json.Marshal(server.LoginRequest{Password: "wrong-password"})

	codes := make(chan int, 20)
	var wg sync.WaitGroup
	for range cap(codes) {
		wg.Go(func() {
			req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
			req.Host = "127.0.0.1:7070"
			req.Header.Set("Origin", "http://127.0.0.1:7070")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			codes <- rec.Code
		})
	}
	wg.Wait()
	close(codes)
	count := map[int]int{}
	for c := range codes {
		count[c]++
	}
	if count[http.StatusUnauthorized] > 3 || count[http.StatusUnauthorized]+count[http.StatusTooManyRequests] != 20 {
		t.Fatalf("20 parallel wrong logins: got %v, want at most 3×401 and the rest 429", count)
	}
}

// R6: GET /api/audit-logs Total must report total matching entries, not len(page).
func TestAuditLogs_TotalReflectsMatchingCount(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	handler := srv.Handler()
	ctx := context.Background()

	// Log in to get a session cookie.
	loginBody, _ := json.Marshal(server.LoginRequest{Password: "correct-password-123"})
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(loginBody))
	req.Host = "127.0.0.1:7070"
	req.Header.Set("Origin", "http://127.0.0.1:7070")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("login failed: %d", rec.Code)
	}
	cookie := rec.Result().Cookies()[0]

	for i := range 5 {
		_ = st.RecordAudit(ctx, "panel", "admin", "test_event", "entry "+string(rune('0'+i)), nil, nil)
	}

	req = httptest.NewRequest("GET", "/api/audit-logs?origin=panel&limit=2&offset=0", nil)
	req.Host = "127.0.0.1:7070"
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/audit-logs: %d", rec.Code)
	}
	var resp server.AuditLogsResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Logs) != 2 || resp.Total <= 2 {
		t.Fatalf("expected 2 logs and Total > 2, got len=%d Total=%d", len(resp.Logs), resp.Total)
	}
}

// Condition 3: mutating panel routes reject non-JSON Content-Type (e.g. text/plain) while allowing bodyless POSTs.
func TestSecurityMiddleware_ContentTypeJSON(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	handler := srv.Handler()

	loginBody, _ := json.Marshal(server.LoginRequest{Password: "correct-password-123"})
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(loginBody))
	req.Host = "127.0.0.1:7070"
	req.Header.Set("Origin", "http://127.0.0.1:7070")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("login failed: %d", rec.Code)
	}
	cookie := rec.Result().Cookies()[0]

	// 1. text/plain with JSON body must be rejected with 415.
	req = httptest.NewRequest("POST", "/api/auth/logout", strings.NewReader(`{}`))
	req.Host = "127.0.0.1:7070"
	req.Header.Set("Origin", "http://127.0.0.1:7070")
	req.Header.Set("Content-Type", "text/plain")
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain POST: expected 415, got %d", rec.Code)
	}

	// 2. application/x-www-form-urlencoded must be rejected with 415.
	req = httptest.NewRequest("POST", "/api/auth/logout", strings.NewReader(`a=1`))
	req.Host = "127.0.0.1:7070"
	req.Header.Set("Origin", "http://127.0.0.1:7070")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("form-urlencoded POST: expected 415, got %d", rec.Code)
	}

	// 3. Bodyless POST (as UI logout/domains-check sends) succeeds without Content-Type.
	req = httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.Host = "127.0.0.1:7070"
	req.Header.Set("Origin", "http://127.0.0.1:7070")
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bodyless POST /api/auth/logout: expected 200, got %d", rec.Code)
	}
}

// ADM-3, SEC-7 (R5): idle (12h), absolute (7d), and TouchSession sliding-window extension.
func TestSessionTimeouts_IdleAbsoluteAndTouch_ADM3_SEC7(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	hash, _ := auth.HashPassword("correct-password-123")
	_ = st.SetSetting(ctx, auth.SettingAdminPassword, hash)
	_ = st.SetSetting(ctx, "setup_completed", "true")

	now := time.Now().UTC()
	srv, err := server.NewServer(server.Config{
		Store: st,
		Now:   func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	handler := srv.Handler()

	// Create session at t0.
	tok1 := "tok-idle-test"
	_ = st.CreateSessionWithMeta(ctx, auth.HashSessionToken(tok1), "admin", "test", "", now.Add(auth.IdleTimeout))

	call := func(tok string) int {
		req := httptest.NewRequest("GET", "/api/audit-logs", nil)
		req.Host = "127.0.0.1:7070"
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: tok})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	// Advance 2m -> TouchSession extends ExpiresAt to t0 + 2m + 12h.
	now = now.Add(2 * time.Minute)
	if code := call(tok1); code != http.StatusOK {
		t.Fatalf("t0+2m: expected 200, got %d", code)
	}

	// Advance 11h59m from touch -> still valid (proves TouchSession extended idle window).
	now = now.Add(11*time.Hour + 59*time.Minute)
	if code := call(tok1); code != http.StatusOK {
		t.Fatalf("11h59m after touch: expected 200, got %d", code)
	}

	// Advance 12h01m from that touch -> idle timeout -> 401.
	now = now.Add(12*time.Hour + time.Minute)
	if code := call(tok1); code != http.StatusUnauthorized {
		t.Fatalf("12h01m after touch: expected 401, got %d", code)
	}

	// Absolute timeout (7d): keep touching every 6h up to 6d23h, then fail at 7d+1m.
	now = time.Now().UTC()
	tStart := now
	tok2 := "tok-abs-test"
	_ = st.CreateSessionWithMeta(ctx, auth.HashSessionToken(tok2), "admin", "test", "", tStart.Add(auth.IdleTimeout))
	for range 27 { // 27 * 6h = 6d18h
		now = now.Add(6 * time.Hour)
		if code := call(tok2); code != http.StatusOK {
			t.Fatalf("before 7d absolute: expected 200, got %d", code)
		}
	}
	now = tStart.Add(auth.AbsoluteTimeout + time.Minute)
	if code := call(tok2); code != http.StatusUnauthorized {
		t.Fatalf("after 7d absolute timeout: expected 401, got %d", code)
	}
}
