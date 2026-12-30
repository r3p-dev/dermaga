package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/auth"
	"dermaga/internal/builder"
	"dermaga/internal/deploy"
	"dermaga/internal/github"
	"dermaga/internal/host"
	"dermaga/internal/store"
)

func setupAppsTestServer(t *testing.T) (*Server, *store.Store, *host.FakeHost, string) {
	t.Helper()
	tmp := t.TempDir()
	s, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	masterKey := make([]byte, 32)
	_, _ = rand.Read(masterKey)

	ctx := context.Background()
	hash, _ := auth.HashPassword("StrongPassword!123")
	_ = s.SetSetting(ctx, "admin_password_hash", hash)
	_ = s.SetSetting(ctx, "hook_domain", "hooks.example.com")
	_ = s.SetSetting(ctx, "panel_domain", "panel.example.com")
	_ = s.ReplaceGitHubInstallationsAndRepos(ctx,
		[]store.GitHubInstallation{{ID: 42, AccountLogin: "octo", AccountType: "User"}},
		[]store.GitHubRepository{{ID: 1, InstallationID: 42, FullName: "octo/portfolio", Owner: "octo", Name: "portfolio", DefaultBranch: "main"}},
	)

	token, err := auth.GenerateSessionToken()
	if err != nil {
		t.Fatalf("GenerateSessionToken: %v", err)
	}
	_ = s.CreateSession(ctx, auth.HashSessionToken(token), "admin", time.Now().Add(time.Hour))

	fh := host.NewFakeHost()
	bld := builder.New(fh, builder.BuildConfig{
		MirrorsDir: filepath.Join(tmp, "mirrors"),
		BuildsDir:  filepath.Join(tmp, "builds"),
	}, nil)
	eng := deploy.NewEngine(s, fh, github.NewClient(), bld, deploy.Config{
		QuadletDir:        filepath.Join(tmp, "quadlet"),
		TraefikDynamicDir: filepath.Join(tmp, "traefik"),
		EnvDir:            filepath.Join(tmp, "env"),
		MirrorsDir:        filepath.Join(tmp, "mirrors"),
		BuildsDir:         filepath.Join(tmp, "builds"),
		BinaryPath:        "/usr/local/bin/dermaga",
		MasterKey:         masterKey,
		UploadsDir:        filepath.Join(tmp, "uploads"),
		PreRestoreDir:     filepath.Join(tmp, "pre-restore"),
		UserUnitDir:       filepath.Join(tmp, "units"),
		StabilityWindow:   5 * time.Millisecond,
		ProbeInterval:     5 * time.Millisecond,
		DrainGrace:        5 * time.Millisecond,
		SwitchTimeout:     100 * time.Millisecond,
		RouteTimeout:      100 * time.Millisecond,
		PanelCSP:          "default-src 'self'",
		VerifyRoute:       func(context.Context, string, string, string) (bool, error) { return !failVerify.Load(), nil },
	})
	fh.Files["/proc/meminfo"] = []byte("MemTotal: 4000000 kB\nMemAvailable: 2097152 kB\n")

	_ = s.SetSetting(ctx, access.SettingAddress, "203.0.113.10")
	srv, err := NewServer(Config{
		Store:     s,
		Deploy:    eng,
		Host:      fh,
		MasterKey: masterKey,
		DNSLookup: fakeDNS,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return srv, s, fh, token
}

// failVerify makes the fake Traefik never load a route (APP-10 failure path).
var failVerify atomic.Bool

// fakeDNS: names starting with "ok." point to this server (203.0.113.10); others have no records.
// Tests never query real DNS.
func fakeDNS(_ context.Context, network, host string) ([]net.IP, error) {
	if network == "ip4" && strings.HasPrefix(host, "ok.") {
		return []net.IP{net.ParseIP("203.0.113.10")}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func doAPIReq(srv *Server, method, path, token string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:7070"+path, &buf)
	req.Host = "127.0.0.1:7070"
	if method != http.MethodGet {
		req.Header.Set("Origin", "http://127.0.0.1:7070")
	}
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: token})
	}
	rr := httptest.NewRecorder()
	srv.httpServer.Handler.ServeHTTP(rr, req)
	return rr
}

func TestAppsAPI_CreateEnvCopyDelete_WIZ6_APP1_UI5_APP9(t *testing.T) {
	srv, s, _, token := setupAppsTestServer(t)

	// Unauthenticated rejected (401)
	if rr := doAPIReq(srv, http.MethodGet, "/api/apps", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", rr.Code)
	}

	// Hook domain rejected as app domain (WIZ-6 / APP-2)
	rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name:         "portfolio",
		RepoFullName: "octo/portfolio",
		Branch:       "main",
		Port:         3000,
		HealthType:   "http",
		HealthPath:   "/health",
		Domain:       "hooks.example.com",
	})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "hook domain") {
		t.Fatalf("expected hook domain validation error, got %d: %s", rr.Code, rr.Body.String())
	}

	// The panel domain is reserved (APP-2, PNL-1), in any letter case
	rr = doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name:         "portfolio",
		RepoFullName: "octo/portfolio",
		Branch:       "main",
		Port:         3000,
		HealthType:   "http",
		HealthPath:   "/health",
		Domain:       "Panel.Example.com",
	})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "panel domain") {
		t.Fatalf("expected panel domain validation error, got %d: %s", rr.Code, rr.Body.String())
	}

	// The wizard's DNS check refuses it too, so the UI says so before the app is created
	rr = doAPIReq(srv, http.MethodPost, "/api/domains/check", token, DomainCheckRequest{Domain: "panel.example.com"})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "panel domain") {
		t.Fatalf("DNS check of the panel domain: %d %s", rr.Code, rr.Body.String())
	}

	// Valid creation
	rr = doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name:         "portfolio",
		RepoFullName: "octo/portfolio",
		Branch:       "main",
		Port:         3000,
		HealthType:   "http",
		HealthPath:   "/health",
		Domain:       "portfolio.example.com",
		Env: []EnvVarInput{
			{Key: "API_KEY", Value: "secret-123", Runtime: true, BuildTime: false},
			{Key: "PUBLIC_URL", Value: "https://portfolio.example.com", Runtime: true, BuildTime: true},
		},
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rr.Code, rr.Body.String())
	}
	var created CreateAppResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &created)

	// GET /api/apps/{id} hides secret values (UI-5)
	rr = doAPIReq(srv, http.MethodGet, "/api/apps/"+created.App.ID, token, nil)
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "secret-123") {
		t.Fatalf("GET app leaked secret or failed: %d %s", rr.Code, rr.Body.String())
	}

	// Copy returns value and writes audit log (UI-5, AUD-1)
	rr = doAPIReq(srv, http.MethodPost, "/api/apps/"+created.App.ID+"/env/copy", token, EnvCopyRequest{
		Key: "API_KEY", Scope: "runtime",
	})
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "secret-123") {
		t.Fatalf("copy failed: %d %s", rr.Code, rr.Body.String())
	}
	logs, _ := s.ListAuditLogs(context.Background(), store.AuditFilter{Limit: 10})
	foundCopy := false
	for _, l := range logs {
		if l.Event == "secret_copy" && !strings.Contains(l.Description, "secret-123") {
			foundCopy = true
		}
	}
	if !foundCopy {
		t.Fatalf("expected secret_copy audit log without secret value, got %+v", logs)
	}

	// Delete requires typed confirmation (APP-9, UI-6)
	rr = doAPIReq(srv, http.MethodDelete, "/api/apps/"+created.App.ID, token, DeleteAppRequest{ConfirmName: "wrong"})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on wrong confirm_name, got %d", rr.Code)
	}
	rr = doAPIReq(srv, http.MethodDelete, "/api/apps/"+created.App.ID, token, DeleteAppRequest{ConfirmName: "portfolio"})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on delete, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAppsAPI_RuntimeLogMasking_SEC9_LOG1(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	ctx := context.Background()

	envSealed, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"DB_PASS": "rt_secret_val_456"})
	_ = s.CreateApp(ctx, &store.App{
		ID: "app_rt", Name: "rtapp", RepoOwner: "octo", RepoName: "portfolio",
		Port: 8080, HealthType: "none", EnvEncrypted: envSealed,
	})
	_ = s.CreateDeployment(ctx, &store.Deployment{
		ID: "dep_rt1", AppID: "app_rt", ReleaseNumber: 1, Status: "active",
		Trigger: "manual", CommitHash: "abc", CommitMessage: "init",
	})
	_ = s.SetActiveRelease(ctx, "app_rt", "dep_rt1")

	fh.StreamMock = func(ctx context.Context, env []string, onLine func(string), name string, args ...string) error {
		onLine("2026-11-26T00:00:00Z connecting with rt_secret_val_456")
		return nil
	}

	rr := doAPIReq(srv, http.MethodGet, "/api/apps/app_rt/logs/stream?follow=false&lines=50", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "rt_secret_val_456") {
		t.Fatalf("runtime secret leaked in runtime log stream: %s", body)
	}
	if !strings.Contains(body, "[MASKED]") {
		t.Fatalf("expected [MASKED] in runtime log stream: %s", body)
	}
}

