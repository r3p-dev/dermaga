package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"dermaga/internal/host"
	"dermaga/internal/store"
)

// State is the daemon's side of an update (ARCHITECTURE §6.4). It changes only in Manager.move.
type State string

const (
	StateIdle        State = "idle"
	StateChecking    State = "checking"
	StateDownloading State = "downloading" // download and SHA-256 check (SEC-22)
	StateRestarting  State = "restarting"  // the job runs outside the service and restarts it
	StateFailed      State = "failed"      // check or download failed; nothing was changed
)

var transitions = map[State][]State{
	StateIdle:        {StateChecking, StateDownloading},
	StateFailed:      {StateChecking, StateDownloading},
	StateChecking:    {StateIdle, StateFailed},
	StateDownloading: {StateRestarting, StateFailed},
	StateRestarting:  {StateFailed},
}

// JobUnit is the transient user unit the job runs in.
const JobUnit = "dermaga-update.service"

const settingLastResult = "update.last_result"

// RefusedError is an update refused before anything changed; the API answers 409 with it.
type RefusedError struct{ Reason string }

func (e *RefusedError) Error() string { return e.Reason }

// Manager runs checks and downloads for the panel and hands the verified binary to the job.
type Manager struct {
	Source     Source
	Host       host.Host
	Store      *store.Store
	Current    string // running version
	Arch       string // runtime.GOARCH
	Bin        string
	ResultPath string
	Busy       func() string                  // "" when no release, rollback or route change runs
	DiskFull   func(ctx context.Context) bool // >= 95 % (DISK-3)
	Now        func() time.Time

	mu        sync.Mutex
	state     State
	available *Release
	checkedAt time.Time
	message   string
	baseCtx   context.Context
}

