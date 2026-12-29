package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"dermaga/internal/store"
)

func TestProjectsAPI_PRJ1_to_PRJ5(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	ctx := context.Background()

	// Auth required on all project routes.
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/projects"},
		{"POST", "/api/projects"},
		{"GET", "/api/projects/prj_default"},
		{"PATCH", "/api/projects/prj_default"},
		{"DELETE", "/api/projects/prj_default"},
		{"POST", "/api/apps/app_1/move"},
	} {
		rr := doAPIReq(srv, tc.method, tc.path, "", nil)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without auth = %d, want 401", tc.method, tc.path, rr.Code)
		}
	}

	// PRJ-1: Default exists on fresh install.
	rr := doAPIReq(srv, "GET", "/api/projects", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/projects = %d: %s", rr.Code, rr.Body.String())
	}
	var list ProjectsListResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Projects) != 1 || list.Projects[0].ID != store.DefaultProjectID || !list.Projects[0].IsDefault {
		t.Fatalf("initial projects = %+v, want [Default]", list.Projects)
	}

	// PRJ-3: Create project + duplicate name rejected with 409.
	rr = doAPIReq(srv, "POST", "/api/projects", token, CreateProjectRequest{Name: "Umimaclean", Description: "Thesis"})
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /api/projects = %d: %s", rr.Code, rr.Body.String())
	}
	var created ProjectSummary
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	rr = doAPIReq(srv, "POST", "/api/projects", token, CreateProjectRequest{Name: "Umimaclean"})
	if rr.Code != http.StatusConflict {
		t.Fatalf("duplicate POST /api/projects = %d, want 409", rr.Code)
	}

	// Create app in Default (no project_id) and move to Umimaclean (PRJ-5).
	_ = st.CreateApp(ctx, &store.App{ID: "app_1", Name: "web", RepoOwner: "octo", RepoName: "portfolio", Port: 8080, HealthType: "none"})
	fh.Commands = nil
	rr = doAPIReq(srv, "POST", "/api/apps/app_1/move", token, MoveAppRequest{ProjectID: created.ID})
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/apps/app_1/move = %d: %s", rr.Code, rr.Body.String())
	}
	if len(fh.Commands) != 0 {
		t.Fatalf("moving app must not run host commands, got %v", fh.Commands)
	}

	// GET /api/projects/{id} shows the moved app.
	rr = doAPIReq(srv, "GET", "/api/projects/"+created.ID, token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/projects/%s = %d: %s", created.ID, rr.Code, rr.Body.String())
	}
	var detail ProjectDetailResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Apps) != 1 || detail.Apps[0].ID != "app_1" || detail.Apps[0].ProjectID != created.ID {
		t.Fatalf("project detail apps = %+v", detail.Apps)
	}

	// PRJ-4: Delete non-empty project refused (409); Default refused (409).
	rr = doAPIReq(srv, "DELETE", "/api/projects/"+created.ID, token, DeleteProjectRequest{ConfirmName: "Umimaclean"})
	if rr.Code != http.StatusConflict {
		t.Fatalf("DELETE non-empty project = %d, want 409", rr.Code)
	}
	rr = doAPIReq(srv, "DELETE", "/api/projects/"+store.DefaultProjectID, token, DeleteProjectRequest{ConfirmName: "Default"})
	if rr.Code != http.StatusConflict {
		t.Fatalf("DELETE Default = %d, want 409", rr.Code)
	}

	// PRJ-3: Rename Default.
	rr = doAPIReq(srv, "PATCH", "/api/projects/"+store.DefaultProjectID, token, UpdateProjectRequest{Name: "General", Description: "Main"})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH Default = %d: %s", rr.Code, rr.Body.String())
	}

	// Move back to Default, then delete empty Umimaclean (wrong confirm -> 400, right confirm -> 200).
	rr = doAPIReq(srv, "POST", "/api/apps/app_1/move", token, MoveAppRequest{ProjectID: store.DefaultProjectID})
	if rr.Code != http.StatusOK {
		t.Fatalf("move back = %d: %s", rr.Code, rr.Body.String())
	}
	rr = doAPIReq(srv, "DELETE", "/api/projects/"+created.ID, token, DeleteProjectRequest{ConfirmName: "wrong"})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("DELETE wrong confirm = %d, want 400", rr.Code)
	}
	rr = doAPIReq(srv, "DELETE", "/api/projects/"+created.ID, token, DeleteProjectRequest{ConfirmName: "Umimaclean"})
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE empty project = %d: %s", rr.Code, rr.Body.String())
	}
}

