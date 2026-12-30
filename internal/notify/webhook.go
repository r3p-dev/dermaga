package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// WebhookSender sends JSON webhooks with SSRF protection, no redirects, timeouts, and retries.
// It reuses a single http.Client and Transport across sends to avoid leaking connections/goroutines.
type WebhookSender struct {
	// DialContext and TLSConfig are injected ONLY by tests to reach local httptest servers.
	// Production code leaves both nil and uses SafeDialer() with default certificate verification.
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)
	TLSConfig   *tls.Config
	// Sleep is injected by tests to avoid real waits during retry backoff tests.
	Sleep func(ctx context.Context, d time.Duration) error

	clientOnce  sync.Once
	client      *http.Client
	transportMu sync.Mutex
	transport   *http.Transport
}

func (s *WebhookSender) httpClient() *http.Client {
	s.clientOnce.Do(func() {
		dial := s.DialContext
		if dial == nil {
			dial = SafeDialer().DialContext
		}
		tr := &http.Transport{
			Proxy:                 nil, // never bypass dial-time SSRF checks through a proxy
			DialContext:           dial,
			TLSClientConfig:       s.TLSConfig,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   WebhookTimeout,
			ResponseHeaderTimeout: WebhookTimeout,
		}
		s.transportMu.Lock()
		s.transport = tr
		s.transportMu.Unlock()
		s.client = &http.Client{
			Timeout: WebhookTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Transport: tr,
		}
	})
	return s.client
}

// Close closes idle connections held by the reused HTTP transport.
func (s *WebhookSender) Close() {
	s.transportMu.Lock()
	tr := s.transport
	s.transportMu.Unlock()
	if tr != nil {
		tr.CloseIdleConnections()
	}
}

func (s *WebhookSender) sleep(ctx context.Context, d time.Duration) error {
	if s.Sleep != nil {
		return s.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Send formats and delivers ev to rawURL. Errors are always fixed strings and NEVER contain the URL or token.
func (s *WebhookSender) Send(ctx context.Context, rawURL, format string, ev Event) error {
	u, err := ValidateWebhookURL(rawURL, format)
	if err != nil {
		return err
	}
	formatted, err := FormatWebhook(u, format, ev)
	if err != nil {
		return err
	}
	// Re-validate the rewritten target URL (e.g. ntfy root rewrite) against SSRF rules.
	if _, err := ValidateWebhookURL(formatted.TargetURL, formatted.Format); err != nil {
		return err
	}

	client := s.httpClient()
	backoff := 1 * time.Second
	var lastErr error

	for attempt := 0; attempt <= WebhookMaxRetries; attempt++ {
		if attempt > 0 {
			if err := s.sleep(ctx, backoff); err != nil {
				return errors.New("webhook delivery timed out")
			}
			backoff *= 2
			if backoff > WebhookMaxBackoff {
				backoff = WebhookMaxBackoff
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, formatted.TargetURL, bytes.NewReader(formatted.Body))
		if err != nil {
			return ErrWebhookInvalidURL
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "dermaga-notify")

		resp, err := client.Do(req)
		if err != nil {
			// Never return Go's *url.Error because it embeds the full webhook URL/token.
			if errors.Is(err, ErrWebhookBlockedAddress) || errors.Is(err, context.DeadlineExceeded) {
				if errors.Is(err, ErrWebhookBlockedAddress) {
					return ErrWebhookBlockedAddress
				}
				lastErr = errors.New("webhook delivery timed out")
				continue
			}
			lastErr = errors.New("webhook delivery failed")
			continue
		}

		body, _ := io.ReadAll(io.LimitReader(resp.Body, WebhookMaxBody))
		_ = resp.Body.Close()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if formatted.Format == "telegram" {
				var tgResp struct {
					OK bool `json:"ok"`
				}
				if err := json.Unmarshal(body, &tgResp); err != nil || !tgResp.OK {
					return errors.New("telegram webhook rejected the message")
				}
			}
			return nil
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
			if ra := parseRetryAfter(resp.Header.Get("Retry-After")); ra > 0 {
				if ra > WebhookMaxBackoff {
					ra = WebhookMaxBackoff
				}
				backoff = ra
			}
			continue
		}

		// Non-429 4xx (including 3xx blocked redirects): never retry.
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return errors.New("webhook redirects are not allowed")
		}
		return fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}

	if lastErr != nil {
		return lastErr
	}
	return errors.New("webhook delivery failed")
}

func parseRetryAfter(h string) time.Duration {
	if h == "" {
		return 0
	}
	if secs, err := strconv.Atoi(h); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}
