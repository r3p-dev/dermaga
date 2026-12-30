package server

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"testing"

	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

type hookedRoundTripper struct {
	base   http.RoundTripper
	called bool
	onCall func()
}

func (h *hookedRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if !h.called && h.onCall != nil {
		h.called = true
		h.onCall()
	}
	return h.base.RoundTrip(req)
}

func TestUpdateAppSettings_DoesNotOverwriteEnv(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	oldEnv, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"KEY": "old"})
	app := &store.App{
		ID:           "app_patch_race",
		Name:         "patch-race",
		SourceType:   store.SourceTypeImage,
		ImageRef:     "docker.io/library/nginx:1.27",
		ImageDigest:  "sha256:1111111111111111111111111111111111111111111111111111111111111111",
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

	// Fire an env save RIGHT INSIDE handleUpdateAppSettings — after GetApp loaded the app and
	// before UpdateAppSettings writes it back.
	reg := &fakeRegistry{arch: runtime.GOARCH, major: "18", build: "1"}
	srv.cfg.Registry = deploy.NewRegistryClientWithTransport(&hookedRoundTripper{
		base: reg,
		onCall: func() {
			newEnv, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"KEY": "new"})
			if _, err := st.SaveAppEnvTx(ctx, app.ID, nil, func(_, curBT string, curRefs []store.EnvReference) (string, string, []store.EnvReference, error) {
				return newEnv, curBT, curRefs, nil
			}); err != nil {
				t.Errorf("concurrent env save inside PATCH failed: %v", err)
			}
		},
	})

	rr := doAPIReq(srv, http.MethodPatch, "/api/apps/"+app.ID, token, UpdateAppSettingsRequest{
		ImageRef:    "docker.io/library/nginx:1.28",
		Port:        4001,
		HealthType:  "none",
		MemoryLimit: "512m",
		CPULimit:    "1.0",
		PidsLimit:   128,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH settings: %d %s", rr.Code, rr.Body.String())
	}
	after, _ := st.GetApp(ctx, app.ID)
	got, _ := deploy.OpenEnvMap(srv.cfg.MasterKey, "env_encrypted", after.EnvEncrypted)
	if got["KEY"] != "new" {
		t.Fatalf("PATCH settings overwrote concurrent env save! got KEY=%q, want new", got["KEY"])
	}
	if after.Port != 4001 {
		t.Fatalf("PATCH settings did not update port: got %d, want 4001", after.Port)
	}
}

