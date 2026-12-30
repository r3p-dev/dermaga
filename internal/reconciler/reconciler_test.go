package reconciler_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/host"
	"dermaga/internal/reconciler"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

func setupTestEnvironment(t *testing.T) (*store.Store, *host.FakeHost, reconciler.Config) {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "dermaga.db")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("opening test store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	fh := host.NewFakeHost()
	cfg := reconciler.Config{
		QuadletDir:        "/home/server/.config/containers/systemd",
		TraefikDynamicDir: "/home/server/.local/share/dermaga/traefik/dynamic",
		EnvDir:            "/home/server/.local/share/dermaga/env",
	}

	return st, fh, cfg
}

func seedActiveApp(t *testing.T, st *store.Store, appName string, relNum int, port int, domain string) {
	t.Helper()
	ctx := context.Background()

	appID := fmt.Sprintf("app_%s", appName)
	depID := fmt.Sprintf("dep_%s_r%d", appName, relNum)
	domID := fmt.Sprintf("dom_%s", appName)

	app := &store.App{
		ID:              appID,
		Name:            appName,
		RepoOwner:       "testorg",
		RepoName:        appName,
		Port:            port,
		HealthType:      "none",
		ActiveReleaseID: &depID,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatalf("seeding app: %v", err)
	}

	dep := &store.Deployment{
		ID:                   depID,
		AppID:                appID,
		ReleaseNumber:        relNum,
		Status:               "active",
		Trigger:              "manual",
		CommitHash:           "abcd123",
		CommitMessage:        "Active deployment",
		EnvSnapshotEncrypted: "",
	}
	if err := st.CreateDeployment(ctx, dep); err != nil {
		t.Fatalf("seeding deployment: %v", err)
	}

	dom := &store.Domain{
		ID:        domID,
		AppID:     appID,
		Domain:    domain,
		IsPrimary: true,
	}
	if err := st.CreateDomain(ctx, dom); err != nil {
		t.Fatalf("seeding domain: %v", err)
	}
}

// 1. Orphan removed
func TestReconcile_OrphanRemoved(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()

	// Seed active app 'active-app' at release 1
	seedActiveApp(t, st, "active-app", 1, 8080, "active.example.com")

	// Set up expected active files
	activeContainer := filepath.Join(cfg.QuadletDir, "app-active-app-r1.container")
	activeTraefik := filepath.Join(cfg.TraefikDynamicDir, "app-active-app.yml")
	netUnit := filepath.Join(cfg.QuadletDir, "web.network")
	globalTraefik := filepath.Join(cfg.TraefikDynamicDir, "00-global.yml")

	_ = fh.WriteFileAtomic(activeContainer, []byte("# managed by dermaga; app=active-app\n[Container]\n"), 0644)
	_ = fh.WriteFileAtomic(activeTraefik, []byte("# managed by dermaga; app=active-app\n{}\n"), 0644)
	_ = fh.WriteFileAtomic(netUnit, []byte("# managed by dermaga; network=web\n"), 0644)
	_ = fh.WriteFileAtomic(globalTraefik, []byte("# managed by dermaga; global\n"), 0644)

	// Stage orphan files (app-orphan-r1.container, app-orphan.yml, app-active-app-r2.container)
	orphanContainer := filepath.Join(cfg.QuadletDir, "app-orphan-r1.container")
	oldReleaseContainer := filepath.Join(cfg.QuadletDir, "app-active-app-r2.container")
	orphanTraefik := filepath.Join(cfg.TraefikDynamicDir, "app-orphan.yml")

	_ = fh.WriteFileAtomic(orphanContainer, []byte("# managed by dermaga; app=orphan\n[Container]\n"), 0644)
	_ = fh.WriteFileAtomic(oldReleaseContainer, []byte("# managed by dermaga; app=active-app\n[Container]\n"), 0644)
	_ = fh.WriteFileAtomic(orphanTraefik, []byte("# managed by dermaga; app=orphan\n{}\n"), 0644)

	// Mock systemctl is-active for active app
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if len(args) >= 3 && args[0] == "--user" && args[1] == "is-active" && args[2] == "app-active-app-r1.service" {
			return []byte("active\n"), nil
		}
		return []byte("ok"), nil
	}

	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}

	// Verify orphans removed
	if len(report.OrphansRemoved) != 3 {
		t.Fatalf("expected 3 orphans removed, got %d: %v", len(report.OrphansRemoved), report.OrphansRemoved)
	}

	// Verify files deleted from host
	if _, err := fh.ReadFile(orphanContainer); err == nil {
		t.Errorf("orphanContainer still exists on host")
	}
	if _, err := fh.ReadFile(oldReleaseContainer); err == nil {
		t.Errorf("oldReleaseContainer still exists on host")
	}
	if _, err := fh.ReadFile(orphanTraefik); err == nil {
		t.Errorf("orphanTraefik still exists on host")
	}

	// Verify active files remain
	if _, err := fh.ReadFile(activeContainer); err != nil {
		t.Errorf("activeContainer was improperly deleted: %v", err)
	}
	if _, err := fh.ReadFile(activeTraefik); err != nil {
		t.Errorf("activeTraefik was improperly deleted: %v", err)
	}
}

// 2. Missing file re-rendered
func TestReconcile_MissingFilesReRendered(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()

	// Seed active app 'blog' at release 2
	seedActiveApp(t, st, "blog", 2, 3000, "blog.example.com")

	// Host has NO files (all missing!)
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if len(args) >= 3 && args[0] == "--user" && args[1] == "is-active" {
			return []byte("active\n"), nil
		}
		return []byte("ok"), nil
	}

	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}

	// Should re-render: web.network, dg-net-default.network, app-blog-r2.container, 00-global.yml, app-blog.yml
	if len(report.FilesReRendered) != 5 {
		t.Fatalf("expected 5 files re-rendered, got %d: %v", len(report.FilesReRendered), report.FilesReRendered)
	}

	// Verify contents written to host
	netData, err := fh.ReadFile(filepath.Join(cfg.QuadletDir, "web.network"))
	if err != nil || len(netData) == 0 {
		t.Fatalf("web.network missing or empty: %v", err)
	}
	cData, err := fh.ReadFile(filepath.Join(cfg.QuadletDir, "app-blog-r2.container"))
	if err != nil || len(cData) == 0 {
		t.Fatalf("app-blog-r2.container missing or empty: %v", err)
	}
	globData, err := fh.ReadFile(filepath.Join(cfg.TraefikDynamicDir, "00-global.yml"))
	if err != nil || len(globData) == 0 {
		t.Fatalf("00-global.yml missing or empty: %v", err)
	}
	appData, err := fh.ReadFile(filepath.Join(cfg.TraefikDynamicDir, "app-blog.yml"))
	if err != nil || len(appData) == 0 {
		t.Fatalf("app-blog.yml missing or empty: %v", err)
	}

	// Verify daemon-reload was called
	foundReload := false
	for _, cmd := range fh.Commands {
		if cmd.Name == "systemctl" && len(cmd.Args) >= 2 && cmd.Args[0] == "--user" && cmd.Args[1] == "daemon-reload" {
			foundReload = true
			break
		}
	}
	if !foundReload {
		t.Errorf("systemctl --user daemon-reload was not called")
	}
}

