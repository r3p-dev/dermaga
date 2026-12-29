package doctor

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/auth"
	"dermaga/internal/crypto"
	"dermaga/internal/github"
	"dermaga/internal/host"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

// healthyHost answers every command the way a healthy Debian 13 server does.
func healthyHost(overrides map[string]string) *host.FakeHost {
	fh := host.NewFakeHost()
	_ = fh.WriteFileAtomic("/var/lib/systemd/linger/server", nil, 0644)
	_ = fh.WriteFileAtomic("/etc/subuid", []byte("debian:100000:65536\nserver:165536:65536\n"), 0644)
	_ = fh.WriteFileAtomic("/etc/subgid", []byte("server:165536:65536\n"), 0644)
	_ = fh.WriteFileAtomic("/proc/meminfo", []byte("MemTotal: 4000000 kB\nMemFree: 100 kB\nMemAvailable: 2000000 kB\n"), 0444)
	answers := map[string]string{
		"systemctl is-active nftables.service":                                        "active\n",
		"systemctl is-active fail2ban.service":                                        "active\n",
		"systemctl is-active apt-daily-upgrade.timer":                                 "active\n",
		"systemctl --user is-active traefik-http.socket traefik-https.socket":         "active\nactive\n",
		"podman version --format {{.Client.Version}}":                                 "5.4.2\n",
		"systemctl --user is-active traefik.service":                                  "active\n",
		"systemctl show -P ActiveState network-online.target":                         "active\n",
		"systemctl show -P ActiveEnterTimestampMonotonic network-online.target":       "3045123\n",
		"timedatectl show -P NTPSynchronized":                                         "yes\n",
		"df --output=pcent /home/server":                                              "Use%\n 12%\n",
		"podman inspect " + quadlet.TraefikContainerName + " --format {{.ImageName}}": traefik.Image + "\n",
	}
	for k, v := range overrides {
		answers[k] = v
	}
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		return []byte(answers[name+" "+strings.Join(args, " ")]), nil
	}
	return fh
}

func statusByName(results []Result) map[string]Status {
	m := map[string]Status{}
	for _, r := range results {
		m[r.Name] = r.Status
	}
	return m
}

func TestDoctorHealthyHost(t *testing.T) {
	results := Checker{Host: healthyHost(nil), User: "server", Home: "/home/server"}.Run(context.Background())
	if Failed(results) {
		t.Fatalf("healthy host reported failures:\n%s", Print(results))
	}
	for _, r := range results {
		if r.Status != OK {
			t.Errorf("%s: %s %s", r.Name, r.Status, r.Detail)
		}
	}
}

// DOC-1: each failure is detected and comes with a fix hint.
func TestDoctorDetectsEachProblem(t *testing.T) {
	cases := map[string]struct {
		overrides map[string]string
		prepare   func(*host.FakeHost)
		check     string
		want      Status
	}{
		"no linger":        {prepare: func(f *host.FakeHost) { _ = f.Remove("/var/lib/systemd/linger/server") }, check: "lingering", want: Fail},
		"small subuid":     {prepare: func(f *host.FakeHost) { _ = f.WriteFileAtomic("/etc/subuid", []byte("server:100000:1000\n"), 0644) }, check: "subuids", want: Fail},
		"missing subgid":   {prepare: func(f *host.FakeHost) { _ = f.Remove("/etc/subgid") }, check: "subgids", want: Fail},
		"socket down":      {overrides: map[string]string{"systemctl --user is-active traefik-http.socket traefik-https.socket": "active\nfailed\n"}, check: "sockets", want: Fail},
		"old podman":       {overrides: map[string]string{"podman version --format {{.Client.Version}}": "4.9.3\n"}, check: "podman", want: Fail},
		"traefik down":     {overrides: map[string]string{"systemctl --user is-active traefik.service": "activating\n"}, check: "traefik", want: Fail},
		"slow network":     {overrides: map[string]string{"systemctl show -P ActiveEnterTimestampMonotonic network-online.target": "91000000\n"}, check: "network-online", want: Warn},
		"network inactive": {overrides: map[string]string{"systemctl show -P ActiveState network-online.target": "inactive\n"}, check: "network-online", want: Warn},
		"clock":            {overrides: map[string]string{"timedatectl show -P NTPSynchronized": "no\n"}, check: "clock", want: Fail},
		"disk 90":          {overrides: map[string]string{"df --output=pcent /home/server": "Use%\n 90%\n"}, check: "disk", want: Warn},
		"disk 96":          {overrides: map[string]string{"df --output=pcent /home/server": "Use%\n 96%\n"}, check: "disk", want: Fail},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fh := healthyHost(tc.overrides)
			if tc.prepare != nil {
				tc.prepare(fh)
			}
			results := Checker{Host: fh, User: "server", Home: "/home/server"}.Run(context.Background())
			if got := statusByName(results)[tc.check]; got != tc.want {
				t.Errorf("%s = %s, want %s\n%s", tc.check, got, tc.want, Print(results))
			}
			for _, r := range results {
				if r.Status != OK && r.Fix == "" {
					t.Errorf("%s has no fix hint", r.Name)
				}
			}
		})
	}
}