// APP-8: auto-deploy and watch paths are saved through the settings form, validated server-side,
// and left unchanged when a request omits them.
func TestAppsAPI_AutoDeployAndWatchPaths_APP8(t *testing.T) {
	srv, s, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	app := &store.App{ID: "app_w", Name: "web", RepoOwner: "octo", RepoName: "portfolio", Branch: "main",
		Port: 3000, HealthType: "none", MemoryLimit: "512m", AutoDeploy: true}
	if err := s.CreateApp(ctx, app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	f, tr := false, true
	settings := func(auto *bool, watch *string) UpdateAppSettingsRequest {
		return UpdateAppSettingsRequest{Branch: "main", Port: 3000, HealthType: "none", AutoDeploy: auto, WatchPaths: watch}
	}
	str := func(v string) *string { return &v }

	if rr := doAPIReq(srv, http.MethodPatch, "/api/apps/app_w", "", settings(&f, nil)); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
	}
	for _, bad := range []string{"/web/", "../up", "[abc"} {
		rr := doAPIReq(srv, http.MethodPatch, "/api/apps/app_w", token, settings(&f, str("ok/\n"+bad)))
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "watch path") || strings.Contains(rr.Body.String(), "APP-8") {
			t.Fatalf("bad watch path %q: %d %s", bad, rr.Code, rr.Body.String())
		}
	}
	if got, _ := s.GetApp(ctx, "app_w"); !got.AutoDeploy || got.WatchPaths != "" {
		t.Fatalf("a refused request changed the app: %+v", got)
	}

	rr := doAPIReq(srv, http.MethodPatch, "/api/apps/app_w", token, settings(&f, str(" web/ \r\n\n go.* ")))
	var resp AppDetailResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if rr.Code != http.StatusOK || resp.AutoDeploy || resp.WatchPaths != "web/\ngo.*" {
		t.Fatalf("save: %d auto=%v watch=%q", rr.Code, resp.AutoDeploy, resp.WatchPaths)
	}
	rr = doAPIReq(srv, http.MethodPatch, "/api/apps/app_w", token, settings(nil, nil))
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp.AutoDeploy || resp.WatchPaths != "web/\ngo.*" {
		t.Fatalf("omitted fields changed: auto=%v watch=%q", resp.AutoDeploy, resp.WatchPaths)
	}
	rr = doAPIReq(srv, http.MethodPatch, "/api/apps/app_w", token, settings(&tr, str("")))
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if !resp.AutoDeploy || resp.WatchPaths != "" {
		t.Fatalf("re-enable: auto=%v watch=%q", resp.AutoDeploy, resp.WatchPaths)
	}
}

