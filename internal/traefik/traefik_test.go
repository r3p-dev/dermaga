package traefik

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "update golden files")

func TestTraefikGolden(t *testing.T) {
	testdataDir := filepath.Join("testdata")
	if err := os.MkdirAll(testdataDir, 0755); err != nil {
		t.Fatalf("creating testdata dir: %v", err)
	}

	// 1. Static Config Golden Test
	t.Run("static-config", func(t *testing.T) {
		spec := StaticSpec{
			ACMEEmail:      "admin@example.com",
			ACMEStaging:    false,
			AccessLog:      true,
			TrustedProxies: []string{"173.245.48.0/20", "103.21.244.0/22"},
		}
		got, err := RenderStatic(spec)
		if err != nil {
			t.Fatalf("render static: %v", err)
		}
		compareGolden(t, testdataDir, "static-config", got)
	})

	// 2. Global Dynamic Config Golden Test
	t.Run("global-dynamic", func(t *testing.T) {
		spec := GlobalSpec{TrustedProxies: []string{"173.245.48.0/20"}}
		got, err := RenderGlobal(spec)
		if err != nil {
			t.Fatalf("render global: %v", err)
		}
		compareGolden(t, testdataDir, "global-dynamic", got)
	})
	// Defaults changed in Settings -> Defaults, with the verify router of a defaults change.
	t.Run("global-custom-verify", func(t *testing.T) {
		got, err := RenderGlobal(GlobalSpec{
			Headers:      []Header{{Name: "X-Frame-Options", Value: "DENY"}, {Name: "Server", Value: ""}},
			RateLimitOff: true,
			VerifyToken:  "global-token-1",
		})
		if err != nil {
			t.Fatalf("render global: %v", err)
		}
		compareGolden(t, testdataDir, "global-custom-verify", got)
	})

	// 3. App Dynamic Config Golden Tests
	appCases := map[string]AppSpec{
		"minimal": {
			AppName:       "portfolio",
			ReleaseNumber: 1,
			Port:          8080,
			Domains: []DomainSpec{
				{Domain: "portfolio.example.com", IsPrimary: true},
			},
		},
		"middleware-toggles": {
			AppName:       "blog",
			ReleaseNumber: 2,
			Port:          3000,
			Domains: []DomainSpec{
				{Domain: "blog.example.com", IsPrimary: true},
			},
			Middleware: MiddlewareSpec{
				Compress: true,
				RateLimit: &RateLimitSpec{
					Average: 50,
					Burst:   100,
				},
			},
		},
		"aliases-www": {
			AppName:       "landing",
			ReleaseNumber: 1,
			Port:          80,
			Domains: []DomainSpec{
				{Domain: "landing.com", IsPrimary: true},
				{Domain: "landing.net"},
				{Domain: "www.landing.com", RedirectTo: "landing.com"},
				{Domain: "www.landing.net", RedirectTo: "landing.com"},
			},
		},
		"path-prefix": {
			AppName:       "api-service",
			ReleaseNumber: 3,
			Port:          8080,
			Domains: []DomainSpec{
				{Domain: "example.com", IsPrimary: true, PathPrefix: "/api/v1", StripPrefix: true},
			},
		},
		"path-prefix-no-strip": {
			AppName:       "docs-service",
			ReleaseNumber: 1,
			Port:          4000,
			Domains: []DomainSpec{
				{Domain: "example.com", IsPrimary: true, PathPrefix: "/docs", StripPrefix: false},
			},
		},
		"basic-auth": {
			AppName:       "internal-portal",
			ReleaseNumber: 1,
			Port:          8080,
			Domains: []DomainSpec{
				{Domain: "portal.example.com", IsPrimary: true},
			},
			Middleware: MiddlewareSpec{
				BasicAuth: []BasicAuthUser{
					{Username: "admin", Hash: "$2a$10$mip4oyvC1HpMevKOZl8OL.HH2EV2Brq6pga/CUOIUZ62TMxii4ZEm"},
					{Username: "operator", Hash: "$2a$10$mip4oyvC1HpMevKOZl8OL.HH2EV2Brq6pga/CUOIUZ62TMxii4ZEm"},
				},
			},
		},
		"allowlist": {
			AppName:       "secure-admin",
			ReleaseNumber: 1,
			Port:          8443,
			Domains: []DomainSpec{
				{Domain: "admin.example.com", IsPrimary: true},
			},
			Middleware: MiddlewareSpec{
				IPAllowList: []string{"192.168.1.0/24", "10.0.0.1/32"},
			},
		},
		"body-size": {
			AppName:       "uploader",
			ReleaseNumber: 1,
			Port:          9000,
			Domains: []DomainSpec{
				{Domain: "upload.example.com", IsPrimary: true},
			},
			Middleware: MiddlewareSpec{
				MaxRequestBodyBytes: 10485760, // 10 MiB
			},
		},
		"custom-removed-headers": {
			AppName:       "custom-headers-app",
			ReleaseNumber: 1,
			Port:          8080,
			Domains: []DomainSpec{
				{Domain: "headers.example.com", IsPrimary: true},
			},
			Headers: HeaderSpec{Own: true, List: []Header{
				{Name: "X-Custom-Header", Value: "custom-value-123"},
				{Name: "Content-Security-Policy", Value: "default-src 'self'"},
				{Name: "Server", Value: ""}, // removed from responses
			}},
		},
		"switch-verify": {
			AppName:       "web-app",
			ReleaseNumber: 1,
			Port:          8080,
			Domains: []DomainSpec{
				{Domain: "webapp.example.com", IsPrimary: true},
			},
			Switch: &SwitchSpec{
				CandidateReleaseNumber: 2,
				CandidatePort:          8080,
				VerifyToken:            "test-switch-verify-token-999",
			},
		},
		// DEC-43: every middleware at once, in the chain order headers -> allowlist -> rate limit ->
		// basic auth -> buffering -> compress -> strip prefix; server defaults by reference.
		"full-chain": {
			AppName:       "everything",
			ReleaseNumber: 2,
			Port:          8080,
			Domains:       []DomainSpec{{Domain: "all.example.com", IsPrimary: true, PathPrefix: "/app", StripPrefix: true}},
			Middleware: MiddlewareSpec{
				Compress:            true,
				DefaultRateLimit:    true,
				BasicAuth:           []BasicAuthUser{{Username: "alice", Hash: "$2a$05$mip4oyvC1HpMevKOZl8OL.HH2EV2Brq6pga/CUOIUZ62TMxii4ZEm"}},
				IPAllowList:         []string{"203.0.113.0/24"},
				MaxRequestBodyBytes: 32 << 20,
			},
		},
		// Own headers, all turned off: no headers middleware at all.
		"headers-off": {
			AppName:       "bare",
			ReleaseNumber: 1,
			Port:          8080,
			Domains:       []DomainSpec{{Domain: "bare.example.com", IsPrimary: true}},
			Headers:       HeaderSpec{Own: true},
		},
		// DEC-38: pending domains get no router; the pending primary still names the verify router.
		"pending-domains": {
			AppName:       "shop",
			ReleaseNumber: 3,
			Port:          3000,
			Domains: []DomainSpec{
				{Domain: "shop.example.com", IsPrimary: true, Pending: true},
				{Domain: "store.example.com"},
				{Domain: "new.example.com", Pending: true},
				{Domain: "www.shop.example.com", RedirectTo: "shop.example.com", Pending: true},
			},
			Switch: &SwitchSpec{
				CandidateReleaseNumber: 4,
				CandidatePort:          3000,
				VerifyToken:            "pending-token",
			},
		},
	}

	for name, spec := range appCases {
		t.Run(name, func(t *testing.T) {
			got, err := RenderApp(spec)
			if err != nil {
				t.Fatalf("render app: %v", err)
			}
			compareGolden(t, testdataDir, name, got)
		})
	}
}

