package deploy

import (
	"context"
	"strings"
	"testing"

	"dermaga/internal/store"
)

func saveProjectVars(t *testing.T, s *store.Store, key []byte, projectID string, runtime, build map[string]string) *store.ProjectEnvVersion {
	t.Helper()
	if runtime == nil {
		runtime = map[string]string{}
	}
	if build == nil {
		build = map[string]string{}
	}
	rtSealed, err := SealEnvMap(key, "project_env_encrypted", runtime)
	if err != nil {
		t.Fatalf("seal project runtime: %v", err)
	}
	btSealed, err := SealEnvMap(key, "project_build_env_encrypted", build)
	if err != nil {
		t.Fatalf("seal project build: %v", err)
	}
	v, err := s.SaveProjectEnvTx(context.Background(), projectID, nil, func(_ *store.ProjectEnvVersion) (string, string, error) {
		return rtSealed, btSealed, nil
	})
	if err != nil {
		t.Fatalf("SaveProjectEnvTx: %v", err)
	}
	return v
}

func TestProjectEnv_RollbackRestoresAllCases(t *testing.T) {
	ctx := context.Background()

	t.Run("changed project variable", func(t *testing.T) {
		s, fh, eng, key := setupTestEngine(t)
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		_ = eng.Start(cctx)

		app := newTestApp(t, s, key, "shop-chg", map[string]string{"APP_ONLY": "1"})
		app, _ = s.GetApp(ctx, app.ID)
		v1 := saveProjectVars(t, s, key, app.ProjectID, map[string]string{"SHARED": "old-shared"}, nil)
		r1 := deployAndWait(t, s, eng, app.ID, "c1", "active")
		if r1.ProjectEnvVersionID == nil || *r1.ProjectEnvVersionID != v1.ID {
			t.Fatalf("r1.ProjectEnvVersionID = %v, want %s", r1.ProjectEnvVersionID, v1.ID)
		}

		saveProjectVars(t, s, key, app.ProjectID, map[string]string{"SHARED": "new-shared"}, nil)
		deployAndWait(t, s, eng, app.ID, "c2", "active")

		rb, err := eng.Rollback(cctx, app.ID, r1.ID)
		if err != nil {
			t.Fatalf("Rollback: %v", err)
		}
		got := waitForStatus(t, s, rb.ID, "active")
		waitIdle(t, eng, app.ID)

		envBytes, err := fh.ReadFile(EnvFilePath(eng.cfg.EnvDir, "shop-chg", got.ReleaseNumber))
		if err != nil || !strings.Contains(string(envBytes), "SHARED=old-shared") {
			t.Fatalf("rollback env = %q (err=%v), want SHARED=old-shared", string(envBytes), err)
		}
		if got.ProjectEnvVersionID == nil || *got.ProjectEnvVersionID != v1.ID {
			t.Fatalf("rollback should copy ProjectEnvVersionID=%s, got %v", v1.ID, got.ProjectEnvVersionID)
		}
	})

	t.Run("deleted project variable", func(t *testing.T) {
		s, fh, eng, key := setupTestEngine(t)
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		_ = eng.Start(cctx)

		app := newTestApp(t, s, key, "shop-del", map[string]string{"APP_ONLY": "1"})
		app, _ = s.GetApp(ctx, app.ID)
		saveProjectVars(t, s, key, app.ProjectID, map[string]string{"SHARED": "was-here"}, nil)
		r1 := deployAndWait(t, s, eng, app.ID, "c1", "active")

		saveProjectVars(t, s, key, app.ProjectID, map[string]string{}, nil)
		deployAndWait(t, s, eng, app.ID, "c2", "active")

		rb, err := eng.Rollback(cctx, app.ID, r1.ID)
		if err != nil {
			t.Fatalf("Rollback: %v", err)
		}
		got := waitForStatus(t, s, rb.ID, "active")
		waitIdle(t, eng, app.ID)

		envBytes, err := fh.ReadFile(EnvFilePath(eng.cfg.EnvDir, "shop-del", got.ReleaseNumber))
		if err != nil || !strings.Contains(string(envBytes), "SHARED=was-here") {
			t.Fatalf("rollback env = %q (err=%v), want SHARED=was-here", string(envBytes), err)
		}
	})

	t.Run("app moved and old project deleted", func(t *testing.T) {
		s, fh, eng, key := setupTestEngine(t)
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		_ = eng.Start(cctx)

		oldProj := &store.Project{ID: "prj_old", Name: "old-proj"}
		newProj := &store.Project{ID: "prj_new", Name: "new-proj"}
		if err := s.CreateProject(ctx, oldProj); err != nil {
			t.Fatal(err)
		}
		if err := s.CreateProject(ctx, newProj); err != nil {
			t.Fatal(err)
		}

		app := newTestApp(t, s, key, "shop-mv", map[string]string{"APP_ONLY": "1"})
		if err := s.MoveAppToProject(ctx, app.ID, oldProj.ID); err != nil {
			t.Fatal(err)
		}
		saveProjectVars(t, s, key, oldProj.ID, map[string]string{"OLD_SHARED": "from-old-proj"}, nil)
		r1 := deployAndWait(t, s, eng, app.ID, "c1", "active")

		if err := s.MoveAppToProject(ctx, app.ID, newProj.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteProject(ctx, oldProj.ID); err != nil {
			t.Fatalf("DeleteProject(oldProj): %v", err)
		}
		saveProjectVars(t, s, key, newProj.ID, map[string]string{"NEW_SHARED": "from-new-proj"}, nil)
		deployAndWait(t, s, eng, app.ID, "c2", "active")

		rb, err := eng.Rollback(cctx, app.ID, r1.ID)
		if err != nil {
			t.Fatalf("Rollback: %v", err)
		}
		got := waitForStatus(t, s, rb.ID, "active")
		waitIdle(t, eng, app.ID)

		envBytes, err := fh.ReadFile(EnvFilePath(eng.cfg.EnvDir, "shop-mv", got.ReleaseNumber))
		if err != nil || !strings.Contains(string(envBytes), "OLD_SHARED=from-old-proj") {
			t.Fatalf("rollback env = %q (err=%v), want OLD_SHARED=from-old-proj", string(envBytes), err)
		}
		if strings.Contains(string(envBytes), "NEW_SHARED=") {
			t.Fatalf("rollback env leaked NEW_SHARED: %q", string(envBytes))
		}
	})

	t.Run("project overrides linked database var", func(t *testing.T) {
		s, fh, eng, key := setupTestEngine(t)
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		_ = eng.Start(cctx)

		app := newTestApp(t, s, key, "shop-db", map[string]string{"APP_ONLY": "1"})
		app, _ = s.GetApp(ctx, app.ID)
		dbCreds, err := SealEnvMap(key, databaseCredentialsColumn, map[string]string{"username": "u", "password": "pw", "database": "d"})
		if err != nil {
			t.Fatal(err)
		}
		dbRow := &store.Database{
			ID:                   "db_link",
			EnvironmentID:        app.EnvironmentID,
			Name:                 "pg-link",
			Engine:               store.EnginePostgres,
			Version:              "16.6",
			MajorVersion:         16,
			ImageRef:             "docker.io/library/postgres:16",
			ImageDigest:          "sha256:0000000000000000000000000000000000000000000000000000000000000000",
			MountPath:            "/var/lib/postgresql/data",
			DesiredState:         store.DatabaseRunning,
			CredentialsEncrypted: dbCreds,
		}
		if err := s.CreateDatabase(ctx, dbRow); err != nil {
			t.Fatal(err)
		}
		if err := s.LinkDatabase(ctx, app.ID, dbRow.ID); err != nil {
			t.Fatal(err)
		}

		// Project overrides PGDATABASE from linked DB.
		saveProjectVars(t, s, key, app.ProjectID, map[string]string{"PGDATABASE": "override-v1"}, nil)
		r1 := deployAndWait(t, s, eng, app.ID, "c1", "active")

		saveProjectVars(t, s, key, app.ProjectID, map[string]string{"PGDATABASE": "override-v2"}, nil)
		deployAndWait(t, s, eng, app.ID, "c2", "active")

		rb, err := eng.Rollback(cctx, app.ID, r1.ID)
		if err != nil {
			t.Fatalf("Rollback: %v", err)
		}
		got := waitForStatus(t, s, rb.ID, "active")
		waitIdle(t, eng, app.ID)

		envBytes, err := fh.ReadFile(EnvFilePath(eng.cfg.EnvDir, "shop-db", got.ReleaseNumber))
		if err != nil || !strings.Contains(string(envBytes), "PGDATABASE=override-v1") {
			t.Fatalf("rollback env = %q (err=%v), want PGDATABASE=override-v1", string(envBytes), err)
		}
	})

	t.Run("pre-0016 release rolls back without project vars", func(t *testing.T) {
		s, fh, eng, key := setupTestEngine(t)
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		_ = eng.Start(cctx)

		app := newTestApp(t, s, key, "shop-pre", map[string]string{"API_KEY": "pre-0016"})
		app, _ = s.GetApp(ctx, app.ID)
		r1 := deployAndWait(t, s, eng, app.ID, "c1", "active")
		if r1.ProjectEnvVersionID != nil {
			t.Fatalf("expected nil ProjectEnvVersionID when project has no vars, got %v", r1.ProjectEnvVersionID)
		}

		saveProjectVars(t, s, key, app.ProjectID, map[string]string{"LATER": "added-later"}, nil)
		deployAndWait(t, s, eng, app.ID, "c2", "active")

		rb, err := eng.Rollback(cctx, app.ID, r1.ID)
		if err != nil {
			t.Fatalf("Rollback: %v", err)
		}
		got := waitForStatus(t, s, rb.ID, "active")
		waitIdle(t, eng, app.ID)

		envBytes, err := fh.ReadFile(EnvFilePath(eng.cfg.EnvDir, "shop-pre", got.ReleaseNumber))
		if err != nil || !strings.Contains(string(envBytes), "API_KEY=pre-0016") {
			t.Fatalf("rollback env = %q (err=%v), want API_KEY=pre-0016", string(envBytes), err)
		}
		if strings.Contains(string(envBytes), "LATER=") {
			t.Fatalf("pre-0016 rollback must not pick up later project vars: %q", string(envBytes))
		}
	})
}

func TestProjectEnv_AppOwnsKeyAcrossAllScopes(t *testing.T) {
	s, _, eng, key := setupTestEngine(t)
	ctx := context.Background()

	app := newTestApp(t, s, key, "shop-scope", map[string]string{"RT_ONLY": "app-rt"})
	app, _ = s.GetApp(ctx, app.ID)
	app.BuildEnvEncrypted, _ = SealEnvMap(key, "build_env_encrypted", map[string]string{"BT_ONLY": "app-bt"})
	if err := s.UpdateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	saveProjectVars(t, s, key, app.ProjectID,
		map[string]string{"SHARED": "proj-rt", "RT_ONLY": "proj-rt-should-lose", "BT_ONLY": "proj-rt-blocked-by-bt"},
		map[string]string{"SHARED_BT": "proj-bt", "RT_ONLY": "proj-bt-blocked-by-rt", "BT_ONLY": "proj-bt-should-lose"},
	)
	app, _ = s.GetApp(ctx, app.ID)

	env, needsSnapshot, err := eng.EffectiveEnv(ctx, app)
	if err != nil {
		t.Fatalf("EffectiveEnv: %v", err)
	}
	if !needsSnapshot {
		t.Fatalf("expected needsSnapshot=true when project has runtime vars")
	}
	if env["SHARED"] != "proj-rt" {
		t.Fatalf("SHARED = %q, want proj-rt", env["SHARED"])
	}
	if env["RT_ONLY"] != "app-rt" {
		t.Fatalf("RT_ONLY = %q, want app-rt", env["RT_ONLY"])
	}
	if _, exists := env["BT_ONLY"]; exists {
		t.Fatalf("BT_ONLY should not inherit project runtime var when app owns BT_ONLY in build_time")
	}

	proj, _ := s.GetProject(ctx, app.ProjectID)
	buildEnv, err := eng.EffectiveBuildEnv(ctx, app, proj.EnvVersionID)
	if err != nil {
		t.Fatalf("EffectiveBuildEnv: %v", err)
	}
	if buildEnv["SHARED_BT"] != "proj-bt" {
		t.Fatalf("SHARED_BT = %q, want proj-bt", buildEnv["SHARED_BT"])
	}
	if buildEnv["BT_ONLY"] != "app-bt" {
		t.Fatalf("BT_ONLY = %q, want app-bt", buildEnv["BT_ONLY"])
	}
	if _, exists := buildEnv["RT_ONLY"]; exists {
		t.Fatalf("RT_ONLY should not inherit project build_time var when app owns RT_ONLY in runtime")
	}

	// Changing project build_time variables later must not affect an older frozen version ID.
	saveProjectVars(t, s, key, app.ProjectID, nil, map[string]string{"SHARED_BT": "changed-later"})
	frozenBuild, err := eng.EffectiveBuildEnv(ctx, app, proj.EnvVersionID)
	if err != nil {
		t.Fatalf("EffectiveBuildEnv(frozen): %v", err)
	}
	if frozenBuild["SHARED_BT"] != "proj-bt" {
		t.Fatalf("frozen build env = %q, want proj-bt (must read from dep.ProjectEnvVersionID)", frozenBuild["SHARED_BT"])
	}
}
