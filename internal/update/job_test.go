package update

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dermaga/internal/host"
	"dermaga/internal/store"
)

// jobHost writes real files in a temp dir and fakes systemctl: "restart"/"start" run whichever
// binary is in place, as decided by the test's behaviour map (binary content -> how it behaves).
type jobHost struct {
	*host.RealHost
	mu        sync.Mutex
	calls     []string
	bin       string
	behaviour map[string]string // "serves <version>", "exits", "serves-then-crashes <version>"
	running   string            // behaviour of the daemon that is up, "" when stopped
	nrestarts int
	afterUp   func()            // runs when a binary comes up (a new version migrating the database)
	versions  map[string]string // binary content -> what `<bin> version` prints
}

func (h *jobHost) RunCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, name+" "+strings.Join(args, " "))
	if strings.HasPrefix(name, h.bin) && len(args) == 1 && args[0] == "version" { // the previous one too
		data, _ := os.ReadFile(name)
		return []byte(h.versions[string(data)]), nil
	}
	if name != "systemctl" {
		return nil, errors.New("unexpected command " + name)
	}
	switch args[1] {
	case "stop":
		h.running = ""
	case "restart", "start":
		data, _ := os.ReadFile(h.bin)
		h.running = h.behaviour[string(data)]
		if h.afterUp != nil && strings.HasPrefix(h.running, "serves") {
			h.afterUp()
		}
	case "show":
		if strings.HasPrefix(h.running, "serves-then-crashes") {
			h.nrestarts++ // every look after the settle sees a new restart
		}
		return []byte(strconv.Itoa(h.nrestarts) + "\n"), nil
	}
	return nil, nil
}

func (h *jobHost) health(context.Context) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f := strings.Fields(h.running)
	if len(f) == 2 {
		return f[1], nil
	}
	if h.running == "serves " { // an older dermaga: answers, but has no /api/health
		return "", nil
	}
	return "", errors.New("connection refused")
}

func newJob(t *testing.T, behaviour map[string]string) (*Job, *jobHost, string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "dermaga")
	if err := os.WriteFile(bin, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	h := &jobHost{RealHost: host.NewRealHost(), bin: bin, behaviour: behaviour, running: behaviour["old"]}
	j := &Job{
		Host: h, Bin: bin, DBPath: filepath.Join(dir, "dermaga.db"), ResultPath: filepath.Join(dir, "update-result.json"),
		Health: h.health, StartTimeout: 50 * time.Millisecond, PollEvery: 5 * time.Millisecond, Settle: time.Millisecond,
		Now: func() time.Time { return time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC) },
	}
	return j, h, dir
}

func stage(t *testing.T, j *Job, content string) (string, string) {
	t.Helper()
	p := j.Bin + ".new"
	if err := os.WriteFile(p, []byte(content), 0755); err != nil {
		t.Fatal(err)
	}
	return p, sum([]byte(content))
}

func readResult(t *testing.T, j *Job) Result {
	t.Helper()
	data, err := os.ReadFile(j.ResultPath)
	if err != nil {
		t.Fatalf("no result file: %v", err)
	}
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func fileIs(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s = %q (%v), want %q", path, got, err, want)
	}
}

func TestApplyHealthyNewVersionUPD2(t *testing.T) {
	j, _, _ := newJob(t, map[string]string{"old": "serves v0.9.0", "new": "serves v0.10.0"})
	staged, digest := stage(t, j, "new")
	r := j.Apply(context.Background(), staged, digest, "v0.9.0", "v0.10.0")
	if r.Outcome != OutcomeUpdated {
		t.Fatalf("outcome %q (%s)", r.Outcome, r.Reason)
	}
	fileIs(t, j.Bin, "new")
	fileIs(t, j.Bin+".previous", "old")
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatal("the staged download must be gone")
	}
	if got := readResult(t, j); got.Outcome != OutcomeUpdated || got.From != "v0.9.0" || got.To != "v0.10.0" {
		t.Fatalf("result file %+v", got)
	}
}

func TestApplyRefusesChangedStagedFileSEC22(t *testing.T) {
	j, h, _ := newJob(t, map[string]string{"old": "serves v0.9.0", "new": "serves v0.10.0"})
	staged, _ := stage(t, j, "new")
	r := j.Apply(context.Background(), staged, sum([]byte("something else")), "v0.9.0", "v0.10.0")
	if r.Outcome != OutcomeRefused {
		t.Fatalf("outcome %q", r.Outcome)
	}
	fileIs(t, j.Bin, "old")
	if len(h.calls) != 0 {
		t.Fatalf("nothing may be restarted: %v", h.calls)
	}
}