// APP-8: Settings → GitHub shows the newest ignored push with its reason.
func TestGitHubStatus_LastIgnoredPush_APP8(t *testing.T) {
	srv, s, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	_ = s.SetSetting(ctx, settingGitHubAppID, "123") // connected: delivery info is shown only then
	var status GitHubStatusResponse
	_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, "/api/settings/github", token, nil).Body.Bytes(), &status)
	if status.LastIgnoredPush != nil {
		t.Fatalf("no ignored push yet, got %+v", status.LastIgnoredPush)
	}
	_ = s.RecordAudit(ctx, "webhook", "github", "push_ignored", "Push to dev (abc1234) ignored for web: the app deploys from main.", nil, nil)
	_ = s.RecordAudit(ctx, "webhook", "github", "push_deploy", "Push to main (def5678) queued release r2 for web.", nil, nil)
	rr := doAPIReq(srv, http.MethodGet, "/api/settings/github", token, nil)
	_ = json.Unmarshal(rr.Body.Bytes(), &status)
	if rr.Code != http.StatusOK || status.LastIgnoredPush == nil || !strings.Contains(status.LastIgnoredPush.Description, "deploys from main") {
		t.Fatalf("last ignored push: %d %+v", rr.Code, status.LastIgnoredPush)
	}
}

