package traefik

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPanelRouteThroughTraefik_PNL1 runs the pinned Traefik with the files dermaga renders (static
// config, 00-global.yml, 01-panel.yml) in rootless Podman and sends requests with spoofed
// X-Forwarded-For / X-Real-Ip. Opt-in (DERMAGA_TRAEFIK_IT=1, needs podman and the pinned image):
// the ACME CA points at a closed local port, so no outside service is asked.
//
// Proves: the backend sees X-Real-Ip = Traefik's TCP peer, never the client's value (PNL-1, HOST-8);
// the panel route carries the CSP and the default headers (PNL-2); the login route answers 429 after
// its 10 a minute (PNL-2). Negative control: with trustedIPs the spoofed value reaches the backend.
func TestPanelRouteThroughTraefik_PNL1(t *testing.T) {
	if os.Getenv("DERMAGA_TRAEFIK_IT") != "1" {
		t.Skip("set DERMAGA_TRAEFIK_IT=1 to run Traefik in podman")
	}
	t.Run("no trusted proxies", func(t *testing.T) {
		got := runPanelTraefik(t, nil)
		if got.realIP == spoofIP || strings.Contains(got.xff, spoofIP) || got.realIP == "" {
			t.Fatalf("spoofed address reached the daemon: X-Real-Ip=%q X-Forwarded-For=%q", got.realIP, got.xff)
		}
		t.Logf("backend saw X-Real-Ip=%q X-Forwarded-For=%q (Traefik's peer)", got.realIP, got.xff)
		if got.csp != "default-src 'self'; script-src 'self'" || got.sts == "" {
			t.Fatalf("headers: CSP=%q STS=%q", got.csp, got.sts)
		}
		if got.loginCodes[9] != http.StatusOK || got.loginCodes[10] != http.StatusTooManyRequests {
			t.Fatalf("login rate limit, codes of 11 requests: %v", got.loginCodes)
		}
	})
	t.Run("negative control: trustedIPs", func(t *testing.T) {
		got := runPanelTraefik(t, []string{"0.0.0.0/0", "::/0"})
		if got.realIP != spoofIP {
			t.Fatalf("control: with trustedIPs the spoofed X-Real-Ip should pass, got %q", got.realIP)
		}
	})
}

const spoofIP = "198.51.100.66"

type traefikResult struct {
	realIP, xff, csp, sts string
	loginCodes            []int
}

func runPanelTraefik(t *testing.T, trusted []string) traefikResult {
	t.Helper()
	// The daemon stand-in: echoes what Traefik forwarded.
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	backend := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Seen-Real-Ip", r.Header.Get("X-Real-Ip"))
		w.Header().Set("X-Seen-Forwarded-For", r.Header.Get("X-Forwarded-For"))
		_, _ = fmt.Fprint(w, "ok")
	})}
	go func() { _ = backend.Serve(ln) }()
	t.Cleanup(func() { _ = backend.Close() })
	port := ln.Addr().(*net.TCPAddr).Port

	dir := t.TempDir()
	dyn := filepath.Join(dir, "dynamic")
	must := func(b []byte, err error) []byte {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	write := func(p string, b []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "traefik.yml"), must(RenderStatic(StaticSpec{
		ACMEStorage: "/etc/traefik/acme.json", CAServer: "https://127.0.0.1:9/dir", TrustedProxies: trusted,
	})))
	write(filepath.Join(dyn, GlobalConfigFileName()), must(RenderGlobal(GlobalSpec{})))
	write(filepath.Join(dyn, PanelFileName), must(RenderPanel(PanelSpec{
		Domain: "panel.example.com", BackendURL: fmt.Sprintf("http://host.containers.internal:%d", port),
		CSP: "default-src 'self'; script-src 'self'",
	})))

	// sniStrict refuses a handshake without a certificate for the name, so the test gives Traefik one.
	certPEM, keyPEM := selfSigned(t, "panel.example.com")
	write(filepath.Join(dyn, "certs", "panel.crt"), certPEM)
	write(filepath.Join(dyn, "certs", "panel.key"), keyPEM)
	write(filepath.Join(dyn, "99-test-cert.yml"), []byte("tls:\n  certificates:\n    - certFile: /etc/traefik/dynamic/certs/panel.crt\n      keyFile: /etc/traefik/dynamic/certs/panel.key\n"))

	name := fmt.Sprintf("dermaga-it-traefik-%d", time.Now().UnixNano())
	run := exec.Command("podman", "run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::443",
		"-v", dir+"/traefik.yml:/etc/traefik/traefik.yml:ro,Z", "-v", dyn+":/etc/traefik/dynamic:ro,Z", Image)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("podman run: %v\n%s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("podman", "rm", "-f", name).Run() })
	out, err := exec.Command("podman", "port", name, "443/tcp").Output()
	if err != nil {
		t.Fatalf("podman port: %v", err)
	}
	addr := strings.TrimSpace(strings.Split(string(out), "\n")[0])

	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "panel.example.com"}, // the test certificate below
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
	}}
	req := func(method, path string) (*http.Response, error) {
		r, _ := http.NewRequest(method, "https://panel.example.com"+path, nil)
		r.Header.Set("X-Forwarded-For", spoofIP)
		r.Header.Set("X-Real-Ip", spoofIP)
		return client.Do(r)
	}
	var res traefikResult
	deadline := time.Now().Add(30 * time.Second)
	for {
		resp, err := req(http.MethodGet, "/")
		if err == nil && resp.StatusCode == http.StatusOK {
			res.realIP, res.xff = resp.Header.Get("X-Seen-Real-Ip"), resp.Header.Get("X-Seen-Forwarded-For")
			res.csp, res.sts = resp.Header.Get("Content-Security-Policy"), resp.Header.Get("Strict-Transport-Security")
			_ = resp.Body.Close()
			break
		}
		if resp != nil {
			_ = resp.Body.Close()
		}
		if time.Now().After(deadline) {
			logs, _ := exec.Command("podman", "logs", name).CombinedOutput()
			t.Fatalf("Traefik never routed the panel (last: %v)\n%s", err, logs)
		}
		time.Sleep(500 * time.Millisecond)
	}
	for range 11 {
		resp, err := req(http.MethodPost, "/api/auth/login")
		if err != nil {
			t.Fatal(err)
		}
		res.loginCodes = append(res.loginCodes, resp.StatusCode)
		_ = resp.Body.Close()
	}
	return res
}

func selfSigned(t *testing.T, host string) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})
}
