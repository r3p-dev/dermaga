package traefik

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dermaga/internal/name"
	"gopkg.in/yaml.v2"
)

func TestTraefikInjectionRejection(t *testing.T) {
	badStrings := []string{
		"test\ninjection",
		"test\r\ninjection",
		"test\x00injection",
		"test; rm -rf /",
		"test`id`",
		"test$(id)",
		"test${VAR}",
		"test\"quote",
		"test'quote",
		"test|pipe",
		"test&background",
		"test>redirect",
	}

	baseSpec := AppSpec{
		AppName:       "clean-app",
		ReleaseNumber: 1,
		Port:          8080,
		Domains: []DomainSpec{
			{Domain: "clean.example.com", IsPrimary: true},
		},
	}

	// 1. AppName injection
	for _, bad := range badStrings {
		spec := baseSpec
		spec.AppName = name.Unit("app-" + bad)
		if _, err := RenderApp(spec); err == nil {
			t.Errorf("expected error for bad AppName %q, got nil", bad)
		}
	}

	// 2. Domain injection
	for _, bad := range badStrings {
		spec := baseSpec
		spec.Domains = []DomainSpec{{Domain: bad, IsPrimary: true}}
		if _, err := RenderApp(spec); err == nil {
			t.Errorf("expected error for bad Domain %q, got nil", bad)
		}
	}

	// 3. PathPrefix injection
	for _, bad := range []string{"api\npath", "/api\r\npath", "/api\x00path", "/api; evil", "/api`id`", "/api\"quote"} {
		spec := baseSpec
		spec.Domains = []DomainSpec{{Domain: "clean.example.com", IsPrimary: true, PathPrefix: bad}}
		if _, err := RenderApp(spec); err == nil {
			t.Errorf("expected error for bad PathPrefix %q, got nil", bad)
		}
	}

	// 4. Header Name injection
	for _, bad := range []string{"X-Header\nInjected", "Header: value", "X-Header\r\nFoo", "Header name with space", "X-Header\x00"} {
		spec := baseSpec
		spec.Headers = HeaderSpec{Own: true, List: []Header{{Name: bad, Value: "clean-val"}}}
		if _, err := RenderApp(spec); err == nil {
			t.Errorf("expected error for bad header name %q, got nil", bad)
		}
	}

	// 5. Header Value injection (newlines, null bytes)
	for _, bad := range []string{"val\ninjected", "val\r\ninjected", "val\x00injected"} {
		spec := baseSpec
		spec.Headers = HeaderSpec{Own: true, List: []Header{{Name: "X-Clean", Value: bad}}}
		if _, err := RenderApp(spec); err == nil {
			t.Errorf("expected error for bad header value %q, got nil", bad)
		}
	}

	// 6. Basic Auth Username injection
	for _, bad := range []string{"user:colon", "user\nnewline", "user\x00null", "user with space"} {
		spec := baseSpec
		spec.Middleware = MiddlewareSpec{
			BasicAuth: []BasicAuthUser{{Username: bad, Hash: "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ012"}},
		}
		if _, err := RenderApp(spec); err == nil {
			t.Errorf("expected error for bad basic auth username %q, got nil", bad)
		}
	}

	// 7. Basic Auth Hash injection
	for _, bad := range []string{"hash\nnewline", "hash\x00null", "hash with space"} {
		spec := baseSpec
		spec.Middleware = MiddlewareSpec{
			BasicAuth: []BasicAuthUser{{Username: "admin", Hash: bad}},
		}
		if _, err := RenderApp(spec); err == nil {
			t.Errorf("expected error for bad basic auth hash %q, got nil", bad)
		}
	}

	// 8. IP Allowlist injection
	for _, bad := range []string{"192.168.1.1\n[evil]", "not-an-ip", "10.0.0.1/33", "192.168.1.1; rm"} {
		spec := baseSpec
		spec.Middleware = MiddlewareSpec{
			IPAllowList: []string{bad},
		}
		if _, err := RenderApp(spec); err == nil {
			t.Errorf("expected error for bad allowlist CIDR %q, got nil", bad)
		}
	}

	// 9. Switch VerifyToken injection
	for _, bad := range badStrings {
		spec := baseSpec
		spec.Switch = &SwitchSpec{
			CandidateReleaseNumber: 2,
			CandidatePort:          8080,
			VerifyToken:            bad,
		}
		if _, err := RenderApp(spec); err == nil {
			t.Errorf("expected error for bad VerifyToken %q, got nil", bad)
		}
	}
}

