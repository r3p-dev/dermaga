package deploy

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dermaga/internal/host"
)

// A layer digest can contain "403" or "404"; a broken download must not be read as a registry answer,
// which would also stop the retries (IMG-1).
func TestPull_LayerDigestIsNoStatusCode_IMG1(t *testing.T) {
	_, fh, e, _ := setupTestEngine(t)
	e.cfg.PullBackoffs = []time.Duration{time.Millisecond}
	const layers = "Copying blob sha256:ca6530c991d061042cb6d516297f054037ac70dfe111703011c55dadad5eb129\n" +
		"Copying blob sha256:40140440429401404429aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"
	for name, tc := range map[string]struct {
		out, want string
		attempts  int
	}{
		"connection lost": {layers + "Error: unexpected EOF", "podman pull failed", 2},
		"private":         {layers + "Error: unexpected status code 403 (Forbidden)", "authentication required", 1},
		"unknown digest":  {layers + "Error: reading manifest: manifest unknown", "not found in registry", 1},
		"rate limit":      {layers + "Error: received unexpected HTTP status: 429", "rate limit", 2},
	} {
		attempts := 0
		fh.CommandMock = func(string, ...string) ([]byte, error) {
			attempts++
			return []byte(tc.out), errors.New("exit status 125")
		}
		err := e.pullImageWithRetry(context.Background(), "docker.io/library/postgres:18", "", func(string) {})
		if err == nil || !strings.Contains(err.Error(), tc.want) || attempts != tc.attempts {
			t.Errorf("%s: %d attempts, %v", name, attempts, err)
		}
	}
}

func TestPull_TimeoutSaysSo_IMG1(t *testing.T) {
	_, fh, e, _ := setupTestEngine(t)
	e.cfg.PullBackoffs = []time.Duration{time.Millisecond}
	e.cfg.PullTimeout = 5 * time.Millisecond
	attempts := 0
	fh.CommandMock = func(string, ...string) ([]byte, error) {
		attempts++
		time.Sleep(20 * time.Millisecond)
		return []byte("Copying blob sha256:ca65"), errors.New("signal: killed")
	}
	err := e.pullImageWithRetry(context.Background(), "docker.io/library/postgres:18", "", func(string) {})
	if err == nil || !strings.Contains(err.Error(), "did not finish within 5ms") || attempts != 1 {
		t.Errorf("%d attempts, %v", attempts, err)
	}
}

// A database's files belong to another user ID and are closed to dermaga, so the size is read inside
// Podman's user namespace (VOL-5, DB-5).
func TestVolumeSizeOfClosedFiles_VOL5(t *testing.T) {
	_, fh, e, _ := setupTestEngine(t)
	dir := t.TempDir()
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		switch cmd := name + " " + strings.Join(args, " "); {
		case strings.HasPrefix(cmd, "podman volume inspect dg-vol-db-main-data "):
			return []byte(dir + "\n"), nil
		case cmd == "podman unshare du -s --block-size=1 "+dir:
			return []byte("113831936\t" + dir + "\n"), nil
		default:
			return nil, errors.New("unexpected command " + cmd)
		}
	}
	if got := e.VolumeSizeBytes(context.Background(), "db-main-data"); got != 113831936 {
		t.Errorf("size = %d, want 113831936", got)
	}
}

// A pinned digest already present in local storage must not contact the registry (M17b Finding 4).
func TestPull_SkipsPullWhenPinnedDigestIsLocal(t *testing.T) {
	_, fh, e, _ := setupTestEngine(t)
	const digest = "sha256:e1929ae2818226284d7ef007329098a30851c11528ab3712bc9c8d68da78278b"
	const ref = "ghcr.io/project-osrm/osrm-backend@" + digest

	pulled := false
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		line := name + " " + strings.Join(args, " ")
		switch {
		case line == "podman image inspect "+ref+" --format {{.Digest}}":
			return []byte(digest + "\n"), nil
		case strings.HasPrefix(line, "podman pull "):
			pulled = true
			return []byte("Error: registry unreachable"), errors.New("exit status 125")
		default:
			return nil, errors.New("unexpected command " + line)
		}
	}
	if err := e.pullImageWithRetry(context.Background(), ref, digest, func(string) {}); err != nil {
		t.Fatalf("expected local pinned image to succeed without pulling, got %v", err)
	}
	if pulled {
		t.Fatal("podman pull was called for a pinned digest already present locally")
	}

	// Negative control: mismatched local digest must still pull.
	pulled = false
	const wrongDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		line := name + " " + strings.Join(args, " ")
		switch {
		case line == "podman image inspect "+ref+" --format {{.Digest}}":
			if pulled {
				return []byte(digest + "\n"), nil
			}
			return []byte(wrongDigest + "\n"), nil
		case line == "podman pull "+ref:
			pulled = true
			return []byte("ok\n"), nil
		default:
			return nil, errors.New("unexpected command " + line)
		}
	}
	if err := e.pullImageWithRetry(context.Background(), ref, digest, func(string) {}); err != nil {
		t.Fatalf("unexpected error after pull: %v", err)
	}
	if !pulled {
		t.Fatal("expected podman pull when local digest does not match")
	}
}