func TestCheckImageDigest_DoesNotOverwriteEnv(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	oldEnv, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"KEY": "old"})
	app := &store.App{
		ID:           "app_digest_race",
		Name:         "digest-race",
		SourceType:   store.SourceTypeImage,
		ImageRef:     "docker.io/library/nginx:1.27",
		ImageDigest:  "sha256:1111111111111111111111111111111111111111111111111111111111111111",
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

	reg := &fakeRegistry{arch: runtime.GOARCH, major: "18", build: "2"}
	srv.cfg.Registry = deploy.NewRegistryClientWithTransport(&hookedRoundTripper{
		base: reg,
		onCall: func() {
			newEnv, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"KEY": "new"})
			if _, err := st.SaveAppEnvTx(ctx, app.ID, nil, func(_, curBT string, curRefs []store.EnvReference) (string, string, []store.EnvReference, error) {
				return newEnv, curBT, curRefs, nil
			}); err != nil {
				t.Errorf("concurrent env save inside image/check failed: %v", err)
			}
		},
	})

	rr := doAPIReq(srv, http.MethodPost, "/api/apps/"+app.ID+"/image/check", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST image/check: %d %s", rr.Code, rr.Body.String())
	}
	after, _ := st.GetApp(ctx, app.ID)
	got, _ := deploy.OpenEnvMap(srv.cfg.MasterKey, "env_encrypted", after.EnvEncrypted)
	if got["KEY"] != "new" {
		t.Fatalf("image/check overwrote concurrent env save! got KEY=%q, want new", got["KEY"])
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

	// Missing version on PUT and DELETE must return 400.
	rr = doAPIReq(srv, http.MethodPut, "/api/projects/"+p.ID+"/env", token, map[string]any{
		"mode":      "replace",
		"variables": []ProjectEnvVarInput{{Key: "NO_VER", Value: "1", Runtime: true}},
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for PUT without version, got %d %s", rr.Code, rr.Body.String())
	}
	rr = doAPIReq(srv, http.MethodDelete, "/api/projects/"+p.ID+"/env/NO_VER", token, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for DELETE without version, got %d %s", rr.Code, rr.Body.String())
	}

	// Project with no apps must serialize shared_with as [] (never null).
	emptyProj := &store.Project{ID: "prj_empty_sw", Name: "empty-sw"}
	if err := st.CreateProject(ctx, emptyProj); err != nil {
		t.Fatal(err)
	}
	zero := 0
	rr = doAPIReq(srv, http.MethodPut, "/api/projects/"+emptyProj.ID+"/env", token, UpdateProjectEnvRequest{
		Version:   zero,
		Mode:      "replace",
		Variables: []ProjectEnvVarInput{{Key: "ONLY", Value: "1", Runtime: true}},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT emptyProj env: %d %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"shared_with":[]`) {
		t.Fatalf("expected shared_with:[] for project without apps, got %s", rr.Body.String())
	}
	var emptyResp UpdateProjectEnvResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &emptyResp)
	if emptyResp.UpdatedAt == "" {
		t.Fatalf("expected response-level updated_at to be populated: %s", rr.Body.String())
	}

	// Unknown keep_value key returns 400.
	rr = doAPIReq(srv, http.MethodPut, "/api/projects/"+p.ID+"/env", token, UpdateProjectEnvRequest{
		Version: zero,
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
		Version: zero,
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
		Version:   zero,
		Mode:      "merge",
		Variables: []ProjectEnvVarInput{{Key: "EXTRA", Value: "1", Runtime: true}},
	})
	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 on stale version, got %d %s", rr.Code, rr.Body.String())
	}

	// Merge adds EXTRA without dropping TZ or LOG_LEVEL (version 1 -> 2).
	one := 1
	rr = doAPIReq(srv, http.MethodPut, "/api/projects/"+p.ID+"/env", token, UpdateProjectEnvRequest{
		Version:   one,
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

	// Verify keep_value preserves DISTINCT runtime and build_time values for the same key.
	distinctRT, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"BOTH": "rt-val-111"})
	distinctBT, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "build_env_encrypted", map[string]string{"BOTH": "bt-val-222"})
	vDistinct, err := st.SaveAppEnvTx(ctx, app.ID, nil, func(_, _ string, refs []store.EnvReference) (string, string, []store.EnvReference, error) {
		return distinctRT, distinctBT, refs, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rr = doAPIReq(srv, http.MethodPut, "/api/apps/"+app.ID+"/env", token, UpdateAppEnvRequest{
		Version: &vDistinct,
		Mode:    "replace",
		Env:     []EnvVarInput{{Key: "BOTH", KeepValue: true, Runtime: true, BuildTime: true}},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("keep_value replace BOTH: %d %s", rr.Code, rr.Body.String())
	}
	afterBoth, _ := st.GetApp(ctx, app.ID)
	gotRT, _ := deploy.OpenEnvMap(srv.cfg.MasterKey, "env_encrypted", afterBoth.EnvEncrypted)
	gotBT, _ := deploy.OpenEnvMap(srv.cfg.MasterKey, "build_env_encrypted", afterBoth.BuildEnvEncrypted)
	if gotRT["BOTH"] != "rt-val-111" || gotBT["BOTH"] != "bt-val-222" {
		t.Fatalf("keep_value did not preserve distinct runtime/build_time values: rt=%q bt=%q", gotRT["BOTH"], gotBT["BOTH"])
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
	rt1, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_env_encrypted", map[string]string{"SHARED": "s1", "ONLY_ONE": "secret-1", "APP_OWNED_LOST": "p1"})
	bt1, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_build_env_encrypted", map[string]string{})
	_, _ = st.SaveProjectEnvTx(ctx, p1.ID, nil, func(_ *store.ProjectEnvVersion) (string, string, error) { return rt1, bt1, nil })
	rt2, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_env_encrypted", map[string]string{"SHARED": "s2", "ONLY_TWO": "secret-2", "APP_OWNED_GAIN": "p2"})
	bt2, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "project_build_env_encrypted", map[string]string{})
	_, _ = st.SaveProjectEnvTx(ctx, p2.ID, nil, func(_ *store.ProjectEnvVersion) (string, string, error) { return rt2, bt2, nil })

	appRT, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"APP_OWNED_GAIN": "app-rt"})
	appBT, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "build_env_encrypted", map[string]string{"APP_OWNED_LOST": "app-bt"})
	app := &store.App{
		ID: "app_mv_diff", EnvironmentID: "env_mv1", Name: "mv-diff",
		RepoOwner: "octo", RepoName: "mv-diff", Branch: "main", Port: 3000,
		HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
		EnvEncrypted: appRT, BuildEnvEncrypted: appBT,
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
