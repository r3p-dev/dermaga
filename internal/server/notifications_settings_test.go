package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/auth"
	"dermaga/internal/builder"
	"dermaga/internal/deploy"
	"dermaga/internal/github"
	"dermaga/internal/name"
	"dermaga/internal/notify"
	"dermaga/internal/store"
	"dermaga/internal/update"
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

	// Invalid SMTP addresses rejected with 400.
	rr = doAPIReq(srv, http.MethodPut, "/api/settings/notifications", token, UpdateNotificationSettingsRequest{
		SMTP: SMTPSettingsInput{Host: "127.0.0.1", Port: 587, From: "not-an-email", To: "ops@example.com"},
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad SMTP From, got %d %s", rr.Code, rr.Body.String())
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

func TestNewDeviceCookie_SecureUsesIsPublicAndRenews(t *testing.T) {
	srv, st, _, _ := setupAppsTestServer(t)
	ctx := context.Background()
	pwHash, err := auth.HashPassword("correct-password-123")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, auth.SettingAdminPassword, pwHash); err != nil {
		t.Fatal(err)
	}

	// Spoofed X-Forwarded-Proto: https on loopback must NOT set Secure.
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"correct-password-123"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-Proto", "https")
	rr := httptest.NewRecorder()
	srv.mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", rr.Code, rr.Body.String())
	}
	var devCookie *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == deviceCookieName {
			devCookie = c
		}
	}
	if devCookie == nil {
		t.Fatal("missing device cookie")
	}
	if devCookie.Secure {
		t.Fatalf("device cookie must NOT be Secure on loopback even with X-Forwarded-Proto: https")
	}
	if devCookie.MaxAge != deviceCookieMaxAge {
		t.Fatalf("expected MaxAge=%d, got %d", deviceCookieMaxAge, devCookie.MaxAge)
	}

	// Second login on a public request MUST renew the cookie with Secure=true and full MaxAge.
	req2 := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"correct-password-123"}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.AddCookie(devCookie)
	req2 = req2.WithContext(context.WithValue(req2.Context(), publicKey{}, true))
	rr2 := httptest.NewRecorder()
	srv.mux.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("second login failed: %d %s", rr2.Code, rr2.Body.String())
	}
	var renewed *http.Cookie
	for _, c := range rr2.Result().Cookies() {
		if c.Name == deviceCookieName {
			renewed = c
		}
	}
	if renewed == nil || !renewed.Secure || renewed.MaxAge != deviceCookieMaxAge || renewed.Value != devCookie.Value {
		t.Fatalf("expected renewed Secure device cookie preserving value, got %+v", renewed)
	}
}

func TestNotificationHref_DatabaseCrashKeepsLink(t *testing.T) {
	dbCrash := store.Notification{
		Event: "app_crash",
		AppID: nil,
		Link:  "/databases/db_123",
	}
	if got := notificationHref(dbCrash); got != "/databases/db_123" {
		t.Fatalf("database crash lost its link: got %q", got)
	}
	deletedAppCrash := store.Notification{
		Event: "app_crash",
		AppID: nil,
		Link:  "/apps/app_gone/logs",
	}
	if got := notificationHref(deletedAppCrash); got != "" {
		t.Fatalf("deleted app crash should omit dead link, got %q", got)
	}
}

