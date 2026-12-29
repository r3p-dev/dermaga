package deploy

import (
	"context"
	"strings"
	"testing"
	"time"

	"dermaga/internal/store"
)

func TestAppRuntimeStatus_RUN1_And_StatsCache(t *testing.T) {
	s, fh, eng, key := setupTestEngine(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	eng.cfg.Now = func() time.Time { return now }

	ctx := context.Background()
	app := newTestApp(t, s, key, "shop", nil)

	// No active release -> not_deployed.
	st := eng.AppRuntimeStatus(ctx, *app, nil)
	if st.State != "not_deployed" {
		t.Fatalf("no release: got %q, want not_deployed", st.State)
	}

	rel := &store.Deployment{ID: "dep-1", AppID: app.ID, ReleaseNumber: 3, Status: "active"}
	statCalls := 0
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) >= 2 && args[1] == "show" {
			return []byte("ActiveState=active\nSubState=running\nActiveEnterTimestamp=@" +
				"1796126300\nResult=success\nNRestarts=0\n"), nil
		}
		if name == "podman" && len(args) >= 1 && args[0] == "stats" {
			statCalls++
			return []byte(`[{"name":"app-shop-r3","cpu_percent":"1.25%","mem_usage":"24.5MB / 512MB","mem_percent":"4.78%"}]`), nil
		}
		return nil, nil
	}

	// Set now to 120s after ActiveEnterTimestamp (1796126300 + 120 = 1796126420).
	now = time.Unix(1796126420, 0).UTC()
	st = eng.AppRuntimeStatus(ctx, *app, rel)
	if st.State != "running" || st.UptimeSec != 120 || st.CPUPercent != "1.25%" || st.MemoryUsage != "24.5MB / 512MB" {
		t.Fatalf("running status mismatch: %+v", st)
	}
	if statCalls != 1 {
		t.Fatalf("expected 1 podman stats call, got %d", statCalls)
	}

	// Second call within 5s uses cached podman stats.
	now = now.Add(2 * time.Second)
	_ = eng.AppRuntimeStatus(ctx, *app, rel)
	if statCalls != 1 {
		t.Fatalf("expected cached podman stats (1 call), got %d", statCalls)
	}

	// After 5s TTL expires, podman stats is queried again.
	now = now.Add(4 * time.Second)
	_ = eng.AppRuntimeStatus(ctx, *app, rel)
	if statCalls != 2 {
		t.Fatalf("expected refreshed podman stats (2 calls), got %d", statCalls)
	}
}

func TestAppRuntimeStatus_CrashLoop_RUN2(t *testing.T) {
	s, fh, eng, key := setupTestEngine(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	eng.cfg.Now = func() time.Time { return now }

	ctx := context.Background()
	app := newTestApp(t, s, key, "shop", nil)
	rel := &store.Deployment{ID: "dep-1", AppID: app.ID, ReleaseNumber: 1, Status: "active"}

	activeState := "active"
	subState := "running"
	result := "success"
	nRestarts := "5" // e.g. crashed 5 times yesterday, healthy today

	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) >= 2 && args[1] == "show" {
			return []byte("ActiveState=" + activeState + "\nSubState=" + subState +
				"\nActiveEnterTimestamp=@1796126000\nResult=" + result + "\nNRestarts=" + nRestarts + "\n"), nil
		}
		if name == "journalctl" {
			return []byte("line 1: panic\nline 2: exit status 1\n"), nil
		}
		if name == "podman" && len(args) >= 1 && args[0] == "stats" {
			return []byte(`[]`), nil
		}
		return nil, nil
	}

	// 1. Healthy app with cumulative NRestarts=5 from yesterday must NOT show crash_loop.
	st := eng.AppRuntimeStatus(ctx, *app, rel)
	if st.State != "running" {
		t.Fatalf("healthy app with old NRestarts=5: got %q, want running", st.State)
	}

	// 2. 3 restarts within 10 minutes -> crash_loop with journalctl tail.
	now = now.Add(30 * time.Second)
	nRestarts = "6"
	_ = eng.AppRuntimeStatus(ctx, *app, rel)
	now = now.Add(30 * time.Second)
	nRestarts = "7"
	_ = eng.AppRuntimeStatus(ctx, *app, rel)
	now = now.Add(8 * time.Minute)
	nRestarts = "8"
	st = eng.AppRuntimeStatus(ctx, *app, rel)
	if st.State != "crash_loop" || len(st.LogTail) != 2 {
		t.Fatalf("3 restarts in 9m: got %+v", st)
	}

	// 3. After 10 minutes pass without new restarts and unit is active/running -> back to running.
	now = now.Add(11 * time.Minute)
	st = eng.AppRuntimeStatus(ctx, *app, rel)
	if st.State != "running" {
		t.Fatalf("after 10m window expires: got %q, want running", st.State)
	}

	// 4. Result == start-limit-hit -> crash_loop immediately.
	activeState, subState, result = "failed", "failed", "start-limit-hit"
	st = eng.AppRuntimeStatus(ctx, *app, rel)
	if st.State != "crash_loop" || len(st.LogTail) == 0 {
		t.Fatalf("start-limit-hit: got %+v", st)
	}

	// 5. SubState == auto-restart repeating across polls -> restarting first, then crash_loop.
	activeState, subState, result = "activating", "auto-restart", "exit-code"
	st = eng.AppRuntimeStatus(ctx, *app, rel)
	if st.State != "restarting" {
		t.Fatalf("first auto-restart: got %q, want restarting", st.State)
	}
	now = now.Add(5 * time.Second)
	st = eng.AppRuntimeStatus(ctx, *app, rel)
	if st.State != "crash_loop" {
		t.Fatalf("repeating auto-restart: got %q, want crash_loop", st.State)
	}
}

func TestRestartApp_RUN3(t *testing.T) {
	s, fh, eng, key := setupTestEngine(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = eng.Start(ctx)
	app := newTestApp(t, s, key, "shop", nil)

	dep, err := eng.Enqueue(ctx, app.ID, "manual", "abc1234", "init", "")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	waitForStatus(t, s, dep.ID, "active")

	restartedUnit := ""
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) >= 3 && args[1] == "restart" {
			restartedUnit = args[2]
			return nil, nil
		}
		return nil, nil
	}

	if err := eng.RestartApp(ctx, app.ID); err != nil {
		t.Fatalf("RestartApp: %v", err)
	}
	if restartedUnit != "app-shop-r1.service" {
		t.Fatalf("restartedUnit = %q, want app-shop-r1.service", restartedUnit)
	}

	logs, _ := s.ListAuditLogs(ctx, store.AuditFilter{Event: "restart", Limit: 5})
	if len(logs) != 1 || !strings.Contains(logs[0].Description, "shop") {
		t.Fatalf("expected restart audit log, got %+v", logs)
	}
}