// 3. Stopped live unit started
func TestReconcile_StoppedLiveUnitStarted(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()

	// Seed active app 'api' at release 1
	seedActiveApp(t, st, "api", 1, 8080, "api.example.com")

	// Pre-create all files
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "web.network"), []byte("# managed by dermaga; network=web\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "app-api-r1.container"), []byte("# managed by dermaga; app=api\n[Container]\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "00-global.yml"), []byte("# managed by dermaga; global\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "app-api.yml"), []byte("# managed by dermaga; app=api\n{}\n"), 0644)

	// Mock systemctl is-active -> returns "inactive\n"
	startedUnits := []string{}
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if len(args) >= 3 && args[0] == "--user" && args[1] == "is-active" {
			return []byte("inactive\n"), fmt.Errorf("exit 3")
		}
		if len(args) >= 3 && args[0] == "--user" && args[1] == "start" {
			startedUnits = append(startedUnits, args[2])
			return []byte("ok"), nil
		}
		return []byte("ok"), nil
	}

	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}

	if len(report.UnitsStarted) != 1 || report.UnitsStarted[0] != "app-api-r1.service" {
		t.Fatalf("expected app-api-r1.service in UnitsStarted, got: %v", report.UnitsStarted)
	}
	if len(startedUnits) != 1 || startedUnits[0] != "app-api-r1.service" {
		t.Fatalf("systemctl --user start was not called for app-api-r1.service: %v", startedUnits)
	}
}

// A live release whose pinned image is missing is not started here: the reconciliation would wait
// for the unit's own pull. The daemon pulls it under the pull limit and starts it then; the rest of
// the reconciliation still runs.
func TestReconcile_LiveUnitWithMissingImageIsLeftToThePull(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()
	seedActiveApp(t, st, "api", 1, 8080, "api.example.com")
	seedActiveApp(t, st, "web", 1, 8081, "web.example.com")
	const ref = "docker.io/nginxinc/nginx-unprivileged:1.29-alpine@sha256:47ce8258a10e47ce8258a10e47ce8258a10e47ce8258a10e47ce8258a10e47ce"
	if _, err := st.DB().Exec(`UPDATE deployments SET image_ref = ? WHERE release_number = 1 AND app_id = (SELECT id FROM apps WHERE name = 'api')`, ref); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"api", "web"} {
		_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "app-"+app+"-r1.container"), []byte("# managed by dermaga; app="+app+"\n[Container]\n"), 0644)
		_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "app-"+app+".yml"), []byte("# managed by dermaga; app="+app+"\n{}\n"), 0644)
	}
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "web.network"), []byte("# managed by dermaga; network=web\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "00-global.yml"), []byte("# managed by dermaga; global\n"), 0644)

	var started []string
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		line := name + " " + strings.Join(args, " ")
		switch {
		case strings.HasPrefix(line, "systemctl --user is-active "):
			return []byte("inactive\n"), fmt.Errorf("exit 3")
		case strings.HasPrefix(line, "systemctl --user start "):
			started = append(started, args[2])
		case line == "podman image exists "+ref:
			return nil, fmt.Errorf("exit 1")
		}
		return []byte("ok"), nil
	}

	report, err := reconciler.New(fh, st, cfg).Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}
	if slices.Contains(started, "app-api-r1.service") {
		t.Error("started the unit whose image is missing; the reconciliation would wait for its pull")
	}
	if !slices.Contains(started, "app-web-r1.service") {
		t.Errorf("the other live unit was not started: %v", started)
	}
	want := []reconciler.MissingImage{{AppID: "app_api", DeploymentID: "dep_api_r1", Service: "app-api-r1.service", ImageRef: ref}}
	if !slices.Equal(report.LiveImagesMissing, want) {
		t.Errorf("LiveImagesMissing = %v, want %v", report.LiveImagesMissing, want)
	}
}

// 4. Leftover verify router removed
func TestReconcile_LeftoverVerifyRouterRemoved(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()

	seedActiveApp(t, st, "webapp", 1, 8080, "webapp.example.com")

	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "web.network"), []byte("# managed by dermaga; network=web\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "app-webapp-r1.container"), []byte("# managed by dermaga; app=webapp\n[Container]\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "00-global.yml"), []byte("# managed by dermaga; global\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "app-webapp.yml"), []byte("# managed by dermaga; app=webapp\n{}\n"), 0644)

	// Stage leftover verify router from crashed deployment
	leftoverVerify := filepath.Join(cfg.TraefikDynamicDir, "app-webapp-verify.yml")
	_ = fh.WriteFileAtomic(leftoverVerify, []byte("# managed by dermaga; app=webapp\nleftover-verify-router"), 0644)

	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		return []byte("active\n"), nil
	}

	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}

	if len(report.VerifyRoutersCleaned) != 1 || report.VerifyRoutersCleaned[0] != "app-webapp-verify.yml" {
		t.Fatalf("expected app-webapp-verify.yml in VerifyRoutersCleaned, got: %v", report.VerifyRoutersCleaned)
	}

	if _, err := fh.ReadFile(leftoverVerify); err == nil {
		t.Errorf("leftover verify router file was not deleted from host")
	}
}

