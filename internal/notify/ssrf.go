package notify

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var (
	ErrWebhookHTTPSOnly      = errors.New("webhook URL must use https://")
	ErrWebhookUserInfo       = errors.New("webhook URL must not include a username or password")
	ErrWebhookInvalidURL     = errors.New("webhook URL is invalid")
	ErrWebhookBlockedAddress = errors.New("webhook URL points to a blocked internal or reserved address")
	ErrTelegramChatIDMissing = errors.New("telegram webhook URL must include a chat_id query parameter")
)

var blockedPrefixes = mustParsePrefixes(
	"0.0.0.0/8",      // unspecified / "this host on this network"
	"10.0.0.0/8",     // RFC 1918 private
	"100.64.0.0/10",  // CGNAT
	"127.0.0.0/8",    // IPv4 loopback
	"169.254.0.0/16", // IPv4 link-local
	"172.16.0.0/12",  // RFC 1918 private
	"192.0.0.0/24",   // IETF protocol assignments
	"192.168.0.0/16", // RFC 1918 private
	"198.18.0.0/15",  // benchmarking
	"224.0.0.0/4",    // IPv4 multicast
	"240.0.0.0/4",    // reserved + broadcast 255.255.255.255/32
	"::/96",          // deprecated IPv4-compatible IPv6
	"::/128",         // IPv6 unspecified
	"::1/128",        // IPv6 loopback
	"64:ff9b::/96",   // NAT64 IPv4-embedded IPv6
	"64:ff9b:1::/48", // local-use NAT64
	"2002::/16",      // 6to4 IPv4-embedded IPv6
	"fc00::/7",       // IPv6 ULA
	"fe80::/10",      // IPv6 link-local
	"ff00::/8",       // IPv6 multicast
)

func mustParsePrefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(cidrs))
	for i, c := range cidrs {
		out[i] = netip.MustParsePrefix(c)
	}
	return out
}

// ValidateWebhookURL validates scheme, host, userinfo, and literal IP restrictions without DNS lookup.
// It also requires chat_id for Telegram URLs. Errors never echo the URL or tokens.
func ValidateWebhookURL(rawURL, format string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return nil, ErrWebhookInvalidURL
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, ErrWebhookHTTPSOnly
	}
	if u.User != nil {
		return nil, ErrWebhookUserInfo
	}
	if strings.Contains(u.Hostname(), "%") {
		return nil, ErrWebhookBlockedAddress
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		if ip.Zone() != "" || IsBlockedAddr(ip) {
			return nil, ErrWebhookBlockedAddress
		}
	}
	if strings.EqualFold(u.Hostname(), "localhost") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".localhost") {
		return nil, ErrWebhookBlockedAddress
	}
	resolved := ResolveWebhookFormat(u, format)
	if resolved == "telegram" && strings.TrimSpace(u.Query().Get("chat_id")) == "" {
		return nil, ErrTelegramChatIDMissing
	}
	return u, nil
}

// IsBlockedAddr returns true if addr (with any IPv6 zone stripped and IPv4-mapped IPv6 unmapped)
// falls in any blocked SSRF range.
func IsBlockedAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.WithZone("").Unmap()
	for _, p := range blockedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// SafeDialer returns a net.Dialer whose Control hook checks every connected IP address after
// DNS resolution, preventing DNS rebinding and IPv4-mapped IPv6 bypasses.
func SafeDialer() *net.Dialer {
	return &net.Dialer{
		Timeout:   WebhookTimeout,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return ErrWebhookBlockedAddress
			}
			addr, err := netip.ParseAddr(host)
			if err != nil || IsBlockedAddr(addr) {
				return ErrWebhookBlockedAddress
			}
			return nil
		},
	}
}
