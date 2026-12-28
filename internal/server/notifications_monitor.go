package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/notify"
)

const (
	monitorInterval    = 60 * time.Second
	dnsGracePeriod     = 30 * time.Minute
	certWarningWindow  = 14 * 24 * time.Hour
	repeatInterval     = 24 * time.Hour
	diskRaiseThreshold = 85
	diskResolveBelow   = 80
)

// StartNotificationMonitor runs one background goroutine checking crash loops (apps + databases),
// certificate renewal failures (including panel domain), DNS problems (>30m on live apps), disk
// usage (>85% raise / <80% resolve), and cached update availability. It stops cleanly with ctx.
func (s *Server) StartNotificationMonitor(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(monitorInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runNotificationCheckOnce(ctx, time.Now().UTC())
			}
		}
	}()
}

// runNotificationCheckOnce executes one sweep of all background notification checks.
func (s *Server) runNotificationCheckOnce(ctx context.Context, now time.Time) {
	s.checkDiskHigh(ctx, now)
	s.checkCertificatesAndDNS(ctx, now)
	s.checkCrashLoops(ctx, now)
	s.checkCachedUpdate(ctx)
}

func (s *Server) checkDiskHigh(ctx context.Context, now time.Time) {
	if s.cfg.Deploy == nil {
		return
	}
	pct, ok := s.cfg.Deploy.DiskUsedPercent(ctx)
	if !ok {
		return
	}
	const dedupeKey = "disk:high"
	if pct > diskRaiseThreshold {
		s.emitNotification(ctx, notify.Event{
			Event:    "disk_high",
			Severity: "warning",
			Title:    fmt.Sprintf("Disk usage high (%d%%)", pct),
			Detail:   "Server storage is above 85%. Free space on the Server page to avoid blocked deploys.",
			Href:     "/server",
		}, dedupeKey, repeatInterval)
	} else if pct < diskResolveBelow {
		_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, dedupeKey, now)
	}
}

func (s *Server) checkCertificatesAndDNS(ctx context.Context, now time.Time) {
	if s.cfg.Deploy == nil {
		return
	}
	certs := s.cfg.Deploy.Certificates()

	// Check panel domain certificate.
	if panelDomain, err := s.cfg.Store.GetSetting(ctx, "panel_domain"); err == nil && strings.TrimSpace(panelDomain) != "" {
		panelDomain = strings.TrimSpace(panelDomain)
		panelKey := "cert:panel:" + panelDomain
		if info, ok := certs[panelDomain]; ok && !info.NotAfter.IsZero() && info.NotAfter.Sub(now) <= certWarningWindow {
			s.emitNotification(ctx, notify.Event{
				Event:    "cert_renewal_failing",
				Severity: "warning",
				Title:    "Certificate expiring soon",
				Detail:   fmt.Sprintf("Panel domain %s certificate expires within 14 days.", panelDomain),
				Href:     "/domains",
			}, panelKey, repeatInterval)
		} else if ok {
			_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, panelKey, now)
		}
	}

	apps, err := s.cfg.Store.ListApps(ctx)
	if err != nil {
		return
	}
	for _, app := range apps {
		domains, err := s.cfg.Store.ListDomainsByApp(ctx, app.ID)
		if err != nil {
			continue
		}
		for _, d := range domains {
			// DNS problem: only after 30 minutes unverified on a live app.
			dnsKey := "dns:" + d.Domain
			isLive := app.ActiveReleaseID != nil && *app.ActiveReleaseID != ""
			verified := d.DNSVerifiedAt != nil && *d.DNSVerifiedAt != ""
			if isLive && !verified {
				createdAt, pErr := time.Parse(time.RFC3339, d.CreatedAt)
				if pErr == nil && now.Sub(createdAt) >= dnsGracePeriod {
					appID := app.ID
					projID := app.ProjectID
					s.emitNotification(ctx, notify.Event{
						Event:     "dns_problem",
						Severity:  "warning",
						Title:     "DNS not verified",
						Detail:    fmt.Sprintf("Domain %s on %s is still not pointing to this server.", d.Domain, app.Name),
						Href:      "/apps/" + app.ID + "/domains",
						AppID:     &appID,
						ProjectID: &projID,
					}, dnsKey, 0)
				}
			} else if verified {
				_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, dnsKey, now)
			}

			// Certificate renewal failure within 14 days of expiry (or recorded failure).
			certKey := "cert:" + d.Domain
			if d.CertFailedAt != nil {
				appID := app.ID
				projID := app.ProjectID
				s.emitNotification(ctx, notify.Event{
					Event:     "cert_renewal_failing",
					Severity:  "error",
					Title:     "Certificate renewal failing",
					Detail:    fmt.Sprintf("Certificate renewal failed for %s (%s).", d.Domain, app.Name),
					Href:      "/apps/" + app.ID + "/domains",
					AppID:     &appID,
					ProjectID: &projID,
				}, certKey, repeatInterval)
			} else if info, ok := certs[d.Domain]; ok && !info.NotAfter.IsZero() && info.NotAfter.Sub(now) <= certWarningWindow {
				appID := app.ID
				projID := app.ProjectID
				s.emitNotification(ctx, notify.Event{
					Event:     "cert_renewal_failing",
					Severity:  "warning",
					Title:     "Certificate expiring soon",
					Detail:    fmt.Sprintf("Certificate for %s (%s) expires within 14 days.", d.Domain, app.Name),
					Href:      "/apps/" + app.ID + "/domains",
					AppID:     &appID,
					ProjectID: &projID,
				}, certKey, repeatInterval)
			} else {
				_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, certKey, now)
			}
		}
	}
}

