package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"

	"dermaga/internal/store"
)

func imageAppRequest(name string) CreateAppRequest {
	digest := "sha256:" + hex.EncodeToString(sha256.New().Sum([]byte(name))[:32])
	return CreateAppRequest{Name: name, SourceType: store.SourceTypeImage, ImageRef: "ghcr.io/org/" + name + ":1",
		ImageDigest: digest, Port: 5000, HealthType: "none"}
}

func getAppDetail(t *testing.T, srv *Server, token, id string) AppDetailResponse {
	t.Helper()
	rr := doAPIReq(srv, http.MethodGet, "/api/apps/"+id, token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET app: %d %s", rr.Code, rr.Body)
	}
	return decode[AppDetailResponse](t, rr.Body.Bytes())
}

// NET-3: names that would collide with another container's DNS name are refused for new apps.
func TestCreateAppRefusesAliasNames_NET3(t *testing.T) {
	srv, _, _, token := setupAppsTestServer(t)
	for _, n := range []string{"hook-relay", "traefik", "pebble", "db-main", "app-x", "vol-x", "dg-x"} {
		req := imageAppRequest(n)
		req.Domain = n + ".example.test"
		rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, req)
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"name":`) {
			t.Errorf("%s: %d %s, want 400 on name", n, rr.Code, rr.Body)
		}
	}
}

// NET-2, NET-1, APP-12: an internal-only app is created without a domain, with a start command, and shows
// its internal address; a public app still needs a domain; an unparseable command is refused.
func TestCreateInternalOnlyAppWithCommand_NET2_NET1_APP12(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)

	bad := imageAppRequest("osrm")
	bad.InternalOnly, bad.Domain = true, "osrm.example.test"
	if rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, bad); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"domain":`) {
		t.Errorf("internal-only with a domain: %d %s", rr.Code, rr.Body)
	}
	public := imageAppRequest("osrm")
	if rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, public); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"domain":`) {
		t.Errorf("public without a domain: %d %s", rr.Code, rr.Body)
	}
	quote := imageAppRequest("osrm")
	quote.InternalOnly, quote.Command = true, `osrm-routed "unclosed`
	if rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, quote); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"command":`) {
		t.Errorf("unclosed quote: %d %s", rr.Code, rr.Body)
	}

	req := imageAppRequest("osrm")
	req.InternalOnly, req.Command = true, "osrm-routed --algorithm ch /data/bandung-raya.osrm"
	rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create internal-only: %d %s", rr.Code, rr.Body)
	}
	created := decode[CreateAppResponse](t, rr.Body.Bytes())
	d := getAppDetail(t, srv, token, created.App.ID)
	if !d.InternalOnly || d.Command != req.Command || d.InternalAddress != "http://osrm:5000" || d.AliasProblem != "" || d.PrimaryDomain != "" {
		t.Errorf("detail: internal %v command %q address %q problem %q domain %q", d.InternalOnly, d.Command, d.InternalAddress, d.AliasProblem, d.PrimaryDomain)
	}
	if doms, _ := st.ListDomainsByApp(context.Background(), created.App.ID); len(doms) != 0 {
		t.Errorf("internal-only app has domains %v", doms)
	}
	// Routing changes have nothing to act on (NET-2).
	rr = doAPIReq(srv, http.MethodPut, "/api/apps/"+created.App.ID+"/domains", token, UpdateDomainsRequest{Domains: []DomainInput{{Domain: "osrm.example.test", Role: "primary"}}})
	if rr.Code != http.StatusConflict {
		t.Errorf("domains on an internal-only app: %d %s", rr.Code, rr.Body)
	}

	// APP-12 in settings: omitted keeps it, a bad line is refused, "" returns to the image default.
	patch := UpdateAppSettingsRequest{Port: 5000, HealthType: "none"}
	if rr := doAPIReq(srv, http.MethodPatch, "/api/apps/"+created.App.ID, token, patch); rr.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rr.Code, rr.Body)
	}
	if d := getAppDetail(t, srv, token, created.App.ID); d.Command != req.Command {
		t.Errorf("omitted command changed it to %q", d.Command)
	}
	trailing := `osrm-routed \`
	patch.Command = &trailing
	if rr := doAPIReq(srv, http.MethodPatch, "/api/apps/"+created.App.ID, token, patch); rr.Code != http.StatusBadRequest {
		t.Errorf("trailing backslash: %d %s", rr.Code, rr.Body)
	}
	empty := "  "
	patch.Command = &empty
	if rr := doAPIReq(srv, http.MethodPatch, "/api/apps/"+created.App.ID, token, patch); rr.Code != http.StatusOK {
		t.Fatalf("PATCH empty command: %d %s", rr.Code, rr.Body)
	}
	if app, _ := st.GetApp(context.Background(), created.App.ID); app.Command != nil {
		t.Errorf("empty command stored as %q, want the image default (nil)", *app.Command)
	}
}

// NET-1, NET-3: an existing app whose name collides keeps working without an alias, and says why.
func TestExistingCollidingNameShowsAliasProblem_NET3(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	app := &store.App{ID: "app_old", Name: "dg-old", SourceType: store.SourceTypeImage, ImageRef: "x", Port: 80, HealthType: "none"}
	if err := st.CreateApp(context.Background(), app); err != nil {
		t.Fatal(err)
	}
	d := getAppDetail(t, srv, token, app.ID)
	if d.InternalAddress != "" || !strings.Contains(d.AliasProblem, `"dg-"`) {
		t.Errorf("address %q problem %q", d.InternalAddress, d.AliasProblem)
	}
}

// NET-2: switching to internal only needs the typed name and removes the domains; switching back needs a domain.
func TestSwitchInternalOnly_NET2(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	req := imageAppRequest("site")
	req.Domain = "site.example.test"
	rr := doAPIReq(srv, http.MethodPost, "/api/apps", token, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rr.Code, rr.Body)
	}
	id := decode[CreateAppResponse](t, rr.Body.Bytes()).App.ID
	path := "/api/apps/" + id + "/network"

	if rr := doAPIReq(srv, http.MethodPut, path, "", UpdateNetworkRequest{InternalOnly: true, ConfirmName: "site"}); rr.Code != http.StatusUnauthorized {
		t.Errorf("no session: %d", rr.Code)
	}
	if rr := doAPIReq(srv, http.MethodPut, path, token, UpdateNetworkRequest{InternalOnly: true, ConfirmName: "stie"}); rr.Code != http.StatusBadRequest {
		t.Errorf("wrong confirmation: %d %s", rr.Code, rr.Body)
	}
	if rr := doAPIReq(srv, http.MethodPut, path, token, UpdateNetworkRequest{InternalOnly: true, ConfirmName: "site"}); rr.Code != http.StatusOK {
		t.Fatalf("to internal: %d %s", rr.Code, rr.Body)
	}
	if app, _ := st.GetApp(ctx, id); !app.InternalOnly {
		t.Error("not internal only after the switch")
	}
	if doms, _ := st.ListDomainsByApp(ctx, id); len(doms) != 0 {
		t.Errorf("domains kept: %v", doms)
	}
	if rr := doAPIReq(srv, http.MethodPut, path, token, UpdateNetworkRequest{}); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"domains":`) {
		t.Errorf("to public without a domain: %d %s", rr.Code, rr.Body)
	}
	rr = doAPIReq(srv, http.MethodPut, path, token, UpdateNetworkRequest{Domains: []DomainInput{{Domain: "site.example.test", Role: "primary"}}})
	if rr.Code != http.StatusOK {
		t.Fatalf("to public: %d %s", rr.Code, rr.Body)
	}
	if d := getAppDetail(t, srv, token, id); d.InternalOnly || d.PrimaryDomain != "site.example.test" {
		t.Errorf("after going public: internal %v domain %q", d.InternalOnly, d.PrimaryDomain)
	}
}

