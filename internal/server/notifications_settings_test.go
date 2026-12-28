package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dermaga/internal/auth"
	"dermaga/internal/host"
	"dermaga/internal/store"
)

func TestNotificationSettingsAPI_EncryptionPasswordResetAndRateLimit(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	// Defaults: deploy_succeeded is off by default.
	rr := doAPIReq(srv, http.MethodGet, "/api/settings/notifications", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET settings: %d %s", rr.Code, rr.Body.String())
	}
	var got NotificationSettingsResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if got.Events["deploy_succeeded"].Email || got.Events["deploy_succeeded"].Webhook {
		t.Fatalf("deploy_succeeded must default to off: %+v", got.Events["deploy_succeeded"])
	}

	// Telegram without chat_id refused with 400.
	rr = doAPIReq(srv, http.MethodPut, "/api/settings/notifications", token, UpdateNotificationSettingsRequest{
		SMTP:          SMTPSettingsInput{Port: 587},
		WebhookURL:    "https://api.telegram.org/botSECRET/sendMessage",
		WebhookFormat: "auto",
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for telegram without chat_id, got %d %s", rr.Code, rr.Body.String())
	}

	// Private webhook URL refused with 400.
	rr = doAPIReq(srv, http.MethodPut, "/api/settings/notifications", token, UpdateNotificationSettingsRequest{
		SMTP:       SMTPSettingsInput{Port: 587},
		WebhookURL: "https://192.168.1.10/hook",
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for private webhook URL, got %d %s", rr.Code, rr.Body.String())
	}

	// Save valid SMTP (private IP allowed!) + Slack webhook.
	const (
		smtpPass   = "smtp-secret-password-888"
		webhookURL = "https://hooks.slack.com/services/T1/B2/SUPER_TOKEN_999"
	)
	rr = doAPIReq(srv, http.MethodPut, "/api/settings/notifications", token, UpdateNotificationSettingsRequest{
		SMTP: SMTPSettingsInput{
			Host:     "127.0.0.1",
			Port:     1,
			Username: "mailer",
			Password: smtpPass,
			From:     "dermaga@example.com",
			To:       "ops@example.com",
		},
		WebhookURL:    webhookURL,
		WebhookFormat: "auto",
		Events: map[string]NotificationChannelSwitches{
			"deploy_failed": {Email: true, Webhook: true},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT settings: %d %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, smtpPass) || strings.Contains(body, "SUPER_TOKEN_999") {
		t.Fatalf("settings response leaked secret: %s", body)
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if !got.SMTP.HasPassword || !got.HasWebhook || got.WebhookHost != "hooks.slack.com" {
		t.Fatalf("unexpected public settings: %+v", got)
	}

	// Changing SMTP host without re-entering password must be refused (400).
	rr = doAPIReq(srv, http.MethodPut, "/api/settings/notifications", token, UpdateNotificationSettingsRequest{
		SMTP: SMTPSettingsInput{
			Host:     "10.0.0.99",
			Port:     587,
			Username: "mailer",
			From:     "dermaga@example.com",
			To:       "ops@example.com",
		},
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when changing SMTP host without password, got %d %s", rr.Code, rr.Body.String())
	}

	// Audit log must never contain password or webhook token.
	logs, _ := st.ListAuditLogs(ctx, store.AuditFilter{Event: "notification_settings_update", Limit: 10})
	if len(logs) != 1 {
		t.Fatalf("expected 1 audit entry, got %d", len(logs))
	}
	rawAudit, _ := json.Marshal(logs)
	if strings.Contains(string(rawAudit), smtpPass) || strings.Contains(string(rawAudit), "SUPER_TOKEN_999") {
		t.Fatalf("audit leaked notification secret: %s", string(rawAudit))
	}

	// Test endpoint rate limit: 5 per minute allowed, 6th returns 429.
	for i := 0; i < 5; i++ {
		rr = doAPIReq(srv, http.MethodPost, "/api/settings/notifications/test", token, TestNotificationRequest{Channel: "email"})
		if rr.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d hit rate limit early", i+1)
		}
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/settings/notifications/test", token, TestNotificationRequest{Channel: "email"})
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 6th test request, got %d", rr.Code)
	}
}

func TestNewDeviceCookie_SurvivesLogout(t *testing.T) {
	srv, st, _, _ := setupAppsTestServer(t)
	ctx := context.Background()
	pwHash, err := auth.HashPassword("correct-password-123")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, auth.SettingAdminPassword, pwHash); err != nil {
		t.Fatal(err)
	}

	login := func(cookie *http.Cookie, ua string) (*http.Cookie, int) {
		body := `{"password":"correct-password-123"}`
		req := doAPIReqWithCookieAndUA(srv, http.MethodPost, "/api/auth/login", body, cookie, ua)
		var out *http.Cookie
		for _, c := range req.Result().Cookies() {
			if c.Name == deviceCookieName {
				out = c
			}
		}
		return out, req.Code
	}

	// First login registers first device silently (no notification).
	devCookie, code := login(nil, "Laptop/1")
	if code != http.StatusOK || devCookie == nil || !devCookie.HttpOnly || devCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("first login: code=%d cookie=%+v", code, devCookie)
	}
	rows, total, _, _ := st.ListNotificationsPage(ctx, 10, 0)
	if total != 0 {
		t.Fatalf("first device must not notify, got %+v", rows)
	}

	// Delete ALL sessions (simulating logout/revoke/password change), then log in again with the
	// SAME device cookie -> MUST NOT trigger new_device_login!
	_, _ = st.DB().ExecContext(ctx, `DELETE FROM sessions`)
	_, code = login(devCookie, "Laptop/2")
	if code != http.StatusOK {
		t.Fatalf("second login same device: %d", code)
	}
	rows, total, _, _ = st.ListNotificationsPage(ctx, 10, 0)
	if total != 0 {
		t.Fatalf("known device after logout must not trigger new_device_login, got %+v", rows)
	}

	// Login from a DIFFERENT device (no cookie) -> MUST notify new_device_login!
	_, code = login(nil, "Phone/1")
	if code != http.StatusOK {
		t.Fatalf("new device login: %d", code)
	}
	rows, total, _, _ = st.ListNotificationsPage(ctx, 10, 0)
	if total != 1 || rows[0].Event != "new_device_login" {
		t.Fatalf("expected 1 new_device_login notification, got total=%d rows=%+v", total, rows)
	}
}

func TestNotificationMonitor_20AppsSingleSystemctlCall(t *testing.T) {
	srv, st, fh, _ := setupAppsTestServer(t)
	ctx := context.Background()

	// Seed 20 live apps.
	for i := 0; i < 20; i++ {
		appID := fmt.Sprintf("app_mon_%02d", i)
		depID := fmt.Sprintf("dep_mon_%02d", i)
		app := &store.App{
			ID: appID, Name: fmt.Sprintf("svc-%02d", i),
			RepoOwner: "octo", RepoName: fmt.Sprintf("svc-%02d", i),
			Branch: "main", Port: 3000 + i, HealthType: "none",
			MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
		}
		if err := st.CreateApp(ctx, app); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateDeployment(ctx, &store.Deployment{
			ID: depID, AppID: appID, ReleaseNumber: 1, Status: "active",
			Trigger: "manual", CommitHash: "abc", CommitMessage: "init",
		}); err != nil {
			t.Fatal(err)
		}
		_, _ = st.DB().ExecContext(ctx, `UPDATE apps SET active_release_id = ? WHERE id = ?`, depID, appID)
	}

	prev := fh.CommandMock
	systemctlCalls := 0
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) > 1 && args[1] == "show" {
			systemctlCalls++
			return []byte(""), nil
		}
		if prev != nil {
			return prev(name, args...)
		}
		return []byte(""), nil
	}

	start := time.Now()
	srv.runNotificationCheckOnce(ctx, time.Now().UTC())
	elapsed := time.Since(start)
	if systemctlCalls != 1 {
		t.Fatalf("expected exactly 1 batched systemctl --user show call for 20 apps, got %d", systemctlCalls)
	}
	t.Logf("20-app notification sweep: %d systemctl call, elapsed=%v", systemctlCalls, elapsed)
	_ = host.NewFakeHost
}

func doAPIReqWithCookieAndUA(srv *Server, method, path, body string, cookie *http.Cookie, ua string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rr := httptest.NewRecorder()
	srv.mux.ServeHTTP(rr, req)
	return rr
}