func compareGolden(t *testing.T, dir, name string, got []byte) {
	t.Helper()
	goldenFile := filepath.Join(dir, name+".golden")
	if *update {
		if err := os.WriteFile(goldenFile, got, 0644); err != nil {
			t.Fatalf("writing golden file: %v", err)
		}
	}

	want, err := os.ReadFile(goldenFile)
	if err != nil {
		t.Fatalf("reading golden file %q: %v (run with -update to generate)", goldenFile, err)
	}

	if string(got) != string(want) {
		t.Errorf("mismatch in golden test %s:\n--- Got:\n%s\n--- Want:\n%s", name, string(got), string(want))
	}
}

// TestLiveRelease_DEP10 reads the live release and a leftover verify router back from a route file.
func TestLiveRelease_DEP10(t *testing.T) {
	spec := AppSpec{AppName: "shop", ReleaseNumber: 12, Port: 8080, Domains: []DomainSpec{{Domain: "shop.example.com", IsPrimary: true}}}
	plain, err := RenderApp(spec)
	if err != nil {
		t.Fatalf("RenderApp: %v", err)
	}
	if rel, verify, ok := LiveRelease(plain, "shop"); !ok || rel != 12 || verify {
		t.Fatalf("plain route: rel=%d verify=%v ok=%v", rel, verify, ok)
	}
	spec.Switch = &SwitchSpec{CandidateReleaseNumber: 13, CandidatePort: 8080, VerifyToken: "tok-abc-123"}
	switching, err := RenderApp(spec)
	if err != nil {
		t.Fatalf("RenderApp switch: %v", err)
	}
	if rel, verify, ok := LiveRelease(switching, "shop"); !ok || rel != 12 || !verify {
		t.Fatalf("switch route: rel=%d verify=%v ok=%v", rel, verify, ok)
	}
	// Negative controls: another app's name, and content that is not a route file.
	if _, _, ok := LiveRelease(plain, "shopx"); ok {
		t.Fatalf("a different app name must not parse")
	}
	if _, _, ok := LiveRelease([]byte("# managed by dermaga; app=shop\nnot json"), "shop"); ok {
		t.Fatalf("garbage must not parse")
	}
}

// TestStripPrefixOncePerPrefix: the path prefix is app-wide, so several domains carrying it give
// one stripPrefix entry, not one per domain.
func TestStripPrefixOncePerPrefix(t *testing.T) {
	data, err := RenderApp(AppSpec{AppName: "blog", ReleaseNumber: 1, Port: 80, Domains: []DomainSpec{
		{Domain: "a.example.com", IsPrimary: true, PathPrefix: "/blog", StripPrefix: true},
		{Domain: "b.example.com", PathPrefix: "/blog", StripPrefix: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), `"/blog"`); n != 1 {
		t.Fatalf("want the prefix once in stripPrefix, found %d times:\n%s", n, data)
	}
}
