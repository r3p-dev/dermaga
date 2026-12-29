package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"dermaga/internal/host"
	"dermaga/internal/store"
)

// Outcome is how an update or rollback job ended; it is what the panel shows as the last update.
type Outcome string

const (
	OutcomeUpdated       Outcome = "updated"        // the new version serves
	OutcomeRefused       Outcome = "refused"        // nothing was changed
	OutcomeRestored      Outcome = "restored"       // the new version failed; the version from before runs again (UPD-3)
	OutcomeRestoreFailed Outcome = "restore_failed" // neither version answered; see journalctl --user -u dermaga
	OutcomeRolledBack    Outcome = "rolled_back"    // dermaga update rollback: the previous version serves
)

// Result is written by the job to ResultPath; the daemon that starts afterwards records it.
type Result struct {
	Outcome          Outcome   `json:"outcome"`
	From             string    `json:"from"`
	To               string    `json:"to"`
	Reason           string    `json:"reason,omitempty"`
	DatabaseRestored bool      `json:"database_restored,omitempty"`
	FinishedAt       time.Time `json:"finished_at"`
}

// Job replaces the binary and proves the new daemon serves. It runs outside dermaga.service
// (a transient unit, the installer, or a shell), because restarting the service ends every
// process in the service's cgroup.
type Job struct {
	Host       host.Host
	Bin        string // ~/.local/bin/dermaga; the previous binary is kept at Bin + ".previous"
	DBPath     string
	ResultPath string
	Unit       string                                    // default dermaga.service
	Health     func(ctx context.Context) (string, error) // version the running daemon reports
	Out        io.Writer
	// BackToWeb undoes the project networks while the daemon is stopped, for a version that does not know
	// them (NET-1).
	BackToWeb func(ctx context.Context) error

	StartTimeout time.Duration // how long the new daemon has to answer (default 60 s)
	Settle       time.Duration // how long it must then keep running without a restart (default 15 s)
	PollEvery    time.Duration // default 1 s
	Now          func() time.Time
}

func (j *Job) defaults() {
	if j.Unit == "" {
		j.Unit = "dermaga.service"
	}
	if j.Out == nil {
		j.Out = io.Discard
	}
	if j.StartTimeout <= 0 {
		j.StartTimeout = 60 * time.Second
	}
	if j.Settle <= 0 {
		j.Settle = 15 * time.Second
	}
	if j.PollEvery <= 0 {
		j.PollEvery = time.Second
	}
	if j.Now == nil {
		j.Now = time.Now
	}
}

func (j *Job) previous() string { return j.Bin + ".previous" }