func TestNotificationMonitor_20AppsSingleSystemctlCall(t *testing.T) {
	srv, st, fh, _ := setupAppsTestServer(t)
	ctx := context.Background()

	// Seed 20 live apps.
	var showBlocks []string
	for i := 0; i < 20; i++ {
		appID := fmt.Sprintf("app_mon_%02d", i)
		depID := fmt.Sprintf("dep_mon_%02d", i)
		appName := fmt.Sprintf("svc-%02d", i)
		app := &store.App{
			ID: appID, Name: appName,
			RepoOwner: "octo", RepoName: appName,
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
		unit := name.AppServiceName(name.Unit(appName), 1)
		showBlocks = append(showBlocks, fmt.Sprintf("Id=%s\nActiveState=active\nSubState=running\nResult=success\nNRestarts=0", unit))
	}

	prev := fh.CommandMock
	systemctlCalls := 0
	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
		if cmd == "systemctl" && len(args) > 1 && args[1] == "show" {
			systemctlCalls++
			return []byte(strings.Join(showBlocks, "\n\n")), nil
		}
		if prev != nil {
			return prev(cmd, args...)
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
}

func TestNotificationMonitor_FakeClockFullMatrix(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	ctx := context.Background()

	// Local TLS webhook receiver to verify 24 h repeats and daemon restart deduplication.
	var whMu sync.Mutex
	var whBodies []string
	whSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		whMu.Lock()
		whBodies = append(whBodies, string(b))
		whMu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()
	whAddr := whSrv.Listener.Addr().String()
	whSender := &notify.WebhookSender{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, whAddr)
		},
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
	disp := notify.NewDispatcher(ctx, whSender, nil, NewNotificationFailHandler(st))
	defer disp.Close()
	srv.notifier = disp

	// Configure panel domain and webhook.
	if err := st.SetSetting(ctx, access.SettingPanelDomain, "panel.example.com"); err != nil {
		t.Fatal(err)
	}
	rr := doAPIReq(srv, http.MethodPut, "/api/settings/notifications", token, UpdateNotificationSettingsRequest{
		SMTP:          SMTPSettingsInput{Port: 587},
		WebhookURL:    "https://example.org/hook",
		WebhookFormat: "generic",
		Events: map[string]NotificationChannelSwitches{
			"cert_renewal_failing": {Webhook: true},
			"disk_high":            {Webhook: true},
			"app_crash":            {Webhook: true},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT settings: %d %s", rr.Code, rr.Body.String())
	}

	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	srv.cfg.Now = func() time.Time { return now }

	// Seed 1 live app + 1 running database + 1 unverified domain + 1 cert-failing domain.
	app := &store.App{
		ID: "app_fc", Name: "fc-app", RepoOwner: "octo", RepoName: "fc-app",
		Branch: "main", Port: 4100, HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateDeployment(ctx, &store.Deployment{
		ID: "dep_fc", AppID: app.ID, ReleaseNumber: 2, Status: "active",
		Trigger: "manual", CommitHash: "abc", CommitMessage: "init",
	}); err != nil {
		t.Fatal(err)
	}
	_, _ = st.DB().ExecContext(ctx, `UPDATE apps SET active_release_id = ? WHERE id = ?`, "dep_fc", app.ID)

	db := &store.Database{
		ID: "db_fc", EnvironmentID: store.DefaultEnvironmentID, Name: "fc-db", Engine: store.EnginePostgres,
		Version: "16", MajorVersion: 16, ImageRef: "docker.io/library/postgres:16",
		ImageDigest: "sha256:" + strings.Repeat("a", 64),
		VolumeID:    "vol_fc", VolumeName: "db-fc-db-data", MountPath: "/var/lib/postgresql",
		DesiredState: store.DatabaseRunning, CredentialsEncrypted: "enc-dummy",
		MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 256,
	}
	if err := st.CreateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}

	dnsCreated := now.Format(time.RFC3339)
	if _, err := st.DB().ExecContext(ctx, `
		INSERT INTO domains (id, app_id, domain, is_primary, created_at) VALUES (?, ?, ?, 1, ?)`,
		"dom_dns", app.ID, "dns.example.com", dnsCreated); err != nil {
		t.Fatal(err)
	}
	certFailedAt := now.Format(time.RFC3339)
	if _, err := st.DB().ExecContext(ctx, `
		INSERT INTO domains (id, app_id, domain, is_primary, created_at, cert_failed_at) VALUES (?, ?, ?, 0, ?, ?)`,
		"dom_cert", app.ID, "cert.example.com", dnsCreated, certFailedAt); err != nil {
		t.Fatal(err)
	}

	// Fake host state: disk % and systemctl responses keyed ONLY by name.AppServiceName / name.DatabaseServiceName.
	appUnit := name.AppServiceName("fc-app", 2)
	dbUnit := name.DatabaseServiceName("fc-db")
	diskPct := 79
	appResult, appActive := "start-limit-hit", "failed"
	dbResult, dbActive := "start-limit-hit", "failed"

	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
		if cmd == "df" {
			return []byte(fmt.Sprintf("1B-blocks Used Avail Use%%\n100 %d %d %d%%\n", diskPct, 100-diskPct, diskPct)), nil
		}
		if cmd == "systemctl" && len(args) > 1 && args[1] == "show" {
			var blocks []string
			for _, u := range args {
				if u == appUnit {
					blocks = append(blocks, fmt.Sprintf("Id=%s\nActiveState=%s\nSubState=running\nResult=%s\nNRestarts=3", appUnit, appActive, appResult))
				}
				if u == dbUnit {
					blocks = append(blocks, fmt.Sprintf("Id=%s\nActiveState=%s\nSubState=running\nResult=%s\nNRestarts=3", dbUnit, dbActive, dbResult))
				}
			}
			return []byte(strings.Join(blocks, "\n\n")), nil
		}
		return []byte(""), nil
	}

	// One alert for a disk that fills up: at 80 %, and none when the clean-up starts at 85 %.
	srv.runNotificationCheckOnce(ctx, now)
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "disk:high"); n != nil {
		t.Fatal("no alert at 79%")
	}
	diskPct = 80
	srv.runNotificationCheckOnce(ctx, now)
	warned, _ := st.GetOpenNotificationByDedupeKey(ctx, "disk:high")
	if warned == nil {
		t.Fatal("expected an alert at 80%")
	}
	diskPct = 86

	// T=0: disk 86 is the same problem, app+db crash raise, cert raises, DNS NOT yet (0m < 30m).
	srv.runNotificationCheckOnce(ctx, now)
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "disk:high"); n == nil || n.ID != warned.ID || *n.LastSentAt != *warned.LastSentAt {
		t.Fatalf("at 86%% the alert is %+v, want only the first one", n)
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "crash:app:"+app.ID); n == nil {
		t.Fatal("expected app crash open using name.AppServiceName")
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "crash:database:"+db.ID); n == nil {
		t.Fatal("expected database crash open using name.DatabaseServiceName")
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "dns:dns.example.com"); n != nil {
		t.Fatal("DNS must not raise at 0m")
	}

	// T=+2m: disk 82 keeps open; active units DO NOT resolve crash loops yet (10m hysteresis).
	now = now.Add(2 * time.Minute)
	diskPct = 82
	appActive, appResult = "active", "success"
	dbActive, dbResult = "active", "success"
	srv.runNotificationCheckOnce(ctx, now)
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "disk:high"); n == nil {
		t.Fatal("expected disk:high kept open at 82%")
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "crash:app:"+app.ID); n == nil {
		t.Fatal("app crash must NOT resolve after only 2m (hysteresis is 10m)")
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "crash:database:"+db.ID); n == nil {
		t.Fatal("database crash must NOT resolve after only 2m (hysteresis is 10m)")
	}

	// T=+11m: disk 74 resolves; app+db crash resolve after >=10m without restart.
	now = now.Add(9 * time.Minute) // total +11m
	diskPct = 74
	srv.runNotificationCheckOnce(ctx, now)
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "disk:high"); n != nil {
		t.Fatal("expected disk:high resolved at 74%")
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "crash:app:"+app.ID); n != nil {
		t.Fatal("expected app crash resolved after 11m")
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "crash:database:"+db.ID); n != nil {
		t.Fatal("expected database crash resolved after 11m")
	}

	// T=+29m: DNS still must NOT raise.
	now = time.Date(2026, 12, 28, 12, 29, 0, 0, time.UTC)
	srv.runNotificationCheckOnce(ctx, now)
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "dns:dns.example.com"); n != nil {
		t.Fatal("DNS must not raise at 29m")
	}

	// T=+31m: DNS MUST raise.
	now = time.Date(2026, 12, 28, 12, 31, 0, 0, time.UTC)
	srv.runNotificationCheckOnce(ctx, now)
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "dns:dns.example.com"); n == nil {
		t.Fatal("expected DNS notification at 31m")
	}

	// Verify daemon restart (new Server on same DB) does NOT send again for open cert problem.
	time.Sleep(50 * time.Millisecond)
	whMu.Lock()
	countBeforeRestart := len(whBodies)
	whMu.Unlock()
	if countBeforeRestart == 0 {
		t.Fatal("expected webhook deliveries from initial sweep")
	}
	srv2, err := NewServer(Config{
		Store:     st,
		Deploy:    srv.cfg.Deploy,
		Host:      srv.cfg.Host,
		MasterKey: srv.cfg.MasterKey,
		Notifier:  disp,
		Now:       func() time.Time { return now.Add(time.Minute) },
	})
	if err != nil {
		t.Fatal(err)
	}
	srv2.runNotificationCheckOnce(ctx, now.Add(time.Minute))
	time.Sleep(50 * time.Millisecond)
	whMu.Lock()
	countAfterRestart := len(whBodies)
	whMu.Unlock()
	if countAfterRestart != countBeforeRestart {
		t.Fatalf("daemon restart re-sent already-open notifications: before=%d after=%d", countBeforeRestart, countAfterRestart)
	}

	// T=+24h1m: certificate repeat sends again to channel WITHOUT inserting a second open row!
	now = time.Date(2026, 12, 29, 12, 1, 0, 0, time.UTC)
	srv.runNotificationCheckOnce(ctx, now)
	time.Sleep(100 * time.Millisecond)
	whMu.Lock()
	countAfter24h := len(whBodies)
	whMu.Unlock()
	if countAfter24h <= countBeforeRestart {
		t.Fatalf("expected 24h certificate repeat delivery: before=%d after=%d", countBeforeRestart, countAfter24h)
	}
	var openCertCount int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE dedupe_key = 'cert:cert.example.com' AND resolved_at IS NULL`).Scan(&openCertCount); err != nil {
		t.Fatal(err)
	}
	if openCertCount != 1 {
		t.Fatalf("24h repeat must keep exactly 1 open row, got %d", openCertCount)
	}

	// Deleting domain resolves its open notification on next sweep.
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM domains WHERE domain = 'dns.example.com'`); err != nil {
		t.Fatal(err)
	}
	srv.runNotificationCheckOnce(ctx, now.Add(time.Minute))
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "dns:dns.example.com"); n != nil {
		t.Fatal("deleting domain should resolve its open dns notification")
	}
}

