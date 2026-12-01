package deploy

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// watcherProofInFlight makes the domain watcher apply an outdated route of app "shop" and holds its
// Traefik proof until release is closed, like the ~1 s proof on dermaga-vm (finding 13). It returns
// once the watcher holds the app lock and is waiting for Traefik.
func watcherProofInFlight(t *testing.T, eng *Engine, appName string, release <-chan struct{}) {
	t.Helper()
	if err := eng.SyncGlobal(context.Background()); err != nil { // so the held proof is the app route's
		t.Fatal(err)
	}
	path := filepath.Join(eng.cfg.TraefikDynamicDir, "app-"+appName+".yml")
	current, err := eng.host.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = eng.host.WriteFileAtomic(path, []byte(strings.Replace(string(current), "app-"+appName+"-host-0", "app-"+appName, 1)), 0600)
	inner := eng.cfg.VerifyRoute
	var calls atomic.Int32
	entered := make(chan struct{})
	eng.cfg.VerifyRoute = func(ctx context.Context, h, p, tok string) (bool, error) {
		if calls.Add(1) == 1 { // the watcher's proof: held until release
			close(entered)
			<-release
		}
		return inner(ctx, h, p, tok)
	}
	go eng.SyncDomains(context.Background())
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the watcher never started its route proof")
	}
}

// TestPanelChangeWaitsForWatcherProof: a panel change (Save or Check again) that arrives while the
// watcher is proving a route waits for it instead of answering 409 "a release is starting or
// switching" (finding 13, rc.4 run on dermaga-vm).
func TestPanelChangeWaitsForWatcherProof(t *testing.T) {
	save := func(ctx context.Context, eng *Engine, appID string) error {
		return eng.ApplyRoute(ctx, appID, nil, nil, nil)
	}
	check := func(ctx context.Context, eng *Engine, appID string) error { return eng.SyncApp(ctx, appID, true) }
	for _, tc := range []struct {
		name string
		hold time.Duration // how long the watcher's proof takes
		call func(ctx context.Context, eng *Engine, appID string) error
	}{
		{"save", 300 * time.Millisecond, save},
		{"check again", 300 * time.Millisecond, check},
		// On dermaga-vm a proof takes ~2.1 s: Traefik applies file changes at most every 2 s
		// (providersThrottleDuration) and the probe asks every second (rc.5 VM run).
		{"save, proof as long as on the VM", 2500 * time.Millisecond, save},
		{"check again, proof as long as on the VM", 2500 * time.Millisecond, check},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, eng, key := setupTestEngine(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			_ = eng.Start(ctx)
			app := liveApp(t, s, eng, key, "shop")
			release := make(chan struct{})
			watcherProofInFlight(t, eng, "shop", release)
			time.AfterFunc(tc.hold, func() { close(release) })
			start := time.Now()
			if err := tc.call(ctx, eng, app.ID); err != nil {
				t.Fatalf("a panel change during the watcher's proof must wait, got %v", err)
			}
			if waited := time.Since(start); waited < tc.hold-50*time.Millisecond {
				t.Fatalf("returned after %s: it did not wait for the watcher", waited)
			}
		})
	}
}

// TestBusyNamesTheRunningChange: when the lock is not free in time, the refusal names what holds it.
// Negative control: a watcher proof that outlasts the wait is refused with the watcher's wording,
// never with the release wording.
func TestBusyNamesTheRunningChange(t *testing.T) {
	s, _, eng, key := setupTestEngine(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = eng.Start(ctx)
	app := liveApp(t, s, eng, key, "shop")

	release := make(chan struct{})
	watcherProofInFlight(t, eng, "shop", release)
	start := time.Now()
	err := eng.ApplyRoute(ctx, app.ID, nil, nil, nil)
	close(release)
	if err == nil || !strings.Contains(err.Error(), "updating this app's route by itself") || strings.Contains(err.Error(), "release") {
		t.Fatalf("watcher holding the lock past the wait: %v", err)
	}
	if waited := time.Since(start); waited < PanelLockWait {
		t.Fatalf("refused after %s, before the %s wait", waited, PanelLockWait)
	}
	time.Sleep(200 * time.Millisecond) // the watcher finishes and unlocks

	for kind, want := range map[string]string{
		LockRelease:  "A new release of this app is starting or switching traffic",
		LockRollback: "A rollback of this app is starting or switching traffic",
		LockRoute:    "Another change to this app's route is being checked through Traefik",
	} {
		if err := eng.tryLockApp(app.ID, kind); err != nil {
			t.Fatalf("lock %s: %v", kind, err)
		}
		start := time.Now()
		err := eng.ApplyRoute(ctx, app.ID, nil, nil, nil)
		eng.unlockApp(app.ID)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("held by %s: %v", kind, err)
		}
		if time.Since(start) > PanelLockWait/2 {
			t.Fatalf("held by %s: only the watcher is waited for", kind)
		}
	}
}
