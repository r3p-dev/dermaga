package deploy

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dermaga/internal/host"
	"dermaga/internal/name"
	"dermaga/internal/store"
)

type orderRecordingHost struct {
	*host.FakeHost
	events []string
}

func (h *orderRecordingHost) Remove(path string) error {
	h.events = append(h.events, "remove "+filepath.Base(path))
	return h.FakeHost.Remove(path)
}

func (h *orderRecordingHost) RunCommand(ctx context.Context, cmd string, args ...string) ([]byte, error) {
	h.events = append(h.events, cmd+" "+strings.Join(args, " "))
	return h.FakeHost.RunCommand(ctx, cmd, args...)
}

func TestDeleteVolume_StopsAndResetsQuadletUnitOrder(t *testing.T) {
	base := host.NewFakeHost()
	eng, st, _ := setupReleaseCmdEngine(t, base)
	oh := &orderRecordingHost{FakeHost: base}
	eng.host = oh
	ctx := context.Background()

	mp := "/data"
	vol := &store.Volume{
		ID:        "vol_delorder1",
		Name:      "data",
		MountPath: &mp,
	}
	if err := st.CreateVolume(ctx, vol); err != nil {
		t.Fatalf("CreateVolume: %v", err)
	}
	unitFile := name.VolumeQuadletFilename(vol.Name)
	unitPath := filepath.Join(eng.cfg.QuadletDir, unitFile)
	if err := base.WriteFileAtomic(unitPath, []byte("[Volume]\n"), 0o644); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}

	if err := eng.DeleteVolume(ctx, vol.ID); err != nil {
		t.Fatalf("DeleteVolume: %v", err)
	}

	svc := name.VolumeServiceName(vol.Name)
	want := []string{
		"remove " + unitFile,
		"systemctl --user stop " + svc,
		"systemctl --user daemon-reload",
		"systemctl --user reset-failed " + svc,
		"podman volume rm -f " + name.VolumePodmanName(vol.Name),
	}
	if !slices.Equal(oh.events, want) {
		t.Fatalf("DeleteVolume order mismatch:\n got: %v\nwant: %v", oh.events, want)
	}

	// Recreating a volume with the same name must succeed and start the volume service again.
	oh.events = nil
	vol2 := &store.Volume{
		ID:        "vol_delorder2",
		Name:      "data",
		MountPath: &mp,
	}
	if err := st.CreateVolume(ctx, vol2); err != nil {
		t.Fatalf("recreate CreateVolume: %v", err)
	}
	if _, err := oh.RunCommand(ctx, "systemctl", "--user", "start", svc); err != nil {
		t.Fatalf("start recreated volume service: %v", err)
	}
	wantRecreate := []string{"systemctl --user start " + svc}
	if !slices.Equal(oh.events, wantRecreate) {
		t.Fatalf("expected recreated volume service start, got %v", oh.events)
	}
}
