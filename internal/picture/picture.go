// Package picture gets the picture that a website itself chose for sharing (og:image) and makes a
// small copy of it. The address of the picture comes from the website, so it is not trusted.
package picture

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"dermaga/internal/notify"
)

// TraefikEnv points the start-page request at another address than Traefik's; only tests set it.
const TraefikEnv = "DERMAGA_TRAEFIK_HTTPS"

const (
	maxPage      = 512 << 10 // og:image is in the head
	maxPicture   = 5 << 20
	maxRedirects = 3
	fetchTimeout = 20 * time.Second
)

// ErrNone says that the website answered and has no picture that can be used. Every other error of Fetch
// can pass by itself: no connection, no answer in time, or a website with trouble.
var ErrNone = errors.New("the website has no usable picture")

// Fetcher gets pictures. Traefik is where the websites of this server answer.
type Fetcher struct {
	Traefik string

	// only tests set these
	dialer  *net.Dialer
	roots   *x509.CertPool
	timeout time.Duration
}

// NewFetcher returns a Fetcher that reaches the websites of this server at traefik.
func NewFetcher(traefik string) *Fetcher {
	if traefik == "" {
		traefik = "127.0.0.1:443"
	}
	return &Fetcher{Traefik: traefik, dialer: notify.SafeDialer(), timeout: fetchTimeout}
}

// Fetch returns a small copy of the picture that https://host+path names, as JPEG, PNG or WebP. See ErrNone.
func (f *Fetcher) Fetch(ctx context.Context, host, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	client := f.client(host)
	defer client.CloseIdleConnections()

	page, at, err := get(ctx, client, (&url.URL{Scheme: "https", Host: host, Path: "/" + strings.TrimPrefix(path, "/")}).String(), maxPage, true)
	if err != nil {
		return nil, fmt.Errorf("reading the start page: %v", err) // not %w: this says nothing about a picture
	}
	ref := findPicture(string(page))
	if ref == "" {
		return nil, ErrNone
	}
	u, err := at.Parse(ref)
	if err != nil {
		return nil, ErrNone
	}
	raw, _, err := get(ctx, client, u.String(), maxPicture, false)
	if errors.Is(err, notify.ErrWebhookBlockedAddress) {
		err = fmt.Errorf("%w: %w", ErrNone, err)
	}
	if err != nil {
		return nil, fmt.Errorf("reading the picture: %w", err)
	}
	small, err := shrink(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNone, err)
	}
	return small, nil
}

// client reaches host through Traefik, because that name points at this server itself. Every other
// address goes through the rules of the webhook sender: https only, and the address is checked at the
// moment of connecting, for each redirect again.
func (f *Fetcher) client(host string) *http.Client {
	own := net.JoinHostPort(strings.ToLower(host), "443")
	return &http.Client{
		Transport: &http.Transport{
			Proxy: nil, // a proxy would connect without the check
			DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				name, _, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				cfg := &tls.Config{ServerName: name, RootCAs: f.roots, MinVersion: tls.VersionTLS12}
				var conn net.Conn
				if strings.EqualFold(addr, own) {
					// Nobody sits between the daemon and Traefik on this server, and the certificate of a
					// new address may still be on its way.
					cfg.InsecureSkipVerify = true
					conn, err = (&net.Dialer{}).DialContext(ctx, network, f.Traefik)
				} else {
					conn, err = f.dialer.DialContext(ctx, network, addr)
				}
				if err != nil {
					return nil, err
				}
				tc := tls.Client(conn, cfg)
				if err := tc.HandshakeContext(ctx); err != nil {
					_ = conn.Close()
					return nil, err
				}
				return tc, nil
			},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("%w: too many redirects", ErrNone)
			}
			return checkAddress(req.URL)
		},
	}
}

func checkAddress(u *url.URL) error {
	if _, err := notify.ValidateWebhookURL(u.String(), "generic"); err != nil {
		return fmt.Errorf("%w: %w", ErrNone, err)
	}
	return nil
}

// get reads address up to limit; cut says whether a longer answer is cut off instead of refused.
func get(ctx context.Context, client *http.Client, address string, limit int64, cut bool) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, err
	}
	if err := checkAddress(req.URL); err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "dermaga")
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		return nil, nil, fmt.Errorf("the answer was HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("%w: the answer was HTTP %d", ErrNone, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(body)) > limit {
		if !cut {
			return nil, nil, fmt.Errorf("%w: larger than %d MB", ErrNone, limit>>20)
		}
		body = body[:limit]
	}
	return body, resp.Request.URL, nil
}

var (
	comments = regexp.MustCompile(`(?s)<!--.*?-->`)
	metaTag  = regexp.MustCompile(`(?is)<meta\s(?:[^>"']|"[^"]*"|'[^']*')*>`)
	metaAttr = regexp.MustCompile(`(?is)([a-z:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

// findPicture returns the first og:image of a page.
func findPicture(page string) string {
	for _, tag := range metaTag.FindAllString(comments.ReplaceAllString(page, ""), -1) {
		attr := map[string]string{}
		for _, m := range metaAttr.FindAllStringSubmatch(tag, -1) {
			attr[strings.ToLower(m[1])] = strings.TrimSpace(html.UnescapeString(m[2] + m[3] + m[4]))
		}
		switch strings.ToLower(attr["property"] + attr["name"]) {
		case "og:image", "og:image:url", "og:image:secure_url":
			if attr["content"] != "" {
				return attr["content"]
			}
		}
	}
	return ""
}
