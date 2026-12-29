package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/builder"
	"dermaga/internal/host"
	"dermaga/internal/name"
	"dermaga/internal/store"
)

const (
	crashLoopWindow       = 5 * time.Minute
	crashLoopResolveAfter = 10 * time.Minute
	crashLoopThreshold    = 3
	statsCacheTTL         = 5 * time.Second
	maxCrashLogLines      = 15
)

// RuntimeStatus describes the live state of an app's active release (RUN-1, RUN-2, DASH-2).
type RuntimeStatus struct {
	State         string   `json:"state"`
	UptimeSec     int64    `json:"uptime_sec"`
	RestartCount  int      `json:"restart_count"`
	CPUPercent    string   `json:"cpu_percent,omitempty"`
	MemoryUsage   string   `json:"memory_usage,omitempty"`
	MemoryPercent string   `json:"memory_percent,omitempty"`
	DownReason    string   `json:"down_reason,omitempty"`
	LogTail       []string `json:"log_tail,omitempty"`
	GaveUp        bool     `json:"gave_up"`          // systemd stopped restarting it (start-limit-hit)
	Crashes       int      `json:"crashes"`          // how often it crashed, for a crash loop only
	CrashWindow   int64    `json:"crash_window_sec"` // seconds between the first and last of them
}

type containerStats struct {
	Name          string `json:"name"`
	CPUPercent    string `json:"cpu_percent"`
	MemoryUsage   string `json:"mem_usage"`
	MemoryPercent string `json:"mem_percent"`
}

// AppRuntimeStatus reads systemd unit state and cached podman stats for the app's live release.
// Crash loop detection uses restarts observed within a 5-minute window, Result=start-limit-hit,
// or a repeating SubState=auto-restart rather than cumulative NRestarts alone.
func (e *Engine) AppRuntimeStatus(ctx context.Context, app store.App, live *store.Deployment) RuntimeStatus {
	if live == nil {
		return RuntimeStatus{State: "not_deployed"}
	}
	if app.Stopped() {
		return RuntimeStatus{State: "stopped"}
	}
	st := e.unitStatus(ctx, name.AppServiceName(app.UnitName, live.ReleaseNumber), name.AppContainerName(app.UnitName, live.ReleaseNumber),
		func() []string { return e.AppLogSecrets(ctx, &app, live) })
	if st.State == "stopped" {
		if r := e.appDownReason(app.ID); r != "" {
			st.State, st.DownReason = "down", r
		}
	}
	return st
}

// unitStatus reads one container unit's state; secrets are masked in the log tail of a crash loop.
func (e *Engine) unitStatus(ctx context.Context, unit, container string, secrets func() []string) RuntimeStatus {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := e.host.RunCommand(queryCtx, "systemctl", "--user", "show", "--timestamp=unix",
		"-p", "ActiveState", "-p", "SubState", "-p", "ActiveEnterTimestamp", "-p", "Result", "-p", "NRestarts", unit)
	if err != nil {
		return RuntimeStatus{State: "stopped"}
	}

	props := parseSystemdProps(string(out))
	activeState := props["ActiveState"]
	subState := props["SubState"]
	result := props["Result"]
	nRestarts, _ := strconv.Atoi(props["NRestarts"])

	now := e.now()
	isCrashLoop := e.recordAndCheckCrashLoop(unit, now, activeState, subState, result, nRestarts)

	var uptimeSec int64
	if activeState == "active" {
		if tsRaw := strings.TrimPrefix(props["ActiveEnterTimestamp"], "@"); tsRaw != "" {
			if unixSec, err := strconv.ParseInt(tsRaw, 10, 64); err == nil && unixSec > 0 {
				if diff := now.Unix() - unixSec; diff > 0 {
					uptimeSec = diff
				}
			}
		}
	}

	state := mapUnitState(activeState, subState, isCrashLoop)
	st := RuntimeStatus{
		State:        state,
		UptimeSec:    uptimeSec,
		RestartCount: nRestarts,
	}

	if state == "running" || state == "starting" || state == "restarting" {
		if cs, ok := e.cachedContainerStats(ctx, container); ok {
			st.CPUPercent = cs.CPUPercent
			st.MemoryUsage = cs.MemoryUsage
			st.MemoryPercent = cs.MemoryPercent
		}
	}

	if state == "crash_loop" {
		st.GaveUp = result == "start-limit-hit"
		st.Crashes, st.CrashWindow = e.readCrashes(ctx, unit)
		masker := builder.NewMasker(secrets())
		for _, l := range e.readUnitLogTail(ctx, unit) {
			st.LogTail = append(st.LogTail, masker.MaskString(l))
		}
	}
	return st
}