func TestApplyNewVersionThatExitsIsRestoredUPD3(t *testing.T) {
	j, h, _ := newJob(t, map[string]string{"old": "serves v0.9.0", "bad": "exits"})
	staged, digest := stage(t, j, "bad")
	r := j.Apply(context.Background(), staged, digest, "v0.9.0", "v0.10.0")
	if r.Outcome != OutcomeRestored || !strings.Contains(r.Reason, "did not answer") {
		t.Fatalf("outcome %q reason %q", r.Outcome, r.Reason)
	}
	fileIs(t, j.Bin, "old")
	if h.running != "serves v0.9.0" {
		t.Fatalf("the previous version must be running again, got %q", h.running)
	}
	if got := readResult(t, j); got.Outcome != OutcomeRestored {
		t.Fatalf("result file %+v", got)
	}
}

func TestApplyNewVersionThatCrashesAfterStartIsRestoredUPD3(t *testing.T) {
	j, _, _ := newJob(t, map[string]string{"old": "serves v0.9.0", "flaky": "serves-then-crashes v0.10.0"})
	staged, digest := stage(t, j, "flaky")
	r := j.Apply(context.Background(), staged, digest, "v0.9.0", "v0.10.0")
	if r.Outcome != OutcomeRestored || !strings.Contains(r.Reason, "restarted") {
		t.Fatalf("outcome %q reason %q", r.Outcome, r.Reason)
	}
	fileIs(t, j.Bin, "old")
}

func TestApplyRestoresDatabaseWhenNewVersionMigratedUPD3(t *testing.T) {
	j, h, _ := newJob(t, map[string]string{"old": "serves v0.9.0", "bad": "serves-then-crashes v0.10.0"})
	makeDB(t, j.DBPath, 6)
	h.afterUp = func() {
		if h.running == "serves-then-crashes v0.10.0" {
			migrateAs(t, j.DBPath, "v0.10.0") // the new binary opens the database: backup + migration to 7
		}
	}
	staged, digest := stage(t, j, "bad")
	r := j.Apply(context.Background(), staged, digest, "v0.9.0", "v0.10.0")
	if r.Outcome != OutcomeRestored || !r.DatabaseRestored {
		t.Fatalf("outcome %q, database restored %v (%s)", r.Outcome, r.DatabaseRestored, r.Reason)
	}
	if schema, err := store.CheckBackup(j.DBPath); err != nil || schema != 6 {
		t.Fatalf("database schema %d (%v), want 6 for the previous binary", schema, err)
	}
}

func TestApplyKeepsDatabaseWhenNewVersionDidNotMigrate(t *testing.T) {
	j, h, _ := newJob(t, map[string]string{"old": "serves v0.9.0", "bad": "exits"})
	makeDB(t, j.DBPath, 7)
	// A stale backup named after the new version from an earlier attempt, at the same schema.
	stale := store.BackupPath(j.DBPath, "v0.10.0")
	makeDB(t, stale, 7)
	_ = h // the new binary exits before opening the database
	staged, digest := stage(t, j, "bad")
	r := j.Apply(context.Background(), staged, digest, "v0.9.0", "v0.10.0")
	if r.Outcome != OutcomeRestored || r.DatabaseRestored {
		t.Fatalf("outcome %q, database restored %v: a backup at the same schema must not replace newer data", r.Outcome, r.DatabaseRestored)
	}
}

func TestApplyRestoreThatAlsoFailsSaysSo(t *testing.T) {
	j, _, _ := newJob(t, map[string]string{"old": "exits", "bad": "exits"})
	staged, digest := stage(t, j, "bad")
	r := j.Apply(context.Background(), staged, digest, "v0.9.0", "v0.10.0")
	if r.Outcome != OutcomeRestoreFailed {
		t.Fatalf("outcome %q", r.Outcome)
	}
	fileIs(t, j.Bin, "old")
}

func TestRollbackSwapsBinaryAndRestoresMatchingDatabase(t *testing.T) {
	j, h, _ := newJob(t, map[string]string{"old": "serves v0.9.0", "new": "serves v0.10.0"})
	makeDB(t, j.DBPath, 6)
	h.afterUp = func() {
		if h.running == "serves v0.10.0" {
			migrateAs(t, j.DBPath, "v0.10.0")
		}
	}
	staged, digest := stage(t, j, "new")
	if r := j.Apply(context.Background(), staged, digest, "v0.9.0", "v0.10.0"); r.Outcome != OutcomeUpdated {
		t.Fatalf("apply: %+v", r)
	}
	h.afterUp = nil

	r := j.Rollback(context.Background(), "v0.10.0")
	if r.Outcome != OutcomeRolledBack || r.To != "v0.9.0" || !r.DatabaseRestored {
		t.Fatalf("rollback: %+v", r)
	}
	fileIs(t, j.Bin, "old")
	fileIs(t, j.Bin+".previous", "new") // going forward again is one more rollback
	if schema, _ := store.CheckBackup(j.DBPath); schema != 6 {
		t.Fatalf("schema %d, want 6", schema)
	}
}

