package deploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/quadlet"
	"dermaga/internal/traefik"
)

// PanelCertRetryInterval is how often the panel's certificate is ordered again while it has none and
// the last order failed: four tries an hour stay under Let's Encrypt's five failed validations per
// hostname and hour.
const PanelCertRetryInterval = 15 * time.Minute

// Settings keys of the panel certificate retry (M12 spike 3).
const (
	settingPanelCertAttempt     = "panel_cert_attempt"
	settingPanelCertRequestedAt = "panel_cert_requested_at"
)

func (e *Engine) panelPath() string {
	return filepath.Join(e.cfg.TraefikDynamicDir, traefik.PanelFileName)
}

// SyncPanel keeps 01-panel.yml in line with the panel domain (PNL-1), with proof through the verify
// router like the server defaults (DEC-33). Traefik does not order a certificate again after a failed
// order, not even once its CA is reachable (M12 spike 3); a router under a new name makes it order. So
// while the domain has no certificate and Traefik logged an order error since the last request, the
// routers get a new name every PanelCertRetryInterval. Without a panel domain an owned file is
// removed; a file without dermaga's marker is left alone.
func (e *Engine) SyncPanel(ctx context.Context) error {
	e.panelMu.Lock()
	defer e.panelMu.Unlock()
	return e.syncPanelLocked(context.WithoutCancel(ctx))
}

// SetPanelDomain changes the panel domain (INST-13: Settings → Panel). It is saved only once Traefik
// loaded the route for it; otherwise the previous domain and its certificate retry state stay. The
// certificate retry starts over for the new domain.
func (e *Engine) SetPanelDomain(ctx context.Context, domain string) error {
	e.panelMu.Lock()
	defer e.panelMu.Unlock()
	ctx = context.WithoutCancel(ctx)
	old := map[string]string{}
	for _, k := range []string{access.SettingPanelDomain, settingPanelCertAttempt, settingPanelCertRequestedAt} {
		old[k], _ = e.store.GetSetting(ctx, k)
	}
	if domain == old[access.SettingPanelDomain] {
		return e.syncPanelLocked(ctx)
	}
	if err := e.store.SetSetting(ctx, access.SettingPanelDomain, domain); err != nil {
		return err
	}
	_ = e.store.SetSetting(ctx, settingPanelCertRequestedAt, "")
	err := e.syncPanelLocked(ctx)
	if err != nil {
		for k, v := range old {
			_ = e.store.SetSetting(ctx, k, v)
		}
	}
	return err
}

func (e *Engine) syncPanelLocked(ctx context.Context) error {
	have, readErr := e.host.ReadFile(e.panelPath())
	if readErr == nil && !traefik.HasPanelMarker(string(have)) {
		return fmt.Errorf("%s has no dermaga marker; it is left as it is", traefik.PanelFileName)
	}
	domain, _ := e.store.GetSetting(ctx, access.SettingPanelDomain)
	if domain == "" {
		if readErr == nil {
			return e.host.Remove(e.panelPath())
		}
		return nil
	}

	attemptStr, _ := e.store.GetSetting(ctx, settingPanelCertAttempt)
	attempt, _ := strconv.Atoi(attemptStr)
	requestedStr, _ := e.store.GetSetting(ctx, settingPanelCertRequestedAt)
	requested, reqErr := time.Parse(time.RFC3339, requestedStr)
	now := e.now()
	if _, ok := e.readCertificates()[domain]; !ok && reqErr == nil && !now.Before(requested.Add(PanelCertRetryInterval)) {
		if ae, failed := e.readACMEErrorsSince(ctx, requested)[domain]; failed && ae.Time.After(requested) {
			attempt++
			reqErr = errors.New("new order")
		}
	}

	spec := traefik.PanelSpec{Domain: domain, BackendURL: quadlet.HookRelayBackendURL, CSP: e.cfg.PanelCSP, Attempt: attempt}
	want, err := traefik.RenderPanel(spec)
	if err != nil {
		return err
	}
	if readErr == nil && bytes.Equal(have, want) {
		return nil
	}

	since := now
	spec.VerifyToken = randomHex(16)
	proof, err := traefik.RenderPanel(spec)
	if err == nil {
		err = e.host.WriteFileAtomic(e.panelPath(), proof, 0644)
	}
	if err == nil {
		err = e.waitVerified(ctx, traefik.PanelVerifyHost, "", spec.VerifyToken, e.cfg.RouteTimeout)
	}
	if err == nil {
		err = e.host.WriteFileAtomic(e.panelPath(), want, 0644)
	}
	if err != nil {
		if readErr == nil {
			_ = e.host.WriteFileAtomic(e.panelPath(), have, 0644)
		} else {
			_ = e.host.Remove(e.panelPath())
		}
		if reason := e.traefikConfigError(ctx, since); reason != "" {
			err = errors.New(reason)
		}
		//lint:ignore ST1005 Traefik is a proper noun; Activity shows this text
		return fmt.Errorf("Traefik did not load the panel route, so the previous one stays in place: %w", err)
	}
	if reqErr != nil { // first route for this domain, or a new order
		_ = e.store.SetSetting(ctx, settingPanelCertAttempt, strconv.Itoa(attempt))
		_ = e.store.SetSetting(ctx, settingPanelCertRequestedAt, now.UTC().Format(time.RFC3339))
	}
	return nil
}

// readACMEErrorsSince reads Traefik's order errors logged since t.
func (e *Engine) readACMEErrorsSince(ctx context.Context, t time.Time) map[string]traefik.ACMEError {
	out, err := e.host.RunCommand(ctx, "journalctl", "--user", "-u", "traefik.service", "-o", "cat", "--no-pager",
		"--since", "@"+strconv.FormatInt(t.Unix(), 10))
	if err != nil {
		return nil
	}
	return traefik.ACMEErrors(out)
}