func (j *Job) systemctl(ctx context.Context, verb string) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if out, err := j.Host.RunCommand(ctx, "systemctl", "--user", verb, j.Unit); err != nil {
		return fmt.Errorf("systemctl --user %s %s: %v: %s", verb, j.Unit, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (j *Job) restarts(ctx context.Context) string {
	out, _ := j.Host.RunCommand(ctx, "systemctl", "--user", "show", j.Unit, "-p", "NRestarts", "--value")
	return strings.TrimSpace(string(out))
}

// firstWithHealth is the first version with /api/health; older ones answer 404 there.
const firstWithHealth = "v0.10.0-rc.1"

// predatesHealth says whether version (as `dermaga version` prints it) is older than /api/health.
// An unknown version does not: then only a real answer counts (owner rule, rc.2 review).
func predatesHealth(version string) bool {
	return semver.IsValid(version) && semver.Compare(version, firstWithHealth) < 0
}

// waitServing waits until the daemon answers with want ("" accepts any version it reports) and then
// keeps running for Settle without systemd restarting it. An answer without a version (404, see
// PanelHealth) counts only when allowNoHealth. It returns the version that answered.
func (j *Job) waitServing(ctx context.Context, want string, allowNoHealth bool) (string, error) {
	start := time.Now()
	var got string
	for {
		v, err := j.Health(ctx)
		if err == nil && ((v != "" && (want == "" || v == want)) || (v == "" && allowNoHealth)) {
			got = v
			break
		}
		if time.Since(start) > j.StartTimeout {
			if err == nil && v == "" {
				return "", fmt.Errorf("%s answered without /api/health (404) within %s", label(want), j.StartTimeout)
			}
			if err == nil {
				return "", fmt.Errorf("dermaga answered as %s instead of %s", v, want)
			}
			return "", fmt.Errorf("%s did not answer within %s", label(want), j.StartTimeout)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(j.PollEvery):
		}
	}
	before := j.restarts(ctx)
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(j.Settle):
	}
	if after := j.restarts(ctx); after != before {
		return "", fmt.Errorf("%s started but systemd restarted it within %s", label(got), j.Settle)
	}
	if v, err := j.Health(ctx); err != nil || v != got {
		return "", fmt.Errorf("%s started but stopped answering within %s", label(got), j.Settle)
	}
	return got, nil
}

// PanelHealth asks the panel at base for its version. dermaga before v0.10.0-rc.1 has no /api/health
// and answers 404, reported as an answer without a version; waitServing accepts it only for a target
// that predates /api/health (found on dermaga-vm with rc.1; rule from the owner's rc.2 review).
func PanelHealth(client *http.Client, base string) func(ctx context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/health", nil)
		if err != nil {
			return "", err
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusOK:
			var h struct {
				Version string `json:"version"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
				return "", fmt.Errorf("reading /api/health: %w", err)
			}
			return h.Version, nil
		case http.StatusNotFound:
			return "", nil
		default:
			return "", fmt.Errorf("/api/health answered %d", resp.StatusCode)
		}
	}
}

// firstWithProjectNetworks is the first version whose containers are not all in web (NET-1).
const firstWithProjectNetworks = "v0.18.0-0"

// knowsProjectNetworks is false for a version that does not say what it is.
func knowsProjectNetworks(version string) bool {
	return semver.IsValid(version) && semver.Compare(version, firstWithProjectNetworks) >= 0
}

// binaryVersion asks a binary for its version ("dermaga version vX (commit Y)").
func (j *Job) binaryVersion(ctx context.Context, bin string) string {
	out, _ := j.Host.RunCommand(ctx, bin, "version")
	if f := strings.Fields(string(out)); len(f) >= 3 && f[0] == "dermaga" && f[1] == "version" {
		return f[2]
	}
	return ""
}

func label(v string) string {
	if v == "" {
		return "dermaga"
	}
	return v
}

func (j *Job) finish(r Result) Result {
	r.FinishedAt = j.Now().UTC()
	if data, err := json.Marshal(r); err == nil {
		if err := j.Host.WriteFileAtomic(j.ResultPath, data, 0600); err != nil {
			fmt.Fprintf(j.Out, "Warning: could not write %s: %v\n", j.ResultPath, err)
		}
	}
	switch r.Outcome {
	case OutcomeUpdated:
		fmt.Fprintf(j.Out, "dermaga %s is running.\n", r.To)
	case OutcomeRolledBack:
		fmt.Fprintf(j.Out, "dermaga %s is running again.\n", r.To)
	default:
		fmt.Fprintf(j.Out, "%s: %s\n", r.Outcome, r.Reason)
	}
	return r
}

// Apply installs the verified binary at staged (its SHA-256 is checked again here, so a file changed
// after the download is refused), restarts dermaga and restores from on failure (UPD-2, UPD-3).
func (j *Job) Apply(ctx context.Context, staged, sha256hex, from, to string) Result {
	j.defaults()
	res := Result{From: from, To: to}
	data, err := j.Host.ReadFile(staged)
	if err != nil {
		res.Outcome, res.Reason = OutcomeRefused, fmt.Sprintf("reading %s: %v", staged, err)
		return j.finish(res)
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != strings.ToLower(sha256hex) {
		_ = j.Host.Remove(staged)
		res.Outcome, res.Reason = OutcomeRefused, fmt.Sprintf("%s: SHA-256 %s does not match %s",
			ErrChecksum, hex.EncodeToString(got[:]), sha256hex)
		return j.finish(res)
	}
	current, err := j.Host.ReadFile(j.Bin)
	if err != nil {
		res.Outcome, res.Reason = OutcomeRefused, fmt.Sprintf("reading %s: %v", j.Bin, err)
		return j.finish(res)
	}
	if err := j.Host.WriteFileAtomic(j.previous(), current, 0755); err != nil {
		res.Outcome, res.Reason = OutcomeRefused, fmt.Sprintf("keeping the previous version: %v", err)
		return j.finish(res)
	}
	fmt.Fprintf(j.Out, "Replacing dermaga %s with %s (previous version kept at %s)\n", from, to, j.previous())
	if err := j.Host.WriteFileAtomic(j.Bin, data, 0755); err != nil {
		res.Outcome, res.Reason = OutcomeRefused, fmt.Sprintf("replacing %s: %v", j.Bin, err)
		return j.finish(res)
	}
	_ = j.Host.Remove(staged)

	fmt.Fprintf(j.Out, "Restarting %s and waiting for %s to answer\n", j.Unit, to)
	err = j.systemctl(ctx, "restart")
	if err == nil {
		_, err = j.waitServing(ctx, to, false)
	}
	if err != nil {
		return j.finish(j.restore(ctx, res, current, err))
	}
	res.Outcome = OutcomeUpdated
	return j.finish(res)
}

// restore puts the binary that ran before back, with the database backup the failed version took
// before migrating, and proves it serves again.
func (j *Job) restore(ctx context.Context, res Result, previous []byte, cause error) Result {
	fmt.Fprintf(j.Out, "%s; restoring %s\n", cause, res.From)
	res.Reason = cause.Error()
	_ = j.systemctl(ctx, "stop")
	if err := j.Host.WriteFileAtomic(j.Bin, previous, 0755); err != nil {
		res.Outcome, res.Reason = OutcomeRestoreFailed, fmt.Sprintf("%s; putting %s back: %v", res.Reason, res.From, err)
		return res
	}
	restored, err := j.restoreDatabase(res.To)
	res.DatabaseRestored = restored
	if err != nil {
		res.Outcome, res.Reason = OutcomeRestoreFailed, fmt.Sprintf("%s; restoring the database: %v", res.Reason, err)
		return res
	}
	err = j.systemctl(ctx, "start")
	if err == nil {
		_, err = j.waitServing(ctx, res.From, false)
	}
	if err != nil {
		res.Outcome, res.Reason = OutcomeRestoreFailed, fmt.Sprintf("%s; then %v", res.Reason, err)
		return res
	}
	res.Outcome = OutcomeRestored
	return res
}

// restoreDatabase brings back the backup that version took before it migrated. The backup exists
// only if version migrated; its schema is then what the binary before it used. A backup at the
// database's own schema (left from an earlier attempt) is never restored over newer data.
func (j *Job) restoreDatabase(version string) (bool, error) {
	backup := store.BackupPath(j.DBPath, version)
	backupSchema, err := store.CheckBackup(backup)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	current, err := store.SchemaVersion(j.DBPath)
	if err != nil {
		return false, err
	}
	if current <= backupSchema {
		return false, nil
	}
	fmt.Fprintf(j.Out, "Restoring the database from %s (schema %d → %d); changes made since the update are lost\n",
		backup, current, backupSchema)
	if err := store.RestoreBackup(backup, j.DBPath); err != nil {
		return false, err
	}
	return true, nil
}

// Rollback swaps in the previous binary (the current one becomes the previous, so a second rollback
// goes forward again) with the database backup current took before migrating, if any.
func (j *Job) Rollback(ctx context.Context, current string) Result {
	j.defaults()
	res := Result{From: current}
	prev, err := j.Host.ReadFile(j.previous())
	if err != nil {
		res.Outcome, res.Reason = OutcomeRefused, fmt.Sprintf("no previous version is kept at %s", j.previous())
		return j.finish(res)
	}
	cur, err := j.Host.ReadFile(j.Bin)
	if err != nil {
		res.Outcome, res.Reason = OutcomeRefused, fmt.Sprintf("reading %s: %v", j.Bin, err)
		return j.finish(res)
	}
	if bytes.Equal(prev, cur) {
		res.Outcome, res.Reason = OutcomeRefused, "the previous version is the same binary as the current one"
		return j.finish(res)
	}
	fmt.Fprintf(j.Out, "Stopping %s and putting the previous version back\n", j.Unit)
	if err := j.systemctl(ctx, "stop"); err != nil {
		res.Outcome, res.Reason = OutcomeRefused, err.Error()
		return j.finish(res)
	}
	if j.BackToWeb != nil && !knowsProjectNetworks(j.binaryVersion(ctx, j.previous())) {
		fmt.Fprintln(j.Out, "Putting every app and database back in the shared network")
		if err := j.BackToWeb(ctx); err != nil {
			_ = j.systemctl(ctx, "start") // it finishes or undoes what was half done
			res.Outcome, res.Reason = OutcomeRefused, fmt.Sprintf("the apps and databases could not all go back to the shared network, so the version was not changed: %v", err)
			return j.finish(res)
		}
	}
	if err := j.Host.WriteFileAtomic(j.Bin, prev, 0755); err != nil {
		_ = j.systemctl(ctx, "start")
		res.Outcome, res.Reason = OutcomeRefused, fmt.Sprintf("replacing %s: %v", j.Bin, err)
		return j.finish(res)
	}
	if err := j.Host.WriteFileAtomic(j.previous(), cur, 0755); err != nil {
		fmt.Fprintf(j.Out, "Warning: could not keep %s at %s: %v\n", current, j.previous(), err)
	}
	restored, err := j.restoreDatabase(current)
	res.DatabaseRestored = restored
	target := j.binaryVersion(ctx, j.Bin) // "" when the binary does not say
	var version string
	if err == nil {
		err = j.systemctl(ctx, "start")
	}
	if err == nil {
		version, err = j.waitServing(ctx, target, predatesHealth(target))
	}
	if err == nil {
		if version == "" {
			version = target
		}
		res.Outcome, res.To = OutcomeRolledBack, version
		return j.finish(res)
	}

	// The previous version did not come up: go forward again. If its database backup was
	// restored, the current binary migrates it again on start (taking a new backup first).
	fmt.Fprintf(j.Out, "%s; starting %s again\n", err, current)
	res.To, res.Reason = current, "the previous version did not start: "+err.Error()
	_ = j.systemctl(ctx, "stop")
	if werr := j.Host.WriteFileAtomic(j.Bin, cur, 0755); werr != nil {
		res.Outcome, res.Reason = OutcomeRestoreFailed, fmt.Sprintf("%s; putting %s back: %v", res.Reason, current, werr)
		return j.finish(res)
	}
	_ = j.Host.WriteFileAtomic(j.previous(), prev, 0755)
	err = j.systemctl(ctx, "start")
	if err == nil {
		_, err = j.waitServing(ctx, current, false)
	}
	if err != nil {
		res.Outcome, res.Reason = OutcomeRestoreFailed, fmt.Sprintf("%s; then %v", res.Reason, err)
		return j.finish(res)
	}
	res.Outcome = OutcomeRestored
	return j.finish(res)
}
