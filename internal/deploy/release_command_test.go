package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/builder"
	"dermaga/internal/host"
	"dermaga/internal/store"
)

func setupReleaseCmdEngine(t *testing.T, fh *host.FakeHost) (*Engine, *store.Store, []byte) {
	t.Helper()
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	fh.Files["/proc/meminfo"] = []byte("MemTotal:        4000000 kB\nMemAvailable:    2097152 kB\n")
	b := builder.New(fh, builder.BuildConfig{
		MirrorsDir: filepath.Join(tmp, "mirrors"),
		BuildsDir:  filepath.Join(tmp, "builds"),
	}, builder.NewLogHub())
	eng := NewEngine(st, fh, nil, b, Config{
		QuadletDir:            filepath.Join(tmp, "quadlet"),
		TraefikDynamicDir:     filepath.Join(tmp, "traefik"),
		EnvDir:                filepath.Join(tmp, "env"),
		BuildsDir:             filepath.Join(tmp, "builds"),
		MasterKey:             key,
		DrainGrace:            1 * time.Millisecond,
		ReleaseCommandTimeout: 500 * time.Millisecond,
		DNSMatches:            func(context.Context, string) bool { return true },
		VerifyRoute:           func(context.Context, string, string, string) (bool, error) { return true, nil },
	})
	return eng, st, key
}

func TestCapAndMaskStartupLogs(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 250; i++ {
		fmt.Fprintf(&b, "line %d secret=super-secret-token-123\n", i)
	}
	got := capAndMaskStartupLogs(b.String(), []string{"super-secret-token-123"})
	if strings.Contains(got, "super-secret-token-123") {
		t.Fatal("secret was not masked")
	}
	lines := strings.Split(got, "\n")
	if len(lines) != maxStartupLogLines {
		t.Fatalf("got %d lines, want %d", len(lines), maxStartupLogLines)
	}
	if !strings.HasPrefix(lines[0], "line 51 ") {
		t.Fatalf("expected tail starting at line 51, got %q", lines[0])
	}

	// Byte cap (64 KiB)
	big := strings.Repeat("a", maxStartupLogBytes+5000)
	gotBig := capAndMaskStartupLogs(big, nil)
	if len(gotBig) != maxStartupLogBytes {
		t.Fatalf("got %d bytes, want %d", len(gotBig), maxStartupLogBytes)
	}
}

func TestFailRelease_CapturesMaskedStartupLogsBeforeCleanup(t *testing.T) {
	fh := host.NewFakeHost()
	eng, st, key := setupReleaseCmdEngine(t, fh)
	ctx := context.Background()

	sealed, err := SealEnvMap(key, "env_encrypted", map[string]string{"DB_PASSWORD": "my-db-secret-value"})
	if err != nil {
		t.Fatal(err)
	}
	hp := "/health/live"
	app := &store.App{
		ID: "app_fail", Name: "failapp", SourceType: store.SourceTypeImage,
		ImageRef: "docker.io/library/nginx:1.27", Port: 80, HealthType: "http", HealthPath: &hp,
		EnvEncrypted: sealed, InternalOnly: true,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	dep := &store.Deployment{
		ID: "dep_fail1", AppID: app.ID, ReleaseNumber: 1, Status: "probing",
		Trigger: "manual", CommitHash: "sha256:abc", EnvVersionID: app.EnvVersionID,
	}
	if err := st.CreateDeployment(ctx, dep); err != nil {
		t.Fatal(err)
	}

	var journalBeforeStop bool
	var sawStop bool
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) >= 2 && args[1] == "stop" {
			sawStop = true
		}
		if name == "journalctl" {
			if !sawStop {
				journalBeforeStop = true
			}
			return []byte("booting\npassword=my-db-secret-value\nfatal error\n"), nil
		}
		return nil, nil
	}

	eng.failRelease(ctx, app, dep, errors.New("HTTP health check /health/live timed out after 30s"), "", false)
	if !journalBeforeStop {
		t.Fatal("expected journalctl to run before candidate cleanup stops/removes unit")
	}
	got, err := st.GetDeployment(ctx, dep.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.StartupLogs, "fatal error") {
		t.Fatalf("expected startup_logs to contain journal output, got %q", got.StartupLogs)
	}
	if strings.Contains(got.StartupLogs, "my-db-secret-value") {
		t.Fatalf("expected secret to be masked in startup_logs, got %q", got.StartupLogs)
	}

	// Cancelled release must not capture startup logs.
	dep2 := &store.Deployment{
		ID: "dep_cancel", AppID: app.ID, ReleaseNumber: 2, Status: "probing",
		Trigger: "manual", CommitHash: "sha256:def", EnvVersionID: app.EnvVersionID,
	}
	if err := st.CreateDeployment(ctx, dep2); err != nil {
		t.Fatal(err)
	}
	eng.failRelease(ctx, app, dep2, errors.New("cancelled"), "", true)
	got2, _ := st.GetDeployment(ctx, dep2.ID)
	if got2.StartupLogs != "" {
		t.Fatalf("cancelled release must not store startup_logs, got %q", got2.StartupLogs)
	}
}