// 5. Foreign files untouched
func TestReconcile_ForeignFilesUntouched(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()

	seedActiveApp(t, st, "portal", 1, 8080, "portal.example.com")

	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "web.network"), []byte("# managed by dermaga; network=web\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "app-portal-r1.container"), []byte("# managed by dermaga; app=portal\n[Container]\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "00-global.yml"), []byte("# managed by dermaga; global\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "app-portal.yml"), []byte("# managed by dermaga; app=portal\n{}\n"), 0644)

	// Stage foreign files
	foreignContainer := filepath.Join(cfg.QuadletDir, "custom-vpn.container")
	foreignNetwork := filepath.Join(cfg.QuadletDir, "db.network")
	foreignTraefik := filepath.Join(cfg.TraefikDynamicDir, "custom-traefik-router.yml")
	foreignToml := filepath.Join(cfg.TraefikDynamicDir, "metrics.toml")

	_ = fh.WriteFileAtomic(foreignContainer, []byte("foreign-vpn"), 0644)
	_ = fh.WriteFileAtomic(foreignNetwork, []byte("foreign-db-net"), 0644)
	_ = fh.WriteFileAtomic(foreignTraefik, []byte("foreign-router"), 0644)
	_ = fh.WriteFileAtomic(foreignToml, []byte("foreign-toml"), 0644)

	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		return []byte("active\n"), nil
	}

	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}

	// Verify foreign files reported
	if len(report.ForeignFilesReported) != 4 {
		t.Fatalf("expected 4 foreign files reported, got %d: %v", len(report.ForeignFilesReported), report.ForeignFilesReported)
	}

	// Verify all foreign files are UNTOUCHED byte-for-byte
	for path, expectedContent := range map[string]string{
		foreignContainer: "foreign-vpn",
		foreignNetwork:   "foreign-db-net",
		foreignTraefik:   "foreign-router",
		foreignToml:      "foreign-toml",
	} {
		content, err := fh.ReadFile(path)
		if err != nil {
			t.Fatalf("foreign file %s was deleted or missing: %v", path, err)
		}
		if string(content) != expectedContent {
			t.Fatalf("foreign file %s content modified! got %q, want %q", path, string(content), expectedContent)
		}
	}
}

// 6. Combined scenario covering all five cases simultaneously
func TestReconcile_CombinedScenario(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()

	// Seed active app
	seedActiveApp(t, st, "demo", 2, 4000, "demo.example.com")

	// 1. Orphan file
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "app-oldapp-r1.container"), []byte("# managed by dermaga; app=oldapp\n[Container]\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "app-oldapp.yml"), []byte("# managed by dermaga; app=oldapp\n{}\n"), 0644)

	// 2. Missing file: app-demo-r2.container and app-demo.yml NOT staged

	// 3. Stopped live unit: systemctl is-active returns inactive
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if len(args) >= 3 && args[0] == "--user" && args[1] == "is-active" {
			return []byte("inactive\n"), fmt.Errorf("exit 3")
		}
		return []byte("ok"), nil
	}

	// 4. Leftover verify router
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "app-demo-verify.yml"), []byte("# managed by dermaga; app=demo\nverify"), 0644)

	// 5. Foreign files (one matches naming pattern but lacks marker; other is non-pattern)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "unmanaged-app.container"), []byte("vpn"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "traefik-custom.yml"), []byte("ext"), 0644)

	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}

	if len(report.OrphansRemoved) != 2 {
		t.Errorf("OrphansRemoved mismatch: %v", report.OrphansRemoved)
	}
	if len(report.FilesReRendered) != 5 { // web.network, dg-net-default.network, app-demo-r2.container, 00-global.yml, app-demo.yml
		t.Errorf("FilesReRendered mismatch: %v", report.FilesReRendered)
	}
	if len(report.UnitsStarted) != 1 || report.UnitsStarted[0] != "app-demo-r2.service" {
		t.Errorf("UnitsStarted mismatch: %v", report.UnitsStarted)
	}
	if len(report.VerifyRoutersCleaned) != 1 || report.VerifyRoutersCleaned[0] != "app-demo-verify.yml" {
		t.Errorf("VerifyRoutersCleaned mismatch: %v", report.VerifyRoutersCleaned)
	}
	if len(report.ForeignFilesReported) != 2 {
		t.Errorf("ForeignFilesReported mismatch: %v", report.ForeignFilesReported)
	}
}

// 7. Foreign file named like managed one (e.g. app-custom-r1.container without marker) is untouched
func TestReconcile_ForeignFileNamedLikeManagedUntouched(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()

	// Seed active app
	seedActiveApp(t, st, "active-app", 1, 8080, "active.example.com")

	// Pre-create active files with proper ownership markers
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "web.network"), []byte("# managed by dermaga; network=web\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "app-active-app-r1.container"), []byte("# managed by dermaga; app=active-app\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "00-global.yml"), []byte("# managed by dermaga; global\n"), 0644)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "app-active-app.yml"), []byte("# managed by dermaga; app=active-app\n"), 0644)

	// Stage files that match Dermaga naming patterns (app-*.container, app-*.yml) but DO NOT have Dermaga marker
	foreignNamedContainer := filepath.Join(cfg.QuadletDir, "app-custom-r1.container")
	foreignNamedTraefik := filepath.Join(cfg.TraefikDynamicDir, "app-custom.yml")
	foreignNamedVerify := filepath.Join(cfg.TraefikDynamicDir, "app-custom-verify.yml")

	unmarkedContainerContent := "[Unit]\nDescription=User unmanaged container unit\n[Container]\nImage=user/custom:latest\n"
	unmarkedTraefikContent := "{\"http\":{\"routers\":{\"user-custom\":{}}}}\n"
	unmarkedVerifyContent := "{\"http\":{\"routers\":{\"user-verify\":{}}}}\n"

	_ = fh.WriteFileAtomic(foreignNamedContainer, []byte(unmarkedContainerContent), 0644)
	_ = fh.WriteFileAtomic(foreignNamedTraefik, []byte(unmarkedTraefikContent), 0644)
	_ = fh.WriteFileAtomic(foreignNamedVerify, []byte(unmarkedVerifyContent), 0644)

	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		return []byte("active\n"), nil
	}

	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}

	// OrphansRemoved must be EMPTY!
	if len(report.OrphansRemoved) != 0 {
		t.Fatalf("expected 0 orphans removed, got %d: %v", len(report.OrphansRemoved), report.OrphansRemoved)
	}
	if len(report.VerifyRoutersCleaned) != 0 {
		t.Fatalf("expected 0 verify routers cleaned, got %d: %v", len(report.VerifyRoutersCleaned), report.VerifyRoutersCleaned)
	}

	// All 3 foreign-named files must be reported in ForeignFilesReported
	for _, expectedFile := range []string{"app-custom-r1.container", "app-custom.yml", "app-custom-verify.yml"} {
		found := false
		for _, f := range report.ForeignFilesReported {
			if f == expectedFile {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected %s in ForeignFilesReported, got: %v", expectedFile, report.ForeignFilesReported)
		}
	}

	// Verify byte-for-byte untouched on disk
	cContent, err := fh.ReadFile(foreignNamedContainer)
	if err != nil || string(cContent) != unmarkedContainerContent {
		t.Errorf("foreignNamedContainer was modified or deleted: %v", err)
	}
	tContent, err := fh.ReadFile(foreignNamedTraefik)
	if err != nil || string(tContent) != unmarkedTraefikContent {
		t.Errorf("foreignNamedTraefik was modified or deleted: %v", err)
	}
	vContent, err := fh.ReadFile(foreignNamedVerify)
	if err != nil || string(vContent) != unmarkedVerifyContent {
		t.Errorf("foreignNamedVerify was modified or deleted: %v", err)
	}
}

