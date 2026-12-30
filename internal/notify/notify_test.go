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
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"runtime"
	"strings"
	"sync"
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
		{"::/96 deprecated IPv4-compat", "::127.0.0.1"},
		{"::1 loopback", "::1"},
		{"::1%lo loopback with zone", "::1%lo"},
		{"fe80::1%eth0 link-local with zone", "fe80::1%eth0"},
		{"fd00::1%eth0 ULA with zone", "fd00::1%eth0"},
		{"IPv4-mapped loopback", "::ffff:127.0.0.1"},
		{"IPv4-mapped link-local", "::ffff:169.254.169.254"},
		{"IPv4-mapped private", "::ffff:10.0.0.5"},
		{"64:ff9b::/96 NAT64", "64:ff9b::127.0.0.1"},
		{"64:ff9b:1::/48 local NAT64", "64:ff9b:1::1"},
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
	if _, err := ValidateWebhookURL("https://[::1%25lo]:7070/x", "auto"); !errors.Is(err, ErrWebhookBlockedAddress) {
		t.Fatalf("expected blocked error for IPv6 zone URL, got %v", err)
	}
	if _, err := ValidateWebhookURL("https://[fe80::1%25eth0]/x", "auto"); !errors.Is(err, ErrWebhookBlockedAddress) {
		t.Fatalf("expected blocked error for link-local IPv6 zone URL, got %v", err)
	}
	if _, err := ValidateWebhookURL("https://api.telegram.org/botTOKEN/sendMessage", "auto"); !errors.Is(err, ErrTelegramChatIDMissing) {
		t.Fatalf("expected chat_id error, got %v", err)
	}

	// Ensure transport/dial errors never leak the secret token in the webhook URL (using a local
	// failing TLS server, never contacting real external hosts).
	const secretToken = "SUPER_SECRET_WEBHOOK_TOKEN_999"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	srvAddr := srv.Listener.Addr().String()
	sender := &WebhookSender{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srvAddr)
		},
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
		Sleep:     func(_ context.Context, _ time.Duration) error { return nil },
	}
	err := sender.Send(context.Background(), "https://example.org/services/"+secretToken, "auto", Event{Title: "t"})
	if err == nil {
		t.Fatalf("expected error from local failing server")
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("error leaked webhook token: %v", err)
	}
}

func TestSafeDialer_BlocksLoopbackIPAndHostname(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var conns atomic.Int32
	go func() {
		for {
			c, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			conns.Add(1)
			_ = c.Close()
		}
	}()

	_, port, _ := net.SplitHostPort(ln.Addr().String())
	d := SafeDialer()

	// By literal loopback IP.
	if c, err := d.DialContext(context.Background(), "tcp", net.JoinHostPort("127.0.0.1", port)); !errors.Is(err, ErrWebhookBlockedAddress) {
		if c != nil {
			_ = c.Close()
		}
		t.Fatalf("expected ErrWebhookBlockedAddress dialing loopback IP, got %v", err)
	}

	// By hostname resolving to loopback.
	if c, err := d.DialContext(context.Background(), "tcp", net.JoinHostPort("localhost", port)); !errors.Is(err, ErrWebhookBlockedAddress) {
		if c != nil {
			_ = c.Close()
		}
		t.Fatalf("expected ErrWebhookBlockedAddress dialing localhost, got %v", err)
	}

	if got := conns.Load(); got != 0 {
		t.Fatalf("listener saw %d connections, want 0", got)
	}
}