func TestReleaseCommand_OrderAndNoVolumes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		internal bool
	}{
		{name: "blue-green", internal: false},
		{name: "recreate", internal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fh := host.NewFakeHost()
			eng, st, key := setupReleaseCmdEngine(t, fh)
			ctx := context.Background()
			relCmd := "node ace migration:run --force"
			sealed, err := SealEnvMap(key, "env_encrypted", map[string]string{"APP_KEY": "rel-secret-xyz"})
			if err != nil {
				t.Fatal(err)
			}
			app := &store.App{
				ID: "app_" + tc.name, Name: "relapp", SourceType: store.SourceTypeImage,
				ImageRef: "docker.io/library/node:24", Port: 3000, HealthType: "none",
				InternalOnly: tc.internal, ReleaseCommand: &relCmd, EnvEncrypted: sealed,
			}
			if err := st.CreateApp(ctx, app); err != nil {
				t.Fatal(err)
			}
			if !tc.internal {
				if err := st.CreateDomain(ctx, &store.Domain{
					ID: "dom_" + tc.name, AppID: app.ID, Domain: "relapp.example.com", IsPrimary: true,
				}); err != nil {
					t.Fatal(err)
				}
			}
			live := &store.Deployment{
				ID: "dep_live_" + tc.name, AppID: app.ID, ReleaseNumber: 1, Status: "active",
				Trigger: "manual", CommitHash: "sha256:111", EnvVersionID: app.EnvVersionID,
				RuntimeConfig: RuntimeConfigOf(app).json(),
			}
			if err := st.CreateDeployment(ctx, live); err != nil {
				t.Fatal(err)
			}
			if err := st.SetActiveRelease(ctx, app.ID, live.ID); err != nil {
				t.Fatal(err)
			}
			app.ActiveReleaseID = &live.ID

			cand := &store.Deployment{
				ID: "dep_cand_" + tc.name, AppID: app.ID, ReleaseNumber: 2, Status: "starting",
				Trigger: "manual", CommitHash: "sha256:222", EnvVersionID: app.EnvVersionID,
				RuntimeConfig: RuntimeConfigOf(app).json(),
			}
			if err := st.CreateDeployment(ctx, cand); err != nil {
				t.Fatal(err)
			}

			var events []string
			fh.InterruptibleMock = func(_ context.Context, _ io.Reader, out io.Writer, name string, args ...string) error {
				line := name + " " + strings.Join(args, " ")
				if name == "podman" && len(args) > 0 && args[0] == "run" {
					if strings.Contains(line, " -v ") || strings.Contains(line, " --volume ") {
						t.Fatalf("release command must not mount volumes: %s", line)
					}
					if !strings.Contains(line, "--name app-relapp-r2-release") {
						t.Fatalf("missing container name: %s", line)
					}
					if !strings.Contains(line, "--network web") {
						t.Fatalf("missing app network: %s", line)
					}
					if !strings.Contains(line, "node ace migration:run --force") {
						t.Fatalf("missing release command args: %s", line)
					}
					events = append(events, "release_cmd")
					_, _ = io.WriteString(out, "migrated ok\n")
				}
				return nil
			}
			fh.CommandMock = func(name string, args ...string) ([]byte, error) {
				line := name + " " + strings.Join(args, " ")
				if name == "systemctl" && strings.Contains(line, "stop app-relapp-r1") {
					events = append(events, "stop_old")
				}
				if name == "systemctl" && strings.Contains(line, "start app-relapp-r2") {
					events = append(events, "start_new")
				}
				return nil, nil
			}

			rc := RuntimeConfigOf(app)
			if err := eng.startAndSwitch(ctx, app, cand, "docker.io/library/node:24", rc, map[string]string{"APP_KEY": "rel-secret-xyz"}, "inactive", func(string) {}); err != nil {
				t.Fatalf("startAndSwitch: %v", err)
			}
			if len(events) == 0 || events[0] != "release_cmd" {
				t.Fatalf("expected release_cmd to run before stop/start, got events=%v", events)
			}
		})
	}
}

