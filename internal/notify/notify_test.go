package notify

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSSRF_BlockedRanges(t *testing.T) {
	blocked := []struct {
		name string
		ip   string
	}{
		{"0.0.0.0/8 unspecified", "0.0.0.0"},
		{"0.0.0.0/8 network", "0.1.2.3"},
		{"10.0.0.0/8 private", "10.0.0.1"},
		{"100.64.0.0/10 CGNAT", "100.64.0.1"},
		{"127.0.0.0/8 loopback", "127.0.0.1"},
		{"169.254.0.0/16 link-local", "169.254.169.254"},
		{"172.16.0.0/12 private", "172.16.0.1"},
		{"192.0.0.0/24 protocol", "192.0.0.1"},
		{"192.168.0.0/16 private", "192.168.1.1"},
		{"198.18.0.0/15 benchmarking", "198.18.0.1"},
		{"224.0.0.0/4 multicast", "224.0.0.1"},
		{"240.0.0.0/4 reserved", "240.0.0.1"},
		{"255.255.255.255 broadcast", "255.255.255.255"},
		{":: unspecified", "::"},
		{"::1 loopback", "::1"},
		{"IPv4-mapped loopback", "::ffff:127.0.0.1"},
		{"IPv4-mapped link-local", "::ffff:169.254.169.254"},
		{"IPv4-mapped private", "::ffff:10.0.0.5"},
		{"64:ff9b::/96 NAT64", "64:ff9b::127.0.0.1"},
		{"2002::/16 6to4", "2002:7f00:0001::"},
		{"fc00::/7 ULA", "fd12:3456:789a::1"},
		{"fe80::/10 link-local", "fe80::1"},
		{"ff00::/8 multicast", "ff02::1"},
	}
	for _, tc := range blocked {
		t.Run(tc.name, func(t *testing.T) {
			addr := netip.MustParseAddr(tc.ip)
			if !IsBlockedAddr(addr) {
				t.Fatalf("expected %s (%s) to be blocked", tc.ip, tc.name)
			}
		})
	}
	if IsBlockedAddr(netip.MustParseAddr("93.184.216.34")) {
		t.Fatalf("public IPv4 should be allowed")
	}
	if IsBlockedAddr(netip.MustParseAddr("2606:2800:220:1:248:1893:25c8:1946")) {
		t.Fatalf("public IPv6 should be allowed")
	}
}

func TestValidateWebhookURL_RulesAndNoSecretLeak(t *testing.T) {
	if _, err := ValidateWebhookURL("http://hooks.slack.com/services/SECRET", "auto"); !errors.Is(err, ErrWebhookHTTPSOnly) {
		t.Fatalf("expected https-only error, got %v", err)
	}
	if _, err := ValidateWebhookURL("https://user:pass@hooks.slack.com/services/SECRET", "auto"); !errors.Is(err, ErrWebhookUserInfo) {
		t.Fatalf("expected userinfo error, got %v", err)
	}
	if _, err := ValidateWebhookURL("https://127.0.0.1/SECRET", "auto"); !errors.Is(err, ErrWebhookBlockedAddress) {
		t.Fatalf("expected blocked error, got %v", err)
	}
	if _, err := ValidateWebhookURL("https://api.telegram.org/botTOKEN/sendMessage", "auto"); !errors.Is(err, ErrTelegramChatIDMissing) {
		t.Fatalf("expected chat_id error, got %v", err)
	}

	// Ensure transport/dial errors never leak the secret token in the webhook URL.
	const secretToken = "SUPER_SECRET_WEBHOOK_TOKEN_999"
	sender := &WebhookSender{} // real SafeDialer blocks 127.0.0.1 at dial time
	err := sender.Send(context.Background(), "https://hooks.slack.com/services/"+secretToken, "auto", Event{Title: "t"})
	if err != nil && strings.Contains(err.Error(), secretToken) {
		t.Fatalf("error leaked webhook token: %v", err)
	}
}