func (s *Server) checkCrashLoops(ctx context.Context, now time.Time) {
	if s.cfg.Deploy == nil {
		return
	}
	apps, err := s.cfg.Store.ListApps(ctx)
	if err != nil {
		return
	}
	dbs, err := s.cfg.Store.ListDatabases(ctx)
	if err != nil {
		return
	}

	type unitTarget struct {
		unit      string
		kind      string // "app" or "database"
		id        string
		name      string
		projectID string
	}
	targets := make([]unitTarget, 0, len(apps)+len(dbs))
	for _, a := range apps {
		if a.ActiveReleaseID == nil || *a.ActiveReleaseID == "" {
			continue
		}
		dep, dErr := s.cfg.Store.GetDeployment(ctx, *a.ActiveReleaseID)
		if dErr != nil || dep.Status != "active" {
			continue
		}
		unit := fmt.Sprintf("dermaga-%s-r%d.service", a.Name, dep.ReleaseNumber)
		targets = append(targets, unitTarget{unit: unit, kind: "app", id: a.ID, name: a.Name, projectID: a.ProjectID})
	}
	for _, db := range dbs {
		if db.DesiredState != "running" {
			continue
		}
		unit := fmt.Sprintf("dermaga-db-%s.service", db.Name)
		targets = append(targets, unitTarget{unit: unit, kind: "database", id: db.ID, name: db.Name, projectID: db.ProjectID})
	}
	if len(targets) == 0 {
		return
	}

	// Single systemctl --user show call for ALL app and database units.
	args := []string{"--user", "show", "-p", "Id,ActiveState,SubState,Result,NRestarts"}
	for _, t := range targets {
		args = append(args, t.unit)
	}
	out, err := s.cfg.Deploy.Host().RunCommand(ctx, "systemctl", args...)
	if err != nil {
		return
	}
	states := parseSystemctlShowBatch(string(out))
	for _, t := range targets {
		st, ok := states[t.unit]
		if !ok {
			continue
		}
		crashing := s.cfg.Deploy.RecordAndCheckCrashLoop(t.unit, now, st.activeState, st.subState, st.result, st.nRestarts)
		dedupeKey := "crash:" + t.kind + ":" + t.id
		if crashing {
			var appID *string
			href := "/databases/" + t.id
			if t.kind == "app" {
				id := t.id
				appID = &id
				href = "/apps/" + t.id + "/logs"
			}
			projID := t.projectID
			s.emitNotification(ctx, notify.Event{
				Event:     "app_crash",
				Severity:  "error",
				Title:     fmt.Sprintf("%s is crashing", t.name),
				Detail:    fmt.Sprintf("The %s %s entered a crash loop or stopped restarting.", t.kind, t.name),
				Href:      href,
				AppID:     appID,
				ProjectID: &projID,
			}, dedupeKey, 0)
		} else {
			_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, dedupeKey, now)
		}
	}
}

type unitShowState struct {
	activeState string
	subState    string
	result      string
	nRestarts   int
}

func parseSystemctlShowBatch(out string) map[string]unitShowState {
	res := make(map[string]unitShowState)
	for _, block := range strings.Split(strings.TrimSpace(out), "\n\n") {
		var id string
		var st unitShowState
		for _, line := range strings.Split(block, "\n") {
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			switch k {
			case "Id":
				id = strings.TrimSpace(v)
			case "ActiveState":
				st.activeState = strings.TrimSpace(v)
			case "SubState":
				st.subState = strings.TrimSpace(v)
			case "Result":
				st.result = strings.TrimSpace(v)
			case "NRestarts":
				st.nRestarts, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		if id != "" {
			res[id] = st
		}
	}
	return res
}

func (s *Server) checkCachedUpdate(ctx context.Context) {
	raw, err := s.cfg.Store.GetSetting(ctx, "update_status_cache")
	if err != nil || raw == "" {
		return
	}
	var cached struct {
		Available     bool   `json:"available"`
		LatestVersion string `json:"latest_version"`
	}
	if err := json.Unmarshal([]byte(raw), &cached); err != nil || !cached.Available || cached.LatestVersion == "" {
		return
	}
	s.emitNotification(ctx, notify.Event{
		Event:    "update_available",
		Severity: "info",
		Title:    fmt.Sprintf("Update available: %s", cached.LatestVersion),
		Detail:   "A newer version of Dermaga is available on the Updates page.",
		Href:     "/settings/updates",
	}, "update:"+cached.LatestVersion, 0)
}
