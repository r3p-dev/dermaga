package deploy

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

func globalFile(t *testing.T, e *Engine) string {
	t.Helper()
	data, err := e.host.ReadFile(filepath.Join(e.cfg.TraefikDynamicDir, "00-global.yml"))
	if err != nil {
		t.Fatalf("00-global.yml: %v", err)
	}
	return string(data)
}

// TestApplyDefaults_ProvenThenSaved_APP11: a defaults change is proven through the global verify
// router (the probe asks for GlobalVerifyHost), the final file has no verify router, and only then
// commit saves the defaults.
func TestApplyDefaults_ProvenThenSaved_APP11(t *testing.T) {
	s, _, eng, _ := setupTestEngine(t)
	ctx := context.Background()
	var probedHost string
	verify := eng.cfg.VerifyRoute
	eng.cfg.VerifyRoute = func(ctx context.Context, host, path, token string) (bool, error) {
		probedHost = host
		return verify(ctx, host, path, token)
	}
	d := BuiltinDefaults()
	d.Headers = []traefik.Header{{Name: "X-Frame-Options", Value: "DENY"}}
	d.RateLimitOff = true
	committed := false
	err := eng.ApplyDefaults(ctx, d, func(ctx context.Context) error {
		committed = true
		raw, _ := json.Marshal(d)
		return s.SetSetting(ctx, SettingDefaults, string(raw))
	})
	if err != nil || !committed {
		t.Fatalf("ApplyDefaults: err=%v committed=%v", err, committed)
	}
	if probedHost != traefik.GlobalVerifyHost {
		t.Fatalf("probe host = %q, want %q", probedHost, traefik.GlobalVerifyHost)
	}
	g := globalFile(t, eng)
	if strings.Contains(g, "global-verify") || !strings.Contains(g, `"X-Frame-Options": "DENY"`) || strings.Contains(g, `"rateLimit"`) {
		t.Fatalf("final 00-global.yml:\n%s", g)
	}
	if got, _ := eng.Defaults(ctx); !reflect.DeepEqual(got, d) {
		t.Fatalf("saved defaults = %+v, want %+v", got, d)
	}
}

