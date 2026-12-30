package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dermaga/internal/auth"
	"dermaga/internal/deploy"
	"dermaga/internal/host"
	"dermaga/internal/store"
)

// fakeRegistry is an in-memory registry: any tag serves one multi-arch image the test can change.
type fakeRegistry struct {
	mu          sync.Mutex
	arch, major string
	build       string // changes the digest
	delay       time.Duration
}

func sha(b string) string { s := sha256.Sum256([]byte(b)); return "sha256:" + hex.EncodeToString(s[:]) }

func (f *fakeRegistry) set(fn func(*fakeRegistry)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeRegistry) documents() (index, manifest, config string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	config = fmt.Sprintf(`{"os":"linux","architecture":%q,"config":{"Env":["PG_MAJOR=%s","PGDATA=/var/lib/postgresql/%s/docker","B=%s"]}}`, f.arch, f.major, f.major, f.build)
	manifest = fmt.Sprintf(`{"config":{"digest":%q}}`, sha(config))
	index = fmt.Sprintf(`{"manifests":[{"digest":%q,"platform":{"os":"linux","architecture":%q}}]}`, sha(manifest), f.arch)
	return index, manifest, config
}

func (f *fakeRegistry) digest() string { i, _, _ := f.documents(); return sha(i) }

func (f *fakeRegistry) RoundTrip(r *http.Request) (*http.Response, error) {
	index, manifest, config := f.documents()
	f.mu.Lock()
	delay := f.delay
	f.mu.Unlock()
	time.Sleep(delay)
	body, ref := "", r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	header := http.Header{}
	switch {
	case ref == sha(manifest):
		body = manifest
	case ref == sha(config):
		body = config
	case strings.HasPrefix(ref, "sha256:") && ref != sha(index): // a built-in pin: serve it as asked
		body = index
		header.Set("Docker-Content-Digest", ref)
	default:
		body = index
	}
	return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func setupDatabaseServer(t *testing.T) (*Server, *store.Store, *host.FakeHost, string, *fakeRegistry) {
	t.Helper()
	srv, st, fh, token := setupAppsTestServer(t)
	reg := &fakeRegistry{arch: runtime.GOARCH, major: "18", build: "1"}
	srv.cfg.Registry = deploy.NewRegistryClientWithTransport(reg)
	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
		line := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(line, "volume exists "), strings.HasPrefix(line, "--user is-failed"):
			return nil, errors.New("exit status 1")
		case cmd == "df":
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		case strings.HasPrefix(line, "--user show "):
			return []byte("ActiveState=active\n"), nil
		}
		return []byte("ok"), nil
	}
	return srv, st, fh, token, reg
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decoding %s: %v", body, err)
	}
	return v
}