// Status is what the Updates tab shows.
type Status struct {
	State      State
	Current    string
	Arch       string
	Available  *Release
	CheckedAt  time.Time
	Message    string
	LastResult *Result
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// move is the only place the state changes.
func (m *Manager) move(to State) error {
	from := m.state
	if from == "" {
		from = StateIdle
	}
	for _, ok := range transitions[from] {
		if ok == to {
			m.state = to
			return nil
		}
	}
	return &RefusedError{Reason: fmt.Sprintf("An update is %s. Wait until it has finished.", from)}
}

// Status records a finished job's result, if any, and reports the current state. While the job
// still runs (the new daemon answers before the job has proven it), the state is restarting.
func (m *Manager) Status(ctx context.Context) Status {
	m.ImportResult(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{State: m.state, Current: m.Current, Arch: m.Arch, Available: m.available, CheckedAt: m.checkedAt, Message: m.message}
	if st.State == "" {
		st.State = StateIdle
	}
	if st.State == StateIdle && m.jobRunning(ctx) {
		st.State = StateRestarting
	}
	if raw, err := m.Store.GetSetting(ctx, settingLastResult); err == nil {
		var r Result
		if json.Unmarshal([]byte(raw), &r) == nil {
			st.LastResult = &r
		}
	}
	return st
}

// Settled reports whether no update is being proven: until then the version from before may come back.
func (m *Manager) Settled(ctx context.Context) bool { return !m.jobRunning(ctx) }

func (m *Manager) jobRunning(ctx context.Context) bool {
	out, _ := m.Host.RunCommand(ctx, "systemctl", "--user", "is-active", JobUnit)
	s := strings.TrimSpace(string(out))
	return s == "active" || s == "activating"
}

// ImportResult moves the job's result file into the settings and the audit log (AUD-1).
func (m *Manager) ImportResult(ctx context.Context) {
	data, err := m.Host.ReadFile(m.ResultPath)
	if err != nil {
		return
	}
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		_ = m.Host.Remove(m.ResultPath)
		return
	}
	if err := m.Store.SetSetting(ctx, settingLastResult, string(data)); err != nil {
		return // keep the file; the next look records it
	}
	_ = m.Host.Remove(m.ResultPath)
	msg := map[Outcome]string{
		OutcomeUpdated:       fmt.Sprintf("dermaga updated from %s to %s", r.From, r.To),
		OutcomeRolledBack:    fmt.Sprintf("dermaga rolled back from %s to %s", r.From, r.To),
		OutcomeRestored:      fmt.Sprintf("dermaga %s did not start; %s was restored: %s", r.To, r.From, r.Reason),
		OutcomeRestoreFailed: fmt.Sprintf("dermaga %s did not start and restoring %s failed: %s", r.To, r.From, r.Reason),
		OutcomeRefused:       fmt.Sprintf("dermaga update to %s refused: %s", r.To, r.Reason),
	}[r.Outcome]
	_ = m.Store.RecordAudit(ctx, "daemon", "system", "update_"+string(r.Outcome), msg, nil,
		map[string]any{"from": r.From, "to": r.To, "database_restored": r.DatabaseRestored})
}

// Check asks the release source, only now, for a newer release (UPD-1, NFR-8).
func (m *Manager) Check(ctx context.Context) (Status, error) {
	m.mu.Lock()
	if err := m.move(StateChecking); err != nil {
		m.mu.Unlock()
		return Status{}, err
	}
	m.mu.Unlock()

	rel, err := m.Source.Latest(ctx, m.Current)

	m.mu.Lock()
	m.checkedAt = m.now()
	if err != nil {
		_ = m.move(StateFailed)
		m.message = err.Error()
		m.available = nil
	} else {
		_ = m.move(StateIdle)
		m.message = ""
		m.available = rel
	}
	m.mu.Unlock()
	return m.Status(ctx), err
}

// Start refuses at once what would cut running work, then downloads and verifies in the
// background and launches the job. Progress is read with Status.
func (m *Manager) Start(ctx context.Context, tag string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.available == nil || m.available.Tag != tag {
		return &RefusedError{Reason: "Check for updates first; " + tag + " is not the release found by the last check."}
	}
	if reason := m.Busy(); reason != "" {
		return &RefusedError{Reason: reason}
	}
	if m.DiskFull != nil && m.DiskFull(ctx) {
		return &RefusedError{Reason: "The disk is at least 95% full. Free space on the System page, then update."}
	}
	if m.jobRunning(ctx) {
		return &RefusedError{Reason: "An update is already running."}
	}
	if err := m.move(StateDownloading); err != nil {
		return err
	}
	m.message = ""
	rel := m.available
	base := m.baseCtx
	if base == nil {
		base = context.Background()
	}
	go m.run(base, rel)
	return nil
}

// run downloads, verifies and launches; the daemon is restarted by the job shortly after.
func (m *Manager) run(ctx context.Context, rel *Release) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	fail := func(event, msg string) {
		// audit first: whoever sees the failed state also finds its entry
		_ = m.Store.RecordAudit(ctx, "daemon", "system", event, msg, nil, map[string]any{"from": m.Current, "to": rel.Tag})
		m.mu.Lock()
		_ = m.move(StateFailed)
		m.message = msg
		m.mu.Unlock()
	}

	data, digest, err := m.Source.Download(ctx, rel, m.Arch)
	if err != nil {
		if errors.Is(err, ErrChecksum) {
			fail("update_refused", fmt.Sprintf("Update to %s refused: %v. Nothing was changed.", rel.Tag, err))
		} else {
			fail("update_failed", fmt.Sprintf("Update to %s failed: %v. Nothing was changed.", rel.Tag, err))
		}
		return
	}
	staged := m.Bin + ".new"
	if err := m.Host.WriteFileAtomic(staged, data, 0755); err != nil {
		fail("update_failed", fmt.Sprintf("Update to %s failed: writing %s: %v. Nothing was changed.", rel.Tag, staged, err))
		return
	}
	if reason := m.Busy(); reason != "" { // something started during the download
		_ = m.Host.Remove(staged)
		fail("update_failed", reason)
		return
	}

	// Recorded before the state says restarting, so whoever sees restarting also finds the entry
	// (the release run of v0.10.0-rc.2 failed on that race).
	_ = m.Store.RecordAudit(ctx, "daemon", "system", "update_started",
		fmt.Sprintf("dermaga update from %s to %s started (SHA-256 %s verified)", m.Current, rel.Tag, digest), nil,
		map[string]any{"from": m.Current, "to": rel.Tag, "sha256": digest})
	m.mu.Lock()
	err = m.move(StateRestarting)
	m.mu.Unlock()
	if err != nil {
		_ = m.Host.Remove(staged)
		return
	}

	// The job runs from the binary that is running now; its file is replaced under it, which
	// leaves the running process alone. It must not run inside dermaga.service (see Job).
	out, err := m.Host.RunCommand(ctx, "systemd-run", "--user", "--unit="+JobUnit, "--collect", "--quiet", "--",
		m.Bin, "update", "apply", "--binary", staged, "--sha256", digest, "--from", m.Current, "--to", rel.Tag)
	if err != nil {
		_ = m.Host.Remove(staged)
		m.mu.Lock()
		_ = m.move(StateFailed)
		m.message = fmt.Sprintf("Update to %s failed: starting the update job: %v %s. Nothing was changed.", rel.Tag, err, strings.TrimSpace(string(out)))
		m.mu.Unlock()
	}
}

// SetContext gives background downloads the daemon's lifetime.
func (m *Manager) SetContext(ctx context.Context) { m.baseCtx = ctx }

// RemoveStale deletes a download left by a daemon that stopped before launching the job.
func (m *Manager) RemoveStale(ctx context.Context) {
	if !m.jobRunning(ctx) {
		if err := m.Host.Remove(m.Bin + ".new"); err != nil && !os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "Warning: removing %s.new: %v\n", m.Bin, err)
		}
	}
}