func TestDoctor_TraefikDownMissingImageMentionsPull(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	_ = st.SetSetting(ctx, traefik.SettingPullError, "dial tcp: i/o timeout")
	_ = st.SetSetting(ctx, traefik.SettingPullNextRetry, "2026-12-08T10:05:00Z")

	fh := healthyHost(map[string]string{
		"systemctl --user is-active traefik.service":                                  "inactive\n",
		"podman inspect " + quadlet.TraefikContainerName + " --format {{.ImageName}}": "",
	})
	origMock := fh.CommandMock
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "podman" && len(args) >= 2 && args[0] == "image" && args[1] == "exists" {
			return nil, errors.New("exit status 1")
		}
		if origMock != nil {
			return origMock(name, args...)
		}
		return nil, nil
	}
	results := Checker{Host: fh, Store: st, User: "server", Home: "/home/server"}.Run(ctx)
	var foundTraefik, foundImage bool
	for _, r := range results {
		if r.Name == "traefik" {
			foundTraefik = true
			if r.Status != Fail || !strings.Contains(r.Detail, "Traefik image pull failed: dial tcp: i/o timeout. Retrying at 2026-12-08T10:05:00Z") || !strings.Contains(r.Detail, "dermaga reconcile") {
				t.Fatalf("unexpected traefik result: %+v", r)
			}
		}
		if r.Name == "traefik image" {
			foundImage = true
			if r.Status != Warn || !strings.Contains(r.Detail, "Retrying at 2026-12-08T10:05:00Z") || strings.Contains(r.Detail, "still runs ,") {
				t.Fatalf("unexpected traefik image result: %+v", r)
			}
		}
	}
	if !foundTraefik || !foundImage {
		t.Fatalf("missing results: traefik=%v traefikImage=%v", foundTraefik, foundImage)
	}
}

func TestOlderThan(t *testing.T) {
	for _, c := range []struct {
		v    string
		want bool
	}{{"5.4.2", false}, {"5.4.1", true}, {"5.10.0", false}, {"6.0.0-rc1", false}, {"4.9.3", true}, {"5.4", true}} {
		if got := olderThan(c.v, "5.4.2"); got != c.want {
			t.Errorf("olderThan(%q) = %v", c.v, got)
		}
	}
}

func TestDoctorTOTPWarning_DOC2(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "doc.db"))
	if err != nil {
		t.Fatalf("store.Open failed: %v", err)
	}
	defer st.Close()

	c := Checker{Host: healthyHost(nil), Store: st, User: "server", Home: "/home/server"}

	if got := statusByName(c.Run(ctx))["totp"]; got != Warn {
		t.Fatalf("uninitialized totp status = %s, want warn", got)
	}

	if err := auth.SetAdminPassword(ctx, st, "panel", "correct-horse-battery"); err != nil {
		t.Fatalf("SetAdminPassword failed: %v", err)
	}
	if got := statusByName(c.Run(ctx))["totp"]; got != Warn {
		t.Fatalf("disabled totp status = %s, want warn", got)
	}

	if err := st.SetSetting(ctx, auth.SettingTOTPEnabled, "true"); err != nil {
		t.Fatalf("SetSetting failed: %v", err)
	}
	if got := statusByName(c.Run(ctx))["totp"]; got != OK {
		t.Fatalf("enabled totp status = %s, want ok", got)
	}
}

