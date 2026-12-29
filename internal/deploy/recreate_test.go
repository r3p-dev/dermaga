package deploy

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"dermaga/internal/host"
	"dermaga/internal/name"
	"dermaga/internal/store"
)

func seedImageVolumeApp(t *testing.T, st *store.Store, h *host.FakeHost, eng *Engine) (*store.App, *store.Volume, *store.Deployment) {
	t.Helper()
	ctx := context.Background()
	digest := "sha256:" + strings.Repeat("a", 64)
	app := &store.App{
		ID:                "app_vol",
		Name:              "osrm",
		SourceType:        store.SourceTypeImage,
		ImageRef:          "ghcr.io/org/osrm:v5.27",
		ImageDigest:       digest,
		Port:              5000,
		HealthType:        "none",
		HealthTimeoutSec:  5,
		HealthConsecutive: 1,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	dom := &store.Domain{ID: "dom_1", AppID: app.ID, Domain: "osrm.example.test", IsPrimary: true}
	now := nowUTC()
	dom.DNSVerifiedAt = &now
	if err := st.CreateDomain(ctx, dom); err != nil {
		t.Fatalf("CreateDomain: %v", err)
	}
	vol := &store.Volume{ID: "vol_1", Name: "osrm-data"}
	if err := st.CreateVolume(ctx, vol); err != nil {
		t.Fatalf("CreateVolume: %v", err)
	}
	if err := st.AttachVolume(ctx, &store.AppVolume{
		ID:        "av_1",
		AppID:     app.ID,
		VolumeID:  vol.ID,
		MountPath: "/data",
	}); err != nil {
		t.Fatalf("AttachVolume: %v", err)
	}

	// Seed active release r1
	r1 := &store.Deployment{
		ID:            "dep_r1",
		AppID:         app.ID,
		ReleaseNumber: 1,
		Status:        "active",
		Trigger:       "manual",
		CommitHash:    digest,
		CommitMessage: "initial",
		ImageRef:      app.ImageRef + "@" + digest,
		RuntimeConfig: RuntimeConfigOf(app).json(),
	}
	if err := st.CreateDeployment(ctx, r1); err != nil {
		t.Fatalf("CreateDeployment(r1): %v", err)
	}
	if err := st.FinishSwitch(ctx, app.ID, r1.ID, "", ""); err != nil {
		t.Fatalf("FinishSwitch(r1): %v", err)
	}
	// Pretend r1's unit exists on disk
	_ = h.WriteFileAtomic(filepath.Join(eng.cfg.QuadletDir, name.AppQuadletFilename(app.UnitName, 1)), []byte("# r1"), 0644)
	return app, vol, r1
}

func TestRecreate_PullBeforeStopAndCleanupAfterActive(t *testing.T) {
	st, h, eng, _ := setupTestEngine(t)
	eng.cfg.DrainGrace = time.Millisecond
	eng.cfg.StabilityWindow = time.Millisecond
	eng.cfg.ProbeInterval = time.Millisecond
	eng.cfg.PullBackoffs = []time.Duration{time.Millisecond}

	app, _, _ := seedImageVolumeApp(t, st, h, eng)
	digest := app.ImageDigest

	var order []string
	pulled := false
	h.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
		if cmdName == "df" {
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		}
		cmd := cmdName + " " + strings.Join(args, " ")
		if strings.HasPrefix(cmd, "podman pull ") {
			pulled = true
			order = append(order, "pull")
			return []byte("pulled"), nil
		}
		if strings.HasPrefix(cmd, "podman image inspect ") {
			if !pulled {
				return []byte("Error: image not known"), errors.New("exit status 125")
			}
			order = append(order, "inspect")
			return []byte(digest + "\n"), nil
		}
		if strings.HasPrefix(cmd, "systemctl --user stop app-osrm-r1.service") {
			order = append(order, "stop_r1")
			return nil, nil
		}
		if strings.HasPrefix(cmd, "systemctl --user start app-osrm-r2.service") {
			order = append(order, "start_r2")
			return nil, nil
		}
		if strings.HasPrefix(cmd, "systemctl --user is-active app-osrm-r2.service") {
			return []byte("active\n"), nil
		}
		return nil, nil
	}

	dep, err := eng.Enqueue(context.Background(), app.ID, "manual", digest, "redeploy", "")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	eng.runOne(context.Background(), dep.ID)

	gotDep, _ := st.GetDeployment(context.Background(), dep.ID)
	if gotDep.Status != "active" {
		t.Fatalf("expected active, got %q (err=%q)", gotDep.Status, gotDep.ErrorMessage)
	}

	// Verify pull + inspect happened BEFORE stop_r1, which happened BEFORE start_r2.
	wantOrder := "pull,inspect,stop_r1,start_r2,stop_r1"
	if got := strings.Join(order, ","); got != wantOrder {
		t.Fatalf("command order = %q, want %q", got, wantOrder)
	}
	// Old unit r1 must be removed now that r2 is active.
	if _, err := h.Stat(filepath.Join(eng.cfg.QuadletDir, name.AppQuadletFilename(app.UnitName, 1))); err == nil {
		t.Fatal("expected old unit r1 to be removed after r2 became active")
	}
}