// 8. Empty DB safe default: existing managed units are preserved when DB has 0 active apps
func TestReconcile_EmptyDBSafeDefault(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()

	// Notice: 0 apps seeded in store (empty database!)

	// Pre-create managed files with valid Dermaga ownership markers
	managedContainer := filepath.Join(cfg.QuadletDir, "app-legacy-r1.container")
	managedTraefik := filepath.Join(cfg.TraefikDynamicDir, "app-legacy.yml")

	_ = fh.WriteFileAtomic(managedContainer, []byte("# managed by dermaga; app=legacy\n[Container]\n"), 0644)
	_ = fh.WriteFileAtomic(managedTraefik, []byte("# managed by dermaga; app=legacy\n{}\n"), 0644)

	rec := reconciler.New(fh, st, cfg) // AllowEmptyDBPrune is false by default
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}

	// Safe default must be triggered!
	if !report.SafeDefaultTriggered {
		t.Errorf("expected SafeDefaultTriggered to be true, got false")
	}

	// Zero orphans removed!
	if len(report.OrphansRemoved) != 0 {
		t.Fatalf("expected 0 orphans removed under safe default, got %d: %v", len(report.OrphansRemoved), report.OrphansRemoved)
	}

	// Both files must remain on disk untouched
	if _, err := fh.ReadFile(managedContainer); err != nil {
		t.Errorf("managedContainer was deleted under safe default: %v", err)
	}
	if _, err := fh.ReadFile(managedTraefik); err != nil {
		t.Errorf("managedTraefik was deleted under safe default: %v", err)
	}
}

// 9. Empty DB with explicit AllowEmptyDBPrune flag deletes managed units
func TestReconcile_EmptyDBWithPruneFlag(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()

	cfg.AllowEmptyDBPrune = true // explicit override

	managedContainer := filepath.Join(cfg.QuadletDir, "app-legacy-r1.container")
	managedTraefik := filepath.Join(cfg.TraefikDynamicDir, "app-legacy.yml")

	_ = fh.WriteFileAtomic(managedContainer, []byte("# managed by dermaga; app=legacy\n[Container]\n"), 0644)
	_ = fh.WriteFileAtomic(managedTraefik, []byte("# managed by dermaga; app=legacy\n{}\n"), 0644)

	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}

	if len(report.OrphansRemoved) != 2 {
		t.Fatalf("expected 2 orphans removed with prune flag, got %d: %v", len(report.OrphansRemoved), report.OrphansRemoved)
	}

	if _, err := fh.ReadFile(managedContainer); err == nil {
		t.Errorf("managedContainer still exists on disk")
	}
	if _, err := fh.ReadFile(managedTraefik); err == nil {
		t.Errorf("managedTraefik still exists on disk")
	}
}

func traefikTestConfig(t *testing.T) (*store.Store, *host.FakeHost, reconciler.Config) {
	st, fh, cfg := setupTestEnvironment(t)
	cfg.UserUnitDir = "/home/server/.config/systemd/user"
	cfg.TraefikDir = "/home/server/.local/share/dermaga/traefik"
	return st, fh, cfg
}

func systemctlCalls(fh *host.FakeHost) []string {
	var calls []string
	for _, c := range fh.Commands {
		if c.Name == "systemctl" {
			calls = append(calls, strings.Join(c.Args, " "))
		}
	}
	return calls
}

// HOST-6 / NFR-3: a fresh host gets Traefik's units and static config, and Traefik is started
// without blocking the daemon.
func TestReconcile_TraefikInstalledAndStarted(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	report, err := reconciler.New(fh, st, cfg).Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(cfg.QuadletDir, "traefik.container"),
		filepath.Join(cfg.UserUnitDir, "traefik-http.socket"),
		filepath.Join(cfg.UserUnitDir, "traefik-https.socket"),
		filepath.Join(cfg.TraefikDir, "traefik.yml"),
	} {
		if _, err := fh.ReadFile(p); err != nil {
			t.Errorf("%s not written: %v", p, err)
		}
	}
	static, _ := fh.ReadFile(filepath.Join(cfg.TraefikDir, "traefik.yml"))
	if !strings.Contains(string(static), `"storage": "/etc/traefik/acme.json"`) || strings.Contains(string(static), `"email"`) {
		t.Errorf("unexpected static config:\n%s", static)
	}
	want := []string{
		"--user daemon-reload",
		"--user enable --now traefik-http.socket traefik-https.socket",
		"--user restart --no-block traefik.service",
	}
	if got := systemctlCalls(fh); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("systemctl calls = %q, want %q", got, want)
	}
	if len(report.ForeignFilesReported) != 0 {
		t.Errorf("unexpected foreign files: %v", report.ForeignFilesReported)
	}

	// A second pass changes nothing and only makes sure Traefik is started.
	fh.Commands = nil
	report, err = reconciler.New(fh, st, cfg).Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(report.FilesReRendered) != 0 {
		t.Errorf("second pass re-rendered %v", report.FilesReRendered)
	}
	want = []string{
		"--user enable --now traefik-http.socket traefik-https.socket",
		"--user start --no-block traefik.service",
	}
	if got := systemctlCalls(fh); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("second pass systemctl calls = %q, want %q", got, want)
	}
}