func TestWebhookSender_ReusesClientNoGoroutineLeak(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	srvAddr := srv.Listener.Addr().String()
	sender := &WebhookSender{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srvAddr)
		},
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
	defer sender.Close()

	// Warm up one send so the reused transport settles.
	if err := sender.Send(context.Background(), "https://example.org/hook", "generic", Event{Title: "warmup"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	before := runtime.NumGoroutine()

	for i := 0; i < 30; i++ {
		if err := sender.Send(context.Background(), "https://example.org/hook", "generic", Event{Title: "ok"}); err != nil {
			t.Fatalf("send %d failed: %v", i, err)
		}
	}
	time.Sleep(50 * time.Millisecond)
	after := runtime.NumGoroutine()
	if after > before+10 {
		t.Fatalf("goroutine leak after 30 sends: before=%d after=%d", before, after)
	}
}

func TestWebhookFormats_LongDetailWithoutLog(t *testing.T) {
	discordURL, _ := url.Parse("https://discord.com/api/webhooks/1/tok")
	fw, err := FormatWebhook(discordURL, "auto", Event{
		Title:  "Deploy failed",
		Detail: strings.Repeat("d", 2500),
		Href:   "https://panel.example.com/apps/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	var db struct {
		Content string `json:"content"`
	}
	_ = json.Unmarshal(fw.Body, &db)
	if len([]rune(db.Content)) > discordMaxChars {
		t.Fatalf("discord content with long detail exceeds %d: %d", discordMaxChars, len([]rune(db.Content)))
	}
	if !strings.Contains(db.Content, "Deploy failed") || !strings.Contains(db.Content, "https://panel.example.com/apps/a") {
		t.Fatalf("discord dropped title or link: %q", db.Content)
	}

	tgURL, _ := url.Parse("https://api.telegram.org/bot123/sendMessage?chat_id=98765")
	fw, err = FormatWebhook(tgURL, "auto", Event{
		Title:  "Backup failed",
		Detail: strings.Repeat("t", 5000),
		Href:   "https://panel.example.com/databases/db1/backups",
	})
	if err != nil {
		t.Fatal(err)
	}
	var tb struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(fw.Body, &tb)
	if len([]rune(tb.Text)) > telegramMaxChars {
		t.Fatalf("telegram text with long detail exceeds %d: %d", telegramMaxChars, len([]rune(tb.Text)))
	}
	if !strings.Contains(tb.Text, "Backup failed") || !strings.Contains(tb.Text, "https://panel.example.com/databases/db1/backups") {
		t.Fatalf("telegram dropped title or link: %q", tb.Text)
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
}

func runFakeSMTPServer(t *testing.T, tlsCfg *tls.Config, implicitTLS bool) (port int, getMsg func() string) {
	t.Helper()
	var ln net.Listener
	var err error
	if implicitTLS {
		ln, err = tls.Listen("tcp", "127.0.0.1:0", tlsCfg)
	} else {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	var mu sync.Mutex
	var received string
	go func() {
		conn, aErr := ln.Accept()
		if aErr != nil {
			return
		}
		defer conn.Close()
		rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
		writeLine := func(s string) {
			_, _ = rw.WriteString(s + "\r\n")
			_ = rw.Flush()
		}
		writeLine("220 fake ESMTP")
		inTLS := implicitTLS
		for {
			line, rErr := rw.ReadString('\n')
			if rErr != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			switch {
			case strings.HasPrefix(line, "EHLO"):
				writeLine("250-fake")
				if !inTLS {
					writeLine("250-STARTTLS")
				}
				writeLine("250 AUTH PLAIN")
			case line == "STARTTLS" && !inTLS:
				writeLine("220 ready")
				tconn := tls.Server(conn, tlsCfg)
				if err := tconn.Handshake(); err != nil {
					return
				}
				conn = tconn
				rw = bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
				inTLS = true
			case strings.HasPrefix(line, "AUTH PLAIN"):
				writeLine("235 OK")
			case strings.HasPrefix(line, "MAIL FROM:"):
				writeLine("250 OK")
			case strings.HasPrefix(line, "RCPT TO:"):
				writeLine("250 OK")
			case line == "DATA":
				writeLine("354 go ahead")
				var buf strings.Builder
				for {
					dl, dErr := rw.ReadString('\n')
					if dErr != nil {
						return
					}
					if dl == ".\r\n" || dl == ".\n" {
						break
					}
					buf.WriteString(dl)
				}
				mu.Lock()
				received = buf.String()
				mu.Unlock()
				writeLine("250 queued")
			case strings.HasPrefix(line, "QUIT"):
				writeLine("221 bye")
				return
			default:
				writeLine("500 unknown")
			}
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}
	return port, func() string {
		mu.Lock()
		defer mu.Unlock()
		return received
	}
}

func TestEmailSender_STARTTLSAndImplicitTLS(t *testing.T) {
	serverTLS := makeSelfSignedTLSConfig(t)
	clientTLS := &tls.Config{InsecureSkipVerify: true} // test-only self-signed cert

	for _, tc := range []struct {
		name        string
		implicitTLS bool
	}{
		{"STARTTLS", false},
		{"ImplicitTLS", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port, getMsg := runFakeSMTPServer(t, serverTLS, tc.implicitTLS)
			sender := &EmailSender{
				TLSConfig:        clientTLS,
				ForceImplicitTLS: tc.implicitTLS,
			}
			err := sender.Send(context.Background(), Settings{
				SMTPHost:     "127.0.0.1",
				SMTPPort:     port,
				SMTPUsername: "admin",
				SMTPPassword: "secret",
				SMTPFrom:     "Dermaga <alerts@example.com>",
				SMTPTo:       "Ops <ops@example.com>",
			}, Event{
				Title:  "Déploy failed\r\nInjected: evil",
				Detail: "Release r3 failed",
				Href:   "https://panel.example.com/apps/a",
			})
			if err != nil {
				t.Fatalf("%s send failed: %v", tc.name, err)
			}
			msg := getMsg()
			head, _, _ := strings.Cut(msg, "\r\n\r\n")
			if strings.Contains(head, "Injected: evil") {
				t.Fatalf("CRLF injection leaked into headers: %q", head)
			}
			if !strings.Contains(head, "From: \"Dermaga\" <alerts@example.com>") {
				t.Fatalf("missing display-name From header: %q", head)
			}
			if !strings.Contains(head, "Date: ") || !strings.Contains(head, "Message-ID: <") {
				t.Fatalf("missing Date or Message-ID header: %q", head)
			}
			dec := new(mime.WordDecoder)
			var subjLine string
			for _, l := range strings.Split(head, "\r\n") {
				if strings.HasPrefix(l, "Subject: ") {
					subjLine = strings.TrimPrefix(l, "Subject: ")
				}
			}
			if !strings.HasPrefix(subjLine, "=?utf-8?q?") {
				t.Fatalf("expected Q-encoded UTF-8 subject, got %q", subjLine)
			}
			decodedSubj, err := dec.DecodeHeader(subjLine)
			if err != nil || !strings.Contains(decodedSubj, "Déploy failed") {
				t.Fatalf("decoded subject wrong: %q err=%v", decodedSubj, err)
			}
		})
	}
}

func TestDispatcher_CloseBoundsHungSMTPServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	accepted := make(chan struct{}, 1)
	go func() {
		conn, aErr := ln.Accept()
		if aErr != nil {
			return
		}
		defer conn.Close()
		select {
		case accepted <- struct{}{}:
		default:
		}
		// Never answer: simulate a hung SMTP server.
		time.Sleep(15 * time.Second)
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}

	disp := NewDispatcher(context.Background(), nil, &EmailSender{
		TLSConfig:        &tls.Config{InsecureSkipVerify: true},
		ForceImplicitTLS: true,
	}, nil)
	disp.Enqueue(Settings{
		SMTPHost: "127.0.0.1",
		SMTPPort: port,
		SMTPFrom: "a@example.com",
		SMTPTo:   "b@example.com",
		Events:   map[string]ChannelSwitches{"deploy_failed": {Email: true}},
	}, Event{Event: "deploy_failed", Title: "hung"})

	select {
	case <-accepted:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not connect to hung SMTP server in time")
	}

	start := time.Now()
	disp.Close()
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("Dispatcher.Close took %v on hung SMTP server, want <= 3s", elapsed)
	}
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