func TestWebhookFormats_ExactHostAndEscaping(t *testing.T) {
	// Substring trap must fall back to generic.
	spoofURL, _ := url.Parse("https://evil-hooks.slack.com/hook")
	if got := ResolveWebhookFormat(spoofURL, "auto"); got != "generic" {
		t.Fatalf("spoofed host resolved to %q, want generic", got)
	}

	// Slack escaping.
	slackURL, _ := url.Parse("https://hooks.slack.com/services/T/B/X")
	fw, err := FormatWebhook(slackURL, "auto", Event{Title: "A & B < C > D", LogTail: "x < y & z"})
	if err != nil || fw.Format != "slack" {
		t.Fatalf("slack format: fw=%+v err=%v", fw, err)
	}
	var slackBody map[string]string
	_ = json.Unmarshal(fw.Body, &slackBody)
	if !strings.Contains(slackBody["text"], "A &amp; B &lt; C &gt; D") || !strings.Contains(slackBody["text"], "x &lt; y &amp; z") {
		t.Fatalf("slack escaping wrong: %q", slackBody["text"])
	}

	// Discord: < 2000 chars total, allowed_mentions.parse empty, triple backticks neutralized.
	discordURL, _ := url.Parse("https://discord.com/api/webhooks/1/tok")
	longLog := "line1\n```\ninjection\n" + strings.Repeat("x", 3000)
	fw, err = FormatWebhook(discordURL, "auto", Event{Title: "Deploy failed", Href: "https://panel.example.com/apps/a", LogTail: longLog})
	if err != nil || fw.Format != "discord" {
		t.Fatalf("discord format: %v", err)
	}
	var discordBody struct {
		Content         string              `json:"content"`
		AllowedMentions map[string][]string `json:"allowed_mentions"`
	}
	_ = json.Unmarshal(fw.Body, &discordBody)
	if len([]rune(discordBody.Content)) > discordMaxChars {
		t.Fatalf("discord content too long: %d chars", len([]rune(discordBody.Content)))
	}
	if !strings.Contains(discordBody.Content, "Deploy failed") || !strings.Contains(discordBody.Content, "https://panel.example.com/apps/a") {
		t.Fatalf("discord dropped title or link: %q", discordBody.Content)
	}
	if discordBody.AllowedMentions["parse"] == nil || len(discordBody.AllowedMentions["parse"]) != 0 {
		t.Fatalf("discord allowed_mentions.parse must be empty slice: %+v", discordBody.AllowedMentions)
	}
	innerLog := strings.TrimSuffix(strings.SplitN(discordBody.Content, "\n```\n", 2)[1], "\n```")
	if strings.Contains(innerLog, "```") {
		t.Fatalf("discord log triple backticks were not escaped: %q", innerLog)
	}

	// ntfy: rewritten to root keeping query string, topic in body, UTF-8-safe 4096-byte limit.
	ntfyURL, _ := url.Parse("https://ntfy.sh/my-alerts?auth=tok123")
	utf8Log := strings.Repeat("🚀", 1500) // 6000 bytes
	fw, err = FormatWebhook(ntfyURL, "auto", Event{Title: "High disk", Detail: "90%", LogTail: utf8Log})
	if err != nil || fw.Format != "ntfy" {
		t.Fatalf("ntfy format: %v", err)
	}
	if fw.TargetURL != "https://ntfy.sh/?auth=tok123" {
		t.Fatalf("ntfy target = %q, want https://ntfy.sh/?auth=tok123", fw.TargetURL)
	}
	var ntfyBody struct {
		Topic   string `json:"topic"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(fw.Body, &ntfyBody)
	if ntfyBody.Topic != "my-alerts" || len(ntfyBody.Message) > ntfyMaxMessageBytes || !utf8.ValidString(ntfyBody.Message) {
		t.Fatalf("ntfy body invalid: topic=%q len=%d valid=%v", ntfyBody.Topic, len(ntfyBody.Message), utf8.ValidString(ntfyBody.Message))
	}

	// Telegram: plain text (no parse_mode) + chat_id from query.
	tgURL, _ := url.Parse("https://api.telegram.org/bot123/sendMessage?chat_id=98765")
	fw, err = FormatWebhook(tgURL, "auto", Event{Title: "Backup failed"})
	if err != nil || fw.Format != "telegram" {
		t.Fatalf("telegram format: %v", err)
	}
	var tgBody map[string]any
	_ = json.Unmarshal(fw.Body, &tgBody)
	if tgBody["chat_id"] != "98765" || tgBody["parse_mode"] != nil {
		t.Fatalf("telegram body wrong: %+v", tgBody)
	}

	// Generic: same field names as bell API.
	genURL, _ := url.Parse("https://example.org/hook")
	fw, err = FormatWebhook(genURL, "auto", Event{ID: "ntf_1", Event: "disk_high", Severity: "warning", Title: "Disk", Detail: "88%", Read: false})
	if err != nil || fw.Format != "generic" {
		t.Fatalf("generic format: %v", err)
	}
	var genBody map[string]any
	_ = json.Unmarshal(fw.Body, &genBody)
	for _, field := range []string{"id", "event", "severity", "title", "detail", "read"} {
		if _, ok := genBody[field]; !ok {
			t.Fatalf("generic payload missing bell API field %q: %+v", field, genBody)
		}
	}
}

func TestWebhookSender_Retries429And5xxAndBlocksRedirects(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "https://hooks.slack.com/other", http.StatusFound)
			return
		}
		if r.URL.Path == "/bad" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if n == 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	srvAddr := srv.Listener.Addr().String()
	var sleeps []time.Duration
	sender := &WebhookSender{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srvAddr)
		},
		TLSConfig: &tls.Config{InsecureSkipVerify: true}, // test-only local httptest cert
		Sleep: func(_ context.Context, d time.Duration) error {
			sleeps = append(sleeps, d)
			return nil
		},
	}

	if err := sender.Send(context.Background(), "https://example.org/hook", "generic", Event{Title: "ok"}); err != nil {
		t.Fatalf("expected retry success, got %v", err)
	}
	if attempts.Load() != 3 || len(sleeps) != 2 || sleeps[0] != time.Second {
		t.Fatalf("attempts=%d sleeps=%v, want 3 attempts and Retry-After=1s", attempts.Load(), sleeps)
	}

	// Non-429 4xx must not retry.
	attempts.Store(0)
	if err := sender.Send(context.Background(), "https://example.org/bad", "generic", Event{Title: "bad"}); err == nil {
		t.Fatalf("expected 400 error")
	}
	if attempts.Load() != 1 {
		t.Fatalf("expected no retry on 400, got %d attempts", attempts.Load())
	}

	// Redirects must not be followed.
	attempts.Store(0)
	if err := sender.Send(context.Background(), "https://example.org/redirect", "generic", Event{Title: "redir"}); err == nil {
		t.Fatalf("expected redirect error")
	}
	if attempts.Load() != 1 {
		t.Fatalf("expected no retry on 302, got %d attempts", attempts.Load())
	}
}

func TestEmailSender_RefusesPlaintextAndStripsCRLF(t *testing.T) {
	// Plaintext server without STARTTLS must be refused before sending password.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, aErr := ln.Accept()
		if aErr != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("220 fake ESMTP\r\n"))
		sc := bufio.NewReader(conn)
		for {
			line, rErr := sc.ReadString('\n')
			if rErr != nil {
				return
			}
			if strings.HasPrefix(line, "EHLO") {
				_, _ = conn.Write([]byte("250-fake\r\n250 AUTH PLAIN\r\n"))
			} else if strings.HasPrefix(line, "QUIT") {
				_, _ = conn.Write([]byte("221 bye\r\n"))
				return
			} else {
				_, _ = conn.Write([]byte("500 nope\r\n"))
			}
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}

	sender := &EmailSender{}
	err = sender.Send(context.Background(), Settings{
		SMTPHost:     "127.0.0.1",
		SMTPPort:     port,
		SMTPUsername: "admin",
		SMTPPassword: "super-secret-smtp-password",
		SMTPFrom:     "from@example.com\r\nBcc: evil@example.com",
		SMTPTo:       "to@example.com",
	}, Event{Title: "Alert\r\nInjected: yes"})
	if err == nil {
		t.Fatalf("expected error refusing plaintext SMTP without STARTTLS")
	}
	if strings.Contains(err.Error(), "super-secret-smtp-password") {
		t.Fatalf("SMTP error leaked password: %v", err)
	}
	if got := stripHeaderCRLF("A\r\nBcc: evil\nC"); strings.ContainsAny(got, "\r\n") {
		t.Fatalf("stripHeaderCRLF left line breaks: %q", got)
	}

	// Self-signed cert helper unused check suppressed cleanly.
	_ = makeSelfSignedTLSConfig
}

func makeSelfSignedTLSConfig(t *testing.T) *tls.Config {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: k}}}
}