// An owned but outdated unit (e.g. an older pinned image) is replaced and Traefik restarted.
func TestReconcile_TraefikOutdatedUnitReplaced(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	if _, err := reconciler.New(fh, st, cfg).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	unit := filepath.Join(cfg.QuadletDir, "traefik.container")
	old, _ := fh.ReadFile(unit)
	_ = fh.WriteFileAtomic(unit, []byte(strings.Replace(string(old), traefik.Image, "docker.io/library/traefik:v3.7.18@sha256:0000", 1)), 0644)
	fh.Commands = nil

	report, err := reconciler.New(fh, st, cfg).Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(report.FilesReRendered, ",") != "traefik.container" {
		t.Errorf("FilesReRendered = %v", report.FilesReRendered)
	}
	if got := systemctlCalls(fh); len(got) != 3 || got[2] != "--user restart --no-block traefik.service" {
		t.Errorf("systemctl calls = %q", got)
	}
}

// REL-11, found while preparing 1.0.0 (Traefik v3.7.19 -> v3.7.20): a release with a new Traefik image
// restarted Traefik before the image was on the server, so the new unit's podman run downloaded it while
// nothing answered (about 85 s on dermaga-vm, M10b spike). Traefik must keep serving until the image is
// there, and the daemon must not wait for the download (the update job needs /api/health within 60 s).
func TestReconcile_NewTraefikImagePulledBeforeRestart_REL11(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	if _, err := reconciler.New(fh, st, cfg).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	unit := filepath.Join(cfg.QuadletDir, "traefik.container")
	old, _ := fh.ReadFile(unit)
	_ = fh.WriteFileAtomic(unit, []byte(strings.Replace(string(old), traefik.Image, "docker.io/library/traefik:v3.7.18@sha256:0000", 1)), 0644)
	present := false
	fh.Commands = nil
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "podman" && len(args) > 1 && args[0] == "image" && args[1] == "exists" && !present {
			return nil, errors.New("exit status 1")
		}
		if name == "podman" && len(args) > 0 && args[0] == "pull" {
			present = true
		}
		return nil, nil
	}
	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range systemctlCalls(fh) {
		if strings.Contains(c, "traefik.service") {
			t.Errorf("Traefik touched before its new image is on the server: %q", c)
		}
	}
	if !report.TraefikRestartPending {
		t.Fatal("report does not say Traefik waits for its image")
	}
	fh.Commands = nil
	if err := rec.PullAndRestartTraefik(context.Background()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range fh.Commands {
		got = append(got, c.Name+" "+strings.Join(c.Args, " "))
	}
	want := []string{"podman image exists " + traefik.Image, "podman pull --quiet " + traefik.Image, "systemctl --user restart --no-block traefik.service"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("commands = %q, want %q", got, want)
	}
}

// Owner review (M11): if the background pull failed or the daemon stopped mid-pull, the unit already names the
// new image, so the next start saw no change and the old Traefik (with its advisories) kept running unnoticed.
// The running container's image is compared with the pin, and the pull and restart are finished.
func TestReconcile_TraefikStillOnOldImageIsFinished_REL11(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	if _, err := reconciler.New(fh, st, cfg).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, pinned, _ := strings.Cut(traefik.Image, "@")
	for _, tc := range []struct {
		running, want    string
		present, pending bool
	}{
		{"docker.io/library/traefik@sha256:aa942a00bce033c909bf1f7e861d93761be4b31a035f10d2410d33e38a8f41cf", "", false, true},
		{"docker.io/library/traefik@sha256:aa942a00bce033c909bf1f7e861d93761be4b31a035f10d2410d33e38a8f41cf", "--user restart --no-block traefik.service", true, false},
		{"docker.io/library/traefik@" + pinned, "--user start --no-block traefik.service", false, false}, // negative control
	} {
		fh.Commands = nil
		fh.CommandMock = func(name string, args ...string) ([]byte, error) {
			call := name + " " + strings.Join(args, " ")
			switch {
			case call == "podman inspect traefik --format {{.ImageName}}":
				return []byte(tc.running + "\n"), nil
			case strings.HasPrefix(call, "podman image exists") && !tc.present:
				return nil, errors.New("exit status 1")
			}
			return nil, nil
		}
		report, err := reconciler.New(fh, st, cfg).Reconcile(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range systemctlCalls(fh) {
			if strings.Contains(c, "traefik.service") {
				got = append(got, c)
			}
		}
		if strings.Join(got, "|") != tc.want || report.TraefikRestartPending != tc.pending {
			t.Errorf("running %s, image present %v: traefik calls %q (want %q), pending %v (want %v)", tc.running[len(tc.running)-12:], tc.present, got, tc.want, report.TraefikRestartPending, tc.pending)
		}
	}
}

// DEC-44 (owner decision, M11): the test-only certificate authority is written by dermaga itself, so
// traefik.yml keeps its marker and dermaga keeps managing Traefik on dermaga-vm; without the setting the
// file goes back to Let's Encrypt.
func TestReconcile_TestACMECAKeepsMarker_DEC44(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	cfg.ACMECAServer = "https://pebble:14000/dir"
	if _, err := reconciler.New(fh, st, cfg).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfg.TraefikDir, "traefik.yml")
	data, _ := fh.ReadFile(path)
	first, _, _ := strings.Cut(string(data), "\n")
	if first != traefik.StaticMarker() || !strings.Contains(string(data), `"caServer": "https://pebble:14000/dir"`) || !strings.Contains(string(data), traefik.ACMECAFile) {
		t.Fatalf("traefik.yml:\n%s", data)
	}
	cfg.ACMECAServer = ""
	report, err := reconciler.New(fh, st, cfg).Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data, _ = fh.ReadFile(path)
	if strings.Contains(string(data), "caServer") || strings.Join(report.FilesReRendered, ",") != "traefik.yml" {
		t.Fatalf("without the setting: re-rendered %v, traefik.yml:\n%s", report.FilesReRendered, data)
	}
	cfg.ACMECAServer = "http://pebble:14000/dir"
	_, _ = reconciler.New(fh, st, cfg).Reconcile(context.Background())
	if data, _ = fh.ReadFile(path); strings.Contains(string(data), "caServer") {
		t.Fatal("only an https:// directory is used")
	}
}

