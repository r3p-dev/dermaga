package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/host"
	"dermaga/internal/store"
)

type mgrEnv struct {
	m    *Manager
	h    *host.FakeHost
	st   *store.Store
	busy string
	disk bool
	job  string // what systemctl is-active says about the job unit
}

func newManager(t *testing.T, srvURL string) *mgrEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "dermaga.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	env := &mgrEnv{h: host.NewFakeHost(), st: st, job: "inactive"}
	env.h.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) > 1 && args[1] == "is-active" {
			return []byte(env.job + "\n"), errors.New("exit 3")
		}
		return nil, nil
	}
	env.m = &Manager{
		Source: Source{ReleasesURL: srvURL + "/releases"}, Host: env.h, Store: st,
		Current: "v0.9.0", Arch: "amd64", Bin: "/home/server/.local/bin/dermaga",
		ResultPath: "/home/server/.local/share/dermaga/update-result.json",
		Busy:       func() string { return env.busy },
		DiskFull:   func(context.Context) bool { return env.disk },
	}
	return env
}

func waitState(t *testing.T, m *Manager, want State) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		st := m.Status(context.Background())
		if st.State == want {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("state %q (message %q), want %q", st.State, st.Message, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func auditEvents(t *testing.T, st *store.Store) []string {
	t.Helper()
	logs, err := st.ListAuditLogs(context.Background(), store.AuditFilter{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range logs {
		out = append(out, l.Event)
	}
	return out
}

func TestCheckIsTheOnlyCallToTheReleaseSourceNFR8(t *testing.T) {
	srv, hits := fakeGitHub(t, []fakeRelease{{Tag: "v0.10.0", Body: "### Upgrade\n- No Traefik restart"}}, nil, "")
	env := newManager(t, srv.URL)
	env.m.Source.HTTP = srv.Client()

	if st := env.m.Status(context.Background()); st.State != StateIdle || st.Available != nil || hits.Load() != 0 {
		t.Fatalf("status before a check: %+v, %d requests", st, hits.Load())
	}
	st, err := env.m.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.State != StateIdle || st.Available == nil || st.Available.Tag != "v0.10.0" || st.CheckedAt.IsZero() || hits.Load() != 1 {
		t.Fatalf("after check: %+v, %d requests", st, hits.Load())
	}
}

func TestCheckFailureIsFailedStateNFR4(t *testing.T) {
	env := newManager(t, "http://127.0.0.1:1")
	st, err := env.m.Check(context.Background())
	if err == nil || st.State != StateFailed || !strings.Contains(st.Message, "could not reach the release page") {
		t.Fatalf("got %+v, %v", st, err)
	}
	// failed -> checking is allowed again
	if _, err := env.m.Check(context.Background()); err == nil {
		t.Fatal("still unreachable")
	}
}

func TestStartRefusalsChangeNothingUPD2(t *testing.T) {
	bin := []byte("new")
	srv, _ := fakeGitHub(t, []fakeRelease{{Tag: "v0.10.0"}}, bin, sum(bin)+"  dermaga-linux-amd64\n")
	env := newManager(t, srv.URL)
	env.m.Source.HTTP = srv.Client()

	if err := env.m.Start(context.Background(), "v0.10.0"); !strings.Contains(fmt.Sprint(err), "Check for updates first") {
		t.Fatalf("before a check: %v", err)
	}
	if _, err := env.m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := env.m.Start(context.Background(), "v0.11.0"); !strings.Contains(fmt.Sprint(err), "not the release found") {
		t.Fatalf("other tag: %v", err)
	}
	env.busy = "A deployment is queued. Update when it has finished."
	if err := env.m.Start(context.Background(), "v0.10.0"); fmt.Sprint(err) != env.busy {
		t.Fatalf("busy: %v", err)
	}
	env.busy, env.disk = "", true
	if err := env.m.Start(context.Background(), "v0.10.0"); !strings.Contains(fmt.Sprint(err), "95%") {
		t.Fatalf("disk full: %v", err)
	}
	env.disk, env.job = false, "active"
	if err := env.m.Start(context.Background(), "v0.10.0"); !strings.Contains(fmt.Sprint(err), "already running") {
		t.Fatalf("job running: %v", err)
	}
	var refused *RefusedError
	if err := env.m.Start(context.Background(), "v0.10.0"); !errors.As(err, &refused) {
		t.Fatalf("refusals are RefusedError: %T", err)
	}
	if len(env.h.Files) != 0 {
		t.Fatalf("nothing may be written: %v", env.h.Files)
	}
}

func TestStartDownloadsVerifiesAndLaunchesJobUPD2(t *testing.T) {
	bin := []byte("new dermaga")
	srv, _ := fakeGitHub(t, []fakeRelease{{Tag: "v0.10.0"}}, bin, sum(bin)+"  dermaga-linux-amd64\n")
	env := newManager(t, srv.URL)
	env.m.Source.HTTP = srv.Client()
	if _, err := env.m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := env.m.Start(context.Background(), "v0.10.0"); err != nil {
		t.Fatal(err)
	}
	waitState(t, env.m, StateRestarting)
	if got := string(env.h.Files[env.m.Bin+".new"]); got != "new dermaga" || env.h.FileModes[env.m.Bin+".new"] != 0755 {
		t.Fatalf("staged binary %q mode %v", got, env.h.FileModes[env.m.Bin+".new"])
	}
	var launch []string
	for _, c := range env.h.Commands {
		if c.Name == "systemd-run" {
			launch = c.Args
		}
	}
	want := "--user --unit=dermaga-update.service --collect --quiet -- /home/server/.local/bin/dermaga update apply --binary /home/server/.local/bin/dermaga.new --sha256 " + sum(bin) + " --from v0.9.0 --to v0.10.0"
	if strings.Join(launch, " ") != want {
		t.Fatalf("launch:\n got %v\nwant %s", launch, want)
	}
	if err := env.m.Start(context.Background(), "v0.10.0"); !strings.Contains(fmt.Sprint(err), "restarting") {
		t.Fatalf("a second start while restarting: %v", err)
	}
	if ev := auditEvents(t, env.st); !contains(ev, "update_started") {
		t.Fatalf("audit: %v", ev)
	}
}

func TestStartTamperedChecksumRefusedSEC22(t *testing.T) {
	srv, _ := fakeGitHub(t, []fakeRelease{{Tag: "v0.10.0"}}, []byte("tampered"), sum([]byte("original"))+"  dermaga-linux-amd64\n")
	env := newManager(t, srv.URL)
	env.m.Source.HTTP = srv.Client()
	if _, err := env.m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := env.m.Start(context.Background(), "v0.10.0"); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, env.m, StateFailed)
	if !strings.Contains(st.Message, "refused") || !strings.Contains(st.Message, "Nothing was changed") {
		t.Fatalf("message %q", st.Message)
	}
	if len(env.h.Files) != 0 {
		t.Fatalf("nothing may be written: %v", env.h.Files)
	}
	for _, c := range env.h.Commands {
		if c.Name == "systemd-run" {
			t.Fatal("the job must not start")
		}
	}
	if ev := auditEvents(t, env.st); !contains(ev, "update_refused") {
		t.Fatalf("audit: %v", ev)
	}
}

func TestStartBusyDuringDownloadStops(t *testing.T) {
	bin := []byte("new")
	srv, _ := fakeGitHub(t, []fakeRelease{{Tag: "v0.10.0"}}, bin, sum(bin)+"  dermaga-linux-amd64\n")
	env := newManager(t, srv.URL)
	env.m.Source.HTTP = srv.Client()
	if _, err := env.m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := 0
	env.m.Busy = func() string {
		calls++
		if calls > 1 {
			return "A deployment is queued. Update when it has finished."
		}
		return ""
	}
	if err := env.m.Start(context.Background(), "v0.10.0"); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, env.m, StateFailed)
	if !strings.Contains(st.Message, "queued") {
		t.Fatalf("message %q", st.Message)
	}
	if _, ok := env.h.Files[env.m.Bin+".new"]; ok {
		t.Fatal("the staged binary must be removed")
	}
}

func TestImportResultRecordsOnceUPD3(t *testing.T) {
	env := newManager(t, "http://127.0.0.1:1")
	r := Result{Outcome: OutcomeRestored, From: "v0.9.0", To: "v0.10.0", Reason: "v0.10.0 did not answer within 1m0s", DatabaseRestored: true}
	data, _ := json.Marshal(r)
	env.h.Files[env.m.ResultPath] = data

	st := env.m.Status(context.Background())
	if st.LastResult == nil || st.LastResult.Outcome != OutcomeRestored || !st.LastResult.DatabaseRestored {
		t.Fatalf("last result %+v", st.LastResult)
	}
	if _, ok := env.h.Files[env.m.ResultPath]; ok {
		t.Fatal("the result file must be removed once recorded")
	}
	env.m.Status(context.Background())
	n := 0
	for _, e := range auditEvents(t, env.st) {
		if e == "update_restored" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("want one update_restored entry, got %d", n)
	}
}

func TestStatusRestartingWhileJobRuns(t *testing.T) {
	env := newManager(t, "http://127.0.0.1:1")
	env.job = "active"
	if st := env.m.Status(context.Background()); st.State != StateRestarting {
		t.Fatalf("state %q", st.State)
	}
}

func TestTransitionsUPD2(t *testing.T) {
	all := []State{StateIdle, StateChecking, StateDownloading, StateRestarting, StateFailed}
	allowed := map[[2]State]bool{
		{StateIdle, StateChecking}: true, {StateIdle, StateDownloading}: true,
		{StateFailed, StateChecking}: true, {StateFailed, StateDownloading}: true,
		{StateChecking, StateIdle}: true, {StateChecking, StateFailed}: true,
		{StateDownloading, StateRestarting}: true, {StateDownloading, StateFailed}: true,
		{StateRestarting, StateFailed}: true,
	}
	for _, from := range all {
		for _, to := range all {
			m := &Manager{state: from}
			err := m.move(to)
			if allowed[[2]State{from, to}] != (err == nil) {
				t.Errorf("%s -> %s: err %v", from, to, err)
			}
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
