package reconciler_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dermaga/internal/builder"
	"dermaga/internal/deploy"
	"dermaga/internal/name"
	"dermaga/internal/reconciler"
	"dermaga/internal/store"
)

func TestReconcile_CrashMidRecreateRestartsLastActiveAndFailsInterrupted(t *testing.T) {
	ctx := context.Background()
	st, fh, cfg := setupTestEnvironment(t)

	digest := "sha256:" + strings.Repeat("c", 64)
	app := &store.App{
		ID:          "app_rec",
		Name:        "osrm",
		SourceType:  store.SourceTypeImage,
		ImageRef:    "ghcr.io/org/osrm:v5.27",
		ImageDigest: digest,
		Port:        5000,
		HealthType:  "none",
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	dom := &store.Domain{ID: "dom_rec", AppID: app.ID, Domain: "osrm.example.test", IsPrimary: true}
	now := "2026-12-16T00:00:00Z"
	dom.DNSVerifiedAt = &now
	if err := st.CreateDomain(ctx, dom); err != nil {
		t.Fatalf("CreateDomain: %v", err)
	}
	vol := &store.Volume{ID: "vol_rec", Name: "osrm-data"}
	if err := st.CreateVolume(ctx, vol); err != nil {
		t.Fatalf("CreateVolume: %v", err)
	}
	if err := st.AttachVolume(ctx, &store.AppVolume{
		ID:        "av_rec",
		AppID:     app.ID,
		VolumeID:  vol.ID,
		MountPath: "/data",
	}); err != nil {
		t.Fatalf("AttachVolume: %v", err)
	}

	r1 := &store.Deployment{
		ID:            "dep_r1",
		AppID:         app.ID,
		ReleaseNumber: 1,
		Status:        "active",
		Trigger:       "manual",
		CommitHash:    digest,
		CommitMessage: "r1",
		ImageRef:      app.ImageRef + "@" + digest,
	}
	if err := st.CreateDeployment(ctx, r1); err != nil {
		t.Fatalf("CreateDeployment(r1): %v", err)
	}
	if err := st.FinishSwitch(ctx, app.ID, r1.ID, "", ""); err != nil {
		t.Fatalf("FinishSwitch(r1): %v", err)
	}

	// Simulate crash mid-recreate: r2 is in 'starting', r1 was stopped on host.
	r2 := &store.Deployment{
		ID:            "dep_r2",
		AppID:         app.ID,
		ReleaseNumber: 2,
		Status:        "starting",
		Trigger:       "manual",
		CommitHash:    digest,
		CommitMessage: "r2",
		ImageRef:      app.ImageRef + "@" + digest,
	}
	if err := st.CreateDeployment(ctx, r2); err != nil {
		t.Fatalf("CreateDeployment(r2): %v", err)
	}

	// Pretend r1 unit was stopped (is-active returns non-zero) and r2 unit file was left on disk.
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, name.AppQuadletFilename(app.UnitName, 2)), []byte("# managed by dermaga; app=osrm\n"), 0644)
	fh.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
		if cmdName == "systemctl" && len(args) >= 3 && args[1] == "is-active" {
			return []byte("inactive\n"), context.DeadlineExceeded
		}
		return nil, nil
	}

	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if !slices.Contains(report.UnitsStarted, name.AppServiceName(app.UnitName, 1)) {
		t.Fatalf("expected r1 service to be restarted, got UnitsStarted=%v", report.UnitsStarted)
	}
	if _, err := fh.Stat(filepath.Join(cfg.QuadletDir, name.VolumeQuadletFilename(vol.Name))); err != nil {
		t.Fatalf("expected .volume unit to be rendered: %v", err)
	}
	if _, err := fh.Stat(filepath.Join(cfg.TraefikDynamicDir, name.AppDynamicFilename(app.UnitName))); err != nil {
		t.Fatalf("expected route file for r1 to be restored: %v", err)
	}

	// Engine.Start marks the interrupted r2 deployment failed.
	eng := deploy.NewEngine(st, fh, nil, builder.New(fh, builder.BuildConfig{}, builder.NewLogHub()), deploy.Config{
		QuadletDir:        cfg.QuadletDir,
		TraefikDynamicDir: cfg.TraefikDynamicDir,
		EnvDir:            cfg.EnvDir,
	})
	startCtx, cancel := context.WithCancel(ctx)
	// Its loops read the store: SQLite then makes files in the folder that the test removes.
	defer func() { cancel(); eng.Wait() }()
	if err := eng.Start(startCtx); err != nil {
		t.Fatalf("Engine.Start: %v", err)
	}

	gotR2, _ := st.GetDeployment(ctx, r2.ID)
	if gotR2.Status != "failed" {
		t.Fatalf("expected interrupted r2 to be marked failed, got %q", gotR2.Status)
	}
}