// DEC-44: the test-only DNS resolver is reported while dermaga.service sets it.
func TestDoctorDNSResolverOverride_DEC44(t *testing.T) {
	results := Checker{Host: healthyHost(map[string]string{
		"systemctl --user show dermaga.service -p Environment --value": "HOME=/home/server DERMAGA_DNS_RESOLVER=127.0.0.1:8053\n",
	}), User: "server", Home: "/home/server"}.Run(context.Background())
	if got := statusByName(results)["dns resolver"]; got != Warn {
		t.Fatalf("dns resolver = %s, want warn", got)
	}
	if got := statusByName(Checker{Host: healthyHost(nil), User: "server", Home: "/home/server"}.Run(context.Background()))["dns resolver"]; got != OK {
		t.Fatalf("negative control: without the variable it is ok, got %s", got)
	}
}

// The test-only release source is reported while dermaga.service sets it, like DEC-44.
func TestDoctorReleaseSourceOverride(t *testing.T) {
	results := Checker{Host: healthyHost(map[string]string{
		"systemctl --user show dermaga.service -p Environment --value": "HOME=/home/server DERMAGA_RELEASES_URL=http://127.0.0.1:8089/releases\n",
	}), User: "server", Home: "/home/server"}.Run(context.Background())
	if got := statusByName(results)["release source"]; got != Warn {
		t.Fatalf("release source = %s, want warn", got)
	}
	if got := statusByName(Checker{Host: healthyHost(nil), User: "server", Home: "/home/server"}.Run(context.Background()))["release source"]; got != OK {
		t.Fatalf("negative control: without the variable it is ok, got %s", got)
	}
}

// TLS-4: a certificate with less than 1/6 of its lifetime left is a warning; a fresh one is not.
func TestDoctorCertificates_TLS4(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "doc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.CreateApp(ctx, &store.App{ID: "app_1", Name: "web", RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none"})
	_ = st.CreateDomain(ctx, &store.Domain{ID: "dom_1", AppID: "app_1", Domain: "web.example.com", IsPrimary: true})
	now := time.Now()
	for _, tc := range []struct {
		notBefore time.Time
		want      Status
	}{
		{now.Add(-85 * 24 * time.Hour), Warn}, // 5 of 90 days left
		{now.Add(-10 * 24 * time.Hour), OK},
	} {
		fh := healthyHost(nil)
		_ = fh.WriteFileAtomic("/home/server/.local/share/dermaga/traefik/acme.json", acmeWithCert(t, "web.example.com", tc.notBefore, tc.notBefore.Add(90*24*time.Hour)), 0600)
		if got := statusByName(Checker{Host: fh, Store: st, User: "server", Home: "/home/server"}.Run(ctx))["certificates"]; got != tc.want {
			t.Errorf("certificate issued %s: status %s, want %s", tc.notBefore.Format(time.DateOnly), got, tc.want)
		}
	}
}

// TLS-4: a failed renewal is a certificates warning while the certificate is still valid, and not a
// "traefik file provider" failure (M10 open item: the M8 test domain's renewal error showed up there).
func TestDoctorRenewalErrorIsACertificateWarning_TLS4(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "doc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.CreateApp(ctx, &store.App{ID: "app_1", Name: "web", RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none"})
	_ = st.CreateDomain(ctx, &store.Domain{ID: "dom_1", AppID: "app_1", Domain: "web.example.com", IsPrimary: true})
	renewal := `{"level":"error","providerName":"le.acme","error":"acme: error: 400 :: urn:ietf:params:acme:error:connection :: dial tcp 1.2.3.4:80: connect: connection refused","time":"2026-12-02T10:00:00Z","message":"Error renewing ACME certificate: {web.example.com []}"}` + "\n"
	notBefore := time.Now().Add(-65 * 24 * time.Hour) // 25 of 90 days left: Traefik renews, doctor's expiry warning not yet due
	for _, tc := range []struct {
		log      string
		cert     Status
		provider Status
	}{
		{renewal, Warn, OK},
		{"", OK, OK}, // negative control: no renewal error, no warning
		{`{"level":"error","providerName":"file","error":"yaml: invalid","message":"Error occurred during watcher callback"}` + "\n", OK, Fail},
	} {
		fh := healthyHost(map[string]string{"journalctl --user -u traefik.service -n 50 --no-pager --output=cat": tc.log})
		_ = fh.WriteFileAtomic("/home/server/.local/share/dermaga/traefik/acme.json", acmeWithCert(t, "web.example.com", notBefore, notBefore.Add(90*24*time.Hour)), 0600)
		results := Checker{Host: fh, Store: st, User: "server", Home: "/home/server"}.RunLocal(ctx)
		got := statusByName(results)
		if got["certificates"] != tc.cert || got["traefik file provider"] != tc.provider {
			t.Errorf("log %.60q: certificates %s (want %s), file provider %s (want %s)", tc.log, got["certificates"], tc.cert, got["traefik file provider"], tc.provider)
		}
		for _, r := range results {
			if r.Name == "certificates" && tc.cert == Warn && !strings.Contains(r.Detail, "web.example.com") {
				t.Errorf("the warning must name the domain: %q", r.Detail)
			}
		}
	}
}

