package deploy

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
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

// TestPullAndStart_PullsBeforeTheUnitStarts: at boot a live release's missing image is pulled under the
// pull limit, and only then is its unit started (its start timeout is the health timeout). A pull that
// fails leaves the unit alone and says why in the daemon log.
func TestPullAndStart_PullsBeforeTheUnitStarts(t *testing.T) {
	_, fh, e, _ := setupTestEngine(t)
	e.cfg.PullBackoffs = []time.Duration{time.Millisecond}
	logs := &lockedBuffer{}
	e.stderr = logs
	const ref = "docker.io/nginxinc/nginx-unprivileged:1.29-alpine@sha256:47ce8258a10e47ce8258a10e47ce8258a10e47ce8258a10e47ce8258a10e47ce"
	var mu sync.Mutex
	var order []string
	pullFails := false
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		line := name + " " + strings.Join(args, " ")
		switch {
		case line == "podman pull "+ref:
			order = append(order, "pull")
			if pullFails {
				return []byte("Error: connection refused"), errors.New("exit status 125")
			}
		case strings.HasPrefix(line, "podman image inspect"):
			return []byte("sha256:47ce8258a10e47ce8258a10e47ce8258a10e47ce8258a10e47ce8258a10e47ce\n"), nil
		case line == "systemctl --user start app-web-r1.service":
			order = append(order, "start")
		}
		return []byte("ok"), nil
	}
	if err := e.PullAndStart(context.Background(), ref, "app-web-r1.service"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(order, []string{"pull", "start"}) {
		t.Fatalf("order %v, want pull then start", order)
	}

	order, pullFails = nil, true
	if err := e.PullAndStart(context.Background(), ref, "app-web-r1.service"); err == nil {
		t.Fatal("a failed pull must be an error")
	}
	if slices.Contains(order, "start") {
		t.Error("started the unit without its image")
	}
	if !strings.Contains(logs.String(), "Warning: app-web-r1.service") {
		t.Errorf("no warning in the daemon log: %q", logs.String())
	}
}