// Host returns the Engine's host command runner (used for batched unit health checks).
func (e *Engine) Host() host.Host { return e.host }

// SeedCrashLoopIfUnknown initializes the 10-minute crash-loop resolve window for unit if the
// Engine has no in-memory history yet (for example right after a daemon restart when an open
// crash notification already exists in SQLite).
func (e *Engine) SeedCrashLoopIfUnknown(unit string, now time.Time) {
	e.runtimeMu.Lock()
	defer e.runtimeMu.Unlock()
	if _, ok := e.crashLoopAt[unit]; ok {
		return
	}
	if _, ok := e.lastRestartAt[unit]; ok {
		return
	}
	e.crashLoopAt[unit] = now
}

// RecordAndCheckCrashLoop updates crash-loop tracking for unit and reports whether the notification
// monitor should treat it as crashing. Unlike AppRuntimeStatus (5-minute window), this applies a
// 10-minute resolve hysteresis so a unit seen briefly as active between restarts does not flap.
func (e *Engine) RecordAndCheckCrashLoop(unit string, now time.Time, activeState, subState, result string, nRestarts int) bool {
	crashing := e.recordAndCheckCrashLoop(unit, now, activeState, subState, result, nRestarts)

	e.runtimeMu.Lock()
	defer e.runtimeMu.Unlock()
	if crashing {
		e.crashLoopAt[unit] = now
		return true
	}
	if triggeredAt, active := e.crashLoopAt[unit]; active {
		lastActivity := triggeredAt
		if lr, ok := e.lastRestartAt[unit]; ok && lr.After(lastActivity) {
			lastActivity = lr
		}
		if now.Sub(lastActivity) < crashLoopResolveAfter {
			return true
		}
		delete(e.crashLoopAt, unit)
	}
	return false
}

func (e *Engine) recordAndCheckCrashLoop(unit string, now time.Time, activeState, subState, result string, nRestarts int) bool {
	e.runtimeMu.Lock()
	defer e.runtimeMu.Unlock()

	if prev, ok := e.lastNRestarts[unit]; ok && nRestarts > prev {
		delta := nRestarts - prev
		if delta > 10 {
			delta = 10
		}
		for i := 0; i < delta; i++ {
			e.restartEvents[unit] = append(e.restartEvents[unit], now)
		}
		e.lastRestartAt[unit] = now
	}
	e.lastNRestarts[unit] = nRestarts

	// Prune events outside the 5-minute window.
	cutoff := now.Add(-crashLoopWindow)
	events := e.restartEvents[unit]
	kept := events[:0]
	for _, ts := range events {
		if !ts.Before(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(e.restartEvents, unit)
	} else {
		e.restartEvents[unit] = kept
	}

	repeatingAutoRestart := false
	if subState == "auto-restart" {
		if first, ok := e.autoRestartAt[unit]; ok {
			if now.Sub(first) >= 2*time.Second {
				repeatingAutoRestart = true
			}
		} else {
			e.autoRestartAt[unit] = now
		}
	} else {
		delete(e.autoRestartAt, unit)
	}

	if result == "start-limit-hit" || repeatingAutoRestart || len(kept) >= crashLoopThreshold {
		return true
	}
	_ = activeState
	return false
}

func mapUnitState(activeState, subState string, isCrashLoop bool) string {
	if isCrashLoop {
		return "crash_loop"
	}
	switch activeState {
	case "active":
		return "running"
	case "activating":
		if subState == "auto-restart" {
			return "restarting"
		}
		return "starting"
	case "reloading":
		return "restarting"
	default:
		return "stopped"
	}
}

func parseSystemdProps(out string) map[string]string {
	m := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			m[k] = v
		}
	}
	return m
}