// DEC-44: `dermaga doctor` runs as a CLI without the daemon's drop-in, so it must take the test resolver from
// dermaga.service like the daemon does; with the system resolver it reported a false "domains dns" failure on
// dermaga-vm (M9 and M10 runs).
func TestDoctorCLIUsesTheDaemonsResolver_DEC44(t *testing.T) {
	t.Setenv(access.ResolverEnv, "")
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "doc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.SetSetting(ctx, "ssh_address", "203.0.113.10")
	_ = st.SetSetting(ctx, access.SettingPanelDomain, "probe.dermaga.test") // the panel domain is checked too (INST-13)
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	got := make(chan bool, 1)
	go func() {
		buf := make([]byte, 512)
		n, _, err := pc.ReadFrom(buf)
		got <- err == nil && strings.Contains(string(buf[:n]), "probe")
	}()
	fh := healthyHost(map[string]string{
		"systemctl --user show dermaga.service -p Environment --value": "HOME=/home/server " + access.ResolverEnv + "=" + pc.LocalAddr().String() + "\n",
	})
	runCtx, cancel := context.WithTimeout(ctx, time.Second) // the listener never answers
	defer cancel()
	_ = Checker{Host: fh, Store: st, User: "server", Home: "/home/server"}.Run(runCtx)
	select {
	case ok := <-got:
		if !ok {
			t.Fatal("the query did not reach the daemon's DNS server")
		}
	case <-time.After(time.Second):
		t.Fatal("no query reached the daemon's DNS server: doctor used the system resolver")
	}
}

// DEC-44 (M11): the test-only certificate authority is reported while dermaga.service sets it.
func TestDoctorACMECAOverride_DEC44(t *testing.T) {
	results := Checker{Host: healthyHost(map[string]string{
		"systemctl --user show dermaga.service -p Environment --value": "HOME=/home/server " + traefik.ACMECAEnv + "=https://pebble:14000/dir\n",
	}), User: "server", Home: "/home/server"}.Run(context.Background())
	if got := statusByName(results)["acme ca"]; got != Warn {
		t.Fatalf("acme ca = %s, want warn", got)
	}
	if got := statusByName(Checker{Host: healthyHost(nil), User: "server", Home: "/home/server"}.Run(context.Background()))["acme ca"]; got != OK {
		t.Fatalf("negative control: without the variable it is ok, got %s", got)
	}
}

// REL-11 (owner review, M11): Traefik still running an image other than the pinned one (a failed or
// interrupted pull) is a warning; a foreign Traefik (before a migration's cutover) is not judged.
func TestDoctorTraefikImage_REL11(t *testing.T) {
	_, pinned, _ := strings.Cut(traefik.Image, "@")
	old := "docker.io/library/traefik@sha256:aa942a00bce033c909bf1f7e861d93761be4b31a035f10d2410d33e38a8f41cf"
	check := func(running string, foreign bool) Status {
		fh := healthyHost(map[string]string{"podman inspect traefik --format {{.ImageName}}": running + "\n"})
		if foreign {
			_ = fh.WriteFileAtomic("/home/server/.config/containers/systemd/traefik.container", []byte("# Managed by vps-setup.sh\n"), 0644)
		}
		return statusByName(Checker{Host: fh, User: "server", Home: "/home/server"}.RunLocal(context.Background()))["traefik image"]
	}
	if got := check(old, false); got != Warn {
		t.Errorf("old image: %s, want warn", got)
	}
	if got := check("docker.io/library/traefik@"+pinned, false); got != OK {
		t.Errorf("pinned image: %s, want ok", got)
	}
	if got := check(old, true); got != OK {
		t.Errorf("foreign Traefik: %s, want ok (not judged)", got)
	}
}