// DEP-1/DEC-33 upgrade path: a plain binary upgrade from v0.6.x/rc.1 (static config without the
// internal verify entrypoint) rewrites traefik.yml and restarts Traefik once; the next start of the
// daemon finds it current and only makes sure Traefik runs (idempotent, no installer re-run).
func TestReconcile_UpgradeAddsVerifyEntrypoint_DEP1(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	if _, err := reconciler.New(fh, st, cfg).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfg.TraefikDir, "traefik.yml")
	current, _ := fh.ReadFile(path)
	marker, body, _ := strings.Cut(string(current), "\n")
	var doc map[string]any
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc["entryPoints"].(map[string]any), traefik.VerifyEntryPoint)
	old, _ := json.MarshalIndent(doc, "", "  ")
	_ = fh.WriteFileAtomic(path, []byte(marker+"\n"+string(old)+"\n"), 0644)
	fh.Commands = nil

	report, err := reconciler.New(fh, st, cfg).Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	upgraded, _ := fh.ReadFile(path)
	if strings.Join(report.FilesReRendered, ",") != "traefik.yml" || !strings.Contains(string(upgraded), `"verify": {`) || !strings.Contains(string(upgraded), `"address": ":8099"`) {
		t.Fatalf("FilesReRendered = %v, traefik.yml:\n%s", report.FilesReRendered, upgraded)
	}
	if got := systemctlCalls(fh); len(got) != 3 || got[2] != "--user restart --no-block traefik.service" {
		t.Errorf("upgrade pass systemctl calls = %q, want one restart of traefik.service", got)
	}

	fh.Commands = nil
	report, err = reconciler.New(fh, st, cfg).Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := systemctlCalls(fh); len(report.FilesReRendered) != 0 || strings.Join(got, "|") != "--user enable --now traefik-http.socket traefik-https.socket|--user start --no-block traefik.service" {
		t.Errorf("second pass: re-rendered %v, systemctl %q; want nothing and no restart", report.FilesReRendered, got)
	}
}

// DEP-10: vps-setup.sh's own Traefik unit has no marker; dermaga reports it, never touches it,
// and does not start its own Traefik next to it.
func TestReconcile_ForeignTraefikUntouched(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	unit := filepath.Join(cfg.QuadletDir, "traefik.container")
	foreign := []byte("# Managed by vps-setup.sh\n[Container]\nImage=docker.io/library/traefik:v3.7\n")
	_ = fh.WriteFileAtomic(unit, foreign, 0644)

	report, err := reconciler.New(fh, st, cfg).Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := fh.ReadFile(unit); string(got) != string(foreign) {
		t.Error("foreign traefik.container was modified")
	}
	if !strings.Contains(strings.Join(report.ForeignFilesReported, ","), "traefik.container") {
		t.Errorf("foreign unit not reported: %v", report.ForeignFilesReported)
	}
	for _, c := range systemctlCalls(fh) {
		if strings.Contains(c, "traefik") {
			t.Errorf("traefik must not be started next to a foreign one: %q", c)
		}
	}
}

// Found on dermaga-vm (M10b spike): next to vps-setup.sh's Traefik, dermaga's pinned image was not on
// the server, so the cutover waited 94 s for its download. The report says Traefik is foreign, and
// PullTraefikImage fetches the image only when it is missing.
func TestReconcile_ForeignTraefikImagePulledAhead(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "traefik.container"), []byte("# Managed by vps-setup.sh\n[Container]\n"), 0644)
	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !report.TraefikForeign {
		t.Fatal("report does not say Traefik is foreign")
	}
	present := false
	fh.Commands = nil
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "podman" && len(args) > 1 && args[0] == "image" && args[1] == "exists" && !present {
			return nil, errors.New("exit status 1")
		}
		return nil, nil
	}
	if err := rec.PullTraefikImage(context.Background()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range fh.Commands {
		got = append(got, c.Name+" "+strings.Join(c.Args, " "))
	}
	want := []string{"podman image exists " + traefik.Image, "podman pull --quiet " + traefik.Image}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("commands = %q, want %q", got, want)
	}
	present, fh.Commands = true, nil
	if err := rec.PullTraefikImage(context.Background()); err != nil || len(fh.Commands) != 1 {
		t.Errorf("image present: err %v, commands %v; want only the exists check", err, fh.Commands)
	}

	_, fh2, cfg2 := traefikTestConfig(t)
	if report, _ := reconciler.New(fh2, st, cfg2).Reconcile(context.Background()); report.TraefikForeign {
		t.Error("fresh host: Traefik is dermaga's, not foreign")
	}
}

func TestStartTraefikPull_BackoffCapSingleFlightWakeCancelAndClear(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	var delays []time.Duration
	afterChs := make(chan chan time.Time, 16)
	cfg.Now = func() time.Time { return now }
	cfg.After = func(d time.Duration) <-chan time.Time {
		delays = append(delays, d)
		ch := make(chan time.Time, 1)
		afterChs <- ch
		return ch
	}
	rec := reconciler.New(fh, st, cfg)

	var pulls int32
	pullErr := errors.New("exit status 125")
	pullCalled := make(chan struct{}, 16)
	var succeed atomic.Bool
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "podman" && len(args) > 1 && args[0] == "image" && args[1] == "exists" {
			if succeed.Load() {
				return nil, nil
			}
			return nil, errors.New("not found")
		}
		if name == "podman" && len(args) > 0 && args[0] == "pull" {
			atomic.AddInt32(&pulls, 1)
			pullCalled <- struct{}{}
			if succeed.Load() {
				return nil, nil
			}
			return []byte("dial tcp: i/o timeout"), pullErr
		}
		return nil, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Concurrent StartTraefikPull calls must be single-flight (only one pull loop).
	for i := 0; i < 4; i++ {
		rec.StartTraefikPull(ctx, true)
	}

	// Drive 5 failures past 3 attempts: 5s, 15s, 45s, 5m, 5m.
	wantDelays := []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second, 5 * time.Minute, 5 * time.Minute}
	for i, want := range wantDelays {
		<-pullCalled
		ch := <-afterChs
		if delays[i] != want {
			t.Fatalf("attempt %d delay = %v, want %v", i+1, delays[i], want)
		}
		errMsg, nextAt := rec.PullStatus()
		if !strings.Contains(errMsg, "i/o timeout") {
			t.Fatalf("PullStatus error = %q, want i/o timeout", errMsg)
		}
		if !nextAt.Equal(now.Add(want)) {
			t.Fatalf("PullStatus nextAt = %v, want %v", nextAt, now.Add(want))
		}
		// Verify store persisted state for CLI doctor.
		if gotErr, _ := st.GetSetting(ctx, traefik.SettingPullError); !strings.Contains(gotErr, "i/o timeout") {
			t.Fatalf("store SettingPullError = %q", gotErr)
		}
		if gotNext, _ := st.GetSetting(ctx, traefik.SettingPullNextRetry); gotNext != nextAt.Format(time.RFC3339) {
			t.Fatalf("store SettingPullNextRetry = %q, want %q", gotNext, nextAt.Format(time.RFC3339))
		}
		if i < len(wantDelays)-1 {
			now = now.Add(want)
			ch <- now
		}
	}

	// WakeTraefikPull wakes the waiting loop immediately before timer fires, and succeeds.
	succeed.Store(true)
	rec.WakeTraefikPull()

	// Wait briefly for loop exit and state clear.
	deadline := time.Now().Add(2 * time.Second)
	for rec.IsPullRunning() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if rec.IsPullRunning() {
		t.Fatal("expected pull loop to exit after success")
	}
	if errMsg, nextAt := rec.PullStatus(); errMsg != "" || !nextAt.IsZero() {
		t.Fatalf("expected cleared PullStatus, got (%q, %v)", errMsg, nextAt)
	}
	if gotErr, _ := st.GetSetting(ctx, traefik.SettingPullError); gotErr != "" {
		t.Fatalf("expected cleared store SettingPullError, got %q", gotErr)
	}
	if gotNext, _ := st.GetSetting(ctx, traefik.SettingPullNextRetry); gotNext != "" {
		t.Fatalf("expected cleared store SettingPullNextRetry, got %q", gotNext)
	}

	// Verify ctx cancel stops an active loop cleanly.
	succeed.Store(false)
	rec.StartTraefikPull(ctx, false)
	<-pullCalled
	<-afterChs
	cancel()
	deadline = time.Now().Add(2 * time.Second)
	for rec.IsPullRunning() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if rec.IsPullRunning() {
		t.Fatal("expected pull loop to stop on ctx cancel")
	}
}

