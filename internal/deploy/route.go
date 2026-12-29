package deploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/name"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

// DNSRecheckInterval is how often a domain whose DNS check has not passed yet is checked again (DEC-38).
const DNSRecheckInterval = 5 * time.Minute

// DefaultRouteTimeout bounds the Traefik proof of a route change. It stays below the panel's HTTP write
// timeout (15 s, SEC-15) together with PanelLockWait, so the panel always receives the result. A
// proof normally takes 2–3 s on dermaga-vm: Traefik applies file changes at most every 2 s
// (providersThrottleDuration) and the probe asks every second (rc.5 VM run).
const DefaultRouteTimeout = 8 * time.Second

// CertRetryInterval is how long a domain without a certificate stays out of the route after its
// order failed (DEC-38): Traefik retries every failed order on any config change, and Let's
// Encrypt allows 5 failed validations per hour per hostname.
const CertRetryInterval = time.Hour

// RouteSpecFor builds an app's route from its domains, for the switch, the startup reconciler and
// panel edits alike (DEC-40). Domains still waiting for DNS or after a failed order get no router.
func RouteSpecFor(app *store.App, domains []store.Domain, live, port int, sw *traefik.SwitchSpec) traefik.AppSpec {
	specs := make([]traefik.DomainSpec, 0, len(domains))
	for _, d := range domains {
		var redir, pfx string
		if d.RedirectTo != nil {
			redir = *d.RedirectTo
		}
		if d.PathPrefix != nil {
			pfx = *d.PathPrefix
		}
		specs = append(specs, traefik.DomainSpec{Domain: d.Domain, IsPrimary: d.IsPrimary, RedirectTo: redir,
			PathPrefix: pfx, StripPrefix: d.StripPrefix, Pending: !d.Routed()})
	}
	return traefik.AppSpec{AppName: app.UnitName, ReleaseNumber: live, Port: port, Domains: specs, Switch: sw,
		Headers: headerSpecOf(app.Routing), Middleware: middlewareSpecOf(app.Routing)}
}

// headerSpecOf and middlewareSpecOf turn an app's stored routing into what the renderer needs
// (DEC-42, DEC-43); server defaults are referenced, not copied.
func headerSpecOf(r store.AppRouting) traefik.HeaderSpec {
	hs := traefik.HeaderSpec{Own: r.OwnHeaders}
	for _, h := range r.Headers {
		hs.List = append(hs.List, traefik.Header{Name: h.Name, Value: h.Value})
	}
	return hs
}

func middlewareSpecOf(r store.AppRouting) traefik.MiddlewareSpec {
	m := traefik.MiddlewareSpec{
		Compress:            r.Compress,
		DefaultRateLimit:    r.RateLimit == store.RateLimitDefault,
		IPAllowList:         r.IPAllowList,
		MaxRequestBodyBytes: int64(r.MaxBodyMB) << 20,
	}
	if r.RateLimit == store.RateLimitCustom {
		m.RateLimit = &traefik.RateLimitSpec{Average: r.RateAverage, Burst: r.RateBurst}
	}
	for _, u := range r.BasicAuth {
		m.BasicAuth = append(m.BasicAuth, traefik.BasicAuthUser{Username: u.Username, Hash: u.Hash})
	}
	return m
}

func (e *Engine) routePath(app name.Unit) string {
	return filepath.Join(e.cfg.TraefikDynamicDir, name.AppDynamicFilename(app))
}

// writeRoute renders the app's route from its stored domains (see writeRouteWith).
func (e *Engine) writeRoute(ctx context.Context, app *store.App, live, port int, sw *traefik.SwitchSpec) (primary, prefix string, err error) {
	domains, err := e.store.ListDomainsByApp(ctx, app.ID)
	if err != nil {
		return "", "", fmt.Errorf("loading domains: %w", err)
	}
	return e.writeRouteWith(ctx, app, domains, live, port, sw)
}

