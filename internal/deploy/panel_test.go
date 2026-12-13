package deploy

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/traefik"
)

func panelFile(t *testing.T, e *Engine) string {
	t.Helper()
	data, err := e.host.ReadFile(filepath.Join(e.cfg.TraefikDynamicDir, traefik.PanelFileName))
	if err != nil {
		t.Fatalf("%s: %v", traefik.PanelFileName, err)
	}
	return string(data)
}

// PNL-1: the panel route is written only when a panel domain is set, proven through the verify
// router, and the final file has no verify router.
func TestSyncPanel_WrittenWithProof_PNL1(t *testing.T) {
	s, fh, eng, _ := setupTestEngine(t)
	ctx := context.Background()
	eng.cfg.PanelCSP = "default-src 'self'"
	if err := eng.SyncPanel(ctx); err != nil {
		t.Fatalf("no domain: %v", err)
	}
	if _, err := fh.ReadFile(filepath.Join(eng.cfg.TraefikDynamicDir, traefik.PanelFileName)); err == nil {
		t.Fatal("route written without a panel domain")
	}

	_ = s.SetSetting(ctx, access.SettingPanelDomain, "panel.example.com")
	var hosts []string
	inner := eng.cfg.VerifyRoute
	eng.cfg.VerifyRoute = func(ctx context.Context, h, p, tok string) (bool, error) {
		hosts = append(hosts, h)
		return inner(ctx, h, p, tok)
	}
	if err := eng.SyncPanel(ctx); err != nil {
		t.Fatal(err)
	}
	f := panelFile(t, eng)
	want, _ := traefik.RenderPanel(traefik.PanelSpec{Domain: "panel.example.com", BackendURL: "http://hook-relay:8080", CSP: "default-src 'self'"})
	if f != string(want) {
		t.Fatalf("final file:\n%s\nwant:\n%s", f, want)
	}
	if len(hosts) == 0 || hosts[0] != traefik.PanelVerifyHost {
		t.Fatalf("not proven through the panel verify router: %v", hosts)
	}
	hosts = nil
	if err := eng.SyncPanel(ctx); err != nil || len(hosts) != 0 {
		t.Fatalf("current file rewritten: err=%v probes=%v", err, hosts)
	}

	// A file without dermaga's marker is left alone.
	path := filepath.Join(eng.cfg.TraefikDynamicDir, traefik.PanelFileName)
	_ = fh.WriteFileAtomic(path, []byte("{}\n"), 0644)
	if err := eng.SyncPanel(ctx); err == nil || !strings.Contains(err.Error(), "no dermaga marker") {
		t.Fatalf("foreign file: %v", err)
	}
}

// Spike 3 (M12): Traefik does not order again after its CA was unreachable at first start. With no
// certificate and an order error since the last request, the watcher renames the routers every
// PanelCertRetryInterval, which makes Traefik order again; with a certificate it stops.
func TestSyncPanel_ReRequestsCertificate_CAUnreachableThenReachable(t *testing.T) {
	s, fh, eng, _ := setupTestEngine(t)
	ctx := context.Background()
	clock := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	eng.cfg.Now = func() time.Time { return clock }
	eng.cfg.PanelCSP = "default-src 'self'"
	eng.cfg.ACMEPath = "/acme.json"
	_ = s.SetSetting(ctx, access.SettingPanelDomain, "panel.example.com")
	logLines := ""
	fh.CommandMock = journalMock(&logLines)

	if err := eng.SyncPanel(ctx); err != nil {
		t.Fatal(err)
	}
	if f := panelFile(t, eng); !strings.Contains(f, `"panel-0"`) {
		t.Fatalf("first route:\n%s", f)
	}

	// First start: the CA cannot be reached.
	logLines = acmeErrorLine("panel.example.com", clock.Add(5*time.Second), "cannot get ACME client get directory at 'https://pebble:14000/dir': connection refused")
	clock = clock.Add(PanelCertRetryInterval - time.Second)
	_ = eng.SyncPanel(ctx)
	if f := panelFile(t, eng); !strings.Contains(f, `"panel-0"`) {
		t.Fatalf("retried before the interval:\n%s", f)
	}
	clock = clock.Add(time.Second)
	if err := eng.SyncPanel(ctx); err != nil {
		t.Fatal(err)
	}
	if f := panelFile(t, eng); !strings.Contains(f, `"panel-1"`) || !strings.Contains(f, `"panel-login-1"`) || strings.Contains(f, `"panel-0"`) {
		t.Fatalf("no new order after the interval:\n%s", f)
	}

	// The old error is older than the new request: it does not count again.
	clock = clock.Add(PanelCertRetryInterval)
	_ = eng.SyncPanel(ctx)
	if f := panelFile(t, eng); !strings.Contains(f, `"panel-1"`) {
		t.Fatalf("an error from before the retry counted:\n%s", f)
	}

	// The CA is reachable now and the certificate arrives: nothing changes any more, even with an
	// error in the log.
	fh.Files["/acme.json"] = acmeWith(t, "panel.example.com")
	logLines = acmeErrorLine("panel.example.com", clock.Add(time.Second), "late error")
	clock = clock.Add(2 * PanelCertRetryInterval)
	_ = eng.SyncPanel(ctx)
	if f := panelFile(t, eng); !strings.Contains(f, `"panel-1"`) {
		t.Fatalf("renamed although the certificate exists:\n%s", f)
	}
}