// slowPullHost holds the pull of ref until hold is closed, outside the fake host's own lock.
type slowPullHost struct {
	*host.FakeHost
	ref           string
	hold, pulling chan struct{}
}

func (h *slowPullHost) RunCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "podman" && strings.Join(args, " ") == "pull "+h.ref {
		h.pulling <- struct{}{}
		<-h.hold
	}
	return h.FakeHost.RunCommand(ctx, name, args...)
}

// bootPullHost answers like the fake host, pulls ref and confirms its digest.
func bootPullHost(fh *host.FakeHost, ref string, fail *atomic.Bool) {
	_, digest, _ := strings.Cut(ref, "@")
	var pulled atomic.Bool
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		line := name + " " + strings.Join(args, " ")
		switch {
		case line == "podman pull "+ref:
			if fail != nil && fail.Load() {
				return []byte("Error: connection refused"), errors.New("exit status 125")
			}
			pulled.Store(true)
		case line == "podman image inspect "+ref+" --format {{.Digest}}":
			if !pulled.Load() || (fail != nil && fail.Load()) {
				return []byte("Error: image not known"), errors.New("exit status 125")
			}
			return []byte(digest + "\n"), nil
		case name == "df":
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		}
		return []byte("ok"), nil
	}
}

// startsOf counts `systemctl --user start` of service from call index from on.
func startsOf(fh *host.FakeHost, from int, service string) int {
	n := 0
	for _, c := range fh.Calls()[from:] {
		if c.Name == "systemctl" && strings.Join(c.Args, " ") == "--user start "+service {
			n++
		}
	}
	return n
}

const bootRef = "docker.io/nginxinc/nginx-unprivileged:1.29-alpine@sha256:47ce8258a10e47ce8258a10e47ce8258a10e47ce8258a10e47ce8258a10e47ce"

// TestPullAndStart_StartsOnlyTheLiveRelease: at boot a live release's missing image is pulled under the
// pull limit, then its unit starts, under the app's lock. A release that is no longer live after the
// pull is not started, and a failed pull leaves the unit alone; both are logged.
func TestPullAndStart_StartsOnlyTheLiveRelease(t *testing.T) {
	s, fh, e, key := setupTestEngine(t)
	e.cfg.PullBackoffs = []time.Duration{time.Millisecond}
	logs := &lockedBuffer{}
	e.stderr = logs
	var fail atomic.Bool
	bootPullHost(fh, bootRef, &fail)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = e.Start(ctx)
	app := newTestApp(t, s, key, "shop", nil)
	r1 := deployAndWait(t, s, e, app.ID, "c1", "active")

	from := len(fh.Calls())
	if err := e.PullAndStart(ctx, app.ID, r1.ID, bootRef); err != nil {
		t.Fatal(err)
	}
	if startsOf(fh, from, "app-shop-r1.service") != 1 || !ranPart(fh, "podman pull "+bootRef) {
		t.Fatal("the live release was not pulled and started")
	}

	fail.Store(true)
	from = len(fh.Calls())
	if err := e.PullAndStart(ctx, app.ID, r1.ID, bootRef); err == nil || startsOf(fh, from, "app-shop-r1.service") != 0 {
		t.Fatalf("a failed pull must leave the unit alone (err %v)", err)
	}
	fail.Store(false)

	deployAndWait(t, s, e, app.ID, "c2", "active")
	from = len(fh.Calls())
	if err := e.PullAndStart(ctx, app.ID, r1.ID, bootRef); err == nil || startsOf(fh, from, "app-shop-r1.service") != 0 {
		t.Fatalf("r1 is no longer live and must not start (err %v)", err)
	}
	for _, want := range []string{"Warning: app-shop-r1.service", "no longer the live release"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("daemon log lacks %q:\n%s", want, logs.String())
		}
	}
}

// TestPullAndStart_DeployDuringASlowPull: a deploy that starts while the boot pull of the live release
// runs cancels it instead of waiting, and the old release is never started next to the new one.
func TestPullAndStart_DeployDuringASlowPull(t *testing.T) {
	s, fh, e, key := setupTestEngine(t)
	e.stderr = &lockedBuffer{}
	hold, pulling := make(chan struct{}), make(chan struct{}, 1)
	bootPullHost(fh, bootRef, nil)
	e.host = &slowPullHost{FakeHost: fh, ref: bootRef, hold: hold, pulling: pulling}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = e.Start(ctx)
	app := newTestApp(t, s, key, "shop", nil)
	r1 := deployAndWait(t, s, e, app.ID, "c1", "active")

	from := len(fh.Calls())
	done := make(chan error, 1)
	go func() { done <- e.PullAndStart(ctx, app.ID, r1.ID, bootRef) }()
	<-pulling
	deployAndWait(t, s, e, app.ID, "c2", "active") // does not wait for the pull
	close(hold)
	if err := <-done; err == nil {
		t.Fatal("the pull of a release replaced meanwhile must report that it did not start it")
	}
	if n := startsOf(fh, from, "app-shop-r1.service"); n != 0 {
		t.Fatalf("the old release was started %d time(s) next to the new one", n)
	}
}