// writeRouteWith renders the app's route with the main service on release `live` (port) and, when
// sw is set, a verify router on sw's release (DEC-16, DEC-33), and writes it atomically. It returns
// the host and path a verify request uses.
func (e *Engine) writeRouteWith(ctx context.Context, app *store.App, domains []store.Domain, live, port int, sw *traefik.SwitchSpec) (primary, prefix string, err error) {
	if app.InternalOnly { // NET-2: no route at all
		if err := e.host.Remove(e.routePath(app.UnitName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", "", fmt.Errorf("removing traefik route: %w", err)
		}
		return "", "", nil
	}
	spec := RouteSpecFor(app, domains, live, port, sw)
	spec.ReservedHost, _ = e.store.GetSetting(ctx, access.SettingPanelDomain)
	data, err := traefik.RenderApp(spec)
	if err != nil {
		return "", "", fmt.Errorf("rendering traefik route: %w", err)
	}
	if err := e.host.WriteFileAtomic(e.routePath(app.UnitName), data, 0600); err != nil {
		return "", "", fmt.Errorf("writing traefik route: %w", err)
	}
	for _, d := range spec.Domains {
		if d.IsPrimary {
			primary, prefix = d.Domain, d.PathPrefix
		}
	}
	return primary, prefix, nil
}

// ApplyRoute puts a changed route live with proof (APP-10, DEC-40) and only then calls commit,
// which saves the change in the database. domains or routing replace what is stored for the new
// route; nil keeps the stored value. It is a panel change: it waits up to PanelLockWait while the
// domain watcher proves a route, and refuses with *AppBusyError (409) naming any other change in
// progress, such as a release starting or switching (owner decisions; finding 13). An app without a
// live release has no route: commit runs at once.
func (e *Engine) ApplyRoute(ctx context.Context, appID string, domains []store.Domain, routing *store.AppRouting, commit func(context.Context) error) error {
	if err := e.lockAppForPanel(appID); err != nil {
		return err
	}
	defer e.unlockApp(appID)
	return e.applyRouteLocked(context.WithoutCancel(ctx), appID, domains, routing, commit)
}

// MakeInternal switches an app to internal only (NET-2) under its panel lock: commit saves the change,
// then the app's route is removed, so Traefik stops serving it.
func (e *Engine) MakeInternal(ctx context.Context, appID string, commit func(context.Context) error) error {
	if err := e.lockAppForPanel(appID); err != nil {
		return err
	}
	defer e.unlockApp(appID)
	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return err
	}
	if err := commit(context.WithoutCancel(ctx)); err != nil {
		return err
	}
	if err := e.host.Remove(e.routePath(app.UnitName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the route: %w", err)
	}
	return e.settleLocked(context.WithoutCancel(ctx), appID) // out of web, without a restart
}

// applyRouteLocked writes the new route plus a verify router to the live release, waits until
// Traefik answers with the token (the whole file is loaded), then writes it without the verify
// router. If Traefik never loads it, the previous file is written back and Traefik's own error is
// returned; the database is not touched.
func (e *Engine) applyRouteLocked(ctx context.Context, appID string, domains []store.Domain, routing *store.AppRouting, commit func(context.Context) error) error {
	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return err
	}
	stored := *app // for the fallback restore below, with the stored routing
	if routing != nil {
		app.Routing = *routing
	}
	if domains != nil {
		app.InternalOnly = false // domains given: the app is (made) public (NET-2)
	}
	if app.ActiveReleaseID == nil || app.InternalOnly { // no route yet, or none at all (NET-2)
		if commit != nil {
			return commit(ctx)
		}
		return nil
	}
	live, err := e.store.GetDeployment(ctx, *app.ActiveReleaseID)
	if err != nil {
		return fmt.Errorf("loading the live release: %w", err)
	}
	rc, err := ReleaseRuntimeConfig(app, live)
	if err != nil {
		return err
	}
	if domains == nil {
		if domains, err = e.store.ListDomainsByApp(ctx, appID); err != nil {
			return fmt.Errorf("loading domains: %w", err)
		}
	}
	path := e.routePath(app.UnitName)
	previous, readErr := e.host.ReadFile(path)
	if app.Stopped() { // nothing answers a proof; StartApp brings the container back behind this route (RUN-4)
		if _, _, err := e.writeRouteWith(ctx, app, domains, live.ReleaseNumber, rc.Port, nil); err != nil {
			return err
		}
		if commit == nil {
			return nil
		}
		if err := commit(ctx); err != nil {
			if readErr == nil {
				_ = e.host.WriteFileAtomic(path, previous, 0600)
			}
			return err
		}
		return nil
	}
	if stored.InternalOnly { // Traefik reaches it only in web
		if err := e.setNetworks(ctx, app); err != nil {
			return err
		}
		defer func() {
			if fresh, gerr := e.store.GetApp(ctx, appID); gerr == nil && fresh.InternalOnly { // not made public after all
				_ = e.setNetworks(ctx, fresh)
			}
		}()
	}
	since := e.now()

	tok := randomHex(16)
	sw := &traefik.SwitchSpec{CandidateReleaseNumber: live.ReleaseNumber, CandidatePort: rc.Port, VerifyToken: tok}
	primary, prefix, err := e.writeRouteWith(ctx, app, domains, live.ReleaseNumber, rc.Port, sw)
	if err == nil {
		err = e.waitVerified(ctx, primary, prefix, tok, e.cfg.RouteTimeout)
	}
	if err != nil {
		if readErr == nil {
			_ = e.host.WriteFileAtomic(path, previous, 0600)
		} else {
			_, _, _ = e.writeRoute(ctx, &stored, live.ReleaseNumber, rc.Port, nil)
		}
		if reason := e.traefikConfigError(ctx, since); reason != "" {
			err = errors.New(reason)
		}
		//lint:ignore ST1005 Traefik is a proper noun; the panel shows this text
		return fmt.Errorf("Traefik did not load the new route, so the previous route and settings stay in place: %w", err)
	}
	if _, _, err := e.writeRouteWith(ctx, app, domains, live.ReleaseNumber, rc.Port, nil); err != nil {
		_ = e.host.WriteFileAtomic(path, previous, 0600)
		return err
	}
	if commit != nil {
		return commit(ctx)
	}
	return nil
}