func TestReleaseCommand_FailureStoresMaskedLogAndKeepsOldLive(t *testing.T) {
	fh := host.NewFakeHost()
	eng, st, key := setupReleaseCmdEngine(t, fh)
	ctx := context.Background()
	relCmd := "node ace migration:run --force"
	sealed, _ := SealEnvMap(key, "env_encrypted", map[string]string{"DB_URL": "postgres://secret-pw@db/app"})
	app := &store.App{
		ID: "app_relfail", Name: "relfail", SourceType: store.SourceTypeImage,
		ImageRef: "docker.io/library/node:24", Port: 3000, HealthType: "none",
		InternalOnly: true, ReleaseCommand: &relCmd, EnvEncrypted: sealed,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	live := &store.Deployment{
		ID: "dep_live_rf", AppID: app.ID, ReleaseNumber: 1, Status: "active",
		Trigger: "manual", CommitHash: "sha256:111", EnvVersionID: app.EnvVersionID,
		RuntimeConfig: RuntimeConfigOf(app).json(),
	}
	_ = st.CreateDeployment(ctx, live)
	_ = st.SetActiveRelease(ctx, app.ID, live.ID)
	app.ActiveReleaseID = &live.ID

	cand := &store.Deployment{
		ID: "dep_cand_rf", AppID: app.ID, ReleaseNumber: 2, Status: "starting",
		Trigger: "manual", CommitHash: "sha256:222", EnvVersionID: app.EnvVersionID,
		RuntimeConfig: RuntimeConfigOf(app).json(),
	}
	_ = st.CreateDeployment(ctx, cand)

	var stoppedOld, removedRel bool
	fh.InterruptibleMock = func(_ context.Context, _ io.Reader, out io.Writer, name string, args ...string) error {
		_, _ = io.WriteString(out, "connecting postgres://secret-pw@db/app\nmigration boom\n")
		return errors.New("exit status 1")
	}
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		line := name + " " + strings.Join(args, " ")
		if strings.Contains(line, "stop app-relfail-r1") {
			stoppedOld = true
		}
		if strings.Contains(line, "podman rm -f --time=0 app-relfail-r2-release") {
			removedRel = true
		}
		return nil, nil
	}

	err := eng.startAndSwitch(ctx, app, cand, "docker.io/library/node:24", RuntimeConfigOf(app), map[string]string{"DB_URL": "postgres://secret-pw@db/app"}, "inactive", func(string) {})
	if err == nil {
		t.Fatal("expected release command failure")
	}
	if stoppedOld {
		t.Fatal("old release must not be stopped when release command fails")
	}
	if !removedRel {
		t.Fatal("expected podman rm -f on failed release command container")
	}
	got, _ := st.GetDeployment(ctx, cand.ID)
	if !strings.Contains(got.StartupLogs, "migration boom") {
		t.Fatalf("expected failure output in startup_logs, got %q", got.StartupLogs)
	}
	if strings.Contains(got.StartupLogs, "postgres://secret-pw@db/app") {
		t.Fatalf("expected secret masked in startup_logs, got %q", got.StartupLogs)
	}

	// Rollback must NOT run the release command.
	rollbackDep := &store.Deployment{
		ID: "dep_rb", AppID: app.ID, ReleaseNumber: 3, Status: "starting",
		Trigger: "rollback", CommitHash: "sha256:111", EnvVersionID: app.EnvVersionID,
		RuntimeConfig: RuntimeConfigOf(app).json(),
	}
	_ = st.CreateDeployment(ctx, rollbackDep)
	ranOnRollback := false
	fh.InterruptibleMock = func(_ context.Context, _ io.Reader, _ io.Writer, _ string, _ ...string) error {
		ranOnRollback = true
		return nil
	}
	if err := eng.startAndSwitch(ctx, app, rollbackDep, "docker.io/library/node:24", RuntimeConfigOf(app), map[string]string{"DB_URL": "postgres://secret-pw@db/app"}, "rolled_back", func(string) {}); err != nil {
		t.Fatalf("rollback startAndSwitch: %v", err)
	}
	if ranOnRollback {
		t.Fatal("rollback must NOT run the release command")
	}
}