// DEC-17, found on dermaga-vm (M10b spike): vps-setup.sh's web.network was reported as foreign and
// then rewritten with dermaga's marker anyway.
func TestReconcile_ForeignWebNetworkUntouched(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	unit := filepath.Join(cfg.QuadletDir, "web.network")
	foreign := []byte("# Managed by vps-setup.sh — shared network between Traefik and public services\n[Network]\nNetworkName=web\n")
	_ = fh.WriteFileAtomic(unit, foreign, 0644)

	report, err := reconciler.New(fh, st, cfg).Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := fh.ReadFile(unit); string(got) != string(foreign) {
		t.Errorf("foreign web.network was modified:\n%s", got)
	}
	if !slices.Contains(report.ForeignFilesReported, "web.network") || slices.Contains(report.FilesReRendered, "web.network") {
		t.Errorf("foreign %v, re-rendered %v; want web.network only reported", report.ForeignFilesReported, report.FilesReRendered)
	}
}

func TestReconcile_HookRelayLifecycle_DEC30_GHA6(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	cfg.HookRelayRootfsDir = "/home/server/.local/share/dermaga/hook-relay-rootfs"
	cfg.BinaryPath = "/home/server/.local/bin/dermaga"
	cfg.SocketDir = "/run/user/1001/dermaga"

	ctx := context.Background()
	_ = st.SetSetting(ctx, "hook_domain", "hooks.example.com")
	_ = st.SetSetting(ctx, "github_app_id", "12345")

	rec := reconciler.New(fh, st, cfg)
	if err := rec.EnsureGitHubRelay(ctx, "hooks.example.com"); err != nil {
		t.Fatalf("EnsureGitHubRelay failed: %v", err)
	}

	relayUnit := filepath.Join(cfg.QuadletDir, "hook-relay.container")
	unitData, err := fh.ReadFile(relayUnit)
	if err != nil {
		t.Fatalf("expected hook-relay.container written: %v", err)
	}
	if !strings.Contains(string(unitData), "Rootfs="+cfg.HookRelayRootfsDir) {
		t.Errorf("expected Rootfs in hook-relay.container, got:\n%s", unitData)
	}

	hookDyn := filepath.Join(cfg.TraefikDynamicDir, "01-hook-domain.yml")
	dynData, err := fh.ReadFile(hookDyn)
	if err != nil {
		t.Fatalf("expected 01-hook-domain.yml written: %v", err)
	}
	if !strings.Contains(string(dynData), "http://hook-relay:8080") {
		t.Errorf("expected http://hook-relay:8080 backend in 01-hook-domain.yml, got:\n%s", dynData)
	}

	// Disconnect removes both relay unit and hook router (GHA-6)
	if err := rec.RemoveGitHubRelay(ctx); err != nil {
		t.Fatalf("RemoveGitHubRelay failed: %v", err)
	}
	if _, err := fh.ReadFile(relayUnit); err == nil {
		t.Error("expected hook-relay.container removed on disconnect")
	}
	if _, err := fh.ReadFile(hookDyn); err == nil {
		t.Error("expected 01-hook-domain.yml removed on disconnect")
	}
}

// PNL-1, DEC-52: a panel domain alone makes the relay desired (no GitHub App needed yet), and the
// relay forwards to panel.sock; the hook domain route, if any, still reaches it (until M12b).
func TestReconcile_RelayForPanelDomain_PNL1(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	cfg.HookRelayRootfsDir = "/home/server/.local/share/dermaga/hook-relay-rootfs"
	cfg.BinaryPath = "/home/server/.local/bin/dermaga"
	cfg.SocketDir = "/run/user/1001/dermaga"
	ctx := context.Background()
	_ = st.SetSetting(ctx, access.SettingPanelDomain, "panel.example.com")

	if _, err := reconciler.New(fh, st, cfg).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	unit, err := fh.ReadFile(filepath.Join(cfg.QuadletDir, "hook-relay.container"))
	if err != nil {
		t.Fatalf("relay not written for a panel domain: %v", err)
	}
	if !strings.Contains(string(unit), "-socket /run/dermaga/panel.sock") || strings.Contains(string(unit), "hooks.sock") {
		t.Fatalf("relay target:\n%s", unit)
	}
	if !slices.Contains(systemctlCalls(fh), "--user restart --no-block hook-relay.service") {
		t.Fatalf("relay not started: %v", systemctlCalls(fh))
	}
}