// traefikConfigError returns the newest configuration error Traefik logged since `since`, if any.
func (e *Engine) traefikConfigError(ctx context.Context, since time.Time) string {
	out, err := e.host.RunCommand(ctx, "journalctl", "--user", "-u", "traefik.service", "-o", "cat", "--no-pager",
		"--since", "@"+strconv.FormatInt(since.Unix(), 10))
	if err != nil {
		return ""
	}
	return traefik.LastConfigError(out)
}

// ---- domain watcher (DEC-38) ----

// RunDomainWatcher syncs 00-global.yml and every app's domains at once (this also brings files
// written by an older version up to date) and then every minute, until ctx ends. The global file
// goes first: app routes reference its default-*@file middlewares.
func (e *Engine) RunDomainWatcher(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		e.SyncDomains(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// SyncDomains runs SyncGlobal, SyncPanel, then SyncApp(…, false) for every app.
func (e *Engine) SyncDomains(ctx context.Context) {
	if err := e.SyncGlobal(ctx); errors.Is(err, ErrDefaultsBusy) {
		// a defaults save is proving its own file right now
	} else if err != nil {
		e.noteSyncError(ctx, "", "defaults_sync_failed", fmt.Sprintf("Could not update the server defaults in Traefik: %v", err))
	} else {
		e.noteSyncError(ctx, "", "", "")
	}
	if err := e.SyncPanel(ctx); err != nil {
		e.noteSyncError(ctx, "panel", "panel_route_sync_failed", fmt.Sprintf("Could not update the panel route: %v", err))
	} else {
		e.noteSyncError(ctx, "panel", "", "")
	}
	apps, err := e.store.ListApps(ctx)
	if err != nil {
		return
	}
	for _, a := range apps {
		err := e.SyncApp(ctx, a.ID, false)
		if errors.Is(err, ErrAppBusy) {
			continue
		}
		msg := ""
		if err != nil {
			msg = fmt.Sprintf("Could not update the route of %s: %v", a.Name, err)
		}
		e.noteSyncError(ctx, a.ID, "route_sync_failed", msg)
	}
}

// noteSyncError records a watcher failure in Activity once per new message, not once per minute
// while it lasts; key "" is the global file, "panel" the panel route, otherwise an app ID. An empty
// msg clears it.
func (e *Engine) noteSyncError(ctx context.Context, key, event, msg string) {
	e.mu.Lock()
	repeated := e.lastSyncErr[key] == msg
	e.lastSyncErr[key] = msg
	e.mu.Unlock()
	if msg == "" || repeated {
		return
	}
	var appID *string
	if key != "" && key != "panel" {
		appID = &key
	}
	_ = e.store.RecordAudit(ctx, "daemon", "system", event, msg, appID, nil)
}

// SyncApp updates the DNS gate and certificate state of an app's domains and applies the route
// when it changed (DEC-38):
//   - a domain whose DNS check has not passed is checked again every 5 minutes (now = "Check again");
//   - a routed domain without a certificate whose order failed since it entered the route leaves it;
//   - a failed domain comes back after an hour (now = "Check again");
//   - the route on disk is rewritten, with proof, whenever it differs from what the domains say.
//
// now is "Check again" from the panel (it waits briefly for a watcher proof, like ApplyRoute). While
// another change holds the app's lock it returns *AppBusyError; a switch renders the current domains
// itself, and the watcher just tries again next minute.
func (e *Engine) SyncApp(ctx context.Context, appID string, now bool) error {
	app, err := e.store.GetApp(ctx, appID)
	if err != nil || app.ActiveReleaseID == nil || app.InternalOnly {
		return err
	}
	domains, err := e.store.ListDomainsByApp(ctx, appID)
	if err != nil {
		return err
	}
	certs := e.readCertificates()
	var acmeErrs map[string]traefik.ACMEError
	t := e.now()
	stamp := t.UTC().Format(time.RFC3339)

	for i := range domains {
		d := &domains[i]
		changed := false
		switch {
		case d.DNSVerifiedAt == nil:
			if (now || e.dnsDue(d.ID, t)) && e.cfg.DNSMatches != nil && e.cfg.DNSMatches(ctx, d.Domain) {
				d.DNSVerifiedAt, d.CertRequestedAt = &stamp, &stamp
				changed = true
				e.logDomainEvent(ctx, appID, d.Domain, "domain_dns_verified", fmt.Sprintf("DNS of %s points to this server; requesting its certificate", d.Domain))
			}
		case d.CertFailedAt != nil:
			failed, _ := time.Parse(time.RFC3339, *d.CertFailedAt)
			if now || !t.Before(failed.Add(CertRetryInterval)) {
				d.CertFailedAt, d.CertError, d.CertRequestedAt = nil, "", &stamp
				changed = true
			}
		default:
			if _, ok := certs[d.Domain]; ok {
				continue
			}
			if acmeErrs == nil {
				acmeErrs = e.readACMEErrors(ctx, domains)
			}
			ae, ok := acmeErrs[d.Domain]
			requested, _ := time.Parse(time.RFC3339, deref(d.CertRequestedAt))
			if ok && ae.Time.After(requested) {
				d.CertFailedAt, d.CertError = &stamp, ae.Detail
				changed = true
				e.logDomainEvent(ctx, appID, d.Domain, "domain_cert_failed", fmt.Sprintf("Certificate for %s failed; it leaves the route until %s or Check again", d.Domain, t.Add(CertRetryInterval).UTC().Format("15:04 UTC")))
			}
		}
		if changed {
			if err := e.store.SetDomainState(ctx, *d); err != nil {
				return err
			}
		}
	}
	return e.syncRoute(ctx, app, domains, now)
}

// CheckWaitingDomains is SyncApp without waiting for the 5 minutes between two DNS checks. A failed
// certificate order keeps its hour.
func (e *Engine) CheckWaitingDomains(ctx context.Context, appID string) error {
	domains, err := e.store.ListDomainsByApp(ctx, appID)
	if err != nil {
		return err
	}
	e.mu.Lock()
	for _, d := range domains {
		delete(e.dnsChecked, d.ID)
	}
	e.mu.Unlock()
	return e.SyncApp(ctx, appID, false)
}

// syncRoute applies the route with proof when the file differs from what the domains say.
func (e *Engine) syncRoute(ctx context.Context, app *store.App, domains []store.Domain, panel bool) error {
	live, err := e.store.GetDeployment(ctx, *app.ActiveReleaseID)
	if err != nil {
		return err
	}
	rc, err := ReleaseRuntimeConfig(app, live)
	if err != nil {
		return err
	}
	spec := RouteSpecFor(app, domains, live.ReleaseNumber, rc.Port, nil)
	spec.ReservedHost, _ = e.store.GetSetting(ctx, access.SettingPanelDomain)
	want, err := traefik.RenderApp(spec)
	if errors.Is(err, traefik.ErrPanelDomain) {
		// a route saved before its domain became the panel's must not stay in Traefik (PNL-1)
		if rmErr := e.host.Remove(e.routePath(app.UnitName)); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			return fmt.Errorf("%w; removing the route: %v", err, rmErr)
		}
		return err
	}
	if err != nil {
		return err
	}
	if have, err := e.host.ReadFile(e.routePath(app.UnitName)); err == nil && bytes.Equal(have, want) {
		return nil
	}
	if panel {
		return e.ApplyRoute(ctx, app.ID, domains, nil, nil)
	}
	if err := e.tryLockApp(app.ID, LockWatcher); err != nil {
		return err
	}
	defer e.unlockApp(app.ID)
	return e.applyRouteLocked(context.WithoutCancel(ctx), app.ID, domains, nil, nil)
}

// dnsDue reports whether a domain's DNS check is due, and records the check.
func (e *Engine) dnsDue(domainID string, t time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if last, ok := e.dnsChecked[domainID]; ok && t.Sub(last) < DNSRecheckInterval {
		return false
	}
	e.dnsChecked[domainID] = t
	return true
}

func (e *Engine) readCertificates() map[string]traefik.Certificate {
	if e.cfg.ACMEPath == "" {
		return nil
	}
	data, err := e.host.ReadFile(e.cfg.ACMEPath)
	if err != nil {
		return nil
	}
	certs, _ := traefik.ReadCertificates(data)
	return certs
}

// readACMEErrors reads Traefik's log since the oldest time one of the domains entered the route.
func (e *Engine) readACMEErrors(ctx context.Context, domains []store.Domain) map[string]traefik.ACMEError {
	var since time.Time
	for _, d := range domains {
		if r, err := time.Parse(time.RFC3339, deref(d.CertRequestedAt)); err == nil && (since.IsZero() || r.Before(since)) {
			since = r
		}
	}
	if since.IsZero() {
		return map[string]traefik.ACMEError{}
	}
	out, err := e.host.RunCommand(ctx, "journalctl", "--user", "-u", "traefik.service", "-o", "cat", "--no-pager",
		"--since", "@"+strconv.FormatInt(since.Unix(), 10))
	if err != nil {
		return map[string]traefik.ACMEError{}
	}
	return traefik.ACMEErrors(out)
}

func (e *Engine) logDomainEvent(ctx context.Context, appID, domain, event, msg string) {
	_ = e.store.RecordAudit(ctx, "daemon", "system", event, msg, &appID, map[string]any{"domain": domain})
}

func (e *Engine) now() time.Time {
	if e.cfg.Now != nil {
		return e.cfg.Now()
	}
	return time.Now()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// DomainStatus is a domain's DNS and certificate state as the panel shows it (TLS-2, TLS-3).
type DomainStatus struct {
	Certificate  string // "active", "waiting_dns", "requesting" or "failed"
	ExpiresAt    time.Time
	ExpiringSoon bool
	Reason, Fix  string // failed only
	NextRetryAt  time.Time
}

// DomainStatusOf derives a domain's status from its stored state and Traefik's certificates.
func DomainStatusOf(d store.Domain, certs map[string]traefik.Certificate, now time.Time) DomainStatus {
	if c, ok := certs[d.Domain]; ok {
		return DomainStatus{Certificate: "active", ExpiresAt: c.NotAfter, ExpiringSoon: c.ExpiringSoon(now)}
	}
	switch {
	case d.DNSVerifiedAt == nil:
		return DomainStatus{Certificate: "waiting_dns"}
	case d.CertFailedAt != nil:
		failed, _ := time.Parse(time.RFC3339, *d.CertFailedAt)
		reason, fix := traefik.PlainReason(d.CertError)
		return DomainStatus{Certificate: "failed", Reason: reason, Fix: fix, NextRetryAt: failed.Add(CertRetryInterval)}
	default:
		return DomainStatus{Certificate: "requesting"}
	}
}

// Certificates returns what Traefik stored in acme.json (nil when it cannot be read).
func (e *Engine) Certificates() map[string]traefik.Certificate {
	return e.readCertificates()
}

// RouteDir is the Traefik dynamic directory route files are written to.
func (e *Engine) RouteDir() string {
	return e.cfg.TraefikDynamicDir
}
