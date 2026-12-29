package deploy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/name"
	"dermaga/internal/store"
)

// NET-2: an internal-only app without volumes still deploys with recreate (no route to verify a switch
// through), never gets a Traefik route, and answers to its name (NET-1).
func TestInternalOnlyAppRecreatesWithoutRoute_NET2(t *testing.T) {
	st, h, eng, _ := setupTestEngine(t)
	eng.cfg.DrainGrace = time.Millisecond
	eng.cfg.StabilityWindow = time.Millisecond
	eng.cfg.ProbeInterval = time.Millisecond
	eng.cfg.PullBackoffs = []time.Duration{time.Millisecond}
	ctx := context.Background()

	digest := "sha256:" + strings.Repeat("b", 64)
	app := &store.App{ID: "app_int", Name: "osrm", SourceType: store.SourceTypeImage, ImageRef: "ghcr.io/org/osrm:v26",
		ImageDigest: digest, Port: 5000, HealthType: "none", HealthTimeoutSec: 5, HealthConsecutive: 1, InternalOnly: true}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	r1 := &store.Deployment{ID: "dep_r1", AppID: app.ID, ReleaseNumber: 1, Status: "active", Trigger: "manual",
		CommitHash: digest, ImageRef: app.ImageRef + "@" + digest, RuntimeConfig: RuntimeConfigOf(app).json()}
	if err := st.CreateDeployment(ctx, r1); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishSwitch(ctx, app.ID, r1.ID, "", ""); err != nil {
		t.Fatal(err)
	}

	var order []string
	h.CommandMock = func(cmdName string, args ...string) ([]byte, error) {
		cmd := cmdName + " " + strings.Join(args, " ")
		switch {
		case cmdName == "df":
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		case strings.HasPrefix(cmd, "podman image inspect "):
			return []byte(digest + "\n"), nil
		case strings.HasPrefix(cmd, "systemctl --user stop app-osrm-r1.service"):
			order = append(order, "stop_r1")
		case strings.HasPrefix(cmd, "systemctl --user start app-osrm-r2.service"):
			order = append(order, "start_r2")
		case strings.HasPrefix(cmd, "systemctl --user is-active app-osrm-r2.service"):
			return []byte("active\n"), nil
		}
		return nil, nil
	}

	dep, err := eng.Enqueue(ctx, app.ID, "manual", digest, "redeploy", "")
	if err != nil {
		t.Fatal(err)
	}
	eng.runOne(ctx, dep.ID)

	got, _ := st.GetDeployment(ctx, dep.ID)
	if got.Status != "active" {
		t.Fatalf("status %q (error %q), want active", got.Status, got.ErrorMessage)
	}
	if len(order) < 2 || order[0] != "stop_r1" || order[1] != "start_r2" {
		t.Errorf("order = %v, want r1 stopped before r2 starts (recreate)", order)
	}
	if _, err := h.Stat(filepath.Join(eng.cfg.TraefikDynamicDir, name.AppDynamicFilename(app.UnitName))); !os.IsNotExist(err) {
		t.Errorf("an internal-only app has a Traefik route (stat err %v)", err)
	}
	unit, err := h.ReadFile(filepath.Join(eng.cfg.QuadletDir, name.AppQuadletFilename(app.UnitName, 2)))
	if err != nil || !strings.Contains(string(unit), "\nNetwork=dg-net-default.network:alias=osrm\n") {
		t.Errorf("r2 unit is not osrm in its project's network (err %v):\n%s", err, unit)
	}
}
