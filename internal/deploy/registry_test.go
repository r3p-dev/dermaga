package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestParseImageRef(t *testing.T) {
	p, err := ParseImageRef("nginx:1.27-alpine")
	if err != nil {
		t.Fatalf("ParseImageRef: %v", err)
	}
	if p.Normalized != "docker.io/library/nginx:1.27-alpine" || p.RegistryHost != "registry-1.docker.io" {
		t.Fatalf("unexpected normalized: %+v", p)
	}

	p2, err := ParseImageRef("ghcr.io/org/osrm:v5.27")
	if err != nil {
		t.Fatalf("ParseImageRef(ghcr): %v", err)
	}
	if p2.Normalized != "ghcr.io/org/osrm:v5.27" || p2.RegistryHost != "ghcr.io" || p2.Repository != "org/osrm" {
		t.Fatalf("unexpected ghcr parsed: %+v", p2)
	}

	for _, bad := range []string{
		"",
		"nginx",
		"ghcr.io/org/app",
		"nginx@sha512:abc",
		"nginx@sha256:short",
		"localhost:5000/app:v1",
		"https://ghcr.io/org/app:v1",
		"nginx:1.27;rm -rf /",
	} {
		if _, err := ParseImageRef(bad); err == nil {
			t.Errorf("expected ParseImageRef(%q) to fail", bad)
		}
	}
}

func TestRegistryClient_DockerHubIndexAndTokenFlow(t *testing.T) {
	cfgBytes := []byte(`{"config":{"ExposedPorts":{"8080/tcp":{}}}}`)
	cfgSum := sha256.Sum256(cfgBytes)
	cfgDigest := "sha256:" + hex.EncodeToString(cfgSum[:])

	singleManifest := fmt.Sprintf(`{"schemaVersion":2,"config":{"digest":%q}}`, cfgDigest)
	singleSum := sha256.Sum256([]byte(singleManifest))
	singleDigest := "sha256:" + hex.EncodeToString(singleSum[:])

	indexManifest := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"digest":%q,"platform":{"os":"linux","architecture":%q}}]}`,
		singleDigest, runtime.GOARCH)
	indexSum := sha256.Sum256([]byte(indexManifest))
	indexDigest := "sha256:" + hex.EncodeToString(indexSum[:])

	var authSrv, regSrv *httptest.Server

	authSrv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "tok-123"})
	}))
	defer authSrv.Close()

	regSrv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-123" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="registry.docker.io",scope="repository:library/caddy:pull"`, authSrv.URL))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v2/library/caddy/manifests/2.9.1":
			w.Header().Set("Docker-Content-Digest", indexDigest)
			_, _ = w.Write([]byte(indexManifest))
		case "/v2/library/caddy/manifests/" + singleDigest:
			w.Header().Set("Docker-Content-Digest", singleDigest)
			_, _ = w.Write([]byte(singleManifest))
		case "/v2/library/caddy/blobs/" + cfgDigest:
			_, _ = w.Write(cfgBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer regSrv.Close()

	// Trust both TLS test servers using a combined transport that delegates by host.
	client := &RegistryClient{
		transport: multiTLSServerTransport{
			strings.TrimPrefix(regSrv.URL, "https://"):  regSrv.Client().Transport,
			strings.TrimPrefix(authSrv.URL, "https://"): authSrv.Client().Transport,
		},
		hostOverride: map[string]string{
			"registry-1.docker.io": strings.TrimPrefix(regSrv.URL, "https://"),
		},
	}

	res, err := client.InspectImage(context.Background(), "caddy:2.9.1")
	if err != nil {
		t.Fatalf("InspectImage: %v", err)
	}
	if res.Digest != indexDigest {
		t.Fatalf("digest = %q, want %q", res.Digest, indexDigest)
	}
	if res.SuggestedPort != 8080 {
		t.Fatalf("suggested_port = %d, want 8080", res.SuggestedPort)
	}
}

