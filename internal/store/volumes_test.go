package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestVolumesCRUDAndConstraints(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	// Create two apps (one github, one image)
	ghApp := &App{
		ID:         "app_gh",
		Name:       "gh-app",
		SourceType: SourceTypeGitHub,
		RepoOwner:  "octo",
		RepoName:   "repo",
		Port:       8080,
		HealthType: "http",
	}
	if err := st.CreateApp(ctx, ghApp); err != nil {
		t.Fatalf("CreateApp(gh): %v", err)
	}

	imgApp := &App{
		ID:          "app_img",
		Name:        "img-app",
		SourceType:  SourceTypeImage,
		ImageRef:    "docker.io/library/caddy:2.9.1-alpine",
		ImageDigest: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Port:        80,
		HealthType:  "http",
	}
	if err := st.CreateApp(ctx, imgApp); err != nil {
		t.Fatalf("CreateApp(img): %v", err)
	}

	// Verify image app never matches webhook push (even with empty owner/name)
	matches, err := st.ListAppsByRepo(ctx, "", "")
	if err != nil {
		t.Fatalf("ListAppsByRepo empty: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected 0 apps for empty repo, got %d", len(matches))
	}
	matches, err = st.ListAppsByRepo(ctx, "octo", "repo")
	if err != nil || len(matches) != 1 || matches[0].ID != "app_gh" {
		t.Fatalf("ListAppsByRepo(octo, repo) = %v, %v", matches, err)
	}

	// Verify trigger rejects invalid source_type
	if _, err := st.db.ExecContext(ctx, `
		INSERT INTO apps (id, name, source_type, repo_owner, repo_name, port, health_type, environment_id)
		VALUES ('app_bad', 'bad-src', 'compose', '', '', 80, 'none', 'env_default')
	`); err == nil {
		t.Fatal("expected trigger to reject invalid source_type")
	}

	// Create volume
	vol := &Volume{ID: "vol_1", Name: "uploads"}
	if err := st.CreateVolume(ctx, vol); err != nil {
		t.Fatalf("CreateVolume: %v", err)
	}

	// Attach to imgApp
	if err := st.AttachVolume(ctx, &AppVolume{
		ID:        "av_1",
		AppID:     imgApp.ID,
		VolumeID:  vol.ID,
		MountPath: "/data",
	}); err != nil {
		t.Fatalf("AttachVolume: %v", err)
	}

	// VOL-2: Attaching same volume to second app must fail with ErrVolumeAlreadyAttached
	err = st.AttachVolume(ctx, &AppVolume{
		ID:        "av_2",
		AppID:     ghApp.ID,
		VolumeID:  vol.ID,
		MountPath: "/other",
	})
	if !errors.Is(err, ErrVolumeAlreadyAttached) {
		t.Fatalf("expected ErrVolumeAlreadyAttached, got %v", err)
	}

	// Duplicate mount path on same app must fail
	vol2 := &Volume{ID: "vol_2", Name: "cache"}
	if err := st.CreateVolume(ctx, vol2); err != nil {
		t.Fatalf("CreateVolume(2): %v", err)
	}
	err = st.AttachVolume(ctx, &AppVolume{
		ID:        "av_3",
		AppID:     imgApp.ID,
		VolumeID:  vol2.ID,
		MountPath: "/data",
	})
	if !errors.Is(err, ErrMountPathInUse) {
		t.Fatalf("expected ErrMountPathInUse, got %v", err)
	}

	// VOL-4: Deleting attached volume must fail with ErrVolumeAttached
	err = st.DeleteVolume(ctx, vol.ID)
	if !errors.Is(err, ErrVolumeAttached) {
		t.Fatalf("expected ErrVolumeAttached, got %v", err)
	}

	// Detach then delete succeeds
	if err := st.DetachVolume(ctx, imgApp.ID, vol.ID); err != nil {
		t.Fatalf("DetachVolume: %v", err)
	}
	if err := st.DeleteVolume(ctx, vol.ID); err != nil {
		t.Fatalf("DeleteVolume after detach: %v", err)
	}

	// App deletion cascades app_volumes while keeping volume row (VOL-6)
	if err := st.AttachVolume(ctx, &AppVolume{
		ID:        "av_4",
		AppID:     imgApp.ID,
		VolumeID:  vol2.ID,
		MountPath: "/cache",
	}); err != nil {
		t.Fatalf("AttachVolume(vol2): %v", err)
	}
	if err := st.DeleteApp(ctx, imgApp.ID); err != nil {
		t.Fatalf("DeleteApp: %v", err)
	}
	gotVol2, err := st.GetVolume(ctx, vol2.ID)
	if err != nil {
		t.Fatalf("GetVolume after DeleteApp: %v", err)
	}
	if gotVol2.AppID != nil {
		t.Fatalf("expected detached volume after DeleteApp, got app_id=%v", *gotVol2.AppID)
	}
}
