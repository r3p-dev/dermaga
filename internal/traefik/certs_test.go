package traefik

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testCertPEM(t *testing.T, host string, notBefore, notAfter time.Time) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host}, NotBefore: notBefore, NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// acmeJSON builds a file in the layout the M8 spike found: {"le": {"Account": …, "Certificates": [{"domain": {"main"}, "certificate", "key", "Store"}]}}.
func acmeJSON(t *testing.T, certs map[string][2]time.Time) []byte {
	t.Helper()
	var list []map[string]any
	for host, d := range certs {
		list = append(list, map[string]any{"domain": map[string]any{"main": host}, "certificate": testCertPEM(t, host, d[0], d[1]), "key": "c2VjcmV0", "Store": "default"})
	}
	b, err := json.Marshal(map[string]any{"le": map[string]any{"Account": map[string]any{"Email": ""}, "Certificates": list}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReadCertificates_TLS3(t *testing.T) {
	now := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	data := acmeJSON(t, map[string][2]time.Time{"Shop.Example.com": {now, now.Add(90 * 24 * time.Hour)}})
	certs, err := ReadCertificates(data)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := certs["shop.example.com"]
	if !ok || !c.NotAfter.Equal(now.Add(90*24*time.Hour)) {
		t.Fatalf("certificate not read: %+v", certs)
	}
	if _, ok := certs["other.example.com"]; ok {
		t.Fatal("negative control: a host without a certificate must be absent")
	}
	if got, err := ReadCertificates(nil); err != nil || len(got) != 0 {
		t.Fatalf("empty acme.json = no certificates, got %v %v", got, err)
	}
	if _, err := ReadCertificates([]byte("{not json")); err == nil {
		t.Fatal("a broken acme.json must be an error")
	}
}

// TestExpiringSoon_TLS4: warn below 1/6 of the lifetime left, for 90- and 45-day certificates.
func TestExpiringSoon_TLS4(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, days := range []int{90, 45} {
		life := time.Duration(days) * 24 * time.Hour
		c := Certificate{NotBefore: start, NotAfter: start.Add(life)}
		if c.ExpiringSoon(start.Add(life * 3 / 4)) {
			t.Errorf("%d days: 1/4 left (after the renewal point, renewal may still be running) is not a warning yet", days)
		}
		if !c.ExpiringSoon(start.Add(life*5/6 + time.Hour)) {
			t.Errorf("%d days: under 1/6 left must warn", days)
		}
	}
	now := start.Add(85 * 24 * time.Hour)
	acme := acmeJSON(t, map[string][2]time.Time{"old.example.com": {start, start.Add(90 * 24 * time.Hour)}, "new.example.com": {now, now.Add(90 * 24 * time.Hour)}})
	certs, _ := ReadCertificates(acme)
	got := ExpiringCertificates(certs, []string{"old.example.com", "new.example.com", "none.example.com"}, now)
	if len(got) != 1 || !strings.Contains(got[0], "old.example.com expires in 5 days") {
		t.Fatalf("expiring list: %v", got)
	}
	// Short certificates (seen on dermaga-vm with 300 s Pebble certificates): no "0 days".
	short := map[string]Certificate{
		"soon.example.com": {NotBefore: now.Add(-260 * time.Second), NotAfter: now.Add(40 * time.Second)},
		"gone.example.com": {NotBefore: now.Add(-400 * time.Second), NotAfter: now.Add(-100 * time.Second)},
	}
	got = ExpiringCertificates(short, []string{"soon.example.com", "gone.example.com"}, now)
	if len(got) != 2 || !strings.Contains(got[0], "expires in less than a day") || !strings.Contains(got[1], "expired on") {
		t.Fatalf("short certificates: %v", got)
	}
}

// TestACMEErrors_TLS3 reads Traefik's real error lines captured in the M8 spike (the time field was
// re-added; the spike's observe script had dropped it): the newest error per domain wins.
func TestACMEErrors_TLS3(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "acme-errors.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	errs := ACMEErrors(data)
	if len(errs) != 3 {
		t.Fatalf("want bad, blocked, nodns; got %v", errs)
	}
	cases := map[string]string{
		"blocked.spike.test": "does not issue certificates",
		"nodns.spike.test":   "could not find a DNS record",
		"bad.spike.test":     "could not reach this server on port 80 in time",
	}
	for host, want := range cases {
		reason, fix := PlainReason(errs[host].Detail)
		if !strings.Contains(reason, want) || fix == "" {
			t.Errorf("%s: reason %q, want %q", host, reason, want)
		}
	}
	if b := errs["blocked.spike.test"]; b.Time.Format(time.RFC3339) != "2026-11-27T04:31:45Z" {
		t.Errorf("newest blocked error must win, got %v", b.Time)
	}
	// Seen on dermaga-vm after Pebble was recreated (v0.8.0-rc.1 run).
	if reason, fix := PlainReason("acme: error: 400 :: POST :: https://pebble:14000/order-plz :: urn:ietf:params:acme:error:accountDoesNotExist :: Account https://pebble:14000/my-account/384c916fa4f8f3b7 not found."); !strings.Contains(reason, "no longer knows") || !strings.Contains(fix, "restart traefik.service") {
		t.Errorf("accountDoesNotExist: %q / %q", reason, fix)
	}
	// Seen on dermaga-vm after a boot, before Pebble ran (v0.8.0-rc.2 run): the server, not the CA, timed out.
	if reason, fix := PlainReason(`cannot get ACME client get directory at 'https://pebble:14000/dir': unable to communicate with the API server: error: Get "https://pebble:14000/dir": dial tcp: lookup pebble on 10.89.0.1:53: read udp 10.89.0.3:39497->10.89.0.1:53: i/o timeout`); !strings.Contains(reason, "could not reach the certificate authority") || !strings.Contains(fix, "outgoing") {
		t.Errorf("CA unreachable: %q / %q", reason, fix)
	}
	// Seen on dermaga-vm with v0.8.0-rc.3: Traefik already had its ACME client, so the order itself failed.
	if reason, _ := PlainReason(`unable to generate a certificate for the domains [fail.dermaga.test]: unable to communicate with the API server: error: Post "https://pebble:14000/order-plz": net/http: timeout awaiting response headers`); !strings.Contains(reason, "could not reach the certificate authority") {
		t.Errorf("CA unreachable during the order: %q", reason)
	}
	reason, _ := PlainReason("acme: error: 400 :: urn:ietf:params:acme:error:connection :: dial tcp 1.2.3.4:80: connect: connection refused")
	if !strings.Contains(reason, "could not connect") {
		t.Errorf("connection refused: %q", reason)
	}
	if len(ACMEErrors([]byte(`{"message":"something else","domains":["x.example.com"]}`))) != 0 {
		t.Error("negative control: other log lines are ignored")
	}
}

// TestLastConfigError_APP10: the reason shown for a refused route change is Traefik's newest
// configuration error, never a per-request error logged meanwhile (seen on dermaga-vm with
// v0.8.0-rc.3: a 413 from the body limit logs "request body over limit" at level error).
func TestLastConfigError_APP10(t *testing.T) {
	log := []byte(`{"level":"error","providerName":"file","error":"yaml: line 1: did not find expected ',' or ']'","message":"Error occurred during watcher callback"}
{"level":"error","entryPointName":"websecure","routerName":"app-testapp-host-1@file","middlewareName":"app-testapp-buffering@file","middlewareType":"Buffer","message":"vulcand/oxy/buffer: request body over limit, err: Maximum size 1048576 was reached"}
{"level":"error","providerName":"le.acme","domains":["x.example.com"],"error":"acme: boom","message":"Unable to obtain ACME certificate for domains"}
`)
	got := LastConfigError(log)
	if got != "Error occurred during watcher callback: yaml: line 1: did not find expected ',' or ']'" {
		t.Fatalf("LastConfigError = %q", got)
	}
	// A failed renewal is about a certificate, not the configuration (seen on dermaga-vm in the M9 and M10
	// runs, where doctor filed it under "traefik file provider").
	if got := LastConfigError([]byte(renewalLine)); got != "" {
		t.Fatalf("an ACME renewal error is not a configuration error, got %q", got)
	}
}

// renewalLine is Traefik's renewal error as dermaga-vm showed it (message and error text from the M10 rc.1
// run's doctor output; the JSON fields as on Traefik's other le.acme lines).
const renewalLine = `{"level":"error","providerName":"le.acme","acmeCA":"https://pebble:14000/dir","error":"resolver: one or more domains had a problem: [expiring.dermaga.test: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:connection :: could not resolve URL]","time":"2026-12-02T10:00:00Z","message":"Error renewing ACME certificate: {expiring.dermaga.test []}"}
`

// TestRenewalErrors_TLS4: Traefik's newest failed renewal per domain; other lines are ignored.
func TestRenewalErrors_TLS4(t *testing.T) {
	log := []byte(renewalLine + `{"level":"error","providerName":"le.acme","error":"acme: older","time":"2026-12-01T10:00:00Z","message":"Error renewing ACME certificate: {expiring.dermaga.test []}"}
{"level":"error","providerName":"le.acme","domains":["x.example.com"],"error":"acme: boom","message":"Unable to obtain ACME certificate for domains"}
{"level":"error","providerName":"file","error":"yaml: invalid","message":"Error occurred during watcher callback"}
`)
	errs := RenewalErrors(log)
	if len(errs) != 1 {
		t.Fatalf("want one domain, got %v", errs)
	}
	e := errs["expiring.dermaga.test"]
	if !strings.Contains(e.Detail, "could not resolve URL") || e.Time.Format(time.RFC3339) != "2026-12-02T10:00:00Z" {
		t.Fatalf("newest renewal error must win, got %+v", e)
	}
}

// Errors of the ACME resolver itself (account, CA directory) are not about one domain's order or renewal,
// and must still reach doctor (owner review, M11). No real sample exists yet, so the line is shaped like
// Traefik's other le.acme lines with a made-up message.
func TestLastACMEError_TLS4(t *testing.T) {
	log := []byte(renewalLine + `{"level":"error","providerName":"le.acme","error":"acme: error: 400 :: newAccount :: boom","time":"2026-12-02T11:00:00Z","message":"Resolver account problem (test line)"}
{"level":"error","providerName":"le.acme","domains":["x.example.com"],"error":"acme: boom","message":"Unable to obtain ACME certificate for domains"}
{"level":"error","providerName":"file","error":"yaml: invalid","message":"Error occurred during watcher callback"}
`)
	if got := LastACMEError(log); got != "Resolver account problem (test line): acme: error: 400 :: newAccount :: boom" {
		t.Fatalf("LastACMEError = %q", got)
	}
	if got := LastACMEError([]byte(renewalLine)); got != "" {
		t.Fatalf("negative control: a renewal error is reported per domain, got %q", got)
	}
}

// The running Traefik container names its image as repository@digest (podman inspect, dermaga-vm).
func TestRunsPinnedImage_REL11(t *testing.T) {
	_, digest, _ := strings.Cut(Image, "@")
	if !RunsPinnedImage("docker.io/library/traefik@"+digest) || !RunsPinnedImage("") || !RunsPinnedImage("Error: no such object: \"traefik\"") {
		t.Fatal("the pinned digest, or no answer, is not an older image")
	}
	if RunsPinnedImage("docker.io/library/traefik@sha256:aa942a00bce033c909bf1f7e861d93761be4b31a035f10d2410d33e38a8f41cf") {
		t.Fatal("v3.7.19's digest must count as another image")
	}
}

// DEC-44: the test-only certificate authority goes into dermaga's own static config, with its root.
func TestRenderStaticTestCA_DEC44(t *testing.T) {
	data, err := RenderStatic(StaticSpec{ACMEStorage: "/etc/traefik/acme.json", CAServer: "https://pebble:14000/dir", CACertificates: []string{ACMECAFile}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"caServer": "https://pebble:14000/dir"`) || !strings.Contains(string(data), `"caCertificates": [`+"\n"+`          "/etc/traefik/acme-ca.pem"`) {
		t.Fatalf("static config:\n%s", data)
	}
	plain, _ := RenderStatic(StaticSpec{ACMEStorage: "/etc/traefik/acme.json"})
	if strings.Contains(string(plain), "caServer") || strings.Contains(string(plain), "caCertificates") {
		t.Fatal("negative control: without the setting Traefik uses Let's Encrypt")
	}
}