// PNL-1, INST-13: traefik.yml carries the optional Let's Encrypt e-mail, and the public entry points
// trust no client-supplied X-Forwarded-For or X-Real-Ip (no forwardedHeaders, no trustedIPs).
func TestReconcile_StaticACMEEmailNoForwardedHeaders_PNL1(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	_ = st.SetSetting(context.Background(), access.SettingACMEEmail, "ops@example.com")
	if _, err := reconciler.New(fh, st, cfg).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, _ := fh.ReadFile(filepath.Join(cfg.TraefikDir, "traefik.yml"))
	if !strings.Contains(string(data), `"email": "ops@example.com"`) {
		t.Fatalf("no ACME e-mail:\n%s", data)
	}
	for _, bad := range []string{"forwardedHeaders", "trustedIPs", "insecure"} {
		if strings.Contains(string(data), bad) {
			t.Fatalf("traefik.yml contains %s:\n%s", bad, data)
		}
	}
}

// PNL-1, APP-2: an app route that claims the panel domain (saved before the domain became the
// panel's) is taken out of Traefik and not written again; the reconcile itself goes on, and the
// panel's own 01-panel.yml is not reported as foreign.
func TestReconcile_RefusesAppRouteOnPanelDomain_PNL1(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()
	_ = st.SetSetting(ctx, access.SettingPanelDomain, "panel.example.com")
	seedActiveApp(t, st, "blog", 2, 3000, "panel.example.com")
	seedActiveApp(t, st, "shop", 1, 3000, "shop.example.com")
	stamp := "2026-12-01T00:00:00Z"
	for _, app := range []string{"app_blog", "app_shop"} {
		ds, _ := st.ListDomainsByApp(ctx, app)
		ds[0].DNSVerifiedAt, ds[0].CertRequestedAt = &stamp, &stamp
		_ = st.SetDomainState(ctx, ds[0])
	}
	route := filepath.Join(cfg.TraefikDynamicDir, "app-blog.yml")
	_ = fh.WriteFileAtomic(route, []byte(traefik.AppMarker("blog")+"\n{\"http\":{\"routers\":{\"blog\":{\"rule\":\"Host(`panel.example.com`) && PathPrefix(`/api`)\"}}}}\n"), 0600)
	panelFile := filepath.Join(cfg.TraefikDynamicDir, traefik.PanelFileName)
	_ = fh.WriteFileAtomic(panelFile, []byte(traefik.PanelMarker+"\n{}\n"), 0600)
	fh.CommandMock = func(name string, args ...string) ([]byte, error) { return []byte("active\n"), nil }

	report, err := reconciler.New(fh, st, cfg).Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if data, err := fh.ReadFile(route); err == nil {
		t.Fatalf("app route on the panel domain kept:\n%s", data)
	}
	if !slices.Contains(report.RoutesRefused, "app-blog.yml") {
		t.Fatalf("refusal not reported: %+v", report.RoutesRefused)
	}
	if data, err := fh.ReadFile(filepath.Join(cfg.TraefikDynamicDir, "app-shop.yml")); err != nil || !strings.Contains(string(data), "shop.example.com") {
		t.Fatalf("other app's route not written: %v", err)
	}
	if slices.Contains(report.ForeignFilesReported, traefik.PanelFileName) {
		t.Fatalf("01-panel.yml reported foreign: %v", report.ForeignFilesReported)
	}
}

// PNL-1, GHA-6: the relay also carries the public panel, so Disconnect keeps it running while a
// panel domain exists and removes only the hook domain's route.
func TestRemoveGitHubRelay_KeepsRelayForPanel_PNL1(t *testing.T) {
	st, fh, cfg := traefikTestConfig(t)
	cfg.HookRelayRootfsDir = "/home/server/.local/share/dermaga/hook-relay-rootfs"
	cfg.BinaryPath = "/home/server/.local/bin/dermaga"
	cfg.SocketDir = "/run/user/1001/dermaga"
	ctx := context.Background()
	_ = st.SetSetting(ctx, access.SettingPanelDomain, "panel.example.com")
	_ = st.SetSetting(ctx, "github_app_id", "12345")
	rec := reconciler.New(fh, st, cfg)
	if err := rec.EnsureGitHubRelay(ctx, "hooks.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := rec.RemoveGitHubRelay(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := fh.ReadFile(filepath.Join(cfg.QuadletDir, "hook-relay.container")); err != nil {
		t.Fatal("relay removed although it serves the panel")
	}
	if slices.Contains(systemctlCalls(fh), "--user stop hook-relay.service") {
		t.Fatalf("relay stopped: %v", systemctlCalls(fh))
	}
	if _, err := fh.ReadFile(filepath.Join(cfg.TraefikDynamicDir, "01-hook-domain.yml")); err == nil {
		t.Fatal("hook domain route kept")
	}
}

// NET-2: at startup an internal-only app gets its unit with its alias (NET-1) but no route; a route left
// behind by a switch to internal only that did not finish is removed.
func TestReconcile_InternalOnlyAppHasNoRoute_NET2(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()
	seedActiveApp(t, st, "osrm", 1, 5000, "osrm.example.com")
	routePath := filepath.Join(cfg.TraefikDynamicDir, "app-osrm.yml")
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if len(args) >= 3 && args[0] == "--user" && args[1] == "is-active" {
			return []byte("active\n"), nil
		}
		return []byte("ok"), nil
	}
	// The public route as it was, then the switch committed but crashed before removing it.
	if _, err := reconciler.New(fh, st, cfg).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := fh.Stat(routePath); err != nil {
		t.Fatalf("setup: no public route: %v", err)
	}
	if err := st.SetNetwork(ctx, "app_osrm", true, nil); err != nil {
		t.Fatal(err)
	}

	report, err := reconciler.New(fh, st, cfg).Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.Stat(routePath); err == nil {
		t.Errorf("the internal-only app still has a route; report %+v", report)
	}
	unit, err := fh.ReadFile(filepath.Join(cfg.QuadletDir, "app-osrm-r1.container"))
	if err != nil || !strings.Contains(string(unit), "\nNetwork=dg-net-default.network:alias=osrm\n") {
		t.Errorf("unit without its name in its project's network (err %v)", err)
	}
	if _, err := reconciler.New(fh, st, cfg).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := fh.Stat(routePath); err == nil {
		t.Error("a later start wrote the route again")
	}
}