func TestReleaseCommand_EmptyNetworkFallbackLimitsAndLabels(t *testing.T) {
	fh := host.NewFakeHost()
	eng, st, _ := setupReleaseCmdEngine(t, fh)
	ctx := context.Background()
	relCmd := "node ace migration:run --force"
	app := &store.App{
		ID: "app_netfallback", Name: "migapp", SourceType: store.SourceTypeImage,
		ImageRef: "docker.io/library/node:24", Port: 3000, HealthType: "none",
		MemoryLimit: "768m", CPULimit: "1.5", PidsLimit: 256,
		InternalOnly: true, ReleaseCommand: &relCmd,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	dep := &store.Deployment{
		ID: "dep_netfallback", AppID: app.ID, ReleaseNumber: 4, Status: "starting",
		Trigger: "manual", CommitHash: "sha256:444", EnvVersionID: app.EnvVersionID,
		RuntimeConfig: RuntimeConfigOf(app).json(),
	}
	if err := st.CreateDeployment(ctx, dep); err != nil {
		t.Fatal(err)
	}

	var gotArgs string
	fh.InterruptibleMock = func(_ context.Context, _ io.Reader, _ io.Writer, name string, args ...string) error {
		gotArgs = name + " " + strings.Join(args, " ")
		return nil
	}

	// Pass a spec with empty Network to trigger the shared fallback helper.
	spec := ContainerSpecFor(app.Name, dep.ReleaseNumber, app.ImageRef, RuntimeConfigOf(app), "/tmp/rel.env")
	spec.Network = ""
	if err := eng.runReleaseCommand(ctx, app, dep, spec, RuntimeConfigOf(app), app.ImageRef, "/tmp/rel.env", func(string) {}); err != nil {
		t.Fatalf("runReleaseCommand: %v", err)
	}

	for _, want := range []string{
		"--network web",
		"--memory=768m",
		"--cpus=1.5",
		"--pids-limit=256",
		"--label dermaga.app=migapp",
		"--label dermaga.release=4",
		"--label dermaga.kind=release-command",
	} {
		if !strings.Contains(gotArgs, want) {
			t.Errorf("release command missing %q in: %s", want, gotArgs)
		}
	}
}
