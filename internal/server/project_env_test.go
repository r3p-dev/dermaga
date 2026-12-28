package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

func TestUpdateAppSettings_DoesNotOverwriteEnv(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	oldEnv, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"KEY": "old"})
	app := &store.App{
		ID:           "app_patch_race",
		Name:         "patch-race",
		RepoOwner:    "octo",
		RepoName:     "portfolio",
		Branch:       "main",
		Port:         3000,
		HealthType:   "none",
		MemoryLimit:  "512m",
		CPULimit:     "1.0",
		PidsLimit:    128,
		EnvEncrypted: oldEnv,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}

	// Simulate a stale app struct loaded before an env save (as UpdateAppSettings does if it writes env columns).
	stale, err := st.GetApp(ctx, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	newEnv, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"KEY": "new"})
	fresh := *stale
	fresh.EnvEncrypted = newEnv
	if err := st.UpdateAppEnv(ctx, &fresh, nil); err != nil {
		t.Fatal(err)
	}

	// Now save settings using the stale snapshot: must NOT revert env_encrypted!
	stale.Port = 4000
	if err := st.UpdateAppSettings(ctx, stale); err != nil {
		t.Fatal(err)
	}
	after, err := st.GetApp(ctx, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := deploy.OpenEnvMap(srv.cfg.MasterKey, "env_encrypted", after.EnvEncrypted)
	if got["KEY"] != "new" {
		t.Fatalf("settings save overwrote env! got KEY=%q, want new", got["KEY"])
	}
	if after.Port != 4000 {
		t.Fatalf("settings save did not update port: got %d, want 4000", after.Port)
	}

	// Also verify via PATCH /api/apps/{id} route.
	rr := doAPIReq(srv, http.MethodPatch, "/api/apps/"+app.ID, token, UpdateAppSettingsRequest{
		Branch:      "main",
		Port:        4001,
		HealthType:  "none",
		MemoryLimit: "512m",
		CPULimit:    "1.0",
		PidsLimit:   128,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH settings: %d %s", rr.Code, rr.Body.String())
	}
	after2, _ := st.GetApp(ctx, app.ID)
	got2, _ := deploy.OpenEnvMap(srv.cfg.MasterKey, "env_encrypted", after2.EnvEncrypted)
	if got2["KEY"] != "new" {
		t.Fatalf("PATCH settings overwrote env! got KEY=%q, want new", got2["KEY"])
	}
}

func TestProjectEnv_API_CRUDLockAndMerge(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	p := &store.Project{ID: "prj_vars", Name: "vars-shop"}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	appEnv, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"TZ": "Asia/Jakarta"})
	app := &store.App{
		ID: "app_vars_1", EnvironmentID: "env_vars", Name: "web",
		RepoOwner: "octo", RepoName: "web", Branch: "main", Port: 3000,
		HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
		EnvEncrypted: appEnv,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}

	// Initially empty, version 0.
	rr := doAPIReq(srv, http.MethodGet, "/api/projects/"+p.ID+"/env", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET project env: %d %s", rr.Code, rr.Body.String())
	}
	var got ProjectEnvResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if got.Version != 0 || len(got.Variables) != 0 || len(got.AffectedApps) != 1 {
		t.Fatalf("unexpected initial project env: %+v", got)
	}

	// Unknown keep_value key returns 400.
	zero := 0
	rr = doAPIReq(srv, http.MethodPut, "/api/projects/"+p.ID+"/env", token, UpdateProjectEnvRequest{
		Version: &zero,
		Mode:    "replace",
		Variables: []ProjectEnvVarInput{
			{Key: "NOPE", KeepValue: true, Runtime: true},
		},
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown keep_value, got %d %s", rr.Code, rr.Body.String())
	}

	// Save TZ and LOG_LEVEL (version 0 -> 1).
	rr = doAPIReq(srv, http.MethodPut, "/api/projects/"+p.ID+"/env", token, UpdateProjectEnvRequest{
		Version: &zero,
		Mode:    "replace",
		Variables: []ProjectEnvVarInput{
			{Key: "TZ", Value: "UTC", Runtime: true},
			{Key: "LOG_LEVEL", Value: "info", Runtime: true, BuildTime: true},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT project env: %d %s", rr.Code, rr.Body.String())
	}
	var saved UpdateProjectEnvResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &saved)
	if saved.Version != 1 || len(saved.Variables) != 2 {
		t.Fatalf("unexpected saved project env: %+v", saved)
	}
	for _, v := range saved.Variables {
		if v.Key == "TZ" && !slices.Equal(v.OverriddenBy, []string{"web"}) {
			t.Fatalf("TZ overridden_by = %v, want [web]", v.OverriddenBy)
		}
		if v.Key == "LOG_LEVEL" && len(v.OverriddenBy) != 0 {
			t.Fatalf("LOG_LEVEL should not be overridden, got %v", v.OverriddenBy)
		}
	}

	// Stale version returns 409.
	rr = doAPIReq(srv, http.MethodPut, "/api/projects/"+p.ID+"/env", token, UpdateProjectEnvRequest{
		Version:   &zero,
		Mode:      "merge",
		Variables: []ProjectEnvVarInput{{Key: "EXTRA", Value: "1", Runtime: true}},
	})
	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 on stale version, got %d %s", rr.Code, rr.Body.String())
	}

	// Merge adds EXTRA without dropping TZ or LOG_LEVEL (version 1 -> 2).
	one := 1
	rr = doAPIReq(srv, http.MethodPut, "/api/projects/"+p.ID+"/env", token, UpdateProjectEnvRequest{
		Version:   &one,
		Mode:      "merge",
		Variables: []ProjectEnvVarInput{{Key: "EXTRA", Value: "1", Runtime: true}},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT merge project env: %d %s", rr.Code, rr.Body.String())
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &saved)
	if saved.Version != 2 || len(saved.Variables) != 3 {
		t.Fatalf("unexpected merged project env: %+v", saved)
	}

	// Never leak secret values in GET list response.
	if strings.Contains(rr.Body.String(), "info") || strings.Contains(rr.Body.String(), "UTC") {
		t.Fatalf("project env list leaked secret value: %s", rr.Body.String())
	}

	// GET /api/apps/{id} includes merged project rows with source/overridden + env_version.
	rr = doAPIReq(srv, http.MethodGet, "/api/apps/"+app.ID, token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET app: %d %s", rr.Code, rr.Body.String())
	}
	var detail AppDetailResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &detail)
	foundProjTZ, foundAppTZ := false, false
	for _, m := range detail.Env {
		if m.Key == "TZ" && m.Source == "project" && m.Overridden && m.SourceName == "vars-shop" {
			foundProjTZ = true
		}
		if m.Key == "TZ" && m.Source == "app" {
			foundAppTZ = true
		}
	}
	if !foundProjTZ || !foundAppTZ {
		t.Fatalf("GET app env missing app/project TZ metadata: %+v", detail.Env)
	}

	// DELETE with stale version -> 409; valid version -> 200.
	rr = doAPIReq(srv, http.MethodDelete, "/api/projects/"+p.ID+"/env/EXTRA?version=1", token, nil)
	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 on stale DELETE, got %d %s", rr.Code, rr.Body.String())
	}
	rr = doAPIReq(srv, http.MethodDelete, "/api/projects/"+p.ID+"/env/EXTRA?version=2", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE project env: %d %s", rr.Code, rr.Body.String())
	}
}