// TestApplyDefaults_TraefikRejects_RestoresAndKeepsSetting_APP10: when Traefik never answers, the
// previous 00-global.yml is written back, nothing is saved and Traefik's error is returned.
func TestApplyDefaults_TraefikRejects_RestoresAndKeepsSetting_APP10(t *testing.T) {
	s, fh, eng, _ := setupTestEngine(t)
	ctx := context.Background()
	if err := eng.SyncGlobal(ctx); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	before := globalFile(t, eng)
	logLines := `{"level":"error","error":"yaml: line 1: did not find expected key","message":"Error occurred during watcher callback"}`
	fh.CommandMock = journalMock(&logLines)
	eng.cfg.VerifyRoute = func(context.Context, string, string, string) (bool, error) { return false, nil }
	d := BuiltinDefaults()
	d.RateLimitAverage = 5
	err := eng.ApplyDefaults(ctx, d, func(context.Context) error {
		t.Fatal("commit must not run when Traefik did not load the defaults")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "did not find expected key") || !strings.Contains(err.Error(), "previous defaults stay") {
		t.Fatalf("want Traefik's error, got %v", err)
	}
	if after := globalFile(t, eng); after != before {
		t.Fatalf("previous 00-global.yml not restored:\n%s", after)
	}
	if _, err := s.GetSetting(ctx, SettingDefaults); err != store.ErrNotFound {
		t.Fatalf("defaults saved anyway: %v", err)
	}
}

// TestSyncGlobal_UpgradesOldFile_LeavesForeign: an outdated 00-global.yml (written by 0.7) is
// replaced with the current rendering, a current one is not touched, a foreign one is left alone.
func TestSyncGlobal_UpgradesOldFile_LeavesForeign(t *testing.T) {
	_, fh, eng, _ := setupTestEngine(t)
	ctx := context.Background()
	path := filepath.Join(eng.cfg.TraefikDynamicDir, "00-global.yml")
	_ = fh.WriteFileAtomic(path, []byte("# managed by dermaga; global\n{\"http\":{\"middlewares\":{\"secure\":{}}}}\n"), 0644)
	if err := eng.SyncGlobal(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	want, _ := traefik.RenderGlobal(globalSpecOf(BuiltinDefaults(), ""))
	if got := globalFile(t, eng); got != string(want) {
		t.Fatalf("outdated file not replaced:\n%s", got)
	}
	probes := 0
	eng.cfg.VerifyRoute = func(context.Context, string, string, string) (bool, error) { probes++; return true, nil }
	if err := eng.SyncGlobal(ctx); err != nil || probes != 0 {
		t.Fatalf("current file rewritten: err=%v probes=%d", err, probes)
	}
	_ = fh.WriteFileAtomic(path, []byte("{\"http\":{}}\n"), 0644)
	if err := eng.SyncGlobal(ctx); err == nil || !strings.Contains(err.Error(), "no dermaga marker") {
		t.Fatalf("foreign file: %v", err)
	}
	if got := globalFile(t, eng); got != "{\"http\":{}}\n" {
		t.Fatalf("foreign file changed: %s", got)
	}
}

// TestApplyRoute_WithRouting_APP4: a routing change goes into the proven route and is saved only by
// commit; the route references the server defaults by name.
func TestApplyRoute_WithRouting_APP4(t *testing.T) {
	s, fh, eng, key := setupTestEngine(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = eng.Start(ctx)
	app := liveApp(t, s, eng, key, "shop")
	if r := routeFile(t, fh, eng, "shop"); !strings.Contains(r, traefik.DefaultHeadersMiddleware) ||
		!strings.Contains(r, traefik.DefaultRateLimitMiddleware) || !strings.Contains(r, traefik.DefaultCompressMiddleware) {
		t.Fatalf("an app with default routing must reference the server defaults:\n%s", r)
	}
	r := store.DefaultRouting()
	r.OwnHeaders = true
	r.Headers = []store.Header{{Name: "Content-Security-Policy", Value: "default-src 'self'"}}
	r.RateLimit = store.RateLimitOff
	r.Compress = false
	if err := eng.ApplyRoute(ctx, app.ID, nil, &r, func(ctx context.Context) error {
		return s.SetAppRouting(ctx, app.ID, r)
	}); err != nil {
		t.Fatalf("ApplyRoute: %v", err)
	}
	got := routeFile(t, fh, eng, "shop")
	if !strings.Contains(got, "default-src 'self'") || strings.Contains(got, "@file") || strings.Contains(got, "verify") {
		t.Fatalf("route after the routing change:\n%s", got)
	}
	if a, _ := s.GetApp(ctx, app.ID); !reflect.DeepEqual(a.Routing, r) {
		t.Fatalf("routing not saved: %+v", a.Routing)
	}
}

// TestSyncDomains_SyncsGlobalFirst: the watcher brings 00-global.yml up to date before the app
// routes that reference its default-*@file middlewares (upgrade from 0.8.0-rc.2).
func TestSyncDomains_SyncsGlobalFirst(t *testing.T) {
	_, fh, eng, _ := setupTestEngine(t)
	ctx := context.Background()
	path := filepath.Join(eng.cfg.TraefikDynamicDir, "00-global.yml")
	_ = fh.WriteFileAtomic(path, []byte("# managed by dermaga; global\n{\"http\":{\"middlewares\":{\"secure\":{}}}}\n"), 0644)
	eng.SyncDomains(ctx)
	want, _ := traefik.RenderGlobal(globalSpecOf(BuiltinDefaults(), ""))
	if got := globalFile(t, eng); got != string(want) {
		t.Fatalf("SyncDomains must update 00-global.yml:\n%s", got)
	}
}