func TestRecreate_DryRunDirContainsReferencedVolumesOnly(t *testing.T) {
	st, h, eng, _ := setupTestEngine(t)
	eng.cfg.DrainGrace = time.Millisecond
	eng.cfg.StabilityWindow = time.Millisecond
	eng.cfg.ProbeInterval = time.Millisecond
	eng.cfg.PullBackoffs = []time.Duration{time.Millisecond}

	app, _, _ := seedImageVolumeApp(t, st, h, eng)
	// Add an unrelated detached volume that must NOT be copied into dryDir.
	_ = st.CreateVolume(context.Background(), &store.Volume{ID: "vol_other", Name: "unrelated-vol"})

	var dryDirFiles []string
	h.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
		if cmdName == "df" {
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		}
		cmd := cmdName + " " + strings.Join(args, " ")
		if strings.Contains(cmd, "podman-system-generator") {
			for p := range h.Files {
				if strings.Contains(p, ".dryrun-") {
					dryDirFiles = append(dryDirFiles, filepath.Base(p))
				}
			}
			return []byte("ok"), nil
		}
		if strings.HasPrefix(cmd, "podman image inspect ") {
			return []byte(app.ImageDigest + "\n"), nil
		}
		if strings.HasPrefix(cmd, "systemctl --user is-active ") {
			return []byte("active\n"), nil
		}
		return nil, nil
	}

	dep, err := eng.Enqueue(context.Background(), app.ID, "manual", app.ImageDigest, "dryrun check", "")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	eng.runOne(context.Background(), dep.ID)

	hasContainer, hasVol, hasUnrelated := false, false, false
	for _, f := range dryDirFiles {
		if f == "app-osrm-r2.container" {
			hasContainer = true
		}
		if f == "vol-osrm-data.volume" {
			hasVol = true
		}
		if strings.Contains(f, "unrelated-vol") {
			hasUnrelated = true
		}
	}
	if !hasContainer || !hasVol || hasUnrelated {
		t.Fatalf("unexpected dryDirFiles=%v (container=%v vol=%v unrelated=%v)", dryDirFiles, hasContainer, hasVol, hasUnrelated)
	}
}

