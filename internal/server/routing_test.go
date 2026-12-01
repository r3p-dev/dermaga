package server

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

func routingOf(t *testing.T, body []byte) RoutingResponse {
	t.Helper()
	var resp RoutingResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decoding %s: %v", body, err)
	}
	return resp
}

func fieldsOf(t *testing.T, body []byte) map[string]string {
	t.Helper()
	var resp struct {
		Fields map[string]string `json:"fields"`
	}
	_ = json.Unmarshal(body, &resp)
	return resp.Fields
}

// TestRoutingAPI_APP3_APP4 covers authentication, the defaults an existing app gets, saving its
// own headers and its middleware into the proven route, and that hashes never leave the server.
func TestRoutingAPI_APP3_APP4(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	seedReleases(t, srv, s)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/apps/app_shop/routing"}, {"PUT", "/api/apps/app_shop/headers"}, {"PUT", "/api/apps/app_shop/middleware"},
		{"GET", "/api/settings/defaults"}, {"PUT", "/api/settings/defaults"},
	} {
		if rr := doAPIReq(srv, tc.method, tc.path, "", map[string]any{}); rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without session: %d", tc.method, tc.path, rr.Code)
		}
	}

	rr := doAPIReq(srv, "GET", "/api/apps/app_shop/routing", token, nil)
	got := routingOf(t, rr.Body.Bytes())
	if rr.Code != http.StatusOK || got.OwnHeaders || !got.Compress || got.RateLimit != "default" || len(got.DefaultHeaders) != 7 ||
		got.DefaultRateAverage != 100 || got.DefaultRateBurst != 200 || got.MaxBodyLimitMB != 32 || !got.Live {
		t.Fatalf("defaults of an existing app: %d %+v", rr.Code, got)
	}

	rr = doAPIReq(srv, "PUT", "/api/apps/app_shop/headers", token, UpdateHeadersRequest{OwnHeaders: true, Headers: []HeaderRow{
		{Name: "Content-Security-Policy", Value: "default-src 'self'"}, {Name: "Server", Value: ""},
	}})
	if rr.Code != http.StatusOK || !routingOf(t, rr.Body.Bytes()).OwnHeaders {
		t.Fatalf("PUT headers: %d %s", rr.Code, rr.Body.String())
	}
	route := func() string {
		data, _ := fh.ReadFile(filepath.Join(srv.cfg.Deploy.RouteDir(), "app-shop.yml"))
		return string(data)
	}
	if r := route(); !strings.Contains(r, `"Content-Security-Policy": "default-src 'self'"`) || strings.Contains(r, traefik.DefaultHeadersMiddleware) {
		t.Fatalf("route after own headers:\n%s", r)
	}

	rr = doAPIReq(srv, "PUT", "/api/apps/app_shop/middleware", token, UpdateMiddlewareRequest{
		Compress: false, RateLimit: "custom", RateAverage: 10, RateBurst: 20,
		BasicAuth:   []BasicAuthUserInput{{Username: "alice", Password: "correct-horse-battery"}},
		IPAllowList: []string{" 203.0.113.7 ", "10.1.2.3/8", ""}, MaxBodyMB: 8,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT middleware: %d %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "$2a$") || strings.Contains(rr.Body.String(), "correct-horse") {
		t.Fatalf("response leaks a hash or the password: %s", rr.Body.String())
	}
	got = routingOf(t, rr.Body.Bytes())
	if got.Compress || got.RateLimit != "custom" || got.RateAverage != 10 || len(got.BasicAuth) != 1 || got.BasicAuth[0].Username != "alice" ||
		strings.Join(got.IPAllowList, ",") != "203.0.113.7,10.0.0.0/8" || got.MaxBodyMB != 8 {
		t.Fatalf("middleware response: %+v", got)
	}
	app, _ := s.GetApp(context.Background(), "app_shop")
	hash := app.Routing.BasicAuth[0].Hash
	// Cost 5: owner decision after the M8 spike (DEC-43), not whatever the constant says.
	if cost, err := bcrypt.Cost([]byte(hash)); err != nil || cost != 5 {
		t.Fatalf("hash cost = %d (%v), want 5", cost, err)
	}
	if r := route(); !strings.Contains(r, "alice:"+hash) || !strings.Contains(r, `"average": 10`) || !strings.Contains(r, `"maxRequestBodyBytes": 8388608`) ||
		strings.Contains(r, traefik.DefaultCompressMiddleware) || strings.Contains(r, traefik.DefaultRateLimitMiddleware) {
		t.Fatalf("route after middleware:\n%s", r)
	}

	// An existing user with an empty password keeps the hash; a new user needs one.
	rr = doAPIReq(srv, "PUT", "/api/apps/app_shop/middleware", token, UpdateMiddlewareRequest{
		Compress: true, RateLimit: "default", BasicAuth: []BasicAuthUserInput{{Username: "alice"}},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("keep password: %d %s", rr.Code, rr.Body.String())
	}
	if app, _ := s.GetApp(context.Background(), "app_shop"); app.Routing.BasicAuth[0].Hash != hash || len(app.Routing.IPAllowList) != 0 {
		t.Fatalf("existing user's hash must stay: %+v", app.Routing)
	}

	acts, _ := s.ListAuditLogs(context.Background(), store.AuditFilter{})
	var events []string
	for _, a := range acts {
		events = append(events, a.Event+": "+a.Description)
	}
	all := strings.Join(events, "\n")
	if !strings.Contains(all, "headers_update: Headers of shop: own list (2)") || !strings.Contains(all, "middleware_update: Middleware of shop: compression off, rate limit 10/s burst 20, 1 basic-auth user(s)") ||
		strings.Contains(all, "correct-horse") {
		t.Fatalf("Activity:\n%s", all)
	}
}

// TestRoutingAPI_Validation_APP3_APP4: every rule refuses with a field error and changes nothing.
func TestRoutingAPI_Validation_APP3_APP4(t *testing.T) {
	srv, s, _, token := setupAppsTestServer(t)
	seedReleases(t, srv, s)
	before, _ := s.GetApp(context.Background(), "app_shop")

	for _, tc := range []struct {
		name  string
		req   UpdateHeadersRequest
		field string
	}{
		{"bad name", UpdateHeadersRequest{OwnHeaders: true, Headers: []HeaderRow{{Name: "X Bad", Value: "v"}}}, "headers.0"},
		{"newline value", UpdateHeadersRequest{OwnHeaders: true, Headers: []HeaderRow{{Name: "X-Ok", Value: "a\nSet-Cookie: x"}}}, "headers.0"},
		{"reserved", UpdateHeadersRequest{OwnHeaders: true, Headers: []HeaderRow{{Name: "x-dermaga-verify", Value: "t"}}}, "headers.0"},
		{"duplicate", UpdateHeadersRequest{OwnHeaders: true, Headers: []HeaderRow{{Name: "X-A", Value: "1"}, {Name: "x-a", Value: "2"}}}, "headers.1"},
	} {
		rr := doAPIReq(srv, "PUT", "/api/apps/app_shop/headers", token, tc.req)
		if rr.Code != http.StatusBadRequest || fieldsOf(t, rr.Body.Bytes())[tc.field] == "" {
			t.Fatalf("%s: %d %s", tc.name, rr.Code, rr.Body.String())
		}
	}
	for _, tc := range []struct {
		name  string
		req   UpdateMiddlewareRequest
		field string
	}{
		{"rate mode", UpdateMiddlewareRequest{RateLimit: "fast"}, "rate_limit"},
		{"rate zero", UpdateMiddlewareRequest{RateLimit: "custom", RateAverage: 0, RateBurst: 5}, "rate_limit"},
		{"short password", UpdateMiddlewareRequest{RateLimit: "off", BasicAuth: []BasicAuthUserInput{{Username: "bob", Password: "elevenchars"}}}, "basic_auth.0.password"},
		{"new user without password", UpdateMiddlewareRequest{RateLimit: "off", BasicAuth: []BasicAuthUserInput{{Username: "bob"}}}, "basic_auth.0.password"},
		{"bad username", UpdateMiddlewareRequest{RateLimit: "off", BasicAuth: []BasicAuthUserInput{{Username: "bob:x", Password: "long-enough-password"}}}, "basic_auth.0.username"},
		{"bad allowlist", UpdateMiddlewareRequest{RateLimit: "off", IPAllowList: []string{"10.0.0.0/33"}}, "ip_allowlist.0"},
		{"body over cap", UpdateMiddlewareRequest{RateLimit: "off", MaxBodyMB: 33}, "max_body_mb"},
	} {
		rr := doAPIReq(srv, "PUT", "/api/apps/app_shop/middleware", token, tc.req)
		if rr.Code != http.StatusBadRequest || fieldsOf(t, rr.Body.Bytes())[tc.field] == "" {
			t.Fatalf("%s: %d %s", tc.name, rr.Code, rr.Body.String())
		}
	}
	if after, _ := s.GetApp(context.Background(), "app_shop"); after.Routing.RateLimit != before.Routing.RateLimit || after.Routing.Compress != before.Routing.Compress {
		t.Fatalf("routing changed by refused requests: %+v", after.Routing)
	}
}

// TestRoutingAPI_TraefikRejects_APP10: a middleware change Traefik does not load answers 502 with
// the reason and keeps the stored routing.
func TestRoutingAPI_TraefikRejects_APP10(t *testing.T) {
	srv, s, _, token := setupAppsTestServer(t)
	seedReleases(t, srv, s)
	failVerify.Store(true)
	defer failVerify.Store(false)
	rr := doAPIReq(srv, "PUT", "/api/apps/app_shop/middleware", token, UpdateMiddlewareRequest{RateLimit: "off"})
	if rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "previous route and settings stay") {
		t.Fatalf("want 502 with the reason, got %d %s", rr.Code, rr.Body.String())
	}
	if app, _ := s.GetApp(context.Background(), "app_shop"); app.Routing.RateLimit != store.RateLimitDefault || !app.Routing.Compress {
		t.Fatalf("routing changed after a failed route: %+v", app.Routing)
	}
}

