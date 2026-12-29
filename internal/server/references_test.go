package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"dermaga/internal/store"
)

// APP-13: Insert reference lists the project's other services; a reference is saved without a value,
// listed with its target, revealed only through Reveal (audited), and its target cannot be deleted.
func TestEnvReferencesAPI_APP13(t *testing.T) {
	srv, st, _, token, _ := setupDatabaseServer(t)
	ctx := context.Background()
	db := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "db"})
	for _, a := range []*store.App{
		{ID: "app_shop", Name: "shop", Port: 3333, HealthType: "none"},
		{ID: "app_osrm", Name: "osrm", Port: 5000, HealthType: "none", InternalOnly: true},
		{ID: "app_old", Name: "dg-old", Port: 80, HealthType: "none"},
	} {
		if err := st.CreateApp(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CreateProject(ctx, &store.Project{ID: "prj_other", Name: "other"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateApp(ctx, &store.App{ID: "app_far", Name: "far", Port: 80, HealthType: "none", EnvironmentID: "env_other"}); err != nil {
		t.Fatal(err)
	}

	if rr := doAPIReq(srv, http.MethodGet, "/api/apps/app_shop/reference-options", "", nil); rr.Code != http.StatusUnauthorized {
		t.Errorf("options without a session: %d", rr.Code)
	}
	rr := doAPIReq(srv, http.MethodGet, "/api/apps/app_shop/reference-options", token, nil)
	opts := decode[ReferenceOptionsResponse](t, rr.Body.Bytes())
	byName := map[string]ReferenceTarget{}
	for _, o := range opts.Targets {
		byName[o.Name] = o
	}
	if _, self := byName["shop"]; self || len(byName["db"].Fields) != 6 || len(byName["osrm"].Fields) != 3 ||
		byName["dg-old"].Problem == "" || len(byName["dg-old"].Fields) != 0 ||
		byName["db"].Port != 5432 || byName["osrm"].Port == 0 {
		t.Errorf("options: %+v", opts.Targets)
	}
	if _, far := byName["far"]; far {
		t.Error("a service of another project is offered")
	}

	put := func(env ...EnvVarInput) *strings.Builder {
		rr := doAPIReq(srv, http.MethodPut, "/api/apps/app_shop/env", token, UpdateAppEnvRequest{Env: env})
		var b strings.Builder
		b.WriteString(rr.Result().Status + " " + rr.Body.String())
		return &b
	}
	ref := func(key, kind, id, field string) EnvVarInput {
		return EnvVarInput{Key: key, Runtime: true, Reference: &EnvReferenceInput{TargetKind: kind, TargetID: id, Field: field}}
	}
	for name, bad := range map[string]EnvVarInput{
		"another project": ref("X", "app", "app_far", "address"),
		"unknown field":   ref("X", "database", db.Database.ID, "secret"),
		"no address":      ref("X", "app", "app_old", "address"),
		"itself":          ref("X", "app", "app_shop", "port"),
		"build time":      {Key: "X", Runtime: true, BuildTime: true, Reference: &EnvReferenceInput{TargetKind: "database", TargetID: db.Database.ID, Field: "host"}},
	} {
		if got := put(bad).String(); !strings.HasPrefix(got, "400") {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := put(EnvVarInput{Key: "DB_HOST", Value: "x", Runtime: true}, ref("DB_HOST", "database", db.Database.ID, "host")).String(); !strings.HasPrefix(got, "400") {
		t.Errorf("typed and referenced at once: %s", got)
	}

	got := put(EnvVarInput{Key: "KEY", Value: "v", Runtime: true},
		ref("DB_PASSWORD", "database", db.Database.ID, "password"),
		ref("OSRM_URL", "app", "app_osrm", "address")).String()
	if !strings.HasPrefix(got, "200") {
		t.Fatalf("save: %s", got)
	}
	d := decode[AppDetailResponse](t, doAPIReq(srv, http.MethodGet, "/api/apps/app_shop", token, nil).Body.Bytes())
	var refs []string
	for _, v := range d.Env {
		if v.Reference != nil {
			refs = append(refs, v.Key+"="+v.Reference.TargetName+"·"+v.Reference.Field)
		}
	}
	if strings.Join(refs, ",") != "DB_PASSWORD=db·password,OSRM_URL=osrm·address" {
		t.Errorf("listed references %v", refs)
	}

	cred := decode[RevealDatabaseResponse](t, doAPIReq(srv, http.MethodPost, "/api/databases/"+db.Database.ID+"/reveal", token, nil).Body.Bytes())
	if strings.Contains(doAPIReq(srv, http.MethodGet, "/api/apps/app_shop", token, nil).Body.String(), cred.Password) {
		t.Error("the referenced password is in the app detail")
	}
	rv := decode[EnvRevealResponse](t, doAPIReq(srv, http.MethodPost, "/api/apps/app_shop/env/reveal", token, EnvRevealRequest{Key: "DB_PASSWORD"}).Body.Bytes())
	if rv.Value != cred.Password {
		t.Error("Reveal does not show the referenced password")
	}
	logs, _ := st.ListAuditLogs(ctx, store.AuditFilter{Limit: 20})
	if !strings.Contains(logs[0].Description, "DB_PASSWORD") || strings.Contains(logs[0].Description, cred.Password) {
		t.Errorf("reveal audit: %q", logs[0].Description)
	}

	// A referenced service cannot be deleted; the refusal names who refers to it.
	rr = doAPIReq(srv, http.MethodDelete, "/api/apps/app_osrm", token, DeleteAppRequest{ConfirmName: "osrm"})
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "shop") {
		t.Errorf("delete referenced app: %d %s", rr.Code, rr.Body)
	}
	rr = doAPIReq(srv, http.MethodDelete, "/api/databases/"+db.Database.ID, token, DeleteDatabaseRequest{ConfirmName: "db"})
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "shop") {
		t.Errorf("delete referenced database: %d %s", rr.Code, rr.Body)
	}
}
