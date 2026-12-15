package server_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/auth"
	"dermaga/internal/server"
	"dermaga/internal/store"
)

const testPanelDomain = "panel.example.com"

// syncBuffer collects the daemon's fail2ban lines from concurrent handlers.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type panelEnv struct {
	st     *store.Store
	sock   string
	client *http.Client
	log    *syncBuffer
	hooks  *[]string
}

// startPanelSocket runs a server with panel.sock like the daemon does (PNL-1); the hooks handler
// records the Host of each webhook delivery it receives.
func startPanelSocket(t *testing.T, withPassword bool) *panelEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "panel.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	ctx := context.Background()
	if err := st.SetSetting(ctx, access.SettingPanelDomain, testPanelDomain); err != nil {
		t.Fatal(err)
	}
	if withPassword {
		if err := auth.SetAdminPassword(ctx, st, "server_command", "correct-password-123"); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	hooks := []string{}
	env := &panelEnv{st: st, sock: filepath.Join(dir, "panel.sock"), log: &syncBuffer{}, hooks: &hooks}
	srv, err := server.NewServer(server.Config{
		ListenAddr:      "127.0.0.1:0",
		PanelSocketPath: env.sock,
		Store:           st,
		Version:         "test",
		FailLog:         env.log,
		Hooks: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			hooks = append(hooks, r.Host)
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.StartPanelSocket(); err != nil {
		t.Fatalf("StartPanelSocket: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close(); _ = st.Close() })
	env.client = &http.Client{
		Timeout: 3 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", env.sock)
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return env
}

func (e *panelEnv) do(t *testing.T, method, host, path, body string, hdr map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, "http://"+host+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s %s: %v", method, host, path, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// PNL-1: before an admin password exists, panel.sock answers nothing at all, not even a 404.
func TestPanelSocket_AnswersNothingBeforeAdminPassword_PNL1(t *testing.T) {
	env := startPanelSocket(t, false)
	for _, path := range []string{"/", "/login", "/api/health", "/api/auth/session", "/hooks/github-app"} {
		conn, err := net.DialTimeout("unix", env.sock, time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = io.WriteString(conn, "GET "+path+" HTTP/1.1\r\nHost: "+testPanelDomain+"\r\n\r\n")
		got, err := io.ReadAll(bufio.NewReader(conn))
		_ = conn.Close()
		if len(got) != 0 {
			t.Fatalf("%s: panel.sock answered before an admin password exists: %q (err %v)", path, got, err)
		}
	}

	// Once the installer sets the password, the same socket serves the panel.
	if err := auth.SetAdminPassword(context.Background(), env.st, "server_command", "correct-password-123"); err != nil {
		t.Fatal(err)
	}
	if resp := env.do(t, http.MethodGet, testPanelDomain, "/api/health", "", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("after the password: /api/health = %d, want 200", resp.StatusCode)
	}
}

// PNL-1: only the panel domain is served; other Host values get 404.
func TestPanelSocket_OnlyPanelDomainHost_PNL1(t *testing.T) {
	env := startPanelSocket(t, true)
	if resp := env.do(t, http.MethodGet, testPanelDomain, "/api/health", "", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("panel domain: %d, want 200", resp.StatusCode)
	}
	for _, host := range []string{"evil.example.com", "127.0.0.1", "localhost", "panel.example.com.evil.net"} {
		if resp := env.do(t, http.MethodGet, host, "/api/health", "", nil); resp.StatusCode != http.StatusNotFound {
			t.Fatalf("Host %s: %d, want 404", host, resp.StatusCode)
		}
	}
}

// PNL-1, SEC-3: mutating requests need Origin https://<panel domain> exactly.
func TestPanelSocket_OriginMustBeHTTPSPanelDomain_PNL1(t *testing.T) {
	env := startPanelSocket(t, true)
	body := `{"password":"correct-password-123"}`
	for _, origin := range []string{"", "http://" + testPanelDomain, "https://evil.example.com", "http://127.0.0.1:7070"} {
		resp := env.do(t, http.MethodPost, testPanelDomain, "/api/auth/login", body,
			map[string]string{"Origin": origin, "Content-Type": "application/json"})
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("Origin %q: %d, want 403", origin, resp.StatusCode)
		}
	}
	resp := env.do(t, http.MethodPost, testPanelDomain, "/api/auth/login", body,
		map[string]string{"Origin": "https://" + testPanelDomain, "Content-Type": "application/json"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Origin https://%s: %d, want 200", testPanelDomain, resp.StatusCode)
	}
}

// PNL-1: the public session cookie is __Host-, Secure, HttpOnly, SameSite=Strict, and it is the one
// the public socket reads; the loopback cookie name is not accepted there.
func TestPanelSocket_SecureHostCookie_PNL1(t *testing.T) {
	env := startPanelSocket(t, true)
	origin := map[string]string{"Origin": "https://" + testPanelDomain, "Content-Type": "application/json"}
	resp := env.do(t, http.MethodPost, testPanelDomain, "/api/auth/login", `{"password":"correct-password-123"}`, origin)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	var c *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == auth.SecureSessionCookieName {
			c = ck
		}
	}
	if c == nil {
		t.Fatalf("no %s cookie in %v", auth.SecureSessionCookieName, resp.Cookies())
	}
	if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
		t.Fatalf("cookie attributes: %+v", c)
	}
	if resp := env.do(t, http.MethodGet, testPanelDomain, "/api/audit-logs", "", map[string]string{"Cookie": c.Name + "=" + c.Value}); resp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated request with the __Host- cookie: %d", resp.StatusCode)
	}
	if resp := env.do(t, http.MethodGet, testPanelDomain, "/api/audit-logs", "", map[string]string{"Cookie": auth.SessionCookieName + "=" + c.Value}); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("loopback cookie name on panel.sock: %d, want 401", resp.StatusCode)
	}
}

// HOST-8: a failed login writes one fixed line with the address Traefik saw (X-Real-Ip, unmapped).
// Client-supplied X-Forwarded-For changes nothing: Traefik overwrites X-Real-Ip (spike 2).
func TestPanelSocket_FailedLoginLineUsesRealIP_HOST8(t *testing.T) {
	env := startPanelSocket(t, true)
	hdr := map[string]string{
		"Origin": "https://" + testPanelDomain, "Content-Type": "application/json",
		"X-Real-Ip": "::ffff:203.0.113.7", "X-Forwarded-For": "198.51.100.99",
	}
	resp := env.do(t, http.MethodPost, testPanelDomain, "/api/auth/login", `{"password":"wrong-password-000"}`, hdr)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", resp.StatusCode)
	}
	want := "dermaga: panel login failed from 203.0.113.7\n"
	if got := env.log.String(); got != want {
		t.Fatalf("fail2ban line = %q, want %q", got, want)
	}
}

// ADM-2 on panel.sock: the backoff is keyed by Traefik's X-Real-Ip, so one client's failures do not
// slow another client, and X-Forwarded-For cannot be used to dodge it.
func TestPanelSocket_RateLimitKeyedByRealIP_ADM2(t *testing.T) {
	env := startPanelSocket(t, true)
	login := func(realIP, xff, pw string) int {
		return env.do(t, http.MethodPost, testPanelDomain, "/api/auth/login", `{"password":"`+pw+`"}`, map[string]string{
			"Origin": "https://" + testPanelDomain, "Content-Type": "application/json",
			"X-Real-Ip": realIP, "X-Forwarded-For": xff,
		}).StatusCode
	}
	for i := range 6 {
		_ = login("203.0.113.7", "198.51.100."+string(rune('1'+i)), "wrong-password-000")
	}
	if code := login("203.0.113.7", "198.51.100.200", "correct-password-123"); code != http.StatusTooManyRequests {
		t.Fatalf("same X-Real-Ip, new X-Forwarded-For: %d, want 429", code)
	}
	if code := login("203.0.113.8", "", "correct-password-123"); code != http.StatusOK {
		t.Fatalf("other client: %d, want 200", code)
	}
}

// GHA-9 (until M12b moves it): webhooks are accepted on the panel domain and on the legacy hook
// domain; the hook domain serves nothing else.
func TestPanelSocket_WebhookOnPanelAndLegacyHookDomain_GHA9(t *testing.T) {
	env := startPanelSocket(t, true)
	if err := env.st.SetSetting(context.Background(), auth.SettingHookDomain, "hooks.example.com"); err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{testPanelDomain, "hooks.example.com"} {
		if resp := env.do(t, http.MethodPost, host, "/hooks/github-app", "{}", nil); resp.StatusCode != http.StatusAccepted {
			t.Fatalf("webhook on %s: %d, want 202", host, resp.StatusCode)
		}
	}
	if got := strings.Join(*env.hooks, ","); got != testPanelDomain+",hooks.example.com" {
		t.Fatalf("hooks handler saw %q", got)
	}
	if resp := env.do(t, http.MethodGet, "hooks.example.com", "/api/health", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("panel path on the hook domain: %d, want 404", resp.StatusCode)
	}
	if resp := env.do(t, http.MethodPost, "evil.example.com", "/hooks/github-app", "{}", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("webhook on a foreign Host: %d, want 404", resp.StatusCode)
	}
}

// Loopback 7070 stays for recovery (LAP-1) and never trusts X-Real-Ip: there is no proxy in front.
func TestLoopback_IgnoresXRealIP_LAP1(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "loop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	_ = auth.SetAdminPassword(context.Background(), st, "server_command", "correct-password-123")
	var buf syncBuffer
	srv, err := server.NewServer(server.Config{ListenAddr: "127.0.0.1:0", Store: st, FailLog: &buf})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	req, _ := http.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"wrong-password-000"}`))
	req.Host = "127.0.0.1:7070"
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Origin", "http://127.0.0.1:7070")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Real-Ip", "203.0.113.7")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if want := "dermaga: panel login failed from 127.0.0.1\n"; buf.String() != want {
		t.Fatalf("loopback fail line = %q, want %q", buf.String(), want)
	}
}

// SETUP-1–SETUP-3 removed: the setup API is gone.
func TestSetupModeRemoved(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	if rec := postJSON(srv.Handler(), "/api/setup/verify-token", map[string]string{"token": "x"}); rec.Code != http.StatusNotFound {
		t.Fatalf("/api/setup/verify-token: %d, want 404", rec.Code)
	}
}

// PNL-2: the CSP allows exactly the inline start-up scripts of the embedded build by hash.
func TestPanelCSPHashesInlineScripts_PNL2(t *testing.T) {
	csp := server.PanelCSP()
	for _, want := range []string{"default-src 'self'", "object-src 'none'", "frame-ancestors 'none'", "base-uri 'none'"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP lacks %q: %s", want, csp)
		}
	}
	if strings.Contains(csp, "unsafe-inline' ;") || strings.Contains(strings.Split(csp, "; ")[1], "unsafe") {
		t.Fatalf("scripts must not be unsafe-*: %s", csp)
	}
	rec := httptest.NewRecorder()
	server.DistHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	m := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatch(rec.Body.String(), -1)
	if len(m) == 0 {
		t.Skip("UI not built")
	}
	for _, s := range m {
		sum := sha256.Sum256([]byte(s[1]))
		if h := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"; !strings.Contains(csp, h) {
			t.Fatalf("index.html inline script %s not in CSP %s", h, csp)
		}
	}
}

// PNL-1: handlers that need the current session (session list, log out others, Connect GitHub)
// read the cookie the request's listener uses, so on the panel domain the session is "current".
func TestPanelSocket_CurrentSessionFromHostCookie_PNL1(t *testing.T) {
	env := startPanelSocket(t, true)
	origin := map[string]string{"Origin": "https://" + testPanelDomain, "Content-Type": "application/json"}
	resp := env.do(t, http.MethodPost, testPanelDomain, "/api/auth/login", `{"password":"correct-password-123"}`, origin)
	c := findCookie(resp.Cookies(), auth.SecureSessionCookieName)
	if c == nil {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	auth := map[string]string{"Cookie": c.Name + "=" + c.Value, "Origin": "https://" + testPanelDomain}
	resp = env.do(t, http.MethodGet, testPanelDomain, "/api/auth/sessions", "", auth)
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `"current":true`) {
		t.Fatalf("no current session on the panel domain: %s", body)
	}
	resp = env.do(t, http.MethodPost, testPanelDomain, "/api/auth/sessions/revoke-others", "", auth)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke others: %d", resp.StatusCode)
	}
	if resp := env.do(t, http.MethodGet, testPanelDomain, "/api/audit-logs", "", auth); resp.StatusCode != http.StatusOK {
		t.Fatalf("log out others ended the current session: %d", resp.StatusCode)
	}
}