// "Used by" comes from the apps themselves, whatever the case of the repository's name.
func TestGitHubStatus_UsedBy_GHA6(t *testing.T) {
	srv, s, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	_ = s.SetSetting(ctx, settingGitHubAppID, "123")
	if err := s.UpsertGitHubInstallation(ctx, store.GitHubInstallation{ID: 1, AccountLogin: "octo", AccountType: "User", RepositorySelection: "all"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGitHubRepositories(ctx, []store.GitHubRepository{
		{ID: 1, InstallationID: 1, FullName: "octo/Portfolio", Owner: "octo", Name: "Portfolio", DefaultBranch: "main"},
		{ID: 2, InstallationID: 1, FullName: "octo/unused", Owner: "octo", Name: "unused", DefaultBranch: "main"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateApp(ctx, &store.App{ID: "app_u", Name: "web", RepoOwner: "octo", RepoName: "portfolio", Branch: "next", Port: 80, HealthType: "none", EnvEncrypted: "e"}); err != nil {
		t.Fatal(err)
	}
	var status GitHubStatusResponse
	_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, "/api/settings/github", token, nil).Body.Bytes(), &status)
	if len(status.Repositories) != 2 {
		t.Fatalf("repositories: %+v", status.Repositories)
	}
	if u := status.Repositories[0].UsedBy; len(u) != 1 || u[0].App != "web" || u[0].Branch != "next" || u[0].Project == "" {
		t.Fatalf("used by: %+v", u)
	}
	if u := status.Repositories[1].UsedBy; u == nil || len(u) != 0 {
		t.Fatalf("unused repository: %+v", u)
	}
}

func TestRestartAppAPI_RUN3(t *testing.T) {
	srv, s, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	// Unauthenticated -> 401.
	rr := doAPIReq(srv, http.MethodPost, "/api/apps/app_r/restart", "", nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", rr.Code)
	}

	// Missing app -> 404.
	rr = doAPIReq(srv, http.MethodPost, "/api/apps/missing/restart", token, nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 missing app, got %d", rr.Code)
	}

	// App with no live release -> 400.
	app := &store.App{
		ID: "app_r", Name: "web", RepoOwner: "octo", RepoName: "web", Branch: "main",
		Port: 8080, HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
	}
	if err := s.CreateApp(ctx, app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/apps/app_r/restart", token, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 no live release, got %d (%s)", rr.Code, rr.Body.String())
	}

	// GET /api/apps includes runtime.state = not_deployed.
	var list AppsListResponse
	rr = doAPIReq(srv, http.MethodGet, "/api/apps", token, nil)
	_ = json.Unmarshal(rr.Body.Bytes(), &list)
	if len(list.Apps) != 1 || list.Apps[0].Runtime == nil || list.Apps[0].Runtime.State != "not_deployed" {
		t.Fatalf("expected runtime not_deployed in list, got %+v", list.Apps)
	}
}

func TestTriggerDeploy_RefusesDiskFull_DISK3(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	envID := "env_1"
	_ = s.CreateApp(ctx, &store.App{
		ID: "app_df", Name: "web", RepoOwner: "octo", RepoName: "web", Branch: "main",
		Port: 8080, HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
		EnvVersionID: &envID,
	})
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			return []byte("1000000000 980000000 20000000 98%\n"), nil
		}
		return nil, nil
	}
	rr := doAPIReq(srv, http.MethodPost, "/api/apps/app_df/deploy", token, map[string]string{})
	if rr.Code != http.StatusInsufficientStorage || !strings.Contains(rr.Body.String(), "95%") {
		t.Fatalf("expected 507 with 95%% message, got %d (%s)", rr.Code, rr.Body.String())
	}
}

