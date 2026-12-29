package reconciler_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"dermaga/internal/reconciler"
	"dermaga/internal/store"
)

// A stopped app stays stopped after a reboot or a daemon restart: a unit left by a crash halfway
// through Stop goes away, nothing is started, and its route stays for the error page (RUN-4).
func TestReconcileLeavesStoppedAppStopped_RUN4(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()
	seedActiveApp(t, st, "shop", 1, 8080, "shop.example.com")
	unit, route := filepath.Join(cfg.QuadletDir, "app-shop-r1.container"), filepath.Join(cfg.TraefikDynamicDir, "app-shop.yml")
	if _, err := reconciler.New(fh, st, cfg).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := fh.Stat(unit); err != nil {
		t.Fatalf("a running app has its unit: %v", err)
	}
	if err := st.SetAppDesiredState(ctx, "app_shop", store.StateStopped); err != nil {
		t.Fatal(err)
	}
	fh.Commands = nil
	for range 2 {
		rep, err := reconciler.New(fh, st, cfg).Reconcile(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(rep.UnitsStarted) != 0 || rep.SafeDefaultTriggered {
			t.Fatalf("report: %+v", rep)
		}
	}
	for _, c := range fh.Commands {
		if strings.Contains(strings.Join(c.Args, " "), "start app-shop") {
			t.Fatalf("started a stopped app: %v", c)
		}
	}
	if _, err := fh.Stat(unit); err == nil {
		t.Fatal("a stopped app must have no unit, or a reboot starts it")
	}
	if _, err := fh.Stat(route); err != nil {
		t.Fatalf("the route must stay: %v", err)
	}
}

// Files on disk carry the unit name, so a renamed app is still found and nothing is an orphan (APP-17).
func TestReconcileRenamedApp_APP17(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()
	seedActiveApp(t, st, "shop", 1, 8080, "shop.example.com")
	if _, err := reconciler.New(fh, st, cfg).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.RenameApp(ctx, "app_shop", "store", ""); err != nil {
		t.Fatal(err)
	}
	rep, err := reconciler.New(fh, st, cfg).Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.OrphansRemoved)+len(rep.FilesReRendered) != 0 {
		t.Fatalf("a rename must not move files: %+v", rep)
	}
	for f := range fh.Files {
		if strings.Contains(filepath.Base(f), "store") {
			t.Errorf("%s is built from the shown name", f)
		}
	}
}