// waitIdle waits until a database's background work ended; gone=true when it was deleted.
func waitIdle(t *testing.T, srv *Server, token, id string) (d DatabaseDetailResponse, gone bool) {
	t.Helper()
	for range 600 {
		rr := doAPIReq(srv, http.MethodGet, "/api/databases/"+id, token, nil)
		if rr.Code == http.StatusNotFound {
			// The row goes first; its image and volume follow while the lock is still held.
			if srv.cfg.Deploy.DatabaseOperation(id) == "" {
				return d, true
			}
			time.Sleep(5 * time.Millisecond)
			continue
		}
		if d = decode[DatabaseDetailResponse](t, rr.Body.Bytes()); d.Database.Operation == "" {
			return d, false
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("database work did not finish")
	return d, false
}

func copyDB(t *testing.T, srv *Server, token, id, field string) string {
	t.Helper()
	rr := doAPIReq(srv, http.MethodPost, "/api/databases/"+id+"/copy", token, DatabaseCopyRequest{Field: field})
	v := decode[DatabaseCopyResponse](t, rr.Body.Bytes()).Value
	if rr.Code != http.StatusOK || v == "" {
		t.Fatalf("copy %s: %d %s", field, rr.Code, rr.Body)
	}
	return v
}

func createDB(t *testing.T, srv *Server, token string, req CreateDatabaseRequest) DatabaseDetailResponse {
	t.Helper()
	rr := doAPIReq(srv, http.MethodPost, "/api/databases", token, req)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("create: %d %s", rr.Code, rr.Body)
	}
	d, _ := waitIdle(t, srv, token, decode[DatabaseSummary](t, rr.Body.Bytes()).ID)
	if d.Database.LastError != "" {
		t.Fatalf("create failed: %s", d.Database.LastError)
	}
	return d
}

func TestDatabasesAPI_RoutesNeedASession_SEC10(t *testing.T) {
	srv, _, _, _, _ := setupDatabaseServer(t)
	for _, route := range []string{
		"GET /api/databases/options", "GET /api/databases", "POST /api/databases", "GET /api/databases/x", "PATCH /api/databases/x",
		"DELETE /api/databases/x", "POST /api/databases/x/start", "POST /api/databases/x/stop", "POST /api/databases/x/restart",
		"POST /api/databases/x/copy", "PUT /api/databases/x/env", "POST /api/databases/x/env/copy", "GET /api/databases/x/logs/stream",
		"GET /api/databases/x/logs/summary", "POST /api/databases/x/password", "POST /api/databases/x/raw-files", "POST /api/databases/x/put-back",
		"POST /api/databases/x/dump", "POST /api/databases/x/image/check", "POST /api/databases/x/image/apply",
		"GET /api/apps/x/databases", "POST /api/apps/x/databases", "DELETE /api/apps/x/databases/y",
	} {
		method, path, _ := strings.Cut(route, " ")
		if rr := doAPIReq(srv, method, path, "", nil); rr.Code != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", route, rr.Code)
		}
	}
	// GET never dumps: a link on another site must not start one
	if rr := doAPIReq(srv, http.MethodGet, "/api/databases/x/dump", "", nil); rr.Code != http.StatusNotFound {
		t.Errorf("GET dump: %d", rr.Code)
	}
}