func TestRecreate_SelfHealOnProbeFailure(t *testing.T) {
	st, h, eng, _ := setupTestEngine(t)
	eng.cfg.DrainGrace = time.Millisecond
	eng.cfg.StabilityWindow = time.Millisecond
	eng.cfg.ProbeInterval = time.Millisecond
	eng.cfg.PullBackoffs = []time.Duration{time.Millisecond}

	app, _, r1 := seedImageVolumeApp(t, st, h, eng)
	digest := app.ImageDigest

	r1Restarted := false
	h.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
		if cmdName == "df" {
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		}
		cmd := cmdName + " " + strings.Join(args, " ")
		if strings.HasPrefix(cmd, "podman image inspect ") {
			return []byte(digest + "\n"), nil
		}
		if strings.HasPrefix(cmd, "systemctl --user is-active app-osrm-r2.service") {
			return []byte("failed\n"), errors.New("unit failed")
		}
		if strings.HasPrefix(cmd, "systemctl --user start app-osrm-r1.service") {
			r1Restarted = true
			return nil, nil
		}
		return nil, nil
	}

	dep, err := eng.Enqueue(context.Background(), app.ID, "manual", digest, "bad release", "")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	eng.runOne(context.Background(), dep.ID)

	gotDep, _ := st.GetDeployment(context.Background(), dep.ID)
	if gotDep.Status != "failed" {
		t.Fatalf("expected failed, got %q", gotDep.Status)
	}
	if !r1Restarted {
		t.Fatal("expected self-heal to restart r1")
	}
	gotApp, _ := st.GetApp(context.Background(), app.ID)
	if gotApp.ActiveReleaseID == nil || *gotApp.ActiveReleaseID != r1.ID {
		t.Fatalf("expected active release to remain r1, got %v", gotApp.ActiveReleaseID)
	}
	if _, err := h.Stat(filepath.Join(eng.cfg.QuadletDir, name.AppQuadletFilename(app.UnitName, 1))); err != nil {
		t.Fatalf("expected r1 unit file to be preserved on self-heal: %v", err)
	}
	// Verify no podman rmi on the shared image and no daemon-reload after r1 restart.
	sawR1Start := false
	for _, c := range h.Commands {
		joined := c.Name + " " + strings.Join(c.Args, " ")
		if strings.HasPrefix(joined, "podman rmi ") {
			t.Fatalf("unexpected podman rmi on shared image during self-heal: %s", joined)
		}
		if joined == "systemctl --user start app-osrm-r1.service" {
			sawR1Start = true
		} else if sawR1Start && joined == "systemctl --user daemon-reload" {
			t.Fatalf("unexpected daemon-reload after r1 restart during self-heal")
		}
	}
}

func TestRecreate_SelfHealOnSwitchFailure(t *testing.T) {
	st, h, eng, _ := setupTestEngine(t)
	eng.cfg.DrainGrace = time.Millisecond
	eng.cfg.StabilityWindow = time.Millisecond
	eng.cfg.ProbeInterval = time.Millisecond
	eng.cfg.SwitchTimeout = 50 * time.Millisecond
	eng.cfg.PullBackoffs = []time.Duration{time.Millisecond}
	eng.cfg.VerifyRoute = func(ctx context.Context, host, path, token string) (bool, error) {
		return false, errors.New("traefik verify failed")
	}

	app, _, _ := seedImageVolumeApp(t, st, h, eng)
	digest := app.ImageDigest

	r1Restarted := false
	h.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
		if cmdName == "df" {
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		}
		cmd := cmdName + " " + strings.Join(args, " ")
		if strings.HasPrefix(cmd, "podman image inspect ") {
			return []byte(digest + "\n"), nil
		}
		if strings.HasPrefix(cmd, "systemctl --user is-active app-osrm-r2.service") {
			return []byte("active\n"), nil
		}
		if strings.HasPrefix(cmd, "systemctl --user start app-osrm-r1.service") {
			r1Restarted = true
			return nil, nil
		}
		return nil, nil
	}

	dep, err := eng.Enqueue(context.Background(), app.ID, "manual", digest, "switch fail", "")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	eng.runOne(context.Background(), dep.ID)

	gotDep, _ := st.GetDeployment(context.Background(), dep.ID)
	if gotDep.Status != "failed" {
		t.Fatalf("expected failed, got %q", gotDep.Status)
	}
	if !r1Restarted {
		t.Fatal("expected self-heal to restart r1 on switch failure")
	}
}