func TestNotificationMonitor_DaemonRestartPreservesOpenCrashAndUpdate(t *testing.T) {
	srv, st, fh, _ := setupAppsTestServer(t)
	ctx := context.Background()

	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	srv.cfg.Now = func() time.Time { return now }

	app := &store.App{
		ID: "app_rst", Name: "rst-app", RepoOwner: "octo", RepoName: "rst-app",
		Branch: "main", Port: 4200, HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateDeployment(ctx, &store.Deployment{
		ID: "dep_rst", AppID: app.ID, ReleaseNumber: 1, Status: "active",
		Trigger: "manual", CommitHash: "abc", CommitMessage: "init",
	}); err != nil {
		t.Fatal(err)
	}
	_, _ = st.DB().ExecContext(ctx, `UPDATE apps SET active_release_id = ? WHERE id = ?`, "dep_rst", app.ID)

	latestTag := "v9.9.9"
	relSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"tag_name":     latestTag,
			"prerelease":   false,
			"draft":        false,
			"published_at": now.Format(time.RFC3339),
			"html_url":     "https://example.org/releases/" + latestTag,
			"body":         "release notes",
			"assets":       []map[string]any{},
		}})
	}))
	defer relSrv.Close()
	src := update.Source{ReleasesURL: relSrv.URL, HTTP: relSrv.Client()}
	upd := &update.Manager{Source: src, Host: fh, Store: st, Current: "v0.18.0", Now: func() time.Time { return now }}
	srv.cfg.Updates = upd

	appUnit := name.AppServiceName("rst-app", 1)
	appActive, appResult := "failed", "start-limit-hit"
	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
		if cmd == "systemctl" && len(args) > 1 && args[1] == "show" {
			return []byte(fmt.Sprintf("Id=%s\nActiveState=%s\nSubState=running\nResult=%s\nNRestarts=3", appUnit, appActive, appResult)), nil
		}
		return []byte(""), nil
	}

	// Sweep 1: raises crash:app:app_rst and update:v9.9.9.
	srv.runNotificationCheckOnce(ctx, now)
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "crash:app:"+app.ID); n == nil {
		t.Fatal("expected crash open before restart")
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "update:v9.9.9"); n == nil {
		t.Fatal("expected update:v9.9.9 open before restart")
	}

	// Simulate daemon restart: brand-new Engine, brand-new update.Manager, brand-new Server on same DB.
	eng2 := deploy.NewEngine(st, fh, github.NewClient(), builder.New(fh, builder.BuildConfig{}, nil), deploy.Config{})
	upd2 := &update.Manager{Source: src, Host: fh, Store: st, Current: "v0.18.0", Now: func() time.Time { return now }}
	srv2, err := NewServer(Config{
		Store:   st,
		Deploy:  eng2,
		Host:    fh,
		Updates: upd2,
		Now:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	// First sweep after restart (even with unit temporarily active): BOTH open rows MUST remain open!
	now = now.Add(time.Minute)
	appActive, appResult = "active", "success"
	srv2.runNotificationCheckOnce(ctx, now)
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "crash:app:"+app.ID); n == nil {
		t.Fatal("restart lost open crash notification on first sweep")
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "update:v9.9.9"); n == nil {
		t.Fatal("restart lost open update notification on first sweep")
	}

	// After 11 minutes without restart, crash resolves.
	now = now.Add(11 * time.Minute)
	srv2.runNotificationCheckOnce(ctx, now)
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "crash:app:"+app.ID); n != nil {
		t.Fatal("expected crash notification resolved after 11m without restart")
	}
	// Update notification must still be open until installed or replaced.
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "update:v9.9.9"); n == nil {
		t.Fatal("update:v9.9.9 should still be open")
	}

	// Newer release v9.9.10 replaces v9.9.9 after next 24h check.
	latestTag = "v9.9.10"
	now = now.Add(24 * time.Hour)
	srv2.runNotificationCheckOnce(ctx, now)
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "update:v9.9.9"); n != nil {
		t.Fatal("older update:v9.9.9 should resolve when replaced by v9.9.10")
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "update:v9.9.10"); n == nil {
		t.Fatal("expected update:v9.9.10 open")
	}

	// Installed version >= v9.9.10 resolves update:v9.9.10 without needing a remote check.
	upd2.Current = "v9.9.10"
	srv2.runNotificationCheckOnce(ctx, now.Add(time.Minute))
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "update:v9.9.10"); n != nil {
		t.Fatal("update:v9.9.10 should resolve once v9.9.10 is installed")
	}
}