func TestDatabasesAPI_CreateCopyDelete_DB3_DB4_DB9(t *testing.T) {
	srv, st, _, token, _ := setupDatabaseServer(t)
	ctx := context.Background()

	for field, req := range map[string]CreateDatabaseRequest{
		"name":          {ProjectID: store.DefaultProjectID, Name: strings.Repeat("a", 25)},
		"database_name": {ProjectID: store.DefaultProjectID, Name: "main", DatabaseName: "my-db"},
		"username":      {ProjectID: store.DefaultProjectID, Name: "main", Username: "pg_x"},
		"version":       {ProjectID: store.DefaultProjectID, Name: "main", Version: "15"},
		"image_ref":     {ProjectID: store.DefaultProjectID, Name: "main", ImageRef: "ghcr.io/org/db"},
		"project_id":    {ProjectID: "prj_none", Name: "main"},
	} {
		rr := doAPIReq(srv, http.MethodPost, "/api/databases", token, req)
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"`+field+`":`) {
			t.Errorf("bad %s: %d %s", field, rr.Code, rr.Body)
		}
	}

	d := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"})
	id := d.Database.ID
	if d.Database.Version != "18" || d.Database.DesiredState != "running" || d.Host != "db-main" || d.Port != 5432 ||
		d.VolumeName != "db-main-data" || d.Database.Runtime.State != "running" || d.Database.IsCustomImage {
		t.Fatalf("detail: %+v", d)
	}
	rr := doAPIReq(srv, http.MethodPost, "/api/databases", token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"})
	if rr.Code != http.StatusConflict {
		t.Errorf("name taken by a database: %d", rr.Code)
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/apps", token, CreateAppRequest{Name: "main", RepoFullName: "octo/portfolio", Branch: "main", Port: 80, HealthType: "none", Domain: "a.example.com"})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "another part of this project already has this name") {
		t.Errorf("app with a database's name: %d %s", rr.Code, rr.Body)
	}

	password := copyDB(t, srv, token, id, "password")
	u, err := url.Parse(copyDB(t, srv, token, id, "url"))
	if pass, _ := u.User.Password(); err != nil || len(password) != 64 || pass != password || u.User.Username() != "dermaga" || u.Path != "/app" ||
		d.Username != "dermaga" || d.DatabaseName != "app" {
		t.Fatal("copied credentials are wrong")
	}
	for _, path := range []string{"/api/databases", "/api/databases/" + id, "/api/projects/" + store.DefaultProjectID, "/api/audit-logs", "/api/volumes"} {
		body := doAPIReq(srv, http.MethodGet, path, token, nil).Body.String()
		if strings.Contains(body, password) {
			t.Errorf("password in %s", path)
		}
		if !strings.Contains(body, "main") {
			t.Errorf("%s does not mention the database: %s", path, body)
		}
	}
	if logs := doAPIReq(srv, http.MethodGet, "/api/audit-logs", token, nil).Body.String(); !strings.Contains(logs, "Copied the password of main") {
		t.Error("the copy is not in the audit log")
	}

	// the data volume belongs to the database (DB-3)
	if rr = doAPIReq(srv, http.MethodDelete, "/api/volumes/"+d.VolumeID, token, DeleteVolumeRequest{ConfirmName: "db-main-data"}); rr.Code != http.StatusConflict {
		t.Errorf("deleting the data volume: %d", rr.Code)
	}
	if err := st.CreateApp(ctx, &store.App{ID: "app_1", Name: "shop", Port: 80, HealthType: "none"}); err != nil {
		t.Fatal(err)
	}
	if rr = doAPIReq(srv, http.MethodPost, "/api/apps/app_1/volumes", token, AttachVolumeRequest{VolumeID: d.VolumeID, MountPath: "/x"}); rr.Code != http.StatusConflict {
		t.Errorf("attaching the data volume: %d", rr.Code)
	}

	if rr = doAPIReq(srv, http.MethodDelete, "/api/databases/"+id, token, DeleteDatabaseRequest{ConfirmName: "Main"}); rr.Code != http.StatusBadRequest {
		t.Errorf("wrong confirmation: %d", rr.Code)
	}
	if rr = doAPIReq(srv, http.MethodDelete, "/api/databases/"+id, token, DeleteDatabaseRequest{ConfirmName: "main"}); rr.Code != http.StatusAccepted {
		t.Fatalf("delete: %d %s", rr.Code, rr.Body)
	}
	if _, gone := waitIdle(t, srv, token, id); !gone {
		t.Fatal("still there after the deletion")
	}
	rr = doAPIReq(srv, http.MethodPost, "/api/databases", token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"})
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "db-main-data") {
		t.Errorf("the kept volume must block the name: %d %s", rr.Code, rr.Body)
	}
}

func TestDatabasesAPI_ProjectWithDatabaseStays_PRJ4(t *testing.T) {
	srv, _, _, token, _ := setupDatabaseServer(t)
	p := decode[ProjectSummary](t, doAPIReq(srv, http.MethodPost, "/api/projects", token, CreateProjectRequest{Name: "Shop"}).Body.Bytes())
	createDB(t, srv, token, CreateDatabaseRequest{ProjectID: p.ID, Name: "main"})
	detail := decode[ProjectDetailResponse](t, doAPIReq(srv, http.MethodGet, "/api/projects/"+p.ID, token, nil).Body.Bytes())
	if detail.Project.DatabaseCount != 1 || detail.Project.RunningCount != 1 || len(detail.Databases) != 1 {
		t.Errorf("project detail: %+v", detail)
	}
	if rr := doAPIReq(srv, http.MethodDelete, "/api/projects/"+p.ID, token, DeleteProjectRequest{ConfirmName: "Shop"}); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "databases") {
		t.Errorf("project with a database: %d %s", rr.Code, rr.Body)
	}
}

func TestDatabasesAPI_ImageRules_DB2_DB8(t *testing.T) {
	srv, _, _, token, reg := setupDatabaseServer(t)
	custom := CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "geo", ImageRef: "postgis/postgis:18-3.6"}

	reg.set(func(f *fakeRegistry) { f.arch = "s390x" })
	rr := doAPIReq(srv, http.MethodPost, "/api/databases", token, custom)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "linux/"+runtime.GOARCH) || !strings.Contains(rr.Body.String(), "s390x") {
		t.Fatalf("image for another architecture: %d %s", rr.Code, rr.Body)
	}
	reg.set(func(f *fakeRegistry) { f.arch = runtime.GOARCH })
	d := createDB(t, srv, token, custom)
	path := "/api/databases/" + d.Database.ID
	check := func() CheckDigestResponse {
		rr := doAPIReq(srv, http.MethodPost, path+"/image/check", token, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("check: %d %s", rr.Code, rr.Body)
		}
		return decode[CheckDigestResponse](t, rr.Body.Bytes())
	}
	if c := check(); c.HasUpdate || !d.Database.IsCustomImage {
		t.Fatalf("no new digest yet: %+v", c)
	}

	reg.set(func(f *fakeRegistry) { f.build = "2" })
	c := check()
	if !c.HasUpdate || c.LatestDigest != reg.digest() {
		t.Fatalf("new digest not seen: %+v", c)
	}
	if now, _ := waitIdle(t, srv, token, d.Database.ID); now.Database.ImageDigest != d.Database.ImageDigest {
		t.Fatal("a check must not change the database")
	}
	if rr = doAPIReq(srv, http.MethodPost, path+"/image/apply", token, ApplyDatabaseImageRequest{Digest: d.Database.ImageDigest}); rr.Code != http.StatusConflict {
		t.Errorf("a digest other than the checked one: %d", rr.Code)
	}

	reg.set(func(f *fakeRegistry) { f.arch = "s390x" })
	if rr = doAPIReq(srv, http.MethodPost, path+"/image/apply", token, ApplyDatabaseImageRequest{Digest: reg.digest()}); rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "architecture") {
		t.Errorf("refresh to another architecture: %d %s", rr.Code, rr.Body)
	}
	reg.set(func(f *fakeRegistry) { f.arch, f.major = runtime.GOARCH, "19" })
	if rr = doAPIReq(srv, http.MethodPost, path+"/image/apply", token, ApplyDatabaseImageRequest{Digest: reg.digest()}); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "major") {
		t.Errorf("another major version: %d %s", rr.Code, rr.Body)
	}

	reg.set(func(f *fakeRegistry) { f.major = "18" })
	if rr = doAPIReq(srv, http.MethodPost, path+"/image/apply", token, ApplyDatabaseImageRequest{Digest: reg.digest()}); rr.Code != http.StatusAccepted {
		t.Fatalf("apply: %d %s", rr.Code, rr.Body)
	}
	if now, _ := waitIdle(t, srv, token, d.Database.ID); now.Database.ImageDigest != reg.digest() || now.Database.LastError != "" {
		t.Fatalf("after the update: %+v", now.Database)
	}
}

func TestDatabasesAPI_VariablesAndLimits_DB5(t *testing.T) {
	srv, _, _, token, _ := setupDatabaseServer(t)
	id := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"}).Database.ID
	path := "/api/databases/" + id

	if rr := doAPIReq(srv, http.MethodPut, path+"/env", token, UpdateDatabaseEnvRequest{Env: []DatabaseEnvInput{{Key: "POSTGRES_PASSWORD", Value: "x"}}}); rr.Code != http.StatusBadRequest {
		t.Errorf("POSTGRES_PASSWORD: %d", rr.Code)
	}
	rr := doAPIReq(srv, http.MethodPut, path+"/env", token, UpdateDatabaseEnvRequest{Env: []DatabaseEnvInput{{Key: "TOKEN", Value: "hidden-value"}}})
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "hidden-value") || !slices.Equal(decode[DatabaseDetailResponse](t, rr.Body.Bytes()).EnvKeys, []string{"TOKEN"}) {
		t.Errorf("env: %d %s", rr.Code, rr.Body)
	}
	if rr = doAPIReq(srv, http.MethodPut, path+"/env", token, UpdateDatabaseEnvRequest{Env: []DatabaseEnvInput{{Key: "TOKEN", KeepValue: true}, {Key: "TZ", Value: "UTC"}}}); rr.Code != http.StatusOK {
		t.Errorf("keep: %d %s", rr.Code, rr.Body)
	}
	if rr = doAPIReq(srv, http.MethodPut, path+"/env", token, UpdateDatabaseEnvRequest{Env: []DatabaseEnvInput{{Key: "GONE", KeepValue: true}}}); rr.Code != http.StatusConflict {
		t.Errorf("keeping a value that is not there: %d", rr.Code)
	}
	if rr = doAPIReq(srv, http.MethodPost, path+"/env/copy", token, DatabaseEnvCopyRequest{Key: "TOKEN"}); decode[DatabaseEnvCopyResponse](t, rr.Body.Bytes()).Value != "hidden-value" {
		t.Errorf("env copy: %d", rr.Code)
	}
	for _, bad := range []UpdateDatabaseRequest{{CPULimit: "1.0", PidsLimit: 10}, {MemoryLimit: "1g --privileged", CPULimit: "1.0", PidsLimit: 10}, {MemoryLimit: "1g", CPULimit: "1.0"}} {
		if rr = doAPIReq(srv, http.MethodPatch, path, token, bad); rr.Code != http.StatusBadRequest {
			t.Errorf("limits %+v: %d", bad, rr.Code)
		}
	}
	rr = doAPIReq(srv, http.MethodPatch, path, token, UpdateDatabaseRequest{MemoryLimit: "1g", CPULimit: "2.0", PidsLimit: 300})
	if rr.Code != http.StatusOK {
		t.Fatalf("limits: %d %s", rr.Code, rr.Body)
	}
	if d, _ := waitIdle(t, srv, token, id); d.MemoryLimit != "1g" || d.PidsLimit != 300 || d.Database.LastError != "" {
		t.Errorf("limits: %+v", d)
	}
}

func TestDatabasesAPI_Links_DB6_DEP4(t *testing.T) {
	srv, st, fh, token, _ := setupDatabaseServer(t)
	ctx := context.Background()
	one := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "one"}).Database.ID
	two := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "two"}).Database.ID
	seedLiveApp(t, srv, st, map[string]string{"PGHOST": "mine"})
	unlinked, _ := st.ListDeploymentsByApp(ctx, "app_live")

	rr := doAPIReq(srv, http.MethodPost, "/api/apps/app_live/databases", token, LinkDatabaseRequest{DatabaseID: one})
	links := decode[AppDatabasesResponse](t, rr.Body.Bytes()).Databases
	if rr.Code != http.StatusCreated || len(links) != 1 || len(links[0].Vars) != 6 {
		t.Fatalf("link: %d %s", rr.Code, rr.Body)
	}
	for _, v := range links[0].Vars {
		if v.Shadowed != (v.Name == "PGHOST") {
			t.Errorf("%s shadowed = %v", v.Name, v.Shadowed)
		}
	}
	if rr = doAPIReq(srv, http.MethodPost, "/api/apps/app_live/databases", token, LinkDatabaseRequest{DatabaseID: two}); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "one") {
		t.Errorf("second link: %d %s", rr.Code, rr.Body)
	}
	if rr = doAPIReq(srv, http.MethodDelete, "/api/databases/"+one, token, DeleteDatabaseRequest{ConfirmName: "one"}); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "live") {
		t.Errorf("deleting a linked database: %d %s", rr.Code, rr.Body)
	}
	if d, _ := waitIdle(t, srv, token, one); len(d.LinkedApps) != 1 || d.LinkedApps[0].Name != "live" {
		t.Errorf("linked apps: %+v", d.LinkedApps)
	}

	// the preview compares with what the next deploy would get, not only the app's own variables
	rr = doAPIReq(srv, http.MethodGet, "/api/apps/app_live/rollback-preview?deployment_id="+unlinked[0].ID, token, nil)
	var names []string
	for _, c := range decode[RollbackPreview](t, rr.Body.Bytes()).EnvChanges {
		names = append(names, c.Name+" "+c.Change)
	}
	if !slices.Equal(names, []string{"DATABASE_URL added", "PGDATABASE added", "PGPASSWORD added", "PGPORT added", "PGUSER added"}) {
		t.Errorf("rollback preview: %v", names)
	}

	// the live log hides the linked password
	dep, err := srv.cfg.Deploy.Enqueue(ctx, "app_live", "manual", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = st.FinishSwitch(ctx, "app_live", dep.ID, "", "")
	password, dbURL := copyDB(t, srv, token, one, "password"), copyDB(t, srv, token, one, "url")
	fh.StreamMock = func(_ context.Context, _ []string, onLine func(string), _ string, _ ...string) error {
		onLine("connecting to " + dbURL + " on port 5432")
		return nil
	}
	for _, path := range []string{"/api/apps/app_live/logs/stream", "/api/databases/" + one + "/logs/stream"} {
		body := doAPIReq(srv, http.MethodGet, path, token, nil).Body.String()
		if strings.Contains(body, password) || !strings.Contains(body, "port 5432") {
			t.Errorf("%s not masked, or masked too much", path)
		}
	}

	if rr = doAPIReq(srv, http.MethodDelete, "/api/apps/app_live/databases/"+one, token, nil); rr.Code != http.StatusOK {
		t.Errorf("unlink: %d %s", rr.Code, rr.Body)
	}
	if rr = doAPIReq(srv, http.MethodDelete, "/api/apps/app_live/databases/"+one, token, nil); rr.Code != http.StatusNotFound {
		t.Errorf("second unlink: %d", rr.Code)
	}
}

// Real connections with the panel's timeouts scaled down: a dump outlives them, a broken one is a
// failed download, and an early failure is a readable error (DB-7).
func TestDatabasesAPI_Dump_DB7(t *testing.T) {
	srv, st, fh, token, _ := setupDatabaseServer(t)
	path := "/api/databases/" + createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"}).Database.ID
	ts := shortTimeoutServer(t, srv)
	var mode string
	fh.OutputMock = func(ctx context.Context, w io.Writer, _ string, _ ...string) error {
		if mode == "early" {
			return errors.New("pg_dump: server closed the connection")
		}
		for range 10 {
			if _, err := w.Write([]byte(strings.Repeat("x", 1000))); err != nil {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
		if mode == "broken" {
			return errors.New("pg_dump: broke midway")
		}
		return nil
	}

	resp, body, err := sendReal(t, ts, http.MethodPost, path+"/dump", token)
	if err != nil || resp.StatusCode != http.StatusOK || len(body) != 10000 {
		t.Fatalf("dump: %v, %d bytes", err, len(body))
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="main-`) || !strings.HasSuffix(cd, `.dump"`) {
		t.Errorf("Content-Disposition %q", cd)
	}

	mode = "broken"
	if _, _, err = sendReal(t, ts, http.MethodPost, path+"/dump", token); err == nil {
		t.Error("a dump that broke midway looks complete")
	}
	mode = "early"
	if resp, body, err = sendReal(t, ts, http.MethodPost, path+"/dump", token); err != nil || resp.StatusCode != http.StatusInternalServerError || !strings.Contains(string(body), "server closed") {
		t.Errorf("early failure: %v %s", err, body)
	}
	logs, _ := st.ListAuditLogs(context.Background(), store.AuditFilter{Limit: 100})
	var outcomes []string
	for _, l := range slices.Backward(logs) {
		if l.Event == "db_dump" {
			outcomes = append(outcomes, strings.Fields(l.Description)[0])
		}
	}
	if !slices.Equal(outcomes, []string{"Started", "Completed", "Started", "Aborted", "Started", "Aborted"}) {
		t.Errorf("audit outcomes: %v", outcomes)
	}

	req, _ := http.NewRequest(http.MethodPost, ts.URL+path+"/dump", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(&http.Cookie{Name: "dermaga_session", Value: token})
	if resp, err := ts.Client().Do(req); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("dump from another origin must be refused: %v", err)
	}

	if rr := doAPIReq(srv, http.MethodPost, path+"/stop", token, nil); rr.Code != http.StatusAccepted {
		t.Fatalf("stop: %d", rr.Code)
	}
	waitIdle(t, srv, token, strings.TrimPrefix(path, "/api/databases/"))
	if rr := doAPIReq(srv, http.MethodPost, path+"/dump", token, nil); rr.Code != http.StatusConflict {
		t.Errorf("dump of a stopped database: %d", rr.Code)
	}
}