// VOL-8: an attachment can be read-only; the list says so.
func TestAttachReadOnlyVolume_VOL8(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	app := &store.App{ID: "app_web", Name: "site", SourceType: store.SourceTypeImage, ImageRef: "x", Port: 80, HealthType: "none"}
	if err := st.CreateApp(context.Background(), app); err != nil {
		t.Fatal(err)
	}
	rr := doAPIReq(srv, http.MethodPost, "/api/apps/app_web/volumes", token, AttachVolumeRequest{Name: "tiles", MountPath: "/app/public/tiles", ReadOnly: true})
	if rr.Code != http.StatusCreated || !decode[AppVolumeInfo](t, rr.Body.Bytes()).ReadOnly {
		t.Fatalf("attach read-only: %d %s", rr.Code, rr.Body)
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/apps/app_web/volumes", token, AttachVolumeRequest{Name: "uploads", MountPath: "/app/storage/uploads"})
	if rr.Code != http.StatusCreated {
		t.Fatalf("attach: %d %s", rr.Code, rr.Body)
	}
	list := decode[struct {
		Volumes []AppVolumeInfo `json:"volumes"`
	}](t, doAPIReq(srv, http.MethodGet, "/api/apps/app_web/volumes", token, nil).Body.Bytes())
	got := map[string]bool{}
	for _, v := range list.Volumes {
		got[v.VolumeName] = v.ReadOnly
	}
	if !got["tiles"] || got["uploads"] || len(got) != 2 {
		t.Errorf("read_only per volume = %v", got)
	}
}

// NET-3, NET-1: a new database cannot take a colliding name; its detail shows the internal address.
func TestDatabaseAliasNames_NET3_NET1(t *testing.T) {
	srv, _, _, token, _ := setupDatabaseServer(t)
	for _, n := range []string{"traefik", "app-main", "dg-x"} {
		rr := doAPIReq(srv, http.MethodPost, "/api/databases", token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: n})
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"name":`) {
			t.Errorf("%s: %d %s", n, rr.Code, rr.Body)
		}
	}
	d := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"})
	if d.InternalAddress != "main:5432" || d.AliasProblem != "" {
		t.Errorf("address %q problem %q", d.InternalAddress, d.AliasProblem)
	}
}