// TLS-4 (owner review, M11): the renewal warning clears once a later renewal succeeded (the certificate in
// acme.json is newer than the error), and an error of the ACME resolver itself still shows.
func TestDoctorRenewalClearsAndResolverErrorShows_TLS4(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "doc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.CreateApp(ctx, &store.App{ID: "app_1", Name: "web", RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none"})
	_ = st.CreateDomain(ctx, &store.Domain{ID: "dom_1", AppID: "app_1", Domain: "web.example.com", IsPrimary: true})
	errAt := time.Now().Add(-48 * time.Hour)
	renewal := fmt.Sprintf(`{"level":"error","providerName":"le.acme","error":"acme: error: 400 :: urn:ietf:params:acme:error:connection :: refused","time":%q,"message":"Error renewing ACME certificate: {web.example.com []}"}`, errAt.UTC().Format(time.RFC3339)) + "\n"
	resolver := `{"level":"error","providerName":"le.acme","error":"acme: newAccount boom","message":"Resolver account problem (test line)"}` + "\n"
	for _, tc := range []struct {
		name      string
		log       string
		notBefore time.Time
		want      Status
		detail    string
	}{
		{"renewed after the error", renewal, errAt.Add(24 * time.Hour), OK, ""},
		{"still the old certificate", renewal, time.Now().Add(-65 * 24 * time.Hour), Warn, "web.example.com"},
		{"resolver error", resolver, time.Now().Add(-10 * 24 * time.Hour), Warn, "newAccount boom"},
	} {
		fh := healthyHost(map[string]string{"journalctl --user -u traefik.service -n 50 --no-pager --output=cat": tc.log})
		_ = fh.WriteFileAtomic("/home/server/.local/share/dermaga/traefik/acme.json", acmeWithCert(t, "web.example.com", tc.notBefore, tc.notBefore.Add(90*24*time.Hour)), 0600)
		for _, r := range (Checker{Host: fh, Store: st, User: "server", Home: "/home/server"}).RunLocal(ctx) {
			if r.Name == "certificates" && (r.Status != tc.want || !strings.Contains(r.Detail, tc.detail)) {
				t.Errorf("%s: %s %q, want %s containing %q", tc.name, r.Status, r.Detail, tc.want, tc.detail)
			}
		}
	}
}

func acmeWithCert(t *testing.T, host string, notBefore, notAfter time.Time) []byte {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{host}, NotBefore: notBefore, NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	return []byte(fmt.Sprintf(`{"le":{"Certificates":[{"domain":{"main":%q},"certificate":%q}]}}`, host, cert))
}