func (e *Engine) cachedContainerStats(ctx context.Context, container string) (containerStats, bool) {
	now := e.now()
	e.statsMu.Lock()
	defer e.statsMu.Unlock()

	if e.statsCacheAt.IsZero() || now.Sub(e.statsCacheAt) >= statsCacheTTL {
		queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out, err := e.host.RunCommand(queryCtx, "podman", "stats", "--no-stream", "--format", "json")
		next := make(map[string]containerStats)
		if err == nil && len(out) > 0 {
			var list []containerStats
			if json.Unmarshal(out, &list) == nil {
				for _, item := range list {
					if item.Name != "" {
						next[item.Name] = item
					}
				}
			}
		}
		e.statsCache = next
		e.statsCacheAt = now
	}
	cs, ok := e.statsCache[container]
	return cs, ok
}

// crashSpan is how far back from the last crash readCrashes counts.
const crashSpan = 10 * time.Minute

// readCrashes counts a unit's crashes from systemd's own journal entries, which survive a daemon
// restart: how many in the crashSpan before the last one, and the seconds they cover.
func (e *Engine) readCrashes(ctx context.Context, unit string) (int, int64) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// the message ID of "Failed with result", see systemd.journal-fields(7) and sd-messages(3)
	out, err := e.host.RunCommand(queryCtx, "journalctl", "--user", "-u", unit, "MESSAGE_ID=d9b373ed55a64feb8242e02dbe79a49c",
		"-o", "short-unix", "-n", "200", "--no-pager")
	if err != nil {
		return 0, 0
	}
	var times []float64
	for _, l := range strings.Split(string(out), "\n") {
		if strings.Contains(l, "'start-limit-hit'") {
			continue // the giving up, not a crash
		}
		stamp, _, _ := strings.Cut(l, " ")
		if t, err := strconv.ParseFloat(stamp, 64); err == nil {
			times = append(times, t)
		}
	}
	if len(times) == 0 {
		return 0, 0
	}
	last, first, n := times[len(times)-1], 0.0, 0
	for _, t := range times {
		if last-t <= crashSpan.Seconds() {
			if n == 0 {
				first = t
			}
			n++
		}
	}
	return n, int64(last - first)
}

func (e *Engine) readUnitLogTail(ctx context.Context, unit string) []string {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := e.host.RunCommand(queryCtx, "journalctl", "--user", "-u", unit, "-n", strconv.Itoa(maxCrashLogLines), "--no-pager")
	if err != nil || len(out) == 0 {
		return nil
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

func (e *Engine) forgetCrashes(unit string) {
	e.runtimeMu.Lock()
	defer e.runtimeMu.Unlock()
	delete(e.restartEvents, unit)
	delete(e.autoRestartAt, unit)
	delete(e.crashLoopAt, unit)
	delete(e.lastRestartAt, unit)
}

// RestartApp restarts the live release's systemd unit (RUN-3) and records an audit event (AUD-1).
func (e *Engine) RestartApp(ctx context.Context, appID string) error {
	if err := e.lockAppForPanel(appID); err != nil {
		return err
	}
	defer e.unlockApp(appID)

	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return fmt.Errorf("loading app: %w", err)
	}
	if app.ActiveReleaseID == nil || *app.ActiveReleaseID == "" {
		return errors.New("app has no live release to restart")
	}
	if app.Stopped() {
		return ErrAppStopped
	}
	dep, err := e.store.GetDeployment(ctx, *app.ActiveReleaseID)
	if err != nil {
		return fmt.Errorf("loading live release: %w", err)
	}

	unit := name.AppServiceName(app.UnitName, dep.ReleaseNumber)
	cmdCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if out, err := e.host.RunCommand(cmdCtx, "systemctl", "--user", "restart", unit); err != nil {
		return fmt.Errorf("restarting %s: %w (%s)", unit, err, strings.TrimSpace(string(out)))
	}

	e.forgetCrashes(unit)

	_ = e.store.RecordAudit(ctx, "panel", "admin", "restart",
		fmt.Sprintf("Restarted live release r%d of %s.", dep.ReleaseNumber, app.Name),
		&app.ID, map[string]any{"release_number": dep.ReleaseNumber, "unit": unit})
	return nil
}
