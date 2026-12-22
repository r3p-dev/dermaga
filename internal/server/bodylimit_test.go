package server_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dermaga/internal/access"
)

// SEC-15: every route has a body limit, so the relay needs none of its own. A body over the default
// is refused with 413 before any handler runs, also on routes that read no body or decode it
// without their own limit.
func TestOversizedBodyRefusedOnEveryRoute_SEC15(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	_ = st.SetSetting(context.Background(), access.SettingPanelDomain, "panel.example.com")
	big := `{"password":"` + strings.Repeat("a", 2<<20) + `"}`

	cases := []struct {
		name, path, origin, host string
		h                        http.Handler
	}{
		{"loopback login (decodes without a limit)", "/api/auth/login", "http://127.0.0.1:7070", "127.0.0.1:7070", srv.Handler()},
		{"loopback logout (reads no body)", "/api/auth/logout", "http://127.0.0.1:7070", "127.0.0.1:7070", srv.Handler()},
		{"panel login", "/api/auth/login", "https://panel.example.com", "panel.example.com", srv.PanelHandler()},
		{"panel unknown route", "/api/nothing-here", "https://panel.example.com", "panel.example.com", srv.PanelHandler()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, c.path, bytes.NewReader([]byte(big)))
			req.Host = c.host
			req.Header.Set("Origin", c.origin)
			req.Header.Set("Content-Type", "application/json")
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()
			c.h.ServeHTTP(rec, req)
			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("status %d, want 413 (body: %.80s)", rec.Code, rec.Body.String())
			}
		})
	}

	// A body within the default still reaches the handler (negative control).
	rec := postJSON(srv.Handler(), "/api/auth/login", map[string]string{"password": "wrong-password-123"})
	if rec.Code == http.StatusRequestEntityTooLarge {
		t.Fatalf("a small login body was refused as too large")
	}
}

// The webhook keeps GitHub's 25 MiB (GHA-8, SEC-11): the default limit must not refuse it first.
func TestWebhookPathKeepsItsOwnBodyLimit_SEC15(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	_ = st.SetSetting(context.Background(), access.SettingPanelDomain, "panel.example.com")
	for _, size := range []int{20 << 20, 26 << 20} {
		req := httptest.NewRequest(http.MethodPost, "/hooks/github-app", bytes.NewReader(make([]byte, size)))
		req.Host = "panel.example.com"
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		srv.PanelHandler().ServeHTTP(rec, req)
		if tooLarge := rec.Code == http.StatusRequestEntityTooLarge; tooLarge != (size > 25<<20) {
			t.Fatalf("%d MiB to the webhook: status %d", size>>20, rec.Code)
		}
	}
}