func TestRecreate_SelfHealFailureReportsDown(t *testing.T) {
	st, h, eng, _ := setupTestEngine(t)
	eng.cfg.DrainGrace = time.Millisecond
	eng.cfg.StabilityWindow = time.Millisecond
	eng.cfg.ProbeInterval = time.Millisecond
	eng.cfg.PullBackoffs = []time.Duration{time.Millisecond}

	app, _, r1 := seedImageVolumeApp(t, st, h, eng)
	digest := app.ImageDigest

	h.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
		if cmdName == "df" {
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		}
		cmd := cmdName + " " + strings.Join(args, " ")
		if strings.HasPrefix(cmd, "podman image inspect ") {
			return []byte(digest + "\n"), nil
		}
		if strings.HasPrefix(cmd, "systemctl --user is-active app-osrm-r2.service") {
			return []byte("failed\n"), errors.New("r2 crashed")
		}
		if strings.HasPrefix(cmd, "systemctl --user start app-osrm-r1.service") {
			return nil, errors.New("r1 also failed to start")
		}
		if strings.HasPrefix(cmd, "systemctl --user show ") {
			return []byte("ActiveState=failed\nSubState=failed\nResult=exit-code\nNRestarts=0\n"), nil
		}
		return nil, nil
	}

	dep, err := eng.Enqueue(context.Background(), app.ID, "manual", digest, "double fail", "")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	eng.runOne(context.Background(), dep.ID)

	gotDep, _ := st.GetDeployment(context.Background(), dep.ID)
	if gotDep.Status != "failed" || !strings.Contains(gotDep.BuildLogs, "CRITICAL:") {
		t.Fatalf("expected failed dep with CRITICAL log, status=%q log=%q", gotDep.Status, gotDep.BuildLogs)
	}
	rt := eng.AppRuntimeStatus(context.Background(), *app, r1)
	if rt.State != "down" || rt.DownReason == "" {
		t.Fatalf("expected runtime state=down with reason, got %+v", rt)
	}
	logs, _ := st.ListAuditLogs(context.Background(), store.AuditFilter{Event: "recreate_self_heal_failed"})
	if len(logs) == 0 {
		t.Fatal("expected recreate_self_heal_failed audit log entry")
	}
}

func TestRollback_RePullsPrunedImageByDigest(t *testing.T) {
	st, h, eng, _ := setupTestEngine(t)
	eng.cfg.DrainGrace = time.Millisecond
	eng.cfg.StabilityWindow = time.Millisecond
	eng.cfg.ProbeInterval = time.Millisecond
	eng.cfg.PullBackoffs = []time.Duration{time.Millisecond}

	app, _, r1 := seedImageVolumeApp(t, st, h, eng)
	// Detach volume so this tests pure rollback re-pull path quickly, or keep it—both work!
	// Create r2 active so we can roll back to r1.
	envVer, _ := st.GetApp(context.Background(), app.ID)
	r1.EnvVersionID = envVer.EnvVersionID
	_, _ = st.DB().Exec(`UPDATE deployments SET env_version_id = ? WHERE id = ?`, *envVer.EnvVersionID, r1.ID)

	r2 := &store.Deployment{
		ID:            "dep_r2",
		AppID:         app.ID,
		ReleaseNumber: 2,
		Status:        "active",
		Trigger:       "manual",
		CommitHash:    app.ImageDigest,
		CommitMessage: "r2",
		EnvVersionID:  envVer.EnvVersionID,
		ImageRef:      r1.ImageRef,
		RuntimeConfig: RuntimeConfigOf(app).json(),
	}
	_ = st.CreateDeployment(context.Background(), r2)
	_ = st.FinishSwitch(context.Background(), app.ID, r2.ID, r1.ID, "inactive")

	pulled := false
	h.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
		if cmdName == "df" {
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		}
		cmd := cmdName + " " + strings.Join(args, " ")
		if strings.HasPrefix(cmd, "podman image exists ") {
			return nil, errors.New("no such image")
		}
		if strings.HasPrefix(cmd, "podman pull ") {
			pulled = true
			return nil, nil
		}
		if strings.HasPrefix(cmd, "podman image inspect ") {
			if !pulled {
				return []byte("Error: image not known"), errors.New("exit status 125")
			}
			return []byte(app.ImageDigest + "\n"), nil
		}
		if strings.HasPrefix(cmd, "systemctl --user is-active ") {
			return []byte("active\n"), nil
		}
		return nil, nil
	}

	rb, err := eng.Rollback(context.Background(), app.ID, r1.ID, "admin")
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		d, _ := st.GetDeployment(context.Background(), rb.ID)
		if d != nil && d.Status == "active" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	d, _ := st.GetDeployment(context.Background(), rb.ID)
	if d.Status != "active" {
		t.Fatalf("expected rollback active, got %q (err=%q)", d.Status, d.ErrorMessage)
	}
	if !pulled {
		t.Fatal("expected rollback to re-pull pruned image by digest")
	}
}

