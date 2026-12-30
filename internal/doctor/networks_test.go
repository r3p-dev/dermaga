package doctor

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"dermaga/internal/host"
	"dermaga/internal/store"
)

// NET-1: only isolate=strict closes a network. A normal one and isolate=true let other projects in.
func TestProjectNetworks_NET1(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.CreateProject(ctx, &store.Project{ID: "prj_shop", Name: "shop"}); err != nil {
		t.Fatal(err)
	}
	env, _ := st.ProjectEnvironmentID(ctx, "prj_shop")
	if err := st.CreateApp(ctx, &store.App{ID: "a", Name: "web", EnvironmentID: env, Port: 80, HealthType: "none"}); err != nil {
		t.Fatal(err)
	}
	check := func(isolate string, err error) Result {
		fh := host.NewFakeHost()
		fh.CommandMock = func(string, ...string) ([]byte, error) { return []byte(isolate + "\n"), err }
		return Checker{Host: fh, Store: st}.ProjectNetworks(ctx)
	}
	if r := check("strict", nil); r.Status != OK || !strings.HasPrefix(r.Detail, "1 ") {
		t.Errorf("strict: %+v", r)
	}
	for _, isolate := range []string{"<no value>", "true", ""} {
		if r := check(isolate, nil); r.Status != Fail || !strings.Contains(r.Detail, "shop") || !strings.Contains(r.Fix, "podman network rm dg-net-shop") {
			t.Errorf("isolate=%q: %+v", isolate, r)
		}
	}
	if r := check("", errors.New("no such network")); r.Status != OK {
		t.Errorf("no network yet: %+v", r)
	}
	if err := st.SetProjectNetwork(ctx, "prj_shop", store.NetworkShared, nil); err != nil {
		t.Fatal(err)
	}
	if r := check("strict", nil); r.Status != OK {
		t.Errorf("on its way: %+v", r)
	}
	if err := st.SetProjectNetwork(ctx, "prj_shop", store.NetworkShared, &store.NetworkNote{Reason: "no"}); err != nil {
		t.Fatal(err)
	}
	if r := check("strict", nil); r.Status != Warn || !strings.Contains(r.Detail, "shop") {
		t.Errorf("still shared: %+v", r)
	}
}