// SEC-17: the branch reaches git as an argument, so it must be a valid branch name and never look like an option.
func TestAppsAPI_BranchMustBeAValidGitBranch_SEC17(t *testing.T) {
	srv, s, _, token := setupAppsTestServer(t)
	app := &store.App{ID: "app_b", Name: "web", RepoOwner: "octo", RepoName: "portfolio", Branch: "main",
		Port: 3000, HealthType: "none", MemoryLimit: "512m"}
	if err := s.CreateApp(context.Background(), app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	for _, bad := range []string{"--output=/home/server/x", "-main", "a..b", "a b", "a~1", "a^", "a:b", "a?", "a*", "a[", `a\b`, "a/", "/a", "a//b", "a.lock", "a.", "a@{1}", "@", ".hidden", "a/.b"} {
		rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{Name: "other", RepoFullName: "octo/portfolio",
			Branch: bad, Port: 3000, HealthType: "none", Domain: "other.example.com"})
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"branch":`) {
			t.Errorf("create with branch %q: %d %s", bad, rr.Code, rr.Body.String())
		}
		rr = doAPIReq(srv, http.MethodPatch, "/api/apps/app_b", token, UpdateAppSettingsRequest{Branch: bad, Port: 3000, HealthType: "none"})
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "branch") {
			t.Errorf("update with branch %q: %d %s", bad, rr.Code, rr.Body.String())
		}
	}
	for _, good := range []string{"main", "release/v1.2", "feat_x-1", "v1.0.0-rc.1"} {
		rr := doAPIReq(srv, http.MethodPatch, "/api/apps/app_b", token, UpdateAppSettingsRequest{Branch: good, Port: 3000, HealthType: "none"})
		if rr.Code != http.StatusOK {
			t.Errorf("update with branch %q: %d %s", good, rr.Code, rr.Body.String())
		}
	}
}

func TestAppsAPI_CapabilitiesAllowlistOnUpdate(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	_ = st.ReplaceGitHubInstallationsAndRepos(ctx,
		[]store.GitHubInstallation{{ID: 1, AccountLogin: "octo", AccountType: "User"}},
		[]store.GitHubRepository{{ID: 10, InstallationID: 1, FullName: "octo/cap", Owner: "octo", Name: "cap", DefaultBranch: "main"}},
	)
	rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name: "capapp", RepoFullName: "octo/cap", Branch: "main", Port: 3000, HealthType: "none", Domain: "cap.example.com",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rr.Code, rr.Body.String())
	}
	var created CreateAppResponse
	_ = json.NewDecoder(rr.Body).Decode(&created)
	rr = doAPIReq(srv, http.MethodPatch, "/api/apps/"+created.App.ID, token, UpdateAppSettingsRequest{
		Branch: "main", Port: 3000, HealthType: "none", AddCapabilities: []string{"SYS_ADMIN"},
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for SYS_ADMIN, got %d %s", rr.Code, rr.Body.String())
	}
	// Negative control: NET_BIND_SERVICE is allowed.
	rr = doAPIReq(srv, http.MethodPatch, "/api/apps/"+created.App.ID, token, UpdateAppSettingsRequest{
		Branch: "main", Port: 3000, HealthType: "none", AddCapabilities: []string{"NET_BIND_SERVICE"},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for NET_BIND_SERVICE, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestCreateApp_ColdDataDirWithoutMirrorsSucceeds(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	_ = st.ReplaceGitHubInstallationsAndRepos(ctx,
		[]store.GitHubInstallation{{ID: 1, AccountLogin: "octo", AccountType: "User"}},
		[]store.GitHubRepository{{ID: 10, InstallationID: 1, FullName: "octo/cold", Owner: "octo", Name: "cold", DefaultBranch: "main"}},
	)
	realHost := host.NewRealHost()
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			return realHost.RunCommand(context.Background(), name, args...)
		}
		return nil, nil
	}

	// MirrorsDir does not exist on disk in setupAppsTestServer (cold data dir).
	rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name: "coldapp", RepoFullName: "octo/cold", Branch: "main", Port: 8080, HealthType: "http", HealthPath: "/", Domain: "cold.example.com",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201 on cold data dir without mirrors/, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestCreateApp_EnqueueFailureRollsBackDBAndExternalArtifacts(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	_ = st.ReplaceGitHubInstallationsAndRepos(ctx,
		[]store.GitHubInstallation{{ID: 1, AccountLogin: "octo", AccountType: "User"}},
		[]store.GitHubRepository{{ID: 10, InstallationID: 1, FullName: "octo/fail", Owner: "octo", Name: "fail", DefaultBranch: "main"}},
	)

	// Pre-populate stale external artifacts for "failapp" to verify RemoveApp cleans them on rollback.
	baseDir := filepath.Dir(st.Path())
	mirrorArt := filepath.Join(baseDir, "mirrors", "failapp.git", "HEAD")
	buildArt := filepath.Join(baseDir, "builds", "failapp", ".keep")
	routeArt := filepath.Join(baseDir, "traefik", "app-failapp.yml")
	fh.Files[mirrorArt] = []byte("ref: refs/heads/main\n")
	fh.Files[buildArt] = []byte("x")
	fh.Files[routeArt] = []byte("# managed by dermaga; app=failapp\n")

	// Case 1: ErrDiskFull -> 507 Insufficient Storage, no orphan rows.
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			return []byte("1000000000 960000000 40000000 96%\n"), nil
		}
		return nil, nil
	}
	rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name: "failapp", RepoFullName: "octo/fail", Branch: "main", Port: 8080, HealthType: "http", HealthPath: "/", Domain: "fail.example.com",
	})
	if rr.Code != http.StatusInsufficientStorage {
		t.Fatalf("expected 507 on ErrDiskFull, got %d %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "95%") {
		t.Fatalf("expected 95%% disk message, got %s", rr.Body.String())
	}
	apps, _ := st.ListApps(ctx)
	if len(apps) != 0 {
		t.Fatalf("expected 0 apps after rollback, got %d", len(apps))
	}
	if exists, _ := st.DomainExists(ctx, "fail.example.com"); exists {
		t.Fatalf("expected domain fail.example.com to be rolled back")
	}
	for _, art := range []string{mirrorArt, buildArt, routeArt} {
		if _, err := fh.Stat(art); !os.IsNotExist(err) {
			t.Fatalf("expected external artifact %q to be removed on rollback", art)
		}
	}

	// Case 2: Generic df failure -> 500 with readable cause, no orphan rows.
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			return nil, os.ErrPermission
		}
		return nil, nil
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name: "failapp2", RepoFullName: "octo/fail", Branch: "main", Port: 8080, HealthType: "http", HealthPath: "/", Domain: "fail2.example.com",
	})
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on df error, got %d %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "failed to enqueue deployment:") {
		t.Fatalf("expected readable cause in 500 response, got %s", rr.Body.String())
	}
	apps, _ = st.ListApps(ctx)
	if len(apps) != 0 {
		t.Fatalf("expected 0 apps after second rollback, got %d", len(apps))
	}
}

func TestCreateApp_SkipDeployAndFirstDeploy(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	_ = st.ReplaceGitHubInstallationsAndRepos(ctx,
		[]store.GitHubInstallation{{ID: 1, AccountLogin: "octo", AccountType: "User"}},
		[]store.GitHubRepository{{ID: 20, InstallationID: 1, FullName: "octo/deferred", Owner: "octo", Name: "deferred", DefaultBranch: "main"}},
	)

	// 1. GitHub app created without deploying.
	rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name:         "deferred-gh",
		RepoFullName: "octo/deferred",
		Branch:       "main",
		Port:         3000,
		HealthType:   "http",
		HealthPath:   "/health",
		Domain:       "deferred.example.com",
		SkipDeploy:   true,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("github skip_deploy create: got %d %s", rr.Code, rr.Body.String())
	}
	var ghCreated CreateAppResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &ghCreated); err != nil {
		t.Fatal(err)
	}
	if ghCreated.Deployment != nil {
		t.Fatalf("expected nil deployment when skip_deploy=true, got %+v", ghCreated.Deployment)
	}
	if deps, _ := st.ListDeploymentsByApp(ctx, ghCreated.App.ID); len(deps) != 0 {
		t.Fatalf("expected 0 deployments before first deploy, got %d", len(deps))
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/apps/"+ghCreated.App.ID+"/deploy", token, nil)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("github first deploy: got %d %s", rr.Code, rr.Body.String())
	}
	var ghDep DeploymentInfo
	if err := json.Unmarshal(rr.Body.Bytes(), &ghDep); err != nil {
		t.Fatal(err)
	}
	if ghDep.ReleaseNumber != 1 {
		t.Fatalf("expected release_number 1, got %d", ghDep.ReleaseNumber)
	}

	// 2. Image app created without deploying (internal only, no previous release).
	reg := &fakeRegistry{arch: runtime.GOARCH, major: "18", build: "1"}
	srv.cfg.Registry = deploy.NewRegistryClientWithTransport(reg)
	wantDigest := reg.digest()
	rr = doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name:         "deferred-img",
		SourceType:   store.SourceTypeImage,
		ImageRef:     "nginx:1.27",
		Port:         80,
		HealthType:   "http",
		HealthPath:   "/",
		InternalOnly: true,
		SkipDeploy:   true,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("image skip_deploy create: got %d %s", rr.Code, rr.Body.String())
	}
	var imgCreated CreateAppResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &imgCreated); err != nil {
		t.Fatal(err)
	}
	if imgCreated.Deployment != nil {
		t.Fatalf("expected nil deployment for image app when skip_deploy=true, got %+v", imgCreated.Deployment)
	}
	// Clear digest to verify first deploy resolves it when missing.
	appRec, err := st.GetApp(ctx, imgCreated.App.ID)
	if err != nil {
		t.Fatal(err)
	}
	appRec.ImageDigest = ""
	if err := st.UpdateAppSettings(ctx, appRec); err != nil {
		t.Fatal(err)
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/apps/"+imgCreated.App.ID+"/deploy", token, nil)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("image first deploy: got %d %s", rr.Code, rr.Body.String())
	}
	var imgDep DeploymentInfo
	if err := json.Unmarshal(rr.Body.Bytes(), &imgDep); err != nil {
		t.Fatal(err)
	}
	if imgDep.ReleaseNumber != 1 {
		t.Fatalf("expected release_number 1, got %d", imgDep.ReleaseNumber)
	}
	if imgDep.CommitHash != wantDigest {
		t.Fatalf("expected first deploy to resolve image digest %s, got %q", wantDigest, imgDep.CommitHash)
	}
}
