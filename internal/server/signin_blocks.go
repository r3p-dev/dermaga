package server

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// The panel jail of fail2ban as the installer writes it (HOST-8, setup_fail2ban in install/install.sh):
// this many wrong tries within the window close ports 80 and 443 for the address.
const (
	signinBlockTries  = 10
	signinBlockWindow = 10 * time.Minute
	signinBlockFor    = time.Hour
)

// BlockedAddress is an address that tried to sign in too many times.
type BlockedAddress struct {
	Address string    `json:"address"`
	Tries   int       `json:"tries"`
	Until   time.Time `json:"until"`
	// ByFirewall: only root can lift it. Otherwise the panel itself makes the address wait.
	ByFirewall bool `json:"by_firewall"`
}

// SigninProtectionResponse is returned by GET /api/settings/signin-blocks.
type SigninProtectionResponse struct {
	Tries          int              `json:"tries"`
	WindowMinutes  int              `json:"window_minutes"`
	BlockMinutes   int              `json:"block_minutes"`
	BlockedToday   int              `json:"blocked_today"`
	Blocked        []BlockedAddress `json:"blocked"`
	UnblockCommand string           `json:"unblock_command"`
}

// firewallBlocks replays the recorded wrong tries the way fail2ban counts them. dermaga runs without
// root, so it cannot ask fail2ban itself.
func firewallBlocks(tries map[string][]time.Time, now time.Time) (blocked []BlockedAddress, today int) {
	for addr, times := range tries {
		if ip, err := netip.ParseAddr(addr); err != nil || ip.IsLoopback() {
			continue // ignoreip in the jail
		}
		slices.SortFunc(times, time.Time.Compare)
		var window []time.Time
		var until time.Time
		count, hit := 0, false
		for _, t := range times {
			if t.Before(until) {
				count++ // requests that were already on their way
				continue
			}
			window = append(window, t)
			for len(window) > 0 && t.Sub(window[0]) > signinBlockWindow {
				window = window[1:]
			}
			if len(window) >= signinBlockTries {
				until, count, window = t.Add(signinBlockFor), len(window), nil
				hit = hit || t.After(now.Add(-24*time.Hour))
			}
		}
		if hit {
			today++
		}
		if until.After(now) {
			blocked = append(blocked, BlockedAddress{Address: addr, Tries: count, Until: until, ByFirewall: true})
		}
	}
	return blocked, today
}

func (s *Server) handleSigninBlocks(w http.ResponseWriter, r *http.Request) {
	now := s.now().UTC()
	tries, err := s.cfg.Store.FailedLogins(r.Context(), now.Add(-24*time.Hour-signinBlockFor))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the wrong sign-ins")
		return
	}
	blocked, today := firewallBlocks(tries, now)
	known := map[string]bool{}
	for _, b := range blocked {
		known[b.Address] = true
	}
	for _, b := range s.rateLimiter.Blocked() {
		if !known[b.Identifier] {
			blocked = append(blocked, BlockedAddress{Address: b.Identifier, Tries: b.Failures, Until: b.Until.UTC()})
		}
	}
	slices.SortFunc(blocked, func(a, b BlockedAddress) int {
		if c := b.Until.Compare(a.Until); c != 0 {
			return c
		}
		return strings.Compare(a.Address, b.Address)
	})
	if blocked == nil {
		blocked = []BlockedAddress{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, SigninProtectionResponse{
		Tries: signinBlockTries, WindowMinutes: int(signinBlockWindow.Minutes()), BlockMinutes: int(signinBlockFor.Minutes()),
		BlockedToday: today, Blocked: blocked,
		UnblockCommand: "sudo fail2ban-client set dermaga-panel unbanip --all",
	})
}

// handleUnblockSignin ends the waits of the panel itself; the response lists what the firewall still holds.
func (s *Server) handleUnblockSignin(w http.ResponseWriter, r *http.Request) {
	s.rateLimiter.Reset()
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", panelUser, "login_unblocked", "Ended the waits at sign-in for all addresses", nil, nil)
	s.handleSigninBlocks(w, r)
}
