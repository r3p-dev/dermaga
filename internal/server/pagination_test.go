package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"dermaga/internal/auth"
	"dermaga/internal/store"
)

func TestPagination_UI9_ValidationAndClamping(t *testing.T) {
	srv, _, _, token := setupAppsTestServer(t)

	for _, path := range []string{
		"/api/projects",
		"/api/volumes",
		"/api/auth/sessions",
		"/api/audit-logs",
		"/api/deployments",
		"/api/domains",
	} {
		// Auth required
		if rr := doAPIReq(srv, http.MethodGet, path, "", nil); rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s without auth: got %d, want 401", path, rr.Code)
		}

		// Clamp limit > 100 to 100
		rr := doAPIReq(srv, http.MethodGet, path+"?limit=500&offset=0", token, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s?limit=500: got %d (%s)", path, rr.Code, rr.Body.String())
		}
		var meta struct {
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
			Total  int `json:"total"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &meta); err != nil {
			t.Fatalf("%s invalid json: %v", path, err)
		}
		if meta.Limit != 100 {
			t.Fatalf("%s?limit=500: got effective limit %d, want 100", path, meta.Limit)
		}

		// Invalid values -> 400
		for _, q := range []string{"?limit=abc", "?limit=0", "?limit=-5", "?offset=xyz", "?offset=-1"} {
			bad := doAPIReq(srv, http.MethodGet, path+q, token, nil)
			if bad.Code != http.StatusBadRequest {
				t.Fatalf("%s%s: got %d, want 400 (%s)", path, q, bad.Code, bad.Body.String())
			}
		}
	}
}

func TestPagination_UI9_ProjectsAndVolumesAllFlag(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	for i := 0; i < 30; i++ {
		if err := st.CreateProject(ctx, &store.Project{ID: fmt.Sprintf("prj_%02d", i), Name: fmt.Sprintf("proj-%02d", i)}); err != nil {
			t.Fatalf("create project %d: %v", i, err)
		}
		if err := st.CreateVolume(ctx, &store.Volume{ID: fmt.Sprintf("vol_%02d", i), Name: fmt.Sprintf("vol-%02d", i)}); err != nil {
			t.Fatalf("create volume %d: %v", i, err)
		}
	}

	rr := doAPIReq(srv, http.MethodGet, "/api/projects", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/projects: %d %s", rr.Code, rr.Body.String())
	}
	var prjPage ProjectsListResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &prjPage); err != nil {
		t.Fatal(err)
	}
	if prjPage.Limit != 25 || len(prjPage.Projects) != 25 || prjPage.Total != 31 {
		t.Fatalf("projects default page: limit=%d len=%d total=%d, want 25/25/31", prjPage.Limit, len(prjPage.Projects), prjPage.Total)
	}
	if !prjPage.Projects[0].IsDefault {
		t.Fatalf("expected Default project first, got %s", prjPage.Projects[0].Name)
	}

	rrAll := doAPIReq(srv, http.MethodGet, "/api/projects?all=true", token, nil)
	var prjAll ProjectsListResponse
	if err := json.Unmarshal(rrAll.Body.Bytes(), &prjAll); err != nil {
		t.Fatal(err)
	}
	if len(prjAll.Projects) != 31 || prjAll.Total != 31 {
		t.Fatalf("projects ?all=true: len=%d total=%d, want 31/31", len(prjAll.Projects), prjAll.Total)
	}

	vrr := doAPIReq(srv, http.MethodGet, "/api/volumes?all=true", token, nil)
	var volAll VolumesListResponse
	if err := json.Unmarshal(vrr.Body.Bytes(), &volAll); err != nil {
		t.Fatal(err)
	}
	if len(volAll.Volumes) != 30 || volAll.Total != 30 {
		t.Fatalf("volumes ?all=true: len=%d total=%d, want 30/30", len(volAll.Volumes), volAll.Total)
	}
}

func TestPagination_UI9_SessionsFiltersExpiredBeforeCounting(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	now := time.Now().UTC()

	if err := st.CreateSession(ctx, "exp_by_expiry", "admin", now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, "exp_by_abs", "admin", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE sessions SET created_at = ? WHERE id = ?`, now.Add(-auth.AbsoluteTimeout-time.Hour).Format(time.RFC3339), "exp_by_abs"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := st.CreateSession(ctx, fmt.Sprintf("valid_%d", i), "admin", now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}

	// Expected valid total: 1 (token) + 3 = 4.
	rr := doAPIReq(srv, http.MethodGet, "/api/auth/sessions?limit=2&offset=0", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/sessions: %d %s", rr.Code, rr.Body.String())
	}
	var resp ActiveSessionsResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Total != 4 || resp.Limit != 2 || len(resp.Sessions) != 2 {
		t.Fatalf("sessions page: total=%d limit=%d len=%d, want 4/2/2", resp.Total, resp.Limit, len(resp.Sessions))
	}
}

func TestPagination_UI9_GlobalDeploymentsAndDomains(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	healthPath := "/health"
	app := &store.App{
		ID:         "app_global_1",
		Name:       "web-global",
		RepoOwner:  "acme",
		RepoName:   "web",
		Branch:     "main",
		Port:       3000,
		HealthType: "http",
		HealthPath: &healthPath,
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	dep := &store.Deployment{
		ID:            "dep_global_1",
		AppID:         app.ID,
		ReleaseNumber: 1,
		Status:        "active",
		Trigger:       "manual",
		CommitHash:    "abc1234",
		CommitMessage: "initial",
		BuildLogs:     "SECRET_BUILD_LOG",
		StartupLogs:   "SECRET_STARTUP_LOG",
	}
	if err := st.CreateDeployment(ctx, dep); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceDomains(ctx, app.ID, []store.Domain{{ID: "dom_1", AppID: app.ID, Domain: "web.example.test", IsPrimary: true}}); err != nil {
		t.Fatal(err)
	}

	drr := doAPIReq(srv, http.MethodGet, "/api/deployments?limit=10&offset=0", token, nil)
	if drr.Code != http.StatusOK {
		t.Fatalf("GET /api/deployments: %d %s", drr.Code, drr.Body.String())
	}
	var dresp GlobalDeploymentsResponse
	if err := json.Unmarshal(drr.Body.Bytes(), &dresp); err != nil {
		t.Fatal(err)
	}
	if dresp.Total != 1 || len(dresp.Deployments) != 1 {
		t.Fatalf("deployments: total=%d len=%d, want 1/1", dresp.Total, len(dresp.Deployments))
	}
	// Global deployments: must omit build_logs and startup_logs keys.
	var rawDep map[string]any
	if err := json.Unmarshal(drr.Body.Bytes(), &rawDep); err != nil {
		t.Fatal(err)
	}
	if list, ok := rawDep["deployments"].([]any); ok && len(list) > 0 {
		first := list[0].(map[string]any)
		if _, has := first["build_logs"]; has {
			t.Fatalf("GET /api/deployments leaked build_logs")
		}
		if _, has := first["startup_logs"]; has {
			t.Fatalf("GET /api/deployments leaked startup_logs")
		}
	}

	domRR := doAPIReq(srv, http.MethodGet, "/api/domains?limit=10&offset=0", token, nil)
	if domRR.Code != http.StatusOK {
		t.Fatalf("GET /api/domains: %d %s", domRR.Code, domRR.Body.String())
	}
	var domResp GlobalDomainsResponse
	if err := json.Unmarshal(domRR.Body.Bytes(), &domResp); err != nil {
		t.Fatal(err)
	}
	if domResp.Total != 1 || len(domResp.Domains) != 1 {
		t.Fatalf("domains: total=%d len=%d, want 1/1", domResp.Total, len(domResp.Domains))
	}
	var rawDom map[string]any
	if err := json.Unmarshal(domRR.Body.Bytes(), &rawDom); err != nil {
		t.Fatal(err)
	}
	if list, ok := rawDom["domains"].([]any); ok && len(list) > 0 {
		if _, has := list[0].(map[string]any)["dns"]; has {
			t.Fatalf("GET /api/domains must not include live DNS lookup")
		}
	}
}