// A slow registry takes longer than the panel's 15 s limits; the panel still gets its answer (SEC-15).
func TestSlowRegistryStillAnswers_IMG2_DB2_DB8(t *testing.T) {
	srv, _, _, token, reg := setupDatabaseServer(t)
	path := "/api/databases/" + createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"}).Database.ID
	reg.set(func(r *fakeRegistry) { r.delay = 100 * time.Millisecond })
	ts := shortTimeoutServer(t, srv)
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/api/images/inspect", `{"image_ref":"docker.io/library/postgres:18"}`, http.StatusOK},
		{path + "/image/check", "", http.StatusOK},
		{"/api/databases", `{"project_id":"` + store.DefaultProjectID + `","name":"slow"}`, http.StatusAccepted},
	} {
		resp, body, err := sendReal(t, ts, http.MethodPost, tc.path, token, tc.body)
		if err != nil {
			t.Errorf("%s: %v", tc.path, err)
		} else if resp.StatusCode != tc.status {
			t.Errorf("%s: %d %s", tc.path, resp.StatusCode, body)
		}
	}
}

// The page posts a form so that the browser saves the dump as it arrives; only this route takes one (DB-7, SEC-3).
func TestDumpTakesTheBrowsersForm_DB7_SEC3(t *testing.T) {
	srv, _, fh, token, _ := setupDatabaseServer(t)
	path := "/api/databases/" + createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"}).Database.ID
	fh.OutputMock = func(_ context.Context, w io.Writer, _ string, _ ...string) error {
		_, err := w.Write([]byte("PGDMP"))
		return err
	}
	for _, tc := range []struct {
		path, origin, contentType string
		want                      int
	}{
		{path + "/dump", "http://127.0.0.1:7070", "application/x-www-form-urlencoded", http.StatusOK},
		{path + "/dump", "http://evil.example", "application/x-www-form-urlencoded", http.StatusForbidden},
		{path + "/dump", "", "application/x-www-form-urlencoded", http.StatusForbidden},
		{path + "/dump", "http://127.0.0.1:7070", "text/plain", http.StatusUnsupportedMediaType},
		{path + "/stop", "http://127.0.0.1:7070", "application/x-www-form-urlencoded", http.StatusUnsupportedMediaType},
		{"/api/auth/dump", "http://127.0.0.1:7070", "application/x-www-form-urlencoded", http.StatusUnsupportedMediaType},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, nil)
		req.Host = "127.0.0.1:7070"
		req.Header.Set("Content-Type", tc.contentType)
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: token})
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s from %q as %s: got %d, want %d (%s)", tc.path, tc.origin, tc.contentType, rec.Code, tc.want, strings.TrimSpace(rec.Body.String()))
		}
	}
}