func TestDiskDF_ExcludesVolumesAndRemoveAppKeepsVolumes(t *testing.T) {
	st, h, eng, _ := setupTestEngine(t)
	eng.cfg.DrainGrace = time.Millisecond

	h.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
		if cmdName+" "+strings.Join(args, " ") == "podman system df --format json" {
			return []byte(`[
				{"Type":"Images","RawSize":1000,"RawReclaimable":500},
				{"Type":"Local Volumes","RawSize":999999,"RawReclaimable":999999}
			]`), nil
		}
		return nil, nil
	}

	sz, volumes := eng.podmanDF(context.Background())
	if sz != 1000 || volumes != 999999 {
		t.Fatalf("podmanDF mixes volumes with images: images=%d volumes=%d", sz, volumes)
	}

	app, vol, _ := seedImageVolumeApp(t, st, h, eng)
	if err := eng.RemoveAppWithOptions(context.Background(), app.ID, false); err != nil {
		t.Fatalf("RemoveAppWithOptions(false): %v", err)
	}
	gotVol, err := st.GetVolume(context.Background(), vol.ID)
	if err != nil {
		t.Fatalf("expected volume to remain after RemoveApp(false): %v", err)
	}
	if gotVol.AppID != nil {
		t.Fatalf("expected volume to be detached, got app_id=%v", *gotVol.AppID)
	}
}

func TestIsImageInUse_FailSafeAndImageIDMatch(t *testing.T) {
	t.Run("store_error_fails_safe", func(t *testing.T) {
		st, h, eng, _ := setupTestEngine(t)
		_ = st.Close() // force store error
		eng.cleanupCandidate(&store.App{ID: "a1", Name: "app"}, 2, "localhost/dermaga/app:r2")
		for _, c := range h.Commands {
			if c.Name == "podman" && len(c.Args) > 0 && c.Args[0] == "rmi" {
				t.Fatalf("unexpected podman rmi on store error: %v", c.Args)
			}
		}
	})

	t.Run("podman_ps_error_fails_safe", func(t *testing.T) {
		_, h, eng, _ := setupTestEngine(t)
		h.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
			if cmdName == "podman" && len(args) > 0 && args[0] == "ps" {
				return nil, errors.New("podman ps failed")
			}
			return []byte("ok"), nil
		}
		eng.cleanupCandidate(&store.App{ID: "a1", Name: "app"}, 2, "localhost/dermaga/app:r2")
		for _, c := range h.Commands {
			if c.Name == "podman" && len(c.Args) > 0 && c.Args[0] == "rmi" {
				t.Fatalf("unexpected podman rmi on podman ps error: %v", c.Args)
			}
		}
	})

	t.Run("same_image_id_under_different_name_no_rmi", func(t *testing.T) {
		_, h, eng, _ := setupTestEngine(t)
		imgID := strings.Repeat("f", 64)
		h.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
			if cmdName == "podman" && len(args) >= 2 && args[0] == "ps" {
				return []byte(imgID[:12] + "\n"), nil
			}
			if cmdName == "podman" && len(args) >= 2 && args[0] == "image" && args[1] == "inspect" {
				return []byte("sha256:" + imgID + "\n"), nil
			}
			return []byte("ok"), nil
		}
		eng.cleanupCandidate(&store.App{ID: "a1", Name: "app"}, 2, "ghcr.io/org/other-tag:v2")
		for _, c := range h.Commands {
			if c.Name == "podman" && len(c.Args) > 0 && c.Args[0] == "rmi" {
				t.Fatalf("unexpected podman rmi when image ID matches running container: %v", c.Args)
			}
		}
	})
}

