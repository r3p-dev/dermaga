package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"dermaga/internal/store"
)

func TestAPI_ImageAppAndVolumesLifecycle(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)

	// Unauthenticated inspect must return 401.
	rr := doAPIReq(srv, http.MethodPost, "/api/images/inspect", "", map[string]string{"image_ref": "caddy:2.9.1"})
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated inspect, got %d", rr.Code)
	}

	// Create image app directly with pinned digest (avoids external network).
	digest := "sha256:" + hex.EncodeToString(sha256.New().Sum([]byte("caddy-test"))[:32])
	rr = doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{
		Name:        "caddy-site",
		SourceType:  store.SourceTypeImage,
		ImageRef:    "docker.io/library/caddy:2.9.1-alpine",
		ImageDigest: digest,
		Port:        80,
		HealthType:  "none",
		Domain:      "caddy.example.test",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create image app: status=%d body=%s", rr.Code, rr.Body.String())
	}
	var created CreateAppResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &created)
	if created.App.SourceType != store.SourceTypeImage || created.App.ImageDigest != digest {
		t.Fatalf("unexpected created app: %+v", created.App)
	}

	// PATCH /api/apps/{id} on image app must succeed without branch.
	rr = doAPIReq(srv, http.MethodPatch, "/api/apps/"+created.App.ID, token, UpdateAppSettingsRequest{
		Port:       8080,
		HealthType: "http",
		HealthPath: "/hello.txt",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH image app without branch: status=%d body=%s", rr.Code, rr.Body.String())
	}

	// POST /api/apps/{id}/deploy on image app uses pinned digest and rejects commit override.
	rr = doAPIReq(srv, http.MethodPost, "/api/apps/"+created.App.ID+"/deploy", token, map[string]string{"commit": "deadbeef"})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for commit override on image app, got %d body=%s", rr.Code, rr.Body.String())
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/apps/"+created.App.ID+"/deploy", token, map[string]string{})
	if rr.Code != http.StatusAccepted {
		t.Fatalf("deploy image app: status=%d body=%s", rr.Code, rr.Body.String())
	}
	var depInfo DeploymentInfo
	_ = json.Unmarshal(rr.Body.Bytes(), &depInfo)
	if depInfo.CommitHash != digest {
		t.Fatalf("expected image app deploy commit_hash=%q, got %q", digest, depInfo.CommitHash)
	}

	// Create a second app to test VOL-2 single-app attachment limit.
	app2 := &store.App{ID: "app_two", Name: "other-app", SourceType: store.SourceTypeGitHub, RepoOwner: "o", RepoName: "r", Port: 8080, HealthType: "none"}
	if err := st.CreateApp(context.Background(), app2); err != nil {
		t.Fatalf("CreateApp(2): %v", err)
	}

	// Invalid mount path must be rejected (400).
	rr = doAPIReq(srv, http.MethodPost, fmt.Sprintf("/api/apps/%s/volumes", created.App.ID), token,
		AttachVolumeRequest{Name: "uploads", MountPath: "/etc"})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for /etc mount path, got %d", rr.Code)
	}

	// Create + attach volume to caddy-site.
	rr = doAPIReq(srv, http.MethodPost, fmt.Sprintf("/api/apps/%s/volumes", created.App.ID), token,
		AttachVolumeRequest{Name: "uploads", MountPath: "/data"})
	if rr.Code != http.StatusCreated {
		t.Fatalf("attach volume: status=%d body=%s", rr.Code, rr.Body.String())
	}
	var av AppVolumeInfo
	_ = json.Unmarshal(rr.Body.Bytes(), &av)

	// Attaching same volume to second app must fail with 409 naming first app (VOL-2).
	rr = doAPIReq(srv, http.MethodPost, fmt.Sprintf("/api/apps/%s/volumes", app2.ID), token,
		AttachVolumeRequest{VolumeID: av.VolumeID, MountPath: "/data"})
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "caddy-site") {
		t.Fatalf("expected 409 naming caddy-site, got %d body=%s", rr.Code, rr.Body.String())
	}

	// Deleting attached volume must fail with 409 (VOL-4).
	rr = doAPIReq(srv, http.MethodDelete, "/api/volumes/"+av.VolumeID, token,
		DeleteVolumeRequest{ConfirmName: "uploads"})
	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 deleting attached volume, got %d body=%s", rr.Code, rr.Body.String())
	}

	// Deleting app with delete_volumes=false keeps the volume detached (VOL-6).
	rr = doAPIReq(srv, http.MethodDelete, "/api/apps/"+created.App.ID, token,
		DeleteAppRequest{ConfirmName: "caddy-site", DeleteVolumes: false})
	if rr.Code != http.StatusOK {
		t.Fatalf("delete app: status=%d body=%s", rr.Code, rr.Body.String())
	}

	// Volume still exists and can now be deleted.
	rr = doAPIReq(srv, http.MethodDelete, "/api/volumes/"+av.VolumeID, token,
		DeleteVolumeRequest{ConfirmName: "uploads"})
	if rr.Code != http.StatusOK {
		t.Fatalf("delete detached volume: status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestAttachVolume_CreatesQuadletVolumeService(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	app := &store.App{
		ID:           "app_volpre",
		Name:         "volpre",
		SourceType:   store.SourceTypeImage,
		ImageRef:     "docker.io/library/nginx:1.27",
		Port:         80,
		HealthType:   "none",
		InternalOnly: true,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	fh.Commands = nil
	rr := doAPIReq(srv, http.MethodPost, fmt.Sprintf("/api/apps/%s/volumes", app.ID), token,
		AttachVolumeRequest{Name: "tiles", MountPath: "/data/tiles"})
	if rr.Code != http.StatusCreated {
		t.Fatalf("attach volume: status=%d body=%s", rr.Code, rr.Body.String())
	}

	var wroteUnit, sawReload, sawStart bool
	for path := range fh.Files {
		if strings.HasSuffix(path, "vol-tiles.volume") {
			wroteUnit = true
		}
	}
	for _, cmd := range fh.Commands {
		line := cmd.Name + " " + strings.Join(cmd.Args, " ")
		if line == "systemctl --user daemon-reload" {
			sawReload = true
		}
		if line == "systemctl --user start vol-tiles-volume.service" {
			sawStart = true
		}
		if strings.Contains(line, "podman volume create") {
			t.Fatalf("must not use raw podman volume create: %s", line)
		}
	}
	if !wroteUnit {
		t.Fatalf("expected Quadlet vol-tiles.volume unit to be written on attach; files=%v", fh.Files)
	}
	if !sawReload {
		t.Fatalf("expected systemctl --user daemon-reload on attach; commands=%v", fh.Commands)
	}
	if !sawStart {
		t.Fatalf("expected systemctl --user start vol-tiles-volume.service on attach; commands=%v", fh.Commands)
	}
}

func TestAttachVolume_ReportsReadyFalseWhenSystemctlFails(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	app := &store.App{
		ID:           "app_volready",
		Name:         "volready",
		SourceType:   store.SourceTypeImage,
		ImageRef:     "docker.io/library/nginx:1.27",
		Port:         80,
		HealthType:   "none",
		InternalOnly: true,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}

	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
		line := cmd + " " + strings.Join(args, " ")
		if cmd == "systemctl" && strings.Contains(line, "start vol-notready-volume.service") {
			return []byte("Failed to connect to bus: No such file or directory"), fmt.Errorf("exit status 1")
		}
		if cmd == "podman" && strings.Contains(line, "volume inspect") {
			return []byte("no such volume"), fmt.Errorf("exit status 125")
		}
		return nil, nil
	}

	rr := doAPIReq(srv, http.MethodPost, fmt.Sprintf("/api/apps/%s/volumes", app.ID), token,
		AttachVolumeRequest{Name: "notready", MountPath: "/data/notready"})
	if rr.Code != http.StatusCreated {
		t.Fatalf("attach volume: status=%d body=%s", rr.Code, rr.Body.String())
	}
	var attached AppVolumeInfo
	if err := json.Unmarshal(rr.Body.Bytes(), &attached); err != nil {
		t.Fatal(err)
	}
	if attached.Ready {
		t.Fatalf("expected ready=false when systemctl start fails, got %+v", attached)
	}
	if !strings.Contains(attached.ReadyError, "vol-notready-volume.service") {
		t.Fatalf("expected ready_error to explain failure, got %q", attached.ReadyError)
	}

	// List volumes also reports ready=false and ready_error.
	rr = doAPIReq(srv, http.MethodGet, fmt.Sprintf("/api/apps/%s/volumes", app.ID), token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list volumes: status=%d body=%s", rr.Code, rr.Body.String())
	}
	var listed struct {
		Volumes []AppVolumeInfo `json:"volumes"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Volumes) != 1 || listed.Volumes[0].Ready || listed.Volumes[0].ReadyError == "" {
		t.Fatalf("expected list to report ready=false and ready_error, got %+v", listed.Volumes)
	}

	// Upload to a volume that is not ready returns 409 ("volume not created yet: <reason>"), not 500.
	rr = doAPIReq(srv, http.MethodPost, "/api/uploads", token, CreateUploadRequest{
		TargetKind: "volume",
		TargetID:   attached.VolumeID,
		AppID:      app.ID,
		FileName:   "test.tar.gz",
		FileSize:   100,
		FileMtime:  "2026-12-25T00:00:00Z",
		Format:     "tar.gz",
	})
	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict uploading to unready volume, got %d body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "volume not created yet:") {
		t.Fatalf("expected 'volume not created yet:' in 409 body, got %s", rr.Body.String())
	}
}