func TestRollbackWithoutMigrationKeepsDatabase(t *testing.T) {
	j, _, _ := newJob(t, map[string]string{"old": "serves v0.9.0", "new": "serves v0.10.0"})
	makeDB(t, j.DBPath, 7)
	// v0.10.0 did not migrate this time; a backup it took in an earlier attempt is at the same schema.
	makeDB(t, store.BackupPath(j.DBPath, "v0.10.0"), 7)
	staged, digest := stage(t, j, "new")
	if r := j.Apply(context.Background(), staged, digest, "v0.9.0", "v0.10.0"); r.Outcome != OutcomeUpdated {
		t.Fatalf("apply: %+v", r)
	}
	r := j.Rollback(context.Background(), "v0.10.0")
	if r.Outcome != OutcomeRolledBack || r.DatabaseRestored {
		t.Fatalf("rollback: %+v", r)
	}
}

func TestRollbackWithoutPreviousBinary(t *testing.T) {
	j, h, _ := newJob(t, map[string]string{"old": "serves v0.9.0"})
	r := j.Rollback(context.Background(), "v0.9.0")
	if r.Outcome != OutcomeRefused || !strings.Contains(r.Reason, "no previous version") {
		t.Fatalf("rollback: %+v", r)
	}
	if len(h.calls) != 0 {
		t.Fatalf("nothing may be stopped: %v", h.calls)
	}
}

func TestRollbackPreviousThatDoesNotStartGoesForwardAgain(t *testing.T) {
	j, h, _ := newJob(t, map[string]string{"old": "exits", "new": "serves v0.10.0"})
	h.running = "serves v0.9.0"
	staged, digest := stage(t, j, "new")
	if r := j.Apply(context.Background(), staged, digest, "v0.9.0", "v0.10.0"); r.Outcome != OutcomeUpdated {
		t.Fatalf("apply: %+v", r)
	}
	r := j.Rollback(context.Background(), "v0.10.0")
	if r.Outcome != OutcomeRestored {
		t.Fatalf("rollback: %+v", r)
	}
	fileIs(t, j.Bin, "new")
	if h.running != "serves v0.10.0" {
		t.Fatalf("running %q", h.running)
	}
}

// makeDB creates a database whose schema_migrations says schema, standing in for a real one.
func makeDB(t *testing.T, path string, schema int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	for v := 1; v <= schema; v++ {
		if _, err := db.Exec(`INSERT OR IGNORE INTO schema_migrations (version) VALUES (?)`, v); err != nil {
			t.Fatal(err)
		}
	}
}