func TestDoctorFileProviderAndNetworkChecks_DOC1(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "doc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.SetSetting(ctx, "ssh_address", "203.0.113.10")
	_ = st.SetSetting(ctx, auth.SettingHookDomain, "hooks.example.com")
	_ = st.CreateApp(ctx, &store.App{ID: "app_1", Name: "web", RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none"})
	_ = st.CreateDomain(ctx, &store.Domain{ID: "dom_1", AppID: "app_1", Domain: "app.example.com", IsPrimary: true})

	// 1. Traefik file provider error -> Fail.
	fhErr := healthyHost(map[string]string{
		"journalctl --user -u traefik.service -n 50 --no-pager --output=cat": `{"level":"error","message":"Error occurred during watcher callback","error":"yaml: invalid"}` + "\n",
	})
	if got := statusByName(Checker{Host: fhErr, User: "server", Home: "/home/server"}.RunLocal(ctx))["traefik file provider"]; got != Fail {
		t.Fatalf("traefik file provider = %s, want fail", got)
	}

	// 2. RunLocal does not call DNSLookup or GitHub.
	netCalls := 0
	fh := healthyHost(nil)
	c := Checker{
		Host:  fh,
		Store: st,
		User:  "server",
		Home:  "/home/server",
		DNSLookup: func(_ context.Context, _, _ string) ([]net.IP, error) {
			netCalls++
			return []net.IP{net.ParseIP("203.0.113.10")}, nil
		},
	}
	_ = c.RunLocal(ctx)
	if netCalls != 0 {
		t.Fatalf("RunLocal should not perform network DNS lookups, got %d", netCalls)
	}

	// 3. Run checks DNS of all domains + hook domain.
	mismatched := Checker{
		Host:  fh,
		Store: st,
		User:  "server",
		Home:  "/home/server",
		DNSLookup: func(_ context.Context, _, host string) ([]net.IP, error) {
			if host == "app.example.com" {
				return []net.IP{net.ParseIP("198.51.100.2")}, nil
			}
			return []net.IP{net.ParseIP("203.0.113.10")}, nil
		},
	}
	if got := statusByName(mismatched.Run(ctx))["domains dns"]; got != Fail {
		t.Fatalf("mismatched domain DNS = %s, want fail", got)
	}
	if got := statusByName(c.Run(ctx))["domains dns"]; got != OK {
		t.Fatalf("matching domain DNS = %s, want ok", got)
	}

	// 4. GitHub App key + reachability check.
	priv, _ := rsa.GenerateKey(rand.Reader, 2048)
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)})
	mkey := make([]byte, 32)
	_, _ = rand.Read(mkey)
	enc, _ := crypto.Encrypt(mkey, "github_app_pem_encrypted", pemBytes)
	_ = st.SetSetting(ctx, auth.SettingGitHubAppID, "42")
	_ = st.SetSetting(ctx, "github_app_pem_encrypted", enc)

	ghCode := http.StatusOK
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(ghCode)
		if ghCode == http.StatusOK {
			_, _ = w.Write([]byte(`{"id":42,"slug":"test-app","name":"Test App"}`))
		}
	}))
	defer ghSrv.Close()

	c.MasterKey = mkey
	gh := github.NewClient()
	gh.APIBaseURL = ghSrv.URL
	c.GitHub = gh
	if got := statusByName(c.Run(ctx))["github"]; got != OK {
		t.Fatalf("valid GitHub App = %s, want ok", got)
	}
	ghCode = http.StatusUnauthorized
	if got := statusByName(c.Run(ctx))["github"]; got != Fail {
		t.Fatalf("invalid GitHub App key = %s, want fail", got)
	}
}

// Found on dermaga-vm (M10b spike): next to vps-setup.sh, Traefik's files belong to vps-setup and
// dermaga's routes are not served, yet every check said OK. Warn (the installer's health check must
// still pass when dermaga is installed alongside), name the files and point to the migration guide.
func TestDoctorForeignTraefikFiles(t *testing.T) {
	ctx := context.Background()
	if got := statusByName(Checker{Host: healthyHost(nil), User: "server", Home: "/home/server"}.RunLocal(ctx))["traefik owner"]; got != OK {
		t.Errorf("fresh host (files not written yet): %q, want ok", got)
	}
	fh := healthyHost(nil)
	_ = fh.WriteFileAtomic("/home/server/.config/containers/systemd/traefik.container", []byte("# Managed by vps-setup.sh\n[Container]\n"), 0644)
	_ = fh.WriteFileAtomic("/home/server/.config/systemd/user/traefik-http.socket", []byte("# Managed by vps-setup.sh\n[Socket]\n"), 0644)
	_ = fh.WriteFileAtomic("/home/server/.config/systemd/user/traefik-https.socket", []byte("# managed by dermaga; unit=traefik-https.socket\n[Socket]\n"), 0644)
	for _, r := range (Checker{Host: fh, User: "server", Home: "/home/server"}).RunLocal(ctx) {
		if r.Name != "traefik owner" {
			continue
		}
		if r.Status != Warn || !strings.Contains(r.Detail, "traefik.container") || !strings.Contains(r.Detail, "traefik-http.socket") ||
			strings.Contains(r.Detail, "traefik-https.socket") || !strings.Contains(r.Fix, "MIGRATING-FROM-VPS-SETUP.md") {
			t.Errorf("got %+v", r)
		}
		return
	}
	t.Error("no traefik owner check")
}