func TestReconcileOrphanNotifications_SkipsDomainsOnDBError(t *testing.T) {
	srv, st, _, _ := setupAppsTestServer(t)
	ctx := context.Background()

	app := &store.App{
		ID: "app_dberr", Name: "dberr-app", RepoOwner: "octo", RepoName: "dberr",
		Branch: "main", Port: 4300, HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateNotification(ctx, &store.Notification{
		Event: "dns_problem", Severity: "warning", Title: "DNS", DedupeKey: "dns:keep.example.com",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateNotification(ctx, &store.Notification{
		Event: "cert_renewal_failing", Severity: "warning", Title: "Cert", DedupeKey: "cert:keep.example.com",
	}); err != nil {
		t.Fatal(err)
	}

	// Break ListDomainsByApp by dropping the domains table.
	if _, err := st.DB().ExecContext(ctx, `DROP TABLE domains`); err != nil {
		t.Fatal(err)
	}
	srv.reconcileOrphanNotifications(ctx, time.Now().UTC())

	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "dns:keep.example.com"); n == nil {
		t.Fatal("DB error in ListDomainsByApp must NOT resolve open dns notification")
	}
	if n, _ := st.GetOpenNotificationByDedupeKey(ctx, "cert:keep.example.com"); n == nil {
		t.Fatal("DB error in ListDomainsByApp must NOT resolve open cert notification")
	}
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