func TestACMEOnEveryRouter(t *testing.T) {
	spec := AppSpec{
		AppName:       "acme-check",
		ReleaseNumber: 1,
		Port:          8080,
		Domains: []DomainSpec{
			{Domain: "acme.example.com", IsPrimary: true},
			{Domain: "www.acme.example.com", RedirectTo: "acme.example.com"},
		},
		Switch: &SwitchSpec{
			CandidateReleaseNumber: 2,
			CandidatePort:          8080,
			VerifyToken:            "test-token",
		},
	}

	data, err := RenderApp(spec)
	if err != nil {
		t.Fatalf("render app: %v", err)
	}

	var doc Dynamic
	if err := json.Unmarshal(StripHeaderComment(data), &doc); err != nil {
		t.Fatalf("unmarshal json: %v", err)
	}

	if doc.HTTP == nil || len(doc.HTTP.Routers) == 0 {
		t.Fatalf("expected routers, got none")
	}

	// Every public router has TLS with certResolver "le"; the verify router lives only on the
	// internal plain-HTTP entrypoint (DEC-33) and must never be on a public one.
	for routerName, r := range doc.HTTP.Routers {
		if routerName == "app-acme-check-verify" {
			if len(r.EntryPoints) != 1 || r.EntryPoints[0] != VerifyEntryPoint || r.TLS != nil {
				t.Errorf("verify router: entryPoints %v tls %v, want only [%s] without TLS", r.EntryPoints, r.TLS, VerifyEntryPoint)
			}
			continue
		}
		if r.TLS == nil {
			t.Errorf("router %q missing TLS configuration", routerName)
			continue
		}
		if r.TLS.CertResolver != "le" {
			t.Errorf("router %q certResolver is %q, want 'le'", routerName, r.TLS.CertResolver)
		}
	}

	// Verify verify router is present when Switch != nil
	verifyRouter, hasVerify := doc.HTTP.Routers["app-acme-check-verify"]
	if !hasVerify {
		t.Errorf("expected verify router app-acme-check-verify, not found")
	} else {
		if !strings.Contains(verifyRouter.Rule, "X-Dermaga-Verify") {
			t.Errorf("verify router rule missing X-Dermaga-Verify: %s", verifyRouter.Rule)
		}
	}

	// Render without Switch: verify router must NOT be present
	spec.Switch = nil
	dataNoSwitch, err := RenderApp(spec)
	if err != nil {
		t.Fatalf("render app without switch: %v", err)
	}
	var docNoSwitch Dynamic
	if err := json.Unmarshal(StripHeaderComment(dataNoSwitch), &docNoSwitch); err != nil {
		t.Fatalf("unmarshal json: %v", err)
	}
	if _, hasVerifyNoSwitch := docNoSwitch.HTTP.Routers["app-acme-check-verify"]; hasVerifyNoSwitch {
		t.Errorf("verify router must NOT be present when Switch is nil")
	}
}

func TestDefaultHeadersMatchVPSSetup(t *testing.T) {
	// Read reference header block from vps-setup.sh golden file
	goldenPath := filepath.Join("testdata", "vps-setup-headers.golden")
	goldenData, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("reading vps-setup-headers.golden: %v", err)
	}

	var ref struct {
		SecurityHeaders struct {
			STSSeconds              int64             `yaml:"stsSeconds"`
			STSIncludeSubdomains    bool              `yaml:"stsIncludeSubdomains"`
			ContentTypeNosniff      bool              `yaml:"contentTypeNosniff"`
			CustomFrameOptionsValue string            `yaml:"customFrameOptionsValue"`
			ReferrerPolicy          string            `yaml:"referrerPolicy"`
			CustomResponseHeaders   map[string]string `yaml:"customResponseHeaders"`
		} `yaml:"securityHeaders"`
		PerAppDefaultHeaders map[string]string `yaml:"perAppDefaultHeaders"`
	}
	if err := yaml.Unmarshal(goldenData, &ref); err != nil {
		t.Fatalf("unmarshaling vps-setup-headers.golden: %v", err)
	}

	// The defaults live in 00-global.yml as response headers (DEC-42); vps-setup.sh's stsSeconds,
	// stsIncludeSubdomains, contentTypeNosniff, frame options and referrer policy are the same
	// response headers (M8 spike: identical responses).
	data, err := RenderGlobal(GlobalSpec{})
	if err != nil {
		t.Fatalf("render global: %v", err)
	}
	var doc Dynamic
	if err := json.Unmarshal(StripHeaderComment(data), &doc); err != nil {
		t.Fatalf("unmarshal json: %v", err)
	}
	mid := doc.HTTP.Middlewares["default-headers"]
	if mid.Headers == nil {
		t.Fatalf("missing default-headers middleware")
	}
	got := mid.Headers.CustomResponseHeaders
	sts := fmt.Sprintf("max-age=%d", ref.SecurityHeaders.STSSeconds)
	if ref.SecurityHeaders.STSIncludeSubdomains {
		sts += "; includeSubDomains"
	}
	want := map[string]string{
		"Strict-Transport-Security": sts,
		"X-Frame-Options":           ref.SecurityHeaders.CustomFrameOptionsValue,
		"Referrer-Policy":           ref.SecurityHeaders.ReferrerPolicy,
	}
	if ref.SecurityHeaders.ContentTypeNosniff {
		want["X-Content-Type-Options"] = "nosniff"
	}
	for k, v := range ref.SecurityHeaders.CustomResponseHeaders {
		want[k] = v
	}
	for k, v := range ref.PerAppDefaultHeaders {
		want[k] = v
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("default headers differ from vps-setup.sh:\n got %v\nwant %v", got, want)
	}
	if rl := doc.HTTP.Middlewares["default-rate-limit"].RateLimit; rl == nil || rl.Average != 100 || rl.Burst != 200 {
		t.Errorf("default rate limit = %+v, want vps-setup.sh's 100/s burst 200", rl)
	}
	if c := doc.HTTP.Middlewares["default-compress"].Compress; c == nil {
		t.Errorf("default compress missing")
	}
}