// The panel can ask for what the store and the engine refuse: a connection between projects, and a name
// that the other project has. A project that still shares its network says with whom.
func TestProjectNetworkAPI_NET1(t *testing.T) {
	srv, st, _, token, _ := setupDatabaseServer(t)
	ctx := context.Background()
	for _, p := range []string{"shop", "blog"} {
		if err := st.CreateProject(ctx, &store.Project{ID: "prj_" + p, Name: p}); err != nil {
			t.Fatal(err)
		}
	}
	db := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: "prj_shop", Name: "db"})
	other := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: "prj_blog", Name: "db"})
	if other.Database.Name != "db" || other.Host != "db-db-2" {
		t.Errorf("a second db: %s at %s", other.Database.Name, other.Host)
	}
	shop, _ := st.ProjectEnvironmentID(ctx, "prj_shop")
	blog, _ := st.ProjectEnvironmentID(ctx, "prj_blog")
	for _, a := range []*store.App{{ID: "a_web", Name: "web", EnvironmentID: shop}, {ID: "a_other", Name: "web", UnitName: "web-2", EnvironmentID: blog}, {ID: "a_cart", Name: "cart", EnvironmentID: shop}} {
		a.Port, a.HealthType = 80, "none"
		if err := st.CreateApp(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	rr := doAPIReq(srv, "POST", "/api/apps/a_cart/databases", token, LinkDatabaseRequest{DatabaseID: other.Database.ID})
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "each project has its own network") {
		t.Errorf("a database of another project: %d %s", rr.Code, rr.Body)
	}
	rr = doAPIReq(srv, "PUT", "/api/apps/a_cart/env", token, UpdateAppEnvRequest{Env: []EnvVarInput{{Key: "X", Runtime: true, Reference: &EnvReferenceInput{TargetKind: "app", TargetID: "a_other", Field: "address"}}}})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "each project has its own network") {
		t.Errorf("a variable that refers to another project: %d %s", rr.Code, rr.Body)
	}

	rr = doAPIReq(srv, "POST", "/api/apps/a_web/move", token, MoveAppRequest{ProjectID: "prj_blog"})
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "blog already has a part that is called web") {
		t.Errorf("a taken name: %d %s", rr.Code, rr.Body)
	}
	if err := st.LinkDatabase(ctx, "a_cart", db.Database.ID); err != nil {
		t.Fatal(err)
	}
	rr = doAPIReq(srv, "POST", "/api/apps/a_cart/move", token, MoveAppRequest{ProjectID: "prj_blog"})
	if resp := parse[MoveAppResponse](t, rr.Body.Bytes()); rr.Code != http.StatusOK || resp.ConnectionsLost != "db" || resp.Deployment != nil {
		t.Errorf("move: %d %s", rr.Code, rr.Body)
	}

	get := func() ProjectNetworkInfo {
		return parse[ProjectDetailResponse](t, doAPIReq(srv, "GET", "/api/projects/prj_blog", token, nil).Body.Bytes()).Project.Network
	}
	if n := get(); !n.Own || len(n.Links) != 0 {
		t.Errorf("a new project: %+v", n)
	}
	link := store.NetworkLink{From: "web", FromProjectID: "prj_blog", FromProject: "blog", To: "db", ToProjectID: "prj_shop", ToProject: "shop", How: "the variable DB"}
	if err := st.SetProjectNetwork(ctx, "prj_blog", store.NetworkShared, &store.NetworkNote{Links: []store.NetworkLink{link}}); err != nil {
		t.Fatal(err)
	}
	if n := get(); n.Own || len(n.Links) != 1 || n.Links[0] != NetworkLinkInfo(link) {
		t.Errorf("a shared project: %+v", n)
	}
	if rr := doAPIReq(srv, "POST", "/api/projects/prj_blog/network", "", nil); rr.Code != http.StatusUnauthorized {
		t.Errorf("without signing in: %d", rr.Code)
	}
	if rr := doAPIReq(srv, "POST", "/api/projects/prj_blog/network", token, nil); rr.Code != http.StatusAccepted || !parse[ProjectNetworkInfo](t, rr.Body.Bytes()).Checking {
		t.Errorf("look again: %d %s", rr.Code, rr.Body)
	}
}
