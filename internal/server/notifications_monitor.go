package server

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/deploy"
	"dermaga/internal/name"
	"dermaga/internal/notify"
	"dermaga/internal/update"

	"golang.org/x/mod/semver"
)

const (
	monitorInterval   = 60 * time.Second
	dnsGracePeriod    = 30 * time.Minute
	certWarningWindow = 14 * 24 * time.Hour
	repeatInterval    = 24 * time.Hour
	updateCheckEvery  = 24 * time.Hour
	diskResolveBelow  = 75 // under the mark, so that a disk around it is one problem and not many

	settingLastAutoUpdateCheck = "update.last_auto_check_at"
)

// StartNotificationMonitor runs one background goroutine checking crash loops (apps + databases),
// certificate renewal failures (including panel domain), DNS problems (>30m on live apps), disk
// usage (80% raise / <75% resolve), orphaned open notifications, and real update availability
// (checking at most once per 24h), and a second one for the website pictures. It stops cleanly with ctx or StopNotificationMonitor.
func (s *Server) StartNotificationMonitor(ctx context.Context) {
	s.monitorMu.Lock()
	if s.monitorCancel != nil {
		s.monitorMu.Unlock()
		return
	}
	mctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.monitorCancel = cancel
	s.monitorDone = done
	s.monitorMu.Unlock()

	interval := s.cfg.MonitorInterval
	if interval <= 0 {
		interval = monitorInterval
	}
	every := func(what func()) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-mctx.Done():
				return
			case <-ticker.C:
				what()
			}
		}
	}
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		// On its own: a slow website must not hold up the checks.
		wg.Go(func() { every(func() { s.refreshPictures(mctx) }) })
		every(func() { s.runNotificationCheckOnce(mctx, s.now().UTC()) })
		wg.Wait()
	}()
}

// StopNotificationMonitor cancels the monitor goroutine and waits up to 5 seconds for it to exit.
func (s *Server) StopNotificationMonitor() {
	s.monitorMu.Lock()
	cancel := s.monitorCancel
	done := s.monitorDone
	s.monitorCancel = nil
	s.monitorDone = nil
	s.monitorMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
}

// runNotificationCheckOnce executes one sweep of all background notification checks.
func (s *Server) runNotificationCheckOnce(ctx context.Context, now time.Time) {
	s.reconcileOrphanNotifications(ctx, now)
	checks := s.automaticChecks(ctx)
	if checks.Disk {
		s.checkDiskHigh(ctx, now)
	}
	if checks.Certificates {
		s.checkCertificatesAndDNS(ctx, now)
	}
	s.checkCrashLoops(ctx, now)
	s.checkUpdateAvailable(ctx, now)
}

// reconcileOrphanNotifications resolves open problem notifications whose subject app, database,
// domain, or panel domain no longer exists (or whose database has been stopped).
func (s *Server) reconcileOrphanNotifications(ctx context.Context, now time.Time) {
	open, err := s.cfg.Store.ListOpenProblemNotifications(ctx)
	if err != nil || len(open) == 0 {
		return
	}
	apps, err := s.cfg.Store.ListApps(ctx)
	if err != nil {
		return
	}
	appExists := make(map[string]bool, len(apps))
	domainExists := make(map[string]bool)
	domainsOK := true
	for _, a := range apps {
		appExists[a.ID] = true
		domains, dErr := s.cfg.Store.ListDomainsByApp(ctx, a.ID)
		if dErr != nil {
			domainsOK = false
			continue
		}
		for _, d := range domains {
			domainExists[d.Domain] = true
		}
	}

	dbs, err := s.cfg.Store.ListDatabases(ctx)
	if err != nil {
		return
	}
	dbRunning := make(map[string]bool, len(dbs))
	dbExists := make(map[string]bool, len(dbs))
	for _, db := range dbs {
		dbExists[db.ID] = true
		if db.DesiredState == "running" {
			dbRunning[db.ID] = true
		}
	}

	panelDomain, _ := s.cfg.Store.GetSetting(ctx, access.SettingPanelDomain)
	panelDomain = strings.TrimSpace(panelDomain)

	for _, n := range open {
		key := n.DedupeKey
		switch {
		case strings.HasPrefix(key, "crash:app:"):
			id := strings.TrimPrefix(key, "crash:app:")
			if !appExists[id] {
				_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, key, now)
			}
		case strings.HasPrefix(key, "crash:database:"):
			id := strings.TrimPrefix(key, "crash:database:")
			if !dbExists[id] || !dbRunning[id] {
				_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, key, now)
			}
		case strings.HasPrefix(key, "backup:"):
			id := strings.TrimPrefix(key, "backup:")
			if !dbExists[id] {
				_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, key, now)
			}
		case strings.HasPrefix(key, "dns:"):
			if !domainsOK {
				continue
			}
			dom := strings.TrimPrefix(key, "dns:")
			if !domainExists[dom] {
				_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, key, now)
			}
		case strings.HasPrefix(key, "cert:panel:"):
			dom := strings.TrimPrefix(key, "cert:panel:")
			if panelDomain == "" || dom != panelDomain {
				_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, key, now)
			}
		case strings.HasPrefix(key, "cert:"):
			if !domainsOK {
				continue
			}
			dom := strings.TrimPrefix(key, "cert:")
			if !domainExists[dom] {
				_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, key, now)
			}
		}
	}
}

