package traefik

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func renderPanelDoc(t *testing.T, spec PanelSpec) Dynamic {
	t.Helper()
	data, err := RenderPanel(spec)
	if err != nil {
		t.Fatalf("RenderPanel: %v", err)
	}
	if !HasPanelMarker(string(data)) {
		t.Fatalf("no marker:\n%s", data)
	}
	var doc Dynamic
	if err := json.Unmarshal(StripHeaderComment(data), &doc); err != nil {
		t.Fatalf("parse: %v\n%s", err, data)
	}
	return doc
}

// PNL-1, PNL-2: HTTPS router on the panel domain to the relay, server default headers plus a strict
// CSP, and a login router with its own rate limit in front of the daemon's (ADM-2).
func TestRenderPanel_PNL1_PNL2(t *testing.T) {
	csp := "default-src 'self'; script-src 'self' 'sha256-abc='"
	doc := renderPanelDoc(t, PanelSpec{Domain: "Panel.Example.com", BackendURL: "http://hook-relay:8080", CSP: csp, Attempt: 2})

	main, ok := doc.HTTP.Routers["panel-2"]
	if !ok {
		t.Fatalf("routers: %v", doc.HTTP.Routers)
	}
	if main.Rule != "Host(`panel.example.com`)" || main.TLS == nil || main.TLS.CertResolver != CertResolverName ||
		strings.Join(main.EntryPoints, ",") != "websecure" || main.Service != "panel" {
		t.Fatalf("panel router: %+v", main)
	}
	if got := strings.Join(main.Middlewares, ","); got != DefaultHeadersMiddleware+",panel-csp,panel-compress" {
		t.Fatalf("panel middlewares: %s", got)
	}
	pc := doc.HTTP.Middlewares["panel-compress"].Compress
	if pc == nil || pc.MinResponseBodyBytes != 1024 || strings.Join(pc.ExcludedContentTypes, ",") != "text/event-stream" {
		t.Fatalf("panel compress middleware must exclude text/event-stream: %+v", pc)
	}
	login := doc.HTTP.Routers["panel-login-2"]
	if login.Rule != "Host(`panel.example.com`) && Path(`/api/auth/login`)" || login.Priority <= len(main.Rule) ||
		login.TLS == nil || login.Service != "panel" {
		t.Fatalf("login router: %+v", login)
	}
	if got := strings.Join(login.Middlewares, ","); got != "panel-login-rate-limit,"+DefaultHeadersMiddleware+",panel-csp,panel-compress" {
		t.Fatalf("login middlewares: %s", got)
	}
	rl := doc.HTTP.Middlewares["panel-login-rate-limit"].RateLimit
	if rl == nil || rl.SourceCriterion != nil || rl.Period != "1m" || rl.Average != 10 {
		t.Fatalf("login rate limit (must key on the real peer, no forwarded headers): %+v", rl)
	}
	if got := doc.HTTP.Middlewares["panel-csp"].Headers.CustomResponseHeaders["Content-Security-Policy"]; got != csp {
		t.Fatalf("csp: %q", got)
	}
	if s := doc.HTTP.Services["panel"].LoadBalancer.Servers; len(s) != 1 || s[0].URL != "http://hook-relay:8080" {
		t.Fatalf("service: %+v", s)
	}
	if len(doc.HTTP.Routers) != 2 {
		t.Fatalf("no verify router without a token: %v", doc.HTTP.Routers)
	}
}

// The verify router proves the file is loaded, like the defaults (DEC-33).
func TestRenderPanel_VerifyRouter(t *testing.T) {
	doc := renderPanelDoc(t, PanelSpec{Domain: "panel.example.com", BackendURL: "http://hook-relay:8080", CSP: "default-src 'self'", VerifyToken: "0123456789abcdef0123456789abcdef"})
	v, ok := doc.HTTP.Routers["panel-verify"]
	if !ok || strings.Join(v.EntryPoints, ",") != VerifyEntryPoint ||
		v.Rule != "Host(`"+PanelVerifyHost+"`) && Header(`"+VerifyHeader+"`, `0123456789abcdef0123456789abcdef`)" {
		t.Fatalf("verify router: %+v", v)
	}
	if _, err := RenderPanel(PanelSpec{Domain: "panel.example.com", CSP: "x", VerifyToken: "bad token"}); err == nil {
		t.Fatal("invalid token accepted")
	}
}

func TestRenderPanel_RejectsBadInput(t *testing.T) {
	for _, spec := range []PanelSpec{
		{Domain: "", CSP: "x"},
		{Domain: "203.0.113.10", CSP: "x"},
		{Domain: "localhost", CSP: "x"},
		{Domain: "a`b.example.com", CSP: "x"},
		{Domain: "panel.example.com", CSP: ""},
		{Domain: "panel.example.com", CSP: "x\ny"},
	} {
		if _, err := RenderPanel(spec); err == nil {
			t.Fatalf("accepted %+v", spec)
		}
	}
}

// APP-2, PNL-1: an app route never claims the panel domain, in any letter case, with or without a
// path prefix; the error names the domain.
func TestValidateAppSpec_RefusesPanelDomain_PNL1(t *testing.T) {
	spec := AppSpec{AppName: "shop", ReleaseNumber: 1, Port: 80, ReservedHost: "panel.example.com",
		Domains: []DomainSpec{{Domain: "shop.example.com", IsPrimary: true}, {Domain: "PANEL.example.com", PathPrefix: "/api"}}}
	err := ValidateAppSpec(spec)
	if !errors.Is(err, ErrPanelDomain) || !strings.Contains(err.Error(), "PANEL.example.com") {
		t.Fatalf("err = %v", err)
	}
	spec.Domains = spec.Domains[:1]
	if err := ValidateAppSpec(spec); err != nil {
		t.Fatalf("negative control: %v", err)
	}
}