// migrateAs does what a newer binary's store.Open does: VACUUM INTO the backup named after it, then migrate.
func migrateAs(t *testing.T, path, version string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`VACUUM INTO ?`, store.BackupPath(path, version)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations (version) VALUES (7)`); err != nil {
		t.Fatal(err)
	}
}

// Found on dermaga-vm with v0.10.0-rc.1: 0.9.0 has no /api/health (it answers 404), so a rollback
// to it was judged "did not start" and went forward again.
func TestPanelHealthOlderDaemonWithoutHealthEndpoint(t *testing.T) {
	codes := map[string]int{"/new/api/health": 200, "/old/api/health": 404, "/broken/api/health": 500}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(codes[r.URL.Path])
		if codes[r.URL.Path] == 200 {
			_, _ = w.Write([]byte(`{"version":"v0.10.0"}`))
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	if v, err := PanelHealth(srv.Client(), srv.URL+"/new")(ctx); err != nil || v != "v0.10.0" {
		t.Fatalf("new daemon: %q %v", v, err)
	}
	if v, err := PanelHealth(srv.Client(), srv.URL+"/old")(ctx); err != nil || v != "" {
		t.Fatalf("older daemon answering 404 must count as answering without a version: %q %v", v, err)
	}
	if _, err := PanelHealth(srv.Client(), srv.URL+"/broken")(ctx); err == nil {
		t.Fatal("a 500 is not an answer")
	}
	if _, err := PanelHealth(srv.Client(), "http://127.0.0.1:1")(ctx); err == nil {
		t.Fatal("connection refused is not an answer")
	}
}

func TestRollbackToVersionWithoutHealthEndpointNamesIt(t *testing.T) {
	j, h, _ := newJob(t, map[string]string{"old": "serves ", "new": "serves v0.10.0"})
	h.running = "serves v0.10.0"
	h.versions = map[string]string{"old": "dermaga version v0.9.0 (commit 1fc726d)\n"}
	_ = os.WriteFile(j.Bin, []byte("new"), 0755)
	_ = os.WriteFile(j.Bin+".previous", []byte("old"), 0755)
	r := j.Rollback(context.Background(), "v0.10.0")
	if r.Outcome != OutcomeRolledBack || r.To != "v0.9.0" {
		t.Fatalf("rollback to a version without /api/health: %+v", r)
	}
}

// Owner rule (rc.2 review): a 404 counts as answering only for a target older than /api/health
// (before v0.10.0-rc.1, read from `dermaga version`); for 0.10.0 and later it is a failure.
func TestRollbackTo010TargetAnswering404GoesForward(t *testing.T) {
	j, h, _ := newJob(t, map[string]string{"old": "serves ", "new": "serves v0.10.0"})
	h.running = "serves v0.10.0"
	h.versions = map[string]string{"old": "dermaga version v0.10.0-rc.1 (commit 1e2a440)\n"}
	_ = os.WriteFile(j.Bin, []byte("new"), 0755)
	_ = os.WriteFile(j.Bin+".previous", []byte("old"), 0755)
	r := j.Rollback(context.Background(), "v0.10.0")
	if r.Outcome != OutcomeRestored {
		t.Fatalf("a 0.10.0+ target answering 404 must not count as rolled back: %+v", r)
	}
	fileIs(t, j.Bin, "new")
}

func TestRollbackTargetWithUnreadableVersionNeeds200(t *testing.T) {
	j, h, _ := newJob(t, map[string]string{"old": "serves ", "new": "serves v0.10.0"})
	h.running = "serves v0.10.0"
	h.versions = map[string]string{} // `dermaga version` prints nothing
	_ = os.WriteFile(j.Bin, []byte("new"), 0755)
	_ = os.WriteFile(j.Bin+".previous", []byte("old"), 0755)
	if r := j.Rollback(context.Background(), "v0.10.0"); r.Outcome != OutcomeRestored {
		t.Fatalf("unknown target version answering 404 must not count: %+v", r)
	}
}

func TestApplyRestoreTargetAnswering404IsFailure(t *testing.T) {
	j, _, _ := newJob(t, map[string]string{"old": "serves ", "bad": "exits"})
	staged, digest := stage(t, j, "bad")
	if r := j.Apply(context.Background(), staged, digest, "v0.10.0-rc.1", "v0.10.0"); r.Outcome != OutcomeRestoreFailed {
		t.Fatalf("restoring a 0.10.0+ version that answers 404 is not a success: %+v", r)
	}
}

func TestPredatesHealthBoundary(t *testing.T) {
	for v, want := range map[string]bool{"v0.9.0": true, "v0.9.9-rc.1": true, "v0.10.0-rc.1": false,
		"v0.10.0-rc.2": false, "v0.10.0": false, "v1.0.0": false, "": false, "dev": false} {
		if got := predatesHealth(v); got != want {
			t.Errorf("predatesHealth(%q) = %v, want %v", v, got, want)
		}
	}
}

// NET-1: before a version that knows only the shared network comes back, every container goes back to it.
func TestRollbackPutsEverythingBackInWeb_UPD4(t *testing.T) {
	for _, c := range []struct {
		name, previous string
		err            error
		back           bool
		want           Outcome
	}{
		{"an older version", "v0.17.1", nil, true, OutcomeRolledBack},
		{"a version that knows project networks", "v0.18.0", nil, false, OutcomeRolledBack},
		{"its release candidate", "v0.18.0-rc.1", nil, false, OutcomeRolledBack},
		{"a build without a version", "dev", nil, true, OutcomeRolledBack},
		{"a container that cannot go back", "v0.17.1", errors.New("putting db-main in network web: no"), true, OutcomeRefused},
	} {
		t.Run(c.name, func(t *testing.T) {
			j, h, _ := newJob(t, map[string]string{"old": "serves " + c.previous, "new": "serves v0.18.1"})
			h.running = "serves v0.18.1"
			h.versions = map[string]string{"old": "dermaga version " + c.previous + " (commit x)\n"}
			_ = os.WriteFile(j.Bin, []byte("new"), 0755)
			_ = os.WriteFile(j.Bin+".previous", []byte("old"), 0755)
			back := false
			j.BackToWeb = func(context.Context) error {
				back = true
				if h.running != "" {
					t.Errorf("the daemon still runs: %q", h.running)
				}
				fileIs(t, j.Bin, "new") // the version changes only afterwards
				return c.err
			}
			r := j.Rollback(context.Background(), "v0.18.1")
			if r.Outcome != c.want || back != c.back {
				t.Fatalf("%+v, back in web: %v", r, back)
			}
			if c.err != nil {
				fileIs(t, j.Bin, "new")
				if h.running != "serves v0.18.1" || !strings.Contains(r.Reason, "putting db-main") {
					t.Errorf("running %q, reason %q", h.running, r.Reason)
				}
			}
		})
	}
}