func TestRegistryClient_SingleArchManifest(t *testing.T) {
	cfgBytes := []byte(`{"config":{"ExposedPorts":{"3000/tcp":{}}}}`)
	cfgSum := sha256.Sum256(cfgBytes)
	cfgDigest := "sha256:" + hex.EncodeToString(cfgSum[:])
	manifest := fmt.Sprintf(`{"schemaVersion":2,"config":{"digest":%q}}`, cfgDigest)
	mSum := sha256.Sum256([]byte(manifest))
	mDigest := "sha256:" + hex.EncodeToString(mSum[:])

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/org/app/manifests/v1":
			w.Header().Set("Docker-Content-Digest", mDigest)
			_, _ = w.Write([]byte(manifest))
		case "/v2/org/app/blobs/" + cfgDigest:
			_, _ = w.Write(cfgBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := &RegistryClient{
		transport: srv.Client().Transport,
		hostOverride: map[string]string{
			"ghcr.io": strings.TrimPrefix(srv.URL, "https://"),
		},
	}

	res, err := client.InspectImage(context.Background(), "ghcr.io/org/app:v1")
	if err != nil {
		t.Fatalf("InspectImage: %v", err)
	}
	if res.Digest != mDigest || res.SuggestedPort != 3000 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestRegistryClient_ErrorMappingAndSecurityGuards(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   string
	}{
		{"401", http.StatusUnauthorized, "authentication required"},
		{"404", http.StatusNotFound, "not found"},
		{"429", http.StatusTooManyRequests, "rate limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte("SECRET_RAW_REGISTRY_BODY"))
			}))
			defer srv.Close()
			c := &RegistryClient{
				transport:    srv.Client().Transport,
				hostOverride: map[string]string{"ghcr.io": strings.TrimPrefix(srv.URL, "https://")},
			}
			_, err := c.InspectImage(context.Background(), "ghcr.io/org/app:v1")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err=%v, want containing %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "SECRET_RAW_REGISTRY_BODY") {
				t.Fatalf("error echoed raw registry body: %v", err)
			}
		})
	}

	t.Run("http_redirect_refused", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://evil.example.com/manifest", http.StatusFound)
		}))
		defer srv.Close()
		c := &RegistryClient{
			transport:    srv.Client().Transport,
			hostOverride: map[string]string{"ghcr.io": strings.TrimPrefix(srv.URL, "https://")},
		}
		_, err := c.InspectImage(context.Background(), "ghcr.io/org/app:v1")
		if err == nil || !strings.Contains(err.Error(), "non-HTTPS") {
			t.Fatalf("expected non-HTTPS redirect refusal, got %v", err)
		}
	})

	t.Run("oversized_manifest_refused", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("a", 64))
			_, _ = w.Write(make([]byte, maxManifestBytes+10))
		}))
		defer srv.Close()
		c := &RegistryClient{
			transport:    srv.Client().Transport,
			hostOverride: map[string]string{"ghcr.io": strings.TrimPrefix(srv.URL, "https://")},
		}
		_, err := c.InspectImage(context.Background(), "ghcr.io/org/app:v1")
		if err == nil || !strings.Contains(err.Error(), "limit") {
			t.Fatalf("expected size limit refusal, got %v", err)
		}
	})

	t.Run("cross_host_redirect_drops_auth", func(t *testing.T) {
		var sawAuth bool
		targetSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				sawAuth = true
			}
			w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("b", 64))
			_, _ = w.Write([]byte(`{}`))
		}))
		defer targetSrv.Close()

		var authSrv, regSrv *httptest.Server
		authSrv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"token":"secret-tok"}`))
		}))
		defer authSrv.Close()

		regSrv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token"`, authSrv.URL))
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, targetSrv.URL+"/v2/org/app/manifests/v1", http.StatusFound)
		}))
		defer regSrv.Close()

		c := &RegistryClient{
			transport: multiTLSServerTransport{
				strings.TrimPrefix(regSrv.URL, "https://"):    regSrv.Client().Transport,
				strings.TrimPrefix(authSrv.URL, "https://"):   authSrv.Client().Transport,
				strings.TrimPrefix(targetSrv.URL, "https://"): targetSrv.Client().Transport,
			},
			hostOverride: map[string]string{"ghcr.io": strings.TrimPrefix(regSrv.URL, "https://")},
		}
		if _, err := c.InspectImage(context.Background(), "ghcr.io/org/app:v1"); err != nil {
			t.Fatalf("InspectImage: %v", err)
		}
		if sawAuth {
			t.Fatal("Authorization header was leaked to redirect target host")
		}
	})
}

type multiTLSServerTransport map[string]http.RoundTripper

func (m multiTLSServerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if rt, ok := m[req.URL.Host]; ok {
		return rt.RoundTrip(req)
	}
	return nil, fmt.Errorf("unexpected host %q in test", req.URL.Host)
}