func (s *Server) checkDiskHigh(ctx context.Context, now time.Time) {
	if s.cfg.Deploy == nil {
		return
	}
	pct, ok := s.cfg.Deploy.DiskUsedPercent(ctx)
	if !ok {
		return
	}
	s.cleanWhenFull(ctx, pct, now)
	const dedupeKey = "disk:high"
	if pct >= deploy.DiskWarnPercent {
		s.emitNotification(ctx, notify.Event{
			Event:    "disk_high",
			Severity: "warning",
			Title:    fmt.Sprintf("Disk usage high (%d%%)", pct),
			Detail:   fmt.Sprintf("Old app versions are removed at %d%%, and new versions are refused at 95%%. See what takes up space on the Server page.", deploy.DiskCleanupPercent),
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
	s.noteCertificates(ctx, certs)

	// Check panel domain certificate.
	if panelDomain, err := s.cfg.Store.GetSetting(ctx, access.SettingPanelDomain); err == nil && strings.TrimSpace(panelDomain) != "" {
		panelDomain = strings.TrimSpace(panelDomain)
		panelKey := "cert:panel:" + panelDomain
		if info, ok := certs[panelDomain]; ok && !info.NotAfter.IsZero() && info.NotAfter.Sub(now) <= certWarningWindow {
			s.emitNotification(ctx, notify.Event{
				Event:    "cert_renewal_failing",
				Severity: "warning",
				Title:    panelDomain + " needs attention",
				Detail:   "The secure connection of the panel ends within 14 days.",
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
						Title:     d.Domain + " needs attention",
						Detail:    "Its address does not point here.",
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
					Title:     d.Domain + " needs attention",
					Detail:    "Its secure connection could not be renewed.",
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
					Title:     d.Domain + " needs attention",
					Detail:    "Its secure connection ends within 14 days.",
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
		if a.Stopped() { // stopped by the owner (RUN-4): nothing to alert about
			_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, "crash:app:"+a.ID, now)
			continue
		}
		// Skip apps while they are actively deploying or queued.
		if s.cfg.Deploy.IsAppDeploying(a.ID) {
			continue
		}
		dep, dErr := s.cfg.Store.GetDeployment(ctx, *a.ActiveReleaseID)
		if dErr != nil || dep.Status != "active" {
			continue
		}
		unit := name.AppServiceName(a.UnitName, dep.ReleaseNumber)
		targets = append(targets, unitTarget{unit: unit, kind: "app", id: a.ID, name: a.DisplayName, projectID: a.ProjectID})
	}
	for _, db := range dbs {
		if db.DesiredState != "running" {
			continue
		}
		unit := name.DatabaseServiceName(db.UnitName)
		targets = append(targets, unitTarget{unit: unit, kind: "database", id: db.ID, name: db.DisplayName, projectID: db.ProjectID})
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
		dedupeKey := "crash:" + t.kind + ":" + t.id
		if open, _ := s.cfg.Store.GetOpenNotificationByDedupeKey(ctx, dedupeKey); open != nil {
			s.cfg.Deploy.SeedCrashLoopIfUnknown(t.unit, now)
		}
		crashing := s.cfg.Deploy.RecordAndCheckCrashLoop(t.unit, now, st.activeState, st.subState, st.result, st.nRestarts)
		if crashing {
			var appID *string
			href := "/databases/" + t.id
			if t.kind == "app" {
				id := t.id
				appID = &id
				href = "/apps/" + t.id + "/logs"
			}
			projID := t.projectID
			detail := "It keeps crashing."
			if st.nRestarts > 1 {
				detail = fmt.Sprintf("It crashed %d times.", st.nRestarts)
			}
			s.emitNotification(ctx, notify.Event{
				Event:     "app_crash",
				Severity:  "error",
				Title:     t.name + " stopped working",
				Detail:    detail,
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

// checkUpdateAvailable reads the update manager's real status, performing at most one remote
// release check every 24 hours (persisted in SQLite so restarts do not re-check).
// Open update notifications are kept across restarts and failed checks; they resolve only when
// the installed version is equal to or newer than the notification's version, when replaced by a
// newer release, or after a successful check that found nothing newer.
func (s *Server) checkUpdateAvailable(ctx context.Context, now time.Time) {
	if s.cfg.Updates == nil {
		return
	}
	shouldCheck := true
	if raw, err := s.cfg.Store.GetSetting(ctx, settingLastAutoUpdateCheck); err == nil && raw != "" {
		if last, pErr := time.Parse(time.RFC3339, raw); pErr == nil && now.Sub(last) < updateCheckEvery {
			shouldCheck = false
		}
	}
	checkedSucceeded := false
	if shouldCheck {
		_ = s.cfg.Store.SetSetting(ctx, settingLastAutoUpdateCheck, now.Format(time.RFC3339))
		if _, err := s.cfg.Updates.Check(ctx); err == nil {
			checkedSucceeded = true
		}
	}

	st := s.cfg.Updates.Status(ctx)
	if st.Available != nil && st.Available.Tag != "" {
		targetKey := "update:" + st.Available.Tag
		if isVersionAtLeast(st.Current, st.Available.Tag) {
			_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, targetKey, now)
			s.resolveOpenUpdatesUpTo(ctx, st.Current, now)
			return
		}
		s.emitNotification(ctx, notify.Event{
			Event:    "update_available",
			Severity: "info",
			Title:    "dermaga " + strings.TrimPrefix(st.Available.Tag, "v") + " is ready",
			Detail:   "See what is new.",
			Href:     "/settings/updates",
		}, targetKey, 0)
		// Resolve any older open update notifications replaced by this release.
		if open, err := s.cfg.Store.ListOpenProblemNotifications(ctx); err == nil {
			for _, n := range open {
				if n.Event == "update_available" && n.DedupeKey != targetKey {
					_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, n.DedupeKey, now)
				}
			}
		}
		return
	}

	// Always resolve open update notifications whose target version is now installed or older.
	s.resolveOpenUpdatesUpTo(ctx, st.Current, now)
	// Resolve remaining open update notifications ONLY after a successful check that found nothing newer.
	if checkedSucceeded && st.State == update.StateIdle {
		_, _ = s.cfg.Store.ResolveNotificationsByEvent(ctx, "update_available", now)
	}
}

func (s *Server) resolveOpenUpdatesUpTo(ctx context.Context, current string, now time.Time) {
	if current == "" {
		return
	}
	open, err := s.cfg.Store.ListOpenProblemNotifications(ctx)
	if err != nil {
		return
	}
	for _, n := range open {
		if n.Event != "update_available" || !strings.HasPrefix(n.DedupeKey, "update:") {
			continue
		}
		tag := strings.TrimPrefix(n.DedupeKey, "update:")
		if isVersionAtLeast(current, tag) {
			_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, n.DedupeKey, now)
		}
	}
}

func isVersionAtLeast(current, target string) bool {
	if current == "" || target == "" {
		return false
	}
	if current == target {
		return true
	}
	cur := current
	if !strings.HasPrefix(cur, "v") {
		cur = "v" + cur
	}
	tgt := target
	if !strings.HasPrefix(tgt, "v") {
		tgt = "v" + tgt
	}
	if semver.IsValid(cur) && semver.IsValid(tgt) {
		return semver.Compare(cur, tgt) >= 0
	}
	return false
}
