package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

// SettingDefaults is the settings key holding the server defaults as JSON (APP-11).
const SettingDefaults = "defaults"

// ErrDefaultsBusy: another defaults change is being proven through Traefik.
var ErrDefaultsBusy = errors.New("the server defaults are being saved")

// Defaults are the server defaults (Settings -> Defaults, APP-11): the response headers and rate
// limit of apps that do not override them, rendered once in 00-global.yml (DEC-42), and the
// resource limits new apps start with.
type Defaults struct {
	Headers          []traefik.Header `json:"headers"` // empty = no headers
	RateLimitOff     bool             `json:"rate_limit_off"`
	RateLimitAverage int              `json:"rate_limit_average"`
	RateLimitBurst   int              `json:"rate_limit_burst"`
	MemoryLimit      string           `json:"memory_limit"`
	CPULimit         string           `json:"cpu_limit"`
	PidsLimit        int              `json:"pids_limit"`
}

// BuiltinDefaults are vps-setup.sh's headers and rate limit (REL-8) and the resource limits new
// apps had before M8.
func BuiltinDefaults() Defaults {
	return Defaults{Headers: traefik.DefaultHeaders(), RateLimitAverage: 100, RateLimitBurst: 200,
		MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128}
}

// Defaults returns the saved server defaults; fields never saved keep the built-in value.
func (e *Engine) Defaults(ctx context.Context) (Defaults, error) {
	d := BuiltinDefaults()
	raw, err := e.store.GetSetting(ctx, SettingDefaults)
	if errors.Is(err, store.ErrNotFound) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return BuiltinDefaults(), fmt.Errorf("reading the server defaults: %w", err)
	}
	return d, nil
}

func globalSpecOf(d Defaults, token string) traefik.GlobalSpec {
	headers := d.Headers
	if headers == nil {
		headers = []traefik.Header{}
	}
	return traefik.GlobalSpec{Headers: headers, RateLimitOff: d.RateLimitOff,
		RateLimitAverage: d.RateLimitAverage, RateLimitBurst: d.RateLimitBurst, VerifyToken: token}
}

func (e *Engine) globalPath() string {
	return filepath.Join(e.cfg.TraefikDynamicDir, traefik.GlobalConfigFileName())
}

func (e *Engine) writeGlobal(d Defaults, token string) error {
	data, err := traefik.RenderGlobal(globalSpecOf(d, token))
	if err != nil {
		return fmt.Errorf("rendering 00-global.yml: %w", err)
	}
	return e.host.WriteFileAtomic(e.globalPath(), data, 0644)
}

// ApplyDefaults puts new server defaults live with proof, like a route change (APP-10, DEC-42):
// 00-global.yml with a verify router answering on the internal entrypoint, wait for its token,
// then the file without it; only then commit saves the defaults. If Traefik does not load it,
// the previous file is written back and Traefik's own error is returned. One write reaches every
// app that uses the defaults, since their routes reference default-*@file.
func (e *Engine) ApplyDefaults(ctx context.Context, d Defaults, commit func(context.Context) error) error {
	if !e.globalMu.TryLock() {
		return ErrDefaultsBusy
	}
	defer e.globalMu.Unlock()
	ctx = context.WithoutCancel(ctx)

	previous, readErr := e.host.ReadFile(e.globalPath())
	restore := func() {
		if readErr == nil {
			_ = e.host.WriteFileAtomic(e.globalPath(), previous, 0644)
		} else if stored, err := e.Defaults(ctx); err == nil {
			_ = e.writeGlobal(stored, "")
		}
	}
	since := e.now()
	tok := randomHex(16)
	err := e.writeGlobal(d, tok)
	if err == nil {
		err = e.waitVerified(ctx, traefik.GlobalVerifyHost, "", tok, e.cfg.RouteTimeout)
	}
	if err != nil {
		restore()
		if reason := e.traefikConfigError(ctx, since); reason != "" {
			err = errors.New(reason)
		}
		//lint:ignore ST1005 Traefik is a proper noun; the panel shows this text
		return fmt.Errorf("Traefik did not load the new defaults, so the previous defaults stay in place: %w", err)
	}
	if err := e.writeGlobal(d, ""); err != nil {
		restore()
		return err
	}
	if commit != nil {
		return commit(ctx)
	}
	return nil
}

// SyncGlobal brings 00-global.yml in line with the saved defaults, with proof, when it differs
// (after an upgrade that renders it differently, or a hand edit). A file without dermaga's marker
// is left alone.
func (e *Engine) SyncGlobal(ctx context.Context) error {
	d, err := e.Defaults(ctx)
	if err != nil {
		return err
	}
	want, err := traefik.RenderGlobal(globalSpecOf(d, ""))
	if err != nil {
		return err
	}
	have, err := e.host.ReadFile(e.globalPath())
	if err == nil && bytes.Equal(have, want) {
		return nil
	}
	if err == nil && !traefik.HasGlobalMarker(string(have)) {
		return fmt.Errorf("%s has no dermaga marker; it is left as it is", traefik.GlobalConfigFileName())
	}
	return e.ApplyDefaults(ctx, d, nil)
}