func TestAppEnv_ModeMergeVersionAndKeepValue(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	app := &store.App{
		ID: "app_env_v2", Name: "env-v2",
		RepoOwner: "octo", RepoName: "env-v2", Branch: "main", Port: 3000,
		HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}

	// Legacy call with omitted version works and returns env_version.
	rr := doAPIReq(srv, http.MethodPut, "/api/apps/"+app.ID+"/env", token, UpdateAppEnvRequest{
		Env: []EnvVarInput{{Key: "A", Value: "1", Runtime: true}},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("legacy PUT app env: %d %s", rr.Code, rr.Body.String())
	}
	var res struct {
		EnvVersion int              `json:"env_version"`
		Env        []EnvVarMetadata `json:"env"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &res)
	if res.EnvVersion < 1 {
		t.Fatalf("expected env_version >= 1, got %d", res.EnvVersion)
	}

	// Stale version returns 409.
	stale := res.EnvVersion - 1
	rr = doAPIReq(srv, http.MethodPut, "/api/apps/"+app.ID+"/env", token, UpdateAppEnvRequest{
		Version: &stale,
		Mode:    "merge",
		Env:     []EnvVarInput{{Key: "B", Value: "2", Runtime: true}},
	})
	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 on stale app env version, got %d %s", rr.Code, rr.Body.String())
	}

	// Unknown keep_value key returns 400.
	cur := res.EnvVersion
	rr = doAPIReq(srv, http.MethodPut, "/api/apps/"+app.ID+"/env", token, UpdateAppEnvRequest{
		Version: &cur,
		Mode:    "merge",
		Env:     []EnvVarInput{{Key: "MISSING", KeepValue: true, Runtime: true}},
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown keep_value, got %d %s", rr.Code, rr.Body.String())
	}

	// Merge keeps A and adds B.
	rr = doAPIReq(srv, http.MethodPut, "/api/apps/"+app.ID+"/env", token, UpdateAppEnvRequest{
		Version: &cur,
		Mode:    "merge",
		Env:     []EnvVarInput{{Key: "B", Value: "2", Runtime: true}},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("merge PUT app env: %d %s", rr.Code, rr.Body.String())
	}
	after, _ := st.GetApp(ctx, app.ID)
	rt, _ := deploy.OpenEnvMap(srv.cfg.MasterKey, "env_encrypted", after.EnvEncrypted)
	if rt["A"] != "1" || rt["B"] != "2" {
		t.Fatalf("expected merged {A:1, B:2}, got %v", rt)
	}
}

func TestMoveApp_ReturnsProjectVarDiff(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	p1 := &store.Project{ID: "prj_mv1", Name: "mv1"}
	p2 := &store.Project{ID: "prj_mv2", Name: "mv2"}
	if err := st.CreateProject(ctx, p1); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateProject(ctx, p2); err != nil {
		t.Fatal(err)
	}
	rt1, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_env_encrypted", map[string]string{"SHARED": "s1", "ONLY_ONE": "secret-1"})
	bt1, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_build_env_encrypted", map[string]string{})
	_, _ = st.SaveProjectEnvTx(ctx, p1.ID, nil, func(_ *store.ProjectEnvVersion) (string, string, error) { return rt1, bt1, nil })
	rt2, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_env_encrypted", map[string]string{"SHARED": "s2", "ONLY_TWO": "secret-2"})
	bt2, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_build_env_encrypted", map[string]string{})
	_, _ = st.SaveProjectEnvTx(ctx, p2.ID, nil, func(_ *store.ProjectEnvVersion) (string, string, error) { return rt2, bt2, nil })

	app := &store.App{
		ID: "app_mv_diff", EnvironmentID: "env_mv1", Name: "mv-diff",
		RepoOwner: "octo", RepoName: "mv-diff", Branch: "main", Port: 3000,
		HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}

	rr := doAPIReq(srv, http.MethodPost, "/api/apps/"+app.ID+"/move", token, MoveAppRequest{ProjectID: p2.ID})
	if rr.Code != http.StatusOK {
		t.Fatalf("move app: %d %s", rr.Code, rr.Body.String())
	}
	var resp MoveAppResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if !slices.Equal(resp.ProjectVarsLost, []string{"ONLY_ONE"}) || !slices.Equal(resp.ProjectVarsGained, []string{"ONLY_TWO"}) {
		t.Fatalf("unexpected diff: %+v", resp)
	}
	if strings.Contains(rr.Body.String(), "secret-1") || strings.Contains(rr.Body.String(), "secret-2") {
		t.Fatalf("move response leaked secret values: %s", rr.Body.String())
	}
}

func TestAppDatabases_ShadowedIncludesProjectRuntimeVars(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	p := &store.Project{ID: "prj_sh", Name: "shadow-proj"}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	rt, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_env_encrypted", map[string]string{"PGDATABASE": "from-project"})
	bt, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_build_env_encrypted", map[string]string{})
	_, _ = st.SaveProjectEnvTx(ctx, p.ID, nil, func(_ *store.ProjectEnvVersion) (string, string, error) { return rt, bt, nil })

	app := &store.App{
		ID: "app_sh", EnvironmentID: "env_sh", Name: "sh-app",
		RepoOwner: "octo", RepoName: "sh-app", Branch: "main", Port: 3000,
		HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	creds, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "credentials_encrypted", map[string]string{"username": "u", "password": "pw", "database": "d"})
	db := &store.Database{
		ID: "db_sh", EnvironmentID: "env_sh", Name: "pg-sh",
		Engine: store.EnginePostgres, Version: "16.6", MajorVersion: 16,
		ImageRef: "docker.io/library/postgres:16", ImageDigest: "sha256:0000000000000000000000000000000000000000000000000000000000000000",
		MountPath: "/var/lib/postgresql/data", DesiredState: store.DatabaseRunning, CredentialsEncrypted: creds,
	}
	if err := st.CreateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkDatabase(ctx, app.ID, db.ID); err != nil {
		t.Fatal(err)
	}

	rr := doAPIReq(srv, http.MethodGet, "/api/apps/"+app.ID+"/databases", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET app databases: %d %s", rr.Code, rr.Body.String())
	}
	var resp AppDatabasesResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if len(resp.Databases) != 1 {
		t.Fatalf("expected 1 linked db, got %+v", resp.Databases)
	}
	shadowed := false
	for _, v := range resp.Databases[0].Vars {
		if v.Name == "PGDATABASE" && v.Shadowed {
			shadowed = true
		}
	}
	if !shadowed {
		t.Fatalf("PGDATABASE should be marked shadowed by project runtime var: %+v", resp.Databases[0].Vars)
	}
}

func TestSecretCopyEndpoints_AuditedNoLeak(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	const (
		appSecret   = "super-secret-app-value-991"
		projSecret  = "super-secret-proj-value-992"
		dbPass      = "super-secret-db-pass-993"
		dbEnvSecret = "super-secret-db-env-994"
	)

	p := &store.Project{ID: "prj_cp", Name: "copy-proj"}
	_ = st.CreateProject(ctx, p)
	prt, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_env_encrypted", map[string]string{"PKEY": projSecret})
	pbt, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_build_env_encrypted", map[string]string{})
	_, _ = st.SaveProjectEnvTx(ctx, p.ID, nil, func(_ *store.ProjectEnvVersion) (string, string, error) { return prt, pbt, nil })

	art, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"AKEY": appSecret})
	app := &store.App{
		ID: "app_cp", EnvironmentID: "env_cp", Name: "cp-app",
		RepoOwner: "octo", RepoName: "cp-app", Branch: "main", Port: 3000,
		HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
		EnvEncrypted: art,
	}
	_ = st.CreateApp(ctx, app)

	creds, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "databases.credentials_encrypted", map[string]string{"username": "u", "password": dbPass, "database": "d"})
	dbEnv, _ := deploy.SealDatabaseEnv(srv.cfg.MasterKey, map[string]string{"DB_EXTRA": dbEnvSecret})
	db := &store.Database{
		ID: "db_cp", EnvironmentID: "env_cp", Name: "pg-cp",
		Engine: store.EnginePostgres, Version: "16.6", MajorVersion: 16,
		ImageRef: "docker.io/library/postgres:16", ImageDigest: "sha256:0000000000000000000000000000000000000000000000000000000000000000",
		MountPath: "/var/lib/postgresql/data", DesiredState: store.DatabaseRunning,
		CredentialsEncrypted: creds, EnvEncrypted: dbEnv,
	}
	_ = st.CreateDatabase(ctx, db)

	// Wrong keys must return 404 WITHOUT creating an audit entry.
	for _, tc := range []struct {
		path string
		body any
	}{
		{"/api/apps/" + app.ID + "/env/copy", EnvCopyRequest{Key: "NOPE", Scope: "runtime"}},
		{"/api/projects/" + p.ID + "/env/copy", EnvCopyRequest{Key: "NOPE", Scope: "runtime"}},
		{"/api/databases/" + db.ID + "/env/copy", DatabaseEnvCopyRequest{Key: "NOPE"}},
	} {
		rr := doAPIReq(srv, http.MethodPost, tc.path, token, tc.body)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("%s wrong key: got %d %s, want 404", tc.path, rr.Code, rr.Body.String())
		}
	}
	logsBefore, _ := st.ListAuditLogs(ctx, store.AuditFilter{Event: "secret_copy", Limit: 50})
	if len(logsBefore) != 0 {
		t.Fatalf("wrong key must not write secret_copy audit entry, got %+v", logsBefore)
	}

	// Valid copy calls return exact value with no-store header and record secret_copy audit entries.
	rr := doAPIReq(srv, http.MethodPost, "/api/apps/"+app.ID+"/env/copy", token, EnvCopyRequest{Key: "AKEY", Scope: "runtime"})
	if rr.Code != http.StatusOK || rr.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rr.Body.String(), appSecret) {
		t.Fatalf("app copy failed: %d cc=%q body=%s", rr.Code, rr.Header().Get("Cache-Control"), rr.Body.String())
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/projects/"+p.ID+"/env/copy", token, EnvCopyRequest{Key: "PKEY", Scope: "runtime"})
	if rr.Code != http.StatusOK || rr.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rr.Body.String(), projSecret) {
		t.Fatalf("project copy failed: %d cc=%q body=%s", rr.Code, rr.Header().Get("Cache-Control"), rr.Body.String())
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/databases/"+db.ID+"/copy", token, DatabaseCopyRequest{Field: "password"})
	if rr.Code != http.StatusOK || rr.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rr.Body.String(), dbPass) {
		t.Fatalf("db password copy failed: %d cc=%q body=%s", rr.Code, rr.Header().Get("Cache-Control"), rr.Body.String())
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/databases/"+db.ID+"/env/copy", token, DatabaseEnvCopyRequest{Key: "DB_EXTRA"})
	if rr.Code != http.StatusOK || rr.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rr.Body.String(), dbEnvSecret) {
		t.Fatalf("db env copy failed: %d cc=%q body=%s", rr.Code, rr.Header().Get("Cache-Control"), rr.Body.String())
	}

	logsAfter, _ := st.ListAuditLogs(ctx, store.AuditFilter{Event: "secret_copy", Limit: 50})
	if len(logsAfter) != 4 {
		t.Fatalf("expected 4 secret_copy audit entries, got %d: %+v", len(logsAfter), logsAfter)
	}
	rawAudit, _ := json.Marshal(logsAfter)
	for _, secret := range []string{appSecret, projSecret, dbPass, dbEnvSecret} {
		if strings.Contains(string(rawAudit), secret) {
			t.Fatalf("audit row leaked secret value: %s", string(rawAudit))
		}
	}
}
