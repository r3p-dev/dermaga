package reconciler_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"dermaga/internal/host"
	"dermaga/internal/reconciler"
	"dermaga/internal/traefik"
)

// rc2Global is 00-global.yml as v0.8.0-rc.2 rendered it: default-rate-limit and default-compress,
// but no default-headers yet (that name arrives with 0.8.0-rc.3).
const rc2Global = `# managed by dermaga; global
{"http":{"middlewares":{
 "default-compress":{"compress":{"minResponseBodyBytes":1024}},
 "default-rate-limit":{"rateLimit":{"average":100,"burst":200,"period":"1s"}},
 "default-security-headers":{"headers":{"stsSeconds":31536000,"customResponseHeaders":{"Server":""}}},
 "secure":{"chain":{"middlewares":["default-security-headers","default-rate-limit","default-compress"]}}}}}
`

// undefinedDefaults returns the default-*@file names the route references that the global file
// does not define; Traefik disables a router whose middleware does not exist.
func undefinedDefaults(t *testing.T, fh *host.FakeHost, cfg reconciler.Config, route string) []string {
	t.Helper()
	var g, r traefik.Dynamic
	gd, _ := fh.ReadFile(filepath.Join(cfg.TraefikDynamicDir, "00-global.yml"))
	_ = json.Unmarshal(traefik.StripHeaderComment(gd), &g)
	rd, err := fh.ReadFile(filepath.Join(cfg.TraefikDynamicDir, route))
	if err != nil {
		t.Fatalf("%s: %v", route, err)
	}
	if err := json.Unmarshal(traefik.StripHeaderComment(rd), &r); err != nil {
		t.Fatalf("%s: %v", route, err)
	}
	var missing []string
	for _, router := range r.HTTP.Routers {
		for _, m := range router.Middlewares {
			name, ok := strings.CutSuffix(m, "@file")
			if !ok || !strings.HasPrefix(name, "default-") {
				continue
			}
			if g.HTTP == nil || g.HTTP.Middlewares[name] == (traefik.Middleware{}) {
				missing = append(missing, m)
			}
		}
	}
	return missing
}

// TestReconcile_RouteNeverReferencesUndefinedDefault: right after an upgrade from 0.8.0-rc.2 the
// old 00-global.yml is still on disk; a route the reconciler writes (crash recovery mid-switch, or a
// missing route file) must load in Traefik, so it may only reference defaults that file defines.
func TestReconcile_RouteNeverReferencesUndefinedDefault(t *testing.T) {
	current, _ := traefik.RenderGlobal(traefik.GlobalSpec{})
	for _, tc := range []struct{ name, setup, global string }{
		{"switch recovery", "switch", rc2Global}, {"missing route file", "missing", rc2Global}, {"current global", "missing", string(current)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, fh, cfg := setupTestEnvironment(t)
			if tc.setup == "switch" {
				seedSwitch(t, st, fh, cfg, "push", 1, "tok-a-123")
			} else {
				seedActiveApp(t, st, "shop", 1, 8080, "shop.example.com")
			}
			// routed (past the DNS gate), so the route has host routers and their middleware chain
			ds, _ := st.ListDomainsByApp(context.Background(), "app_shop")
			now := "2026-12-01T00:00:00Z"
			ds[0].DNSVerifiedAt, ds[0].CertRequestedAt = &now, &now
			if err := st.SetDomainState(context.Background(), ds[0]); err != nil {
				t.Fatal(err)
			}
			_ = fh.WriteFileAtomic(filepath.Join(cfg.TraefikDynamicDir, "00-global.yml"), []byte(tc.global), 0644)
			if _, err := reconciler.New(fh, st, cfg).Reconcile(context.Background()); err != nil {
				t.Fatalf("Reconcile: %v", err)
			}
			route, _ := fh.ReadFile(filepath.Join(cfg.TraefikDynamicDir, "app-shop.yml"))
			if !strings.Contains(string(route), "Host(`shop.example.com`)") {
				t.Fatalf("test setup: the route must have the host router:\n%s", route)
			}
			if missing := undefinedDefaults(t, fh, cfg, "app-shop.yml"); len(missing) > 0 {
				t.Fatalf("route references %v, which 00-global.yml does not define: Traefik would disable the router", missing)
			}
			// The old file lacks default-headers: the security headers go into the route itself, no gap.
			// A current file defines it: the route references it, nothing inlined.
			inlined := strings.Contains(string(route), "Strict-Transport-Security")
			refs := strings.Contains(string(route), traefik.DefaultHeadersMiddleware)
			if tc.global == rc2Global && (!inlined || refs) || tc.global != rc2Global && (inlined || !refs) {
				t.Fatalf("headers inlined=%v referenced=%v with the %s:\n%s", inlined, refs, tc.name, route)
			}
		})
	}
}