func TestDoctorWarnsOnNonAllowlistedCapability(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "doc.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	_ = st.CreateApp(ctx, &store.App{
		ID: "app_1", Name: "privapp", RepoOwner: "o", RepoName: "r", Branch: "main",
		Port: 8080, HealthType: "none", AddCapabilities: "NET_BIND_SERVICE,SYS_ADMIN",
	})
	fh := host.NewFakeHost()
	var capRes *Result
	for _, r := range (Checker{Host: fh, Store: st, User: "server", Home: "/home/server"}).RunLocal(ctx) {
		if r.Name == "capabilities" {
			rc := r
			capRes = &rc
			break
		}
	}
	if capRes == nil || capRes.Status != Warn || !strings.Contains(capRes.Detail, "SYS_ADMIN") {
		t.Fatalf("expected capabilities WARN mentioning SYS_ADMIN, got %+v", capRes)
	}
}

type recordingHost struct {
	*host.FakeHost
	onRun func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (r *recordingHost) RunCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	if r.onRun != nil {
		return r.onRun(ctx, name, args...)
	}
	return r.FakeHost.RunCommand(ctx, name, args...)
}

func TestRunLocalDeduplicatesAndBoundsCommands(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "doc.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var journalCalls, daemonEnvCalls int
	fh := healthyHost(nil)
	rh := &recordingHost{
		FakeHost: fh,
		onRun: func(cmdCtx context.Context, name string, args ...string) ([]byte, error) {
			cmd := name + " " + strings.Join(args, " ")
			if name == "journalctl" {
				journalCalls++
				dl, ok := cmdCtx.Deadline()
				if !ok || time.Until(dl) > 5*time.Second+100*time.Millisecond {
					t.Errorf("journalctl deadline = (%v, %v), want <= 5s", dl, ok)
				}
			}
			if cmd == "systemctl --user show dermaga.service -p Environment --value" {
				daemonEnvCalls++
			}
			if cmd == "podman image exists "+traefik.Image {
				dl, ok := cmdCtx.Deadline()
				if !ok || time.Until(dl) > 5*time.Second+100*time.Millisecond {
					t.Errorf("podman image exists deadline = (%v, %v), want <= 5s", dl, ok)
				}
			}
			return fh.RunCommand(cmdCtx, name, args...)
		},
	}

	_ = (Checker{Host: rh, Store: st, User: "server", Home: "/home/server"}).RunLocal(ctx)
	if journalCalls != 1 {
		t.Errorf("journalctl calls = %d, want 1", journalCalls)
	}
	if daemonEnvCalls != 1 {
		t.Errorf("daemonEnv calls = %d, want 1", daemonEnvCalls)
	}
}

func TestRunLocalSkipsJournalctlWithoutUserBusAndStopsOnTimeout(t *testing.T) {
	ctx := context.Background()
	fh := healthyHost(nil)
	var journalCalls int
	rhNoBus := &recordingHost{
		FakeHost: fh,
		onRun: func(cmdCtx context.Context, name string, args ...string) ([]byte, error) {
			if name == "systemctl" && len(args) >= 3 && args[0] == "--user" && args[1] == "show" && args[2] == "traefik.service" {
				return nil, errors.New("Failed to connect to user scope bus")
			}
			if name == "journalctl" {
				journalCalls++
			}
			return fh.RunCommand(cmdCtx, name, args...)
		},
	}
	_ = (Checker{Host: rhNoBus, User: "server", Home: "/home/server"}).RunLocal(ctx)
	if journalCalls != 0 {
		t.Errorf("journalctl calls without user systemd bus = %d, want 0", journalCalls)
	}

	// A hanging journalctl must abort when the per-command timeout expires.
	origTimeout := commandTimeout
	commandTimeout = 50 * time.Millisecond
	t.Cleanup(func() { commandTimeout = origTimeout })

	rhHang := &recordingHost{
		FakeHost: fh,
		onRun: func(cmdCtx context.Context, name string, args ...string) ([]byte, error) {
			if name == "journalctl" {
				<-cmdCtx.Done()
				return nil, cmdCtx.Err()
			}
			return fh.RunCommand(cmdCtx, name, args...)
		},
	}
	start := time.Now()
	_ = (Checker{Host: rhHang, User: "server", Home: "/home/server"}).RunLocal(ctx)
	if elapsed := time.Since(start); elapsed > 1*time.Second {
		t.Fatalf("RunLocal took %v with hanging journalctl, expected <= 1s", elapsed)
	}
}