// hook-relay runs from a root filesystem and has no image: Podman 5.4.2 fails on {{.ImageID}} for it unless
// --no-trunc is set, and every image then counted as in use, so none was ever removed.
func TestImageInUse_ContainerWithoutImage(t *testing.T) {
	_, fh, e, _ := setupTestEngine(t)
	const used, unused = "7769503122301c0a21b1249f494f1095edada19c354b1f04b330ddd6ccfc7a47", "6cb75ec20a1d7a81c2c92b9a0ab681ffa4d540a5ec404a977def81ffd0138eca"
	fh.CommandMock = func(_ string, args ...string) ([]byte, error) {
		switch {
		case args[0] == "ps" && !slices.Contains(args, "--no-trunc"):
			return []byte("Error: template: ps:1:2: slice bounds out of range [:12] with length 0"), errors.New("exit status 125")
		case args[0] == "ps":
			return []byte("\n" + used + "\n"), nil
		case args[len(args)-1] == "example.test/used:1":
			return []byte(used + "\n"), nil
		default:
			return []byte(unused + "\n"), nil
		}
	}
	if inUse, err := e.isImageInUse(context.Background(), "", 0, "example.test/used:1"); !inUse || err != nil {
		t.Errorf("the image of a running container counts as unused (%v)", err)
	}
	if inUse, err := e.isImageInUse(context.Background(), "", 0, "example.test/unused:1"); inUse || err != nil {
		t.Errorf("an image nothing uses counts as in use (%v)", err)
	}
}

// seedSharedImageApp stores an image app whose releases r1..rN all run ref, the last one live.
func seedSharedImageApp(t *testing.T, st *store.Store, id, appName, ref string, releases int) *store.App {
	t.Helper()
	ctx := context.Background()
	imageRef, digest, _ := strings.Cut(ref, "@")
	app := &store.App{ID: id, Name: appName, SourceType: store.SourceTypeImage, ImageRef: imageRef, ImageDigest: digest,
		Port: 8080, HealthType: "none", HealthTimeoutSec: 5, HealthConsecutive: 1}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	for r := 1; r <= releases; r++ {
		dep := &store.Deployment{ID: fmt.Sprintf("dep_%s_%d", id, r), AppID: id, ReleaseNumber: r, Status: "inactive",
			Trigger: "manual", CommitHash: digest, ImageRef: ref, RuntimeConfig: RuntimeConfigOf(app).json()}
		if err := st.CreateDeployment(ctx, dep); err != nil {
			t.Fatal(err)
		}
		if err := st.FinishSwitch(ctx, id, dep.ID, "", ""); err != nil {
			t.Fatal(err)
		}
		if r > 1 { // as after a switch: the previous release stays as a rollback target
			_ = st.UpdateDeploymentStatus(ctx, fmt.Sprintf("dep_%s_%d", id, r-1), "inactive", "", nil)
		}
	}
	return app
}

// TestRemoveImageApp_RemovesItsImage_APP9: the releases of an image app share one image; deleting the
// app removes it unless another app still uses it.
func TestRemoveImageApp_RemovesItsImage_APP9(t *testing.T) {
	st, h, eng, _ := setupTestEngine(t)
	eng.cfg.DrainGrace = time.Millisecond
	ctx := context.Background()
	const ref = "docker.io/nginxinc/nginx-unprivileged:1.29-alpine@sha256:0c79d56aee561a1d81c63f00eee5fb5fe29279560cdc55e91425133104c7fbe6"
	removed := func() bool { return ranPart(h, "podman rmi --ignore "+ref) }

	web := seedSharedImageApp(t, st, "app_web", "web", ref, 3)
	other := seedSharedImageApp(t, st, "app_other", "other", ref, 3)
	if err := eng.RemoveApp(ctx, web.ID); err != nil {
		t.Fatal(err)
	}
	if removed() {
		t.Fatal("removed the image another app still runs")
	}
	if err := eng.RemoveApp(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if !removed() {
		t.Fatal("the image of a deleted image app stays on disk")
	}
	if w := eng.ImageCleanupWarning(); w != "" {
		t.Errorf("cleanup warning: %s", w)
	}
}
