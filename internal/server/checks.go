package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"dermaga/internal/deploy"
	"dermaga/internal/doctor"
	"dermaga/internal/traefik"
)

const (
	settingAutoChecks   = "checks"             // JSON of AutomaticChecks
	settingCertificates = "certificates.known" // JSON: domain to the end of its certificate
	autoCleanupEvery    = 6 * time.Hour        // a full disk that a clean-up cannot empty is not cleaned every minute
)

// AutomaticChecks are the checks that Settings → Automatic checks turns on and off.
type AutomaticChecks struct {
	Disk         bool `json:"disk"`
	Certificates bool `json:"certificates"`
	Restart      bool `json:"restart"`
}

func (s *Server) automaticChecks(ctx context.Context) AutomaticChecks {
	c := AutomaticChecks{Disk: true, Certificates: true, Restart: true}
	if raw, err := s.cfg.Store.GetSetting(ctx, settingAutoChecks); err == nil {
		_ = json.Unmarshal([]byte(raw), &c)
	}
	return c
}

func (s *Server) handleGetChecks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.automaticChecks(r.Context()))
}

func (s *Server) handleSaveChecks(w http.ResponseWriter, r *http.Request) {
	next := s.automaticChecks(r.Context())
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&next); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	raw, _ := json.Marshal(next)
	if err := s.cfg.Store.SetSetting(r.Context(), settingAutoChecks, string(raw)); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save the automatic checks")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", panelUser, "checks_update", "Changed the automatic checks", nil,
		map[string]any{"disk": next.Disk, "certificates": next.Certificates, "restart": next.Restart})
	writeJSON(w, http.StatusOK, next)
}

// cleanWhenFull removes old versions when the disk passes the mark, next to the daily clean-up.
func (s *Server) cleanWhenFull(ctx context.Context, pct int, now time.Time) {
	if pct <= deploy.DiskCleanupPercent || now.Sub(s.lastAutoCleanup) < autoCleanupEvery {
		return
	}
	s.lastAutoCleanup = now
	_, _ = s.cfg.Deploy.RunCleanup(ctx, "daemon")
}

// withoutRestart leaves the restart check out while it is turned off.
func (s *Server) withoutRestart(ctx context.Context, results []doctor.Result) []doctor.Result {
	if s.automaticChecks(ctx).Restart {
		return results
	}
	return slices.DeleteFunc(results, func(r doctor.Result) bool { return r.Name == doctor.RestartCheck })
}

// noteCertificates records a new or renewed certificate. Traefik does both by itself, so dermaga only
// sees that the end date moved.
func (s *Server) noteCertificates(ctx context.Context, certs map[string]traefik.Certificate) {
	known := map[string]time.Time{}
	raw, err := s.cfg.Store.GetSetting(ctx, settingCertificates)
	first := err != nil
	if !first {
		_ = json.Unmarshal([]byte(raw), &known)
	}
	changed := first
	for domain, info := range certs {
		before, seen := known[domain]
		if info.NotAfter.IsZero() || seen && !info.NotAfter.After(before) {
			continue
		}
		known[domain], changed = info.NotAfter.UTC(), true
		if first {
			continue // what was there before dermaga looked is not news
		}
		event, what := "cert_created", "Made the certificate of "
		if seen {
			event, what = "cert_renewed", "Renewed the certificate of "
		}
		var appID *string // nil for the panel's own address
		if id, err := s.cfg.Store.DomainOwner(ctx, domain); err == nil && id != "" {
			appID = &id
		}
		_ = s.cfg.Store.RecordAudit(ctx, "daemon", "system", event, what+domain, appID, map[string]any{"domain": domain})
	}
	if changed {
		if b, err := json.Marshal(known); err == nil {
			_ = s.cfg.Store.SetSetting(ctx, settingCertificates, string(b))
		}
	}
}

// handleRestartTraefik restarts Traefik. Its sockets belong to systemd, so new visitors wait meanwhile.
func (s *Server) handleRestartTraefik(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Host == nil {
		writeError(w, http.StatusServiceUnavailable, "the server cannot be reached")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 12*time.Second) // this request came through Traefik
	defer cancel()
	out, err := s.cfg.Host.RunCommand(ctx, "systemctl", "--user", "restart", "traefik.service")
	details := map[string]any{"outcome": "completed"}
	if err != nil {
		details["outcome"] = "failed"
	}
	_ = s.cfg.Store.RecordAudit(context.WithoutCancel(ctx), "panel", panelUser, "traefik_restart", "Restarted Traefik", nil, details)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Traefik did not start again: "+strings.TrimSpace(string(out)))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

// CleanupEstimateResponse is returned by GET /api/system/cleanup.
type CleanupEstimateResponse struct {
	FreeBytes int64 `json:"free_bytes"` // at least this much
}

func (s *Server) handleCleanupEstimate(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusServiceUnavailable, "deploy engine is unavailable")
		return
	}
	n, err := s.cfg.Deploy.CleanupEstimate(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not measure it: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, CleanupEstimateResponse{FreeBytes: n})
}

// systemName reads the name of the system, such as Debian GNU/Linux 13 (trixie).
func systemName() string {
	raw, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

// traefikVersion is the version this dermaga pins: the tag of traefik.Image.
func traefikVersion() string {
	_, tag, _ := strings.Cut(shortImage(traefik.Image), ":")
	return tag
}
