package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/auth"
)

// publicKey marks a request that came in on panel.sock, i.e. through Traefik and the relay (PNL-1).
type publicKey struct{}

func isPublic(r *http.Request) bool { return r.Context().Value(publicKey{}) != nil }

// sessionCookieName is the __Host- cookie on the public panel and the plain one on loopback, which is
// plain HTTP through the SSH tunnel (LAP-1) where a Secure cookie would not be sent.
func sessionCookieName(r *http.Request) string {
	if isPublic(r) {
		return auth.SecureSessionCookieName
	}
	return auth.SessionCookieName
}

// clientIPFromRequest is the TCP peer on loopback. On panel.sock the peer is the relay, so it is
// X-Real-Ip, which Traefik sets to its own TCP peer: its entry points trust no forwarded headers,
// so a client cannot choose it (PNL-1, M12 spike 2). IPv4-mapped IPv6 is unmapped for fail2ban.
func clientIPFromRequest(r *http.Request) string {
	raw := r.RemoteAddr
	if isPublic(r) {
		raw = r.Header.Get("X-Real-Ip")
	} else if h, _, err := net.SplitHostPort(raw); err == nil {
		raw = h
	}
	if a, err := netip.ParseAddr(strings.TrimSpace(raw)); err == nil {
		return a.Unmap().String()
	}
	return raw
}

// logFailedLogin writes the one fixed line fail2ban's dermaga-panel jail matches (HOST-8).
func (s *Server) logFailedLogin(r *http.Request) {
	w := s.cfg.FailLog
	if w == nil {
		w = os.Stdout
	}
	_, _ = fmt.Fprintf(w, "dermaga: panel login failed from %s\n", clientIPFromRequest(r))
}

// publicMiddleware guards panel.sock (PNL-1): the panel only on the panel domain, the webhook on the
// panel domain and, until it moves (GHA-9), on the old hook domain; everything else gets 404.
// Mutating requests need Origin https://<panel domain>.
// PanelHandler serves what arrives on panel.sock through Traefik (PNL-1).
func (s *Server) PanelHandler() http.Handler { return limitBody(s.publicMiddleware(s.mux)) }

func (s *Server) publicMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		panelDomain, _ := s.cfg.Store.GetSetting(r.Context(), access.SettingPanelDomain)
		if r.URL.Path == "/hooks/github-app" && s.cfg.Hooks != nil {
			hookDomain, _ := s.cfg.Store.GetSetting(r.Context(), auth.SettingHookDomain)
			if host != "" && (host == panelDomain || host == hookDomain) {
				s.cfg.Hooks.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}
		if panelDomain == "" || host != panelDomain {
			http.NotFound(w, r)
			return
		}
		if !checkMutating(w, r, "https://"+panelDomain) {
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), publicKey{}, true)))
	})
}

// gatedListener drops every connection until open() is true: panel.sock answers nothing, not even a
// 404, before an admin password exists (PNL-1).
type gatedListener struct {
	net.Listener
	open func() bool
}

func (l gatedListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil || l.open() {
			return c, err
		}
		_ = c.Close()
	}
}

// adminPasswordSet reports whether an admin password exists; once true it stays true.
func (s *Server) adminPasswordSet(set *atomic.Bool) func() bool {
	return func() bool {
		if set.Load() {
			return true
		}
		if _, err := s.cfg.Store.GetSetting(context.Background(), auth.SettingAdminPassword); err == nil {
			set.Store(true)
		}
		return set.Load()
	}
}

// StartPanelSocket serves the public panel on PanelSocketPath (0600; the relay reaches it, DEC-30).
func (s *Server) StartPanelSocket() error {
	if err := os.MkdirAll(filepath.Dir(s.cfg.PanelSocketPath), 0700); err != nil {
		return fmt.Errorf("creating socket directory: %w", err)
	}
	_ = os.Remove(s.cfg.PanelSocketPath)
	l, err := net.Listen("unix", s.cfg.PanelSocketPath)
	if err != nil {
		return fmt.Errorf("listening on panel socket: %w", err)
	}
	if err := os.Chmod(s.cfg.PanelSocketPath, 0600); err != nil {
		_ = l.Close()
		return fmt.Errorf("chmod panel socket: %w", err)
	}
	var set atomic.Bool
	srv := &http.Server{
		Handler:           s.PanelHandler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	s.mu.Lock()
	s.panelServer = srv
	s.mu.Unlock()
	go func() { _ = srv.Serve(gatedListener{Listener: l, open: s.adminPasswordSet(&set)}) }()
	return nil
}