// TestDefaultsAPI_APP11: defaults are saved after 00-global.yml is proven, apps without overrides
// follow them by reference (their route file does not change), counts are reported, new apps
// start with the default limits, and a rejected file keeps the old defaults.
func TestDefaultsAPI_APP11(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	seedReleases(t, srv, s)
	routeBefore, _ := fh.ReadFile(filepath.Join(srv.cfg.Deploy.RouteDir(), "app-shop.yml"))

	rr := doAPIReq(srv, "GET", "/api/settings/defaults", token, nil)
	var got DefaultsResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if rr.Code != http.StatusOK || got.Defaults.RateLimitAverage != 100 || got.Defaults.MemoryLimit != "512m" || got.AppCount != 1 || got.AppsUsingHeaders != 1 {
		t.Fatalf("GET defaults: %d %s", rr.Code, rr.Body.String())
	}

	want := ServerDefaults{Headers: []HeaderRow{{Name: "X-Frame-Options", Value: "DENY"}}, RateLimitAverage: 50, RateLimitBurst: 80,
		MemoryLimit: "256m", CPULimit: "0.5", PidsLimit: 64}
	rr = doAPIReq(srv, "PUT", "/api/settings/defaults", token, want)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT defaults: %d %s", rr.Code, rr.Body.String())
	}
	global, _ := fh.ReadFile(filepath.Join(srv.cfg.Deploy.RouteDir(), "00-global.yml"))
	if g := string(global); !strings.Contains(g, `"X-Frame-Options": "DENY"`) || !strings.Contains(g, `"average": 50`) || strings.Contains(g, "global-verify") {
		t.Fatalf("00-global.yml:\n%s", g)
	}
	if routeAfter, _ := fh.ReadFile(filepath.Join(srv.cfg.Deploy.RouteDir(), "app-shop.yml")); string(routeAfter) != string(routeBefore) {
		t.Fatalf("an app using the defaults must not need a new route file")
	}

	for name, bad := range map[string]ServerDefaults{
		"rate_limit":   {RateLimitAverage: 0, RateLimitBurst: 1, MemoryLimit: "1g", CPULimit: "1", PidsLimit: 64},
		"memory_limit": {RateLimitOff: true, MemoryLimit: "lots", CPULimit: "1", PidsLimit: 64},
		"cpu_limit":    {RateLimitOff: true, MemoryLimit: "1g", CPULimit: "-1", PidsLimit: 64},
		"pids_limit":   {RateLimitOff: true, MemoryLimit: "1g", CPULimit: "1", PidsLimit: 2},
		"headers.0":    {RateLimitOff: true, MemoryLimit: "1g", CPULimit: "1", PidsLimit: 64, Headers: []HeaderRow{{Name: "Bad Name"}}},
	} {
		rr := doAPIReq(srv, "PUT", "/api/settings/defaults", token, bad)
		if rr.Code != http.StatusBadRequest || fieldsOf(t, rr.Body.Bytes())[name] == "" {
			t.Fatalf("%s: %d %s", name, rr.Code, rr.Body.String())
		}
	}

	failVerify.Store(true)
	rr = doAPIReq(srv, "PUT", "/api/settings/defaults", token, ServerDefaults{RateLimitOff: true, MemoryLimit: "1g", CPULimit: "1", PidsLimit: 64})
	failVerify.Store(false)
	if rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "previous defaults stay") {
		t.Fatalf("rejected defaults: %d %s", rr.Code, rr.Body.String())
	}
	d, _ := srv.cfg.Deploy.Defaults(context.Background())
	if d.RateLimitOff || d.RateLimitAverage != 50 || d.MemoryLimit != "256m" {
		t.Fatalf("defaults changed after a rejected file: %+v", d)
	}
}

// TestCreateAppUsesDefaultLimits_APP11: a new app starts with the resource limits saved in
// Settings -> Defaults.
func TestCreateAppUsesDefaultLimits_APP11(t *testing.T) {
	srv, s, _, token := setupAppsTestServer(t)
	if err := s.SetSetting(context.Background(), "defaults", `{"memory_limit":"256m","cpu_limit":"0.5","pids_limit":64}`); err != nil {
		t.Fatal(err)
	}
	rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name: "portfolio", RepoFullName: "octo/portfolio", Branch: "main", Port: 3000,
		HealthType: "http", HealthPath: "/health", Domain: "portfolio.example.com",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rr.Code, rr.Body.String())
	}
	var created CreateAppResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &created)
	app, _ := s.GetApp(context.Background(), created.App.ID)
	if app.MemoryLimit != "256m" || app.CPULimit != "0.5" || app.PidsLimit != 64 {
		t.Fatalf("limits = %s %s %d, want the defaults", app.MemoryLimit, app.CPULimit, app.PidsLimit)
	}
}
