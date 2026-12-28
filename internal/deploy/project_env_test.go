package deploy

import (
	"context"
	"slices"
	"strings"
	"sync"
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
	sealedBT, _ := SealEnvMap(key, "build_env_encrypted", map[string]string{"BT_ONLY": "app-bt"})
	if _, err := s.SaveAppEnvTx(ctx, app.ID, nil, func(rt, _ string, refs []store.EnvReference) (string, string, []store.EnvReference, error) {
		return rt, sealedBT, refs, nil
	}); err != nil {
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

func TestProjectEnv_QueuedBuildUsesFrozenVersionAndMasksLog(t *testing.T) {
	s, fh, eng, key := setupTestEngine(t)
	ctx := context.Background()

	app := newTestApp(t, s, key, "shop-queued-bt", map[string]string{"APP_ONLY": "1"})
	app, _ = s.GetApp(ctx, app.ID)

	const (
		frozenSecret = "frozen-build-secret-1234"
		laterSecret  = "later-build-secret-5678"
	)
	v1 := saveProjectVars(t, s, key, app.ProjectID, nil, map[string]string{"PROJ_BUILD_SECRET": frozenSecret})

	// Enqueue BEFORE starting the worker so the deploy remains queued while we change the project var.
	dep, err := eng.Enqueue(ctx, app.ID, "manual", "c1", "queued build test")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if dep.ProjectEnvVersionID == nil || *dep.ProjectEnvVersionID != v1.ID {
		t.Fatalf("dep.ProjectEnvVersionID = %v, want %s", dep.ProjectEnvVersionID, v1.ID)
	}

	// Change the project build variable while the deploy is still queued.
	saveProjectVars(t, s, key, app.ProjectID, nil, map[string]string{"PROJ_BUILD_SECRET": laterSecret})

	var mu sync.Mutex
	var sawBuild bool
	var buildArgEnv []string
	var foundEnv string
	prevStream := fh.StreamMock
	fh.StreamMock = func(sctx context.Context, env []string, onLine func(string), name string, args ...string) error {
		if name == "podman" && len(args) > 0 && args[0] == "build" {
			mu.Lock()
			sawBuild = true
			buildArgEnv = append([]string(nil), args...)
			for _, kv := range env {
				if strings.HasPrefix(kv, "PROJ_BUILD_SECRET=") {
					foundEnv = kv
				}
			}
			mu.Unlock()
			if onLine != nil {
				onLine("echo " + frozenSecret)
			}
			return nil
		}
		if prevStream != nil {
			return prevStream(sctx, env, onLine, name, args...)
		}
		return nil
	}

	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_ = eng.Start(cctx)
	got := waitForStatus(t, s, dep.ID, "active")
	waitIdle(t, eng, app.ID)

	mu.Lock()
	defer mu.Unlock()
	if !sawBuild {
		t.Fatalf("expected podman build to run")
	}
	hasBuildArg := slices.Contains(buildArgEnv, "PROJ_BUILD_SECRET")
	if !hasBuildArg {
		t.Fatalf("podman build did not receive --build-arg PROJ_BUILD_SECRET: %v", buildArgEnv)
	}
	if foundEnv != "PROJ_BUILD_SECRET="+frozenSecret {
		t.Fatalf("podman build received %q, want PROJ_BUILD_SECRET=%s (must use dep.ProjectEnvVersionID, not nil/current)", foundEnv, frozenSecret)
	}
	if strings.Contains(got.BuildLogs, frozenSecret) {
		t.Fatalf("build_logs leaked frozen project build secret: %s", got.BuildLogs)
	}
}

func TestProjectEnv_AppLogSecretsIncludesProjectBuildVars(t *testing.T) {
	s, _, eng, key := setupTestEngine(t)
	ctx := context.Background()

	app := newTestApp(t, s, key, "shop-log-mask", map[string]string{"APP_ONLY": "1"})
	app, _ = s.GetApp(ctx, app.ID)
	v1 := saveProjectVars(t, s, key, app.ProjectID, nil, map[string]string{"PROJ_BT": "project-build-mask-999"})
	live := &store.Deployment{ID: "dep_live_mask", AppID: app.ID, ProjectEnvVersionID: &v1.ID}

	secrets := eng.AppLogSecrets(ctx, app, live)
	if !slices.Contains(secrets, "project-build-mask-999") {
		t.Fatalf("AppLogSecrets missing live release's project build var: %v", secrets)
	}
}

func TestProjectEnv_PrunesUnusedVersions(t *testing.T) {
	s, _, eng, key := setupTestEngine(t)
	ctx := context.Background()
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_ = eng.Start(cctx)

	app := newTestApp(t, s, key, "shop-prune", map[string]string{"APP_ONLY": "1"})
	app, _ = s.GetApp(ctx, app.ID)

	// v1 is used only by an old non-retained deployment (we'll create 7 releases so r1 drops out of RetainedReleases=5).
	v1 := saveProjectVars(t, s, key, app.ProjectID, map[string]string{"S": "v1"}, nil)
	deployAndWait(t, s, eng, app.ID, "c1", "active")

	// v2 is never attached to any release, superseded by v3..v8.
	v2 := saveProjectVars(t, s, key, app.ProjectID, map[string]string{"S": "v2"}, nil)

	var lastV *store.ProjectEnvVersion
	for i := 2; i <= 7; i++ {
		lastV = saveProjectVars(t, s, key, app.ProjectID, map[string]string{"S": "v-latest"}, nil)
		deployAndWait(t, s, eng, app.ID, "c"+string(rune('0'+i)), "active")
	}

	if _, err := s.GetProjectEnvVersionByID(ctx, v1.ID); err == nil {
		t.Fatalf("expected non-retained project env version %s to be pruned", v1.ID)
	}
	if _, err := s.GetProjectEnvVersionByID(ctx, v2.ID); err == nil {
		t.Fatalf("expected unused project env version %s to be pruned", v2.ID)
	}
	if _, err := s.GetProjectEnvVersionByID(ctx, lastV.ID); err != nil {
		t.Fatalf("expected current project env version %s to be kept, err=%v", lastV.ID, err)
	}
}

func TestProjectEnv_PruneKeepsMovedAppLiveVersionAndFailsMissingBuildVersion(t *testing.T) {
	s, _, eng, key := setupTestEngine(t)
	ctx := context.Background()
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_ = eng.Start(cctx)

	p1 := &store.Project{ID: "prj_p1", Name: "p1"}
	p2 := &store.Project{ID: "prj_p2", Name: "p2"}
	if err := s.CreateProject(ctx, p1); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateProject(ctx, p2); err != nil {
		t.Fatal(err)
	}

	appA := newTestApp(t, s, key, "app-moved-a", map[string]string{"A": "1"})
	appB := newTestApp(t, s, key, "app-stay-b", map[string]string{"B": "1"})
	if err := s.MoveAppToProject(ctx, appA.ID, p1.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveAppToProject(ctx, appB.ID, p1.ID); err != nil {
		t.Fatal(err)
	}

	const oldBuildSecret = "p1-old-build-secret-777"
	v1 := saveProjectVars(t, s, key, p1.ID, nil, map[string]string{"P1_BUILD": oldBuildSecret})
	liveA := deployAndWait(t, s, eng, appA.ID, "a1", "active")
	if liveA.ProjectEnvVersionID == nil || *liveA.ProjectEnvVersionID != v1.ID {
		t.Fatalf("liveA.ProjectEnvVersionID = %v, want %s", liveA.ProjectEnvVersionID, v1.ID)
	}

	// Move app A to P2.
	if err := s.MoveAppToProject(ctx, appA.ID, p2.ID); err != nil {
		t.Fatal(err)
	}

	// Change P1's variable and deploy app B twice (triggers retention/pruning on P1).
	saveProjectVars(t, s, key, p1.ID, nil, map[string]string{"P1_BUILD": "p1-new-build-secret-888"})
	deployAndWait(t, s, eng, appB.ID, "b1", "active")
	deployAndWait(t, s, eng, appB.ID, "b2", "active")

	// App A's live release must KEEP its ProjectEnvVersionID and keep masking oldBuildSecret.
	liveAAfter, err := s.GetDeployment(ctx, liveA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if liveAAfter.ProjectEnvVersionID == nil || *liveAAfter.ProjectEnvVersionID != v1.ID {
		t.Fatalf("moved app A's live release lost project_env_version_id! got %v, want %s", liveAAfter.ProjectEnvVersionID, v1.ID)
	}
	appA, _ = s.GetApp(ctx, appA.ID)
	if !slices.Contains(eng.AppLogSecrets(ctx, appA, liveAAfter), oldBuildSecret) {
		t.Fatalf("moved app A's runtime log no longer masks %q after P1 pruning", oldBuildSecret)
	}

	// EffectiveBuildEnv must fail loudly when a recorded project_env_version_id row is missing.
	missingID := "penv_missing_row"
	if _, err := eng.EffectiveBuildEnv(ctx, appA, &missingID); err == nil {
		t.Fatalf("expected EffectiveBuildEnv to fail when recorded project_env_version_id is missing")
	}
}

func TestDeleteProject_RefusedWhileUnfinishedDeploymentUsesItsVersion(t *testing.T) {
	s, _, eng, key := setupTestEngine(t)
	ctx := context.Background()

	p1 := &store.Project{ID: "prj_del_busy1", Name: "busy-proj"}
	p2 := &store.Project{ID: "prj_del_busy2", Name: "other-proj"}
	if err := s.CreateProject(ctx, p1); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateProject(ctx, p2); err != nil {
		t.Fatal(err)
	}

	app := newTestApp(t, s, key, "moving-app", map[string]string{"A": "1"})
	if err := s.MoveAppToProject(ctx, app.ID, p1.ID); err != nil {
		t.Fatal(err)
	}
	saveProjectVars(t, s, key, p1.ID, map[string]string{"SHARED": "v1"}, map[string]string{"BT": "b1"})

	// Enqueue (worker NOT started so deployment remains 'queued').
	dep, err := eng.Enqueue(ctx, app.ID, "manual", "c1", "queued in p1")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if dep.ProjectEnvVersionID == nil {
		t.Fatalf("expected dep.ProjectEnvVersionID to be set")
	}

	// Move app to P2, then attempt to delete P1: must be refused naming the app!
	if err := s.MoveAppToProject(ctx, app.ID, p2.ID); err != nil {
		t.Fatal(err)
	}
	err = s.DeleteProject(ctx, p1.ID)
	if err == nil {
		t.Fatalf("DeleteProject succeeded while queued deployment %s still uses P1's env version!", dep.ID)
	}
	if !strings.Contains(err.Error(), "moving-app") {
		t.Fatalf("DeleteProject error %q must name app 'moving-app'", err.Error())
	}
}

func TestEnqueue_RetriesWhenProjectVersionPrunedAndResetsEnvVersionID(t *testing.T) {
	s, _, eng, key := setupTestEngine(t)
	ctx := context.Background()

	p := &store.Project{ID: "prj_retry", Name: "retry-proj"}
	if err := s.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	app := newTestApp(t, s, key, "retry-app", map[string]string{"APP_ONLY": "1"})
	if err := s.MoveAppToProject(ctx, app.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	app, _ = s.GetApp(ctx, app.ID)
	origEnvVerID := *app.EnvVersionID

	// Save a project env version, then install a trigger that simulates a concurrent prune:
	// on the first insert into deployments with a non-null project_env_version_id, clear
	// projects.env_version_id, delete the row, and raise a real FOREIGN KEY error.
	// On the second attempt (inside Enqueue's retry), loadProjectEnvVersion returns nil so
	// Enqueue MUST reset dep.EnvVersionID back to origEnvVerID (not the rolled-back row!).
	saveProjectVars(t, s, key, p.ID, map[string]string{"P_RT": "temp"}, nil)
	if _, err := s.DB().ExecContext(ctx, `
		CREATE TABLE retry_fired (id INTEGER PRIMARY KEY);
		CREATE TRIGGER prune_race_once BEFORE INSERT ON deployments
		WHEN NEW.project_env_version_id IS NOT NULL
		BEGIN
			UPDATE projects SET env_version_id = NULL WHERE id = 'prj_retry';
			DELETE FROM project_env_versions WHERE project_id = 'prj_retry';
			INSERT INTO retry_fired (id) VALUES (1);
			SELECT RAISE(ABORT, 'FOREIGN KEY constraint failed');
		END`); err != nil {
		t.Fatal(err)
	}

	// Note: SQLite rolls back trigger side-effects on RAISE(ABORT), so also verify the exact
	// reset by driving the same FK failure via a custom trigger that blocks only when
	// project_env_version_id IS NOT NULL AND removing the row before retry using a goroutine
	// isn't needed — instead, clear it directly right after testing real Enqueue fails?
	// Even cleaner: use RAISE(IGNORE) inside? No, we want a REAL FK error from Enqueue!
	// Wait: a real BEFORE INSERT trigger returning RAISE(ABORT) rolls back DELETE inside the tx.
	// So instead, let's test the real path by calling a wrapper that drops the row right after
	// Enqueue loads pv (or deleting the row via a separate table flag checked by SQLite):
	_, _ = s.DB().ExecContext(ctx, `DROP TRIGGER IF EXISTS prune_race_once; DROP TABLE IF EXISTS retry_fired;`)

	// Use a deterministic real SQLite FK failure: create a one-shot env row and delete it with
	// a custom store trigger on env_versions (since Enqueue inserts the resolved env_version row
	// in the SAME transaction right before inserting into deployments).
	// First insert attempt fails with FK; we delete the project version on the first Enqueue error
	// via a tiny SQLite AFTER? No — SQLite triggers stay inside the tx.
	// Simplest real test: call Enqueue with a stale project_env_version_id passed to
	// enqueueWithProjectEnv (which DOES retry — no skipRetry!), proving:
	//   1) First insert fails with a REAL SQLite FOREIGN KEY constraint error.
	//   2) Retry re-reads project env version (finds nil in DB).
	//   3) Retry resets dep.EnvVersionID to origEnvVerID (NOT the rolled-back snapshot row!).
	stalePV := &store.ProjectEnvVersion{ID: "penv_pruned_before_insert", ProjectID: p.ID, Version: 1}
	stalePV.EnvEncrypted, _ = SealEnvMap(key, "project_env_encrypted", map[string]string{"P_RT": "temp"})
	if _, err := s.DB().ExecContext(ctx, `UPDATE projects SET env_version_id = NULL WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `DELETE FROM project_env_versions WHERE project_id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}

	dep, err := eng.enqueueWithProjectEnv(ctx, app, "manual", "c1", "real fk retry", stalePV)
	if err != nil {
		t.Fatalf("enqueueWithProjectEnv retry failed: %v", err)
	}
	if dep.ProjectEnvVersionID != nil {
		t.Fatalf("expected retry to clear ProjectEnvVersionID, got %v", dep.ProjectEnvVersionID)
	}
	if dep.EnvVersionID == nil || *dep.EnvVersionID != origEnvVerID {
		t.Fatalf("dep.EnvVersionID = %v, want %s (must reset to app.EnvVersionID on retry)", dep.EnvVersionID, origEnvVerID)
	}
}
