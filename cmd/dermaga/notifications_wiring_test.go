package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/builder"
	"dermaga/internal/crypto"
	"dermaga/internal/deploy"
	"dermaga/internal/github"
	"dermaga/internal/host"
	"dermaga/internal/notify"
	"dermaga/internal/server"
	"dermaga/internal/store"
)

func TestDaemonWiring_DeployAndBackupFailuresReachBellAndWebhook(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	masterKey := make([]byte, 32)
	if _, err := rand.Read(masterKey); err != nil {
		t.Fatal(err)
	}

	// Configure panel domain and Slack/generic webhook.
	if err := st.SetSetting(ctx, access.SettingPanelDomain, "panel.example.com"); err != nil {
		t.Fatal(err)
	}
	sealedWH, err := crypto.Encrypt(masterKey, "notification_settings.webhook_url_encrypted", []byte("https://example.org/hook"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveNotificationSettings(ctx, &store.NotificationSettingsRow{
		SMTPPort:            587,
		WebhookURLEncrypted: sealedWH,
		WebhookHost:         "example.org",
		WebhookFormat:       "generic",
		EventsJSON:          `{"deploy_failed":{"webhook":true},"backup_failed":{"webhook":true}}`,
	}); err != nil {
		t.Fatal(err)
	}

	// Seed a project with a secret, an app linked to it, and an in-flight deployment (to test
	// FailInFlightDeployments running inside depEng.Start BEFORE wireDaemonServer!).
	const projSecret = "PROJ_SUPER_SECRET_XYZ_987"
	proj := &store.Project{ID: "prj_wire", Name: "wire-proj"}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	sealedProjEnv, err := deploy.SealEnvMap(masterKey, "project_env_encrypted", map[string]string{"SHARED_TOKEN": projSecret})
	if err != nil {
		t.Fatal(err)
	}
	sealedProjBuild, err := deploy.SealEnvMap(masterKey, "project_build_env_encrypted", map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	pv, err := st.SaveProjectEnvTx(ctx, proj.ID, nil, func(_ *store.ProjectEnvVersion) (string, string, error) {
		return sealedProjEnv, sealedProjBuild, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	app := &store.App{
		ID: "app_wire", ProjectID: proj.ID, Name: "wire-app", RepoOwner: "octo", RepoName: "wire-app",
		Branch: "main", Port: 3000, HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	dep := &store.Deployment{
		ID: "dep_wire_1", AppID: app.ID, ReleaseNumber: 1, Status: "building",
		Trigger: "manual", CommitHash: "deadbeef", CommitMessage: "boom",
		BuildLogs:           "step 1\nleak: " + projSecret + "\nstep 3",
		ProjectEnvVersionID: &pv.ID,
	}
	if err := st.CreateDeployment(ctx, dep); err != nil {
		t.Fatal(err)
	}

	// Local TLS webhook receiver.
	var mu sync.Mutex
	var payloads []map[string]any
	whSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		mu.Lock()
		payloads = append(payloads, m)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()
	whAddr := whSrv.Listener.Addr().String()
	whSender := &notify.WebhookSender{
		DialContext: func(c context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(c, network, whAddr)
		},
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}

	fh := host.NewFakeHost()
	eventBuf := server.NewEventBuffer()
	depEng := deploy.NewEngine(st, fh, github.NewClient(), builder.New(fh, builder.BuildConfig{
		MirrorsDir: filepath.Join(tmp, "mirrors"),
		BuildsDir:  filepath.Join(tmp, "builds"),
	}, nil), deploy.Config{
		QuadletDir:        filepath.Join(tmp, "quadlet"),
		TraefikDynamicDir: filepath.Join(tmp, "traefik"),
		EnvDir:            filepath.Join(tmp, "env"),
		MirrorsDir:        filepath.Join(tmp, "mirrors"),
		BuildsDir:         filepath.Join(tmp, "builds"),
		MasterKey:         masterKey,
		BackupsDir:        filepath.Join(tmp, "backups"),
		Events:            eventBuf,
	})

	// FailInFlightDeployments runs BEFORE wireDaemonServer (same order as runDaemon in main.go).
	if err := depEng.Start(ctx); err != nil {
		t.Fatal(err)
	}

	// Construct server through the EXACT same helper runDaemon uses.
	srv, notifier, stopMonitor, err := wireDaemonServer(ctx, server.Config{
		ListenAddr: "127.0.0.1:0",
		Store:      st,
		Deploy:     depEng,
		Host:       fh,
		MasterKey:  masterKey,
	}, eventBuf, whSender, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		stopMonitor()
		notifier.Close()
		_ = srv.Close()
	}()

	// Emit a failed backup event (with raw secret URL/password that must NOT reach webhook).
	eventBuf.OnBackupFailed(deploy.BackupEvent{
		DatabaseID:   "db_wire",
		DatabaseName: "wire-db",
		ProjectID:    proj.ID,
		RunID:        "bkr_1",
		Trigger:      "schedule",
	})

	// Wait briefly for the async dispatcher to deliver both webhooks.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(payloads)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	mu.Lock()
	got := append([]map[string]any(nil), payloads...)
	mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("expected 2 webhook deliveries (deploy_failed + backup_failed), got %d: %+v", len(got), got)
	}

	var sawDeploy, sawBackup bool
	for _, p := range got {
		raw, _ := json.Marshal(p)
		if strings.Contains(string(raw), projSecret) {
			t.Fatalf("project secret leaked into webhook payload: %s", string(raw))
		}
		ev, _ := p["event"].(string)
		href, _ := p["href"].(string)
		if ev == "deploy_failed" {
			sawDeploy = true
			if !strings.HasPrefix(href, "https://panel.example.com/apps/app_wire/deployments/") {
				t.Fatalf("deploy_failed webhook href must be absolute, got %q", href)
			}
		}
		if ev == "backup_failed" {
			sawBackup = true
			if href != "https://panel.example.com/databases/db_wire/backups" {
				t.Fatalf("backup_failed webhook href must be absolute, got %q", href)
			}
		}
	}
	if !sawDeploy || !sawBackup {
		t.Fatalf("missing event in webhook deliveries: sawDeploy=%v sawBackup=%v", sawDeploy, sawBackup)
	}

	// Verify bell rows exist and keep relative paths.
	rows, total, _, err := st.ListNotificationsPage(ctx, 20, 0)
	if err != nil || total != 2 {
		t.Fatalf("expected 2 bell rows, got total=%d err=%v", total, err)
	}
	for _, r := range rows {
		if !strings.HasPrefix(r.Link, "/") {
			t.Fatalf("bell row should keep relative link, got %q", r.Link)
		}
	}

	// Next successful backup resolves the open backup_failed row.
	eventBuf.OnBackupSucceeded(deploy.BackupEvent{DatabaseID: "db_wire"})
	if open, _ := st.GetOpenNotificationByDedupeKey(ctx, "backup:db_wire"); open != nil {
		t.Fatalf("expected backup:db_wire resolved after backup_succeeded, got %+v", open)
	}
}

func TestDaemonWiring_MonitorRunsThroughWireDaemonServer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	masterKey := make([]byte, 32)
	if _, err := rand.Read(masterKey); err != nil {
		t.Fatal(err)
	}
	fh := host.NewFakeHost()
	fh.CommandMock = func(cmd string, _ ...string) ([]byte, error) {
		if cmd == "df" {
			return []byte("1B-blocks Used Avail Use%\n100 92 8 92%\n"), nil
		}
		return []byte(""), nil
	}
	eventBuf := server.NewEventBuffer()
	depEng := deploy.NewEngine(st, fh, github.NewClient(), builder.New(fh, builder.BuildConfig{
		MirrorsDir: filepath.Join(tmp, "mirrors"),
		BuildsDir:  filepath.Join(tmp, "builds"),
	}, nil), deploy.Config{
		QuadletDir:        filepath.Join(tmp, "quadlet"),
		TraefikDynamicDir: filepath.Join(tmp, "traefik"),
		EnvDir:            filepath.Join(tmp, "env"),
		MirrorsDir:        filepath.Join(tmp, "mirrors"),
		BuildsDir:         filepath.Join(tmp, "builds"),
		MasterKey:         masterKey,
		Events:            eventBuf,
	})

	srv, notifier, stopMonitor, err := wireDaemonServer(ctx, server.Config{
		ListenAddr:      "127.0.0.1:0",
		Store:           st,
		Deploy:          depEng,
		Host:            fh,
		MasterKey:       masterKey,
		MonitorInterval: 20 * time.Millisecond,
	}, eventBuf, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		stopMonitor()
		notifier.Close()
		_ = srv.Close()
	}()

	// Do NOT call runNotificationCheckOnce manually — prove the monitor started by wireDaemonServer runs it.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if open, _ := st.GetOpenNotificationByDedupeKey(ctx, "disk:high"); open != nil {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("monitor started by wireDaemonServer never raised disk:high")
}