// TestImageCleanupFailureShowsOnTheServerPage: deleting a database keeps its image when podman ps
// fails, and the Server page's health checks and the dashboard's warnings say why.
func TestImageCleanupFailureShowsOnTheServerPage(t *testing.T) {
	srv, _, fh, token, _ := setupDatabaseServer(t)
	var psFails atomic.Bool
	mock := fh.CommandMock
	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
		if cmd == "podman" && len(args) > 0 && args[0] == "ps" && psFails.Load() {
			return []byte("Error: template: ps:1:2: slice bounds out of range"), errors.New("exit status 125")
		}
		return mock(cmd, args...)
	}
	d := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"})
	psFails.Store(true)
	if rr := doAPIReq(srv, http.MethodDelete, "/api/databases/"+d.Database.ID, token, DeleteDatabaseRequest{ConfirmName: "main"}); rr.Code != http.StatusAccepted {
		t.Fatalf("delete: %d %s", rr.Code, rr.Body)
	}
	if _, gone := waitIdle(t, srv, token, d.Database.ID); !gone {
		t.Fatal("still there after the deletion")
	}

	health := decode[HealthChecksResponse](t, doAPIReq(srv, http.MethodGet, "/api/settings/health", token, nil).Body.Bytes())
	found := false
	for _, c := range health.Checks {
		if c.Name == "image cleanup" {
			found = c.Status == "warn" && strings.Contains(c.Detail, "podman ps") && c.Fix != ""
		}
	}
	if !found {
		t.Errorf("no image cleanup warning in the health checks: %+v", health.Checks)
	}
	status := doAPIReq(srv, http.MethodGet, "/api/server/status", token, nil).Body.String()
	if !strings.Contains(status, "image cleanup") {
		t.Errorf("no image cleanup warning on the dashboard: %s", status)
	}
}
