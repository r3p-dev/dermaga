package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"dermaga/internal/name"
)

// NET-3: a name is unique in its project over apps and databases together, and free in another project.
// What the host has keeps a name of its own.
func TestNamesPerProject_NET3(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	for _, p := range []string{"shop", "blog"} {
		if err := st.CreateProject(ctx, &Project{ID: "prj_" + p, Name: p}); err != nil {
			t.Fatal(err)
		}
	}
	shop, _ := st.ProjectEnvironmentID(ctx, "prj_shop")
	blog, _ := st.ProjectEnvironmentID(ctx, "prj_blog")
	add := func(id, n, env string) error {
		unit, err := st.FreeUnit(ctx, n, name.MaxLen)
		if err != nil {
			t.Fatal(err)
		}
		return st.CreateApp(ctx, &App{ID: id, Name: n, UnitName: name.Unit(unit), EnvironmentID: env, Port: 80, HealthType: "none"})
	}
	addDB := func(id, n, env string) error {
		unit, err := st.FreeUnit(ctx, n, name.MaxDatabaseNameLen)
		if err != nil {
			t.Fatal(err)
		}
		d := testDatabase(n)
		d.ID, d.EnvironmentID, d.UnitName, d.VolumeID, d.VolumeName = id, env, name.DatabaseUnit(unit), "vol_"+id, name.DatabaseVolumeName(name.DatabaseUnit(unit))
		return st.CreateDatabase(ctx, d)
	}
	if err := errors.Join(add("a1", "web", shop), add("a2", "web", blog), addDB("d1", "db", shop), addDB("d2", "db", blog), add("a3", "db2", shop)); err != nil {
		t.Fatal(err)
	}
	for what, err := range map[string]error{
		"a second app": add("a4", "web", shop), "a database called like an app": addDB("d3", "web", shop), "an app called like a database": add("a5", "db", blog),
		"a rename": st.RenameApp(ctx, "a3", "db", ""),
	} {
		if !errors.Is(err, ErrNameTaken) {
			t.Errorf("%s with a taken name: %v", what, err)
		}
	}
	a1, _ := st.GetApp(ctx, "a1")
	a2, _ := st.GetApp(ctx, "a2")
	d2, _ := st.GetDatabase(ctx, "d2")
	if a1.UnitName != "web" || a2.UnitName != "web-2" || a2.Name != "web" || d2.UnitName != "db-2" || d2.Name != "db" {
		t.Errorf("units %s %s %s, names %s %s", a1.UnitName, a2.UnitName, d2.UnitName, a2.Name, d2.Name)
	}
	if d2.DisplayName != "db in blog" {
		t.Errorf("two databases called db: %q", d2.DisplayName)
	}

	// the longest name still gives a valid unit name
	long := "abcdefghijklmnopqrstuvwxyzabcdef"
	if err := add("a6", long, shop); err != nil {
		t.Fatal(err)
	}
	if unit, _ := st.FreeUnit(ctx, long, name.MaxLen); len(unit) != name.MaxLen || name.Validate(unit) != nil {
		t.Errorf("unit %q", unit)
	}

	// a connection to another project cannot work any more
	if err := st.LinkDatabase(ctx, "a1", "d2"); !errors.Is(err, ErrOtherProject) {
		t.Errorf("a link across projects: %v", err)
	}
	if err := st.LinkDatabase(ctx, "a1", "d1"); err != nil {
		t.Error(err)
	}
}

// A database from v0.17 keeps every name, and its projects start in the shared network.
func TestMigration0023_NET1(t *testing.T) {
	ctx, path := context.Background(), filepath.Join(t.TempDir(), "old.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(st.CreateApp(ctx, testApp("web")), st.CreateDatabase(ctx, testDatabase("main"))); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DROP INDEX idx_apps_shown_name`, `DROP INDEX idx_databases_shown_name`,
		`ALTER TABLE apps DROP COLUMN shown_name`, `ALTER TABLE databases DROP COLUMN shown_name`, `ALTER TABLE apps DROP COLUMN moved`,
		`ALTER TABLE projects DROP COLUMN network`, `ALTER TABLE projects DROP COLUMN network_note`,
		`UPDATE apps SET name = 'store'`, // renamed under v0.17: apps.name was the shown name
	} {
		if _, err := st.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	sql, err := os.ReadFile("migrations/0023_v018_project_networks.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(string(sql)); err != nil {
		t.Fatal(err)
	}
	app, err := st.GetApp(ctx, "app_web")
	if err != nil || app.Name != "store" || app.UnitName != "web" || app.ProjectNetwork != NetworkShared {
		t.Errorf("app %+v, %v", app, err)
	}
	db, err := st.GetDatabase(ctx, "db_main")
	if err != nil || db.Name != "main" || db.UnitName != "main" || db.ProjectNetwork != NetworkShared {
		t.Errorf("database %+v, %v", db, err)
	}
	// a project that is made now has its own network from the start
	if err := st.CreateProject(ctx, &Project{ID: "prj_new", Name: "new"}); err != nil {
		t.Fatal(err)
	}
	if p, _ := st.GetProject(ctx, "prj_new"); p.Network != NetworkOwn {
		t.Errorf("a new project is %s", p.Network)
	}
	_ = st.Close()
}
