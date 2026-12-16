package server

import (
	"context"
	"encoding/json"
	"net/http"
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
