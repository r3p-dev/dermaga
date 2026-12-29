package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/auth"
	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

func writeTestACME(t *testing.T, acmePath string, certs map[string]time.Time) {
	t.Helper()
	type certEntry struct {
		Domain      struct{ Main string } `json:"domain"`
		Certificate string                `json:"certificate"`
	}
	var list []certEntry
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for host, notAfter := range certs {
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(1),
			DNSNames:     []string{host},
			NotBefore:    time.Now().Add(-60 * 24 * time.Hour),
			NotAfter:     notAfter,
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
		var e certEntry
		e.Domain.Main = host
		e.Certificate = base64.StdEncoding.EncodeToString(pemBytes)
		list = append(list, e)
	}
	payload := map[string]any{"le": map[string]any{"Certificates": list}}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(acmePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(acmePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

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
		if rr := doAPIReq(srv, http.MethodGet, path, "", nil); rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s without auth: got %d, want 401", path, rr.Code)
		}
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
	var rawDep map[string]any
	if err := json.Unmarshal(drr.Body.Bytes(), &rawDep); err != nil {
		t.Fatal(err)
	}
	first := rawDep["deployments"].([]any)[0].(map[string]any)
	for _, forbidden := range []string{"build_logs", "startup_logs", "rollback_eligible"} {
		if _, has := first[forbidden]; has {
			t.Fatalf("GET /api/deployments leaked %s", forbidden)
		}
	}

	domRR := doAPIReq(srv, http.MethodGet, "/api/domains?limit=10&offset=0", token, nil)
	if domRR.Code != http.StatusOK {
		t.Fatalf("GET /api/domains: %d %s", domRR.Code, domRR.Body.String())
	}
	var rawDom map[string]any
	if err := json.Unmarshal(domRR.Body.Bytes(), &rawDom); err != nil {
		t.Fatal(err)
	}
	if _, has := rawDom["domains"].([]any)[0].(map[string]any)["dns"]; has {
		t.Fatalf("GET /api/domains must not include live DNS lookup")
	}
}

func TestPagination_UI9_GlobalDomainsMatchesAppDomainsCertStatus(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	oldStr := now.Add(-2 * time.Hour).Format(time.RFC3339)

	acmePath := filepath.Join(t.TempDir(), "acme.json")
	writeTestACME(t, acmePath, map[string]time.Time{
		"act.example.test": now.Add(60 * 24 * time.Hour),
		"exp.example.test": now.Add(5 * 24 * time.Hour),
	})
	rawACME, err := os.ReadFile(acmePath)
	if err != nil {
		t.Fatal(err)
	}
	fh.Files[acmePath] = rawACME
	srv.cfg.Deploy = deploy.NewEngine(st, fh, nil, nil, deploy.Config{ACMEPath: acmePath})

	app := &store.App{
		ID:         "app_cert_eq",
		Name:       "cert-eq",
		RepoOwner:  "acme",
		RepoName:   "cert-eq",
		Branch:     "main",
		Port:       3000,
		HealthType: "none",
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	domains := []store.Domain{
		{ID: "d_wait", AppID: app.ID, Domain: "wait.example.test", IsPrimary: true},
		{ID: "d_req", AppID: app.ID, Domain: "req.example.test", DNSVerifiedAt: &nowStr, CertRequestedAt: &nowStr},
		{ID: "d_act", AppID: app.ID, Domain: "act.example.test", DNSVerifiedAt: &nowStr, CertRequestedAt: &nowStr},
		{ID: "d_exp", AppID: app.ID, Domain: "exp.example.test", DNSVerifiedAt: &nowStr, CertRequestedAt: &nowStr},
		{ID: "d_fail", AppID: app.ID, Domain: "fail.example.test", DNSVerifiedAt: &nowStr, CertRequestedAt: &oldStr, CertFailedAt: &nowStr, CertError: "ACME challenge failed"},
	}
	if err := st.ReplaceDomains(ctx, app.ID, domains); err != nil {
		t.Fatal(err)
	}

	appRR := doAPIReq(srv, http.MethodGet, "/api/apps/"+app.ID+"/domains", token, nil)
	if appRR.Code != http.StatusOK {
		t.Fatalf("GET app domains: %d %s", appRR.Code, appRR.Body.String())
	}
	var appResp DomainsResponse
	if err := json.Unmarshal(appRR.Body.Bytes(), &appResp); err != nil {
		t.Fatal(err)
	}
	globalRR := doAPIReq(srv, http.MethodGet, "/api/domains?limit=25&offset=0", token, nil)
	if globalRR.Code != http.StatusOK {
		t.Fatalf("GET global domains: %d %s", globalRR.Code, globalRR.Body.String())
	}
	var globalResp GlobalDomainsResponse
	if err := json.Unmarshal(globalRR.Body.Bytes(), &globalResp); err != nil {
		t.Fatal(err)
	}

	byHostApp := map[string]CertificateInfo{}
	for _, d := range appResp.Domains {
		byHostApp[d.Domain] = d.Certificate
	}
	byHostGlobal := map[string]CertificateInfo{}
	for _, d := range globalResp.Domains {
		byHostGlobal[d.Domain] = d.Certificate
	}

	for host, want := range byHostApp {
		got, ok := byHostGlobal[host]
		if !ok {
			t.Fatalf("host %s missing from global domains", host)
		}
		if got != want {
			t.Fatalf("host %s cert mismatch:\n  global=%+v\n  app   =%+v", host, got, want)
		}
	}
	if byHostGlobal["req.example.test"].Status != "requesting" {
		t.Fatalf("req.example.test got %q, want requesting", byHostGlobal["req.example.test"].Status)
	}
	if !byHostGlobal["exp.example.test"].ExpiringSoon {
		t.Fatalf("exp.example.test should have ExpiringSoon=true")
	}
	if byHostGlobal["fail.example.test"].Status != "failed" || byHostGlobal["fail.example.test"].Detail != "ACME challenge failed" {
		t.Fatalf("fail.example.test unexpected cert: %+v", byHostGlobal["fail.example.test"])
	}
}

func TestPagination_UI9_AppDeploymentsRollbackEligibilityAcrossPages(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	app := &store.App{
		ID:         "app_rb_page",
		Name:       "rb-page",
		RepoOwner:  "acme",
		RepoName:   "rb-page",
		Branch:     "main",
		Port:       3000,
		HealthType: "none",
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	var activeID string
	for i := 1; i <= 12; i++ {
		stName := "inactive"
		if i == 12 {
			stName = "active"
		}
		id := fmt.Sprintf("dep_rb_%02d", i)
		if i == 12 {
			activeID = id
		}
		if err := st.CreateDeployment(ctx, &store.Deployment{
			ID:            id,
			AppID:         app.ID,
			ReleaseNumber: i,
			Status:        stName,
			Trigger:       "manual",
			CommitHash:    fmt.Sprintf("c%02d", i),
			CommitMessage: fmt.Sprintf("msg %d", i),
			EnvVersionID:  app.EnvVersionID,
			ImageRef:      fmt.Sprintf("localhost/rb-page:r%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetActiveRelease(ctx, app.ID, activeID); err != nil {
		t.Fatal(err)
	}

	rr := doAPIReq(srv, http.MethodGet, "/api/apps/"+app.ID+"/deployments?limit=5&offset=6", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET page: %d %s", rr.Code, rr.Body.String())
	}
	var resp AppDeploymentsResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Total != 12 || len(resp.Deployments) != 5 {
		t.Fatalf("total=%d len=%d, want 12/5", resp.Total, len(resp.Deployments))
	}
	for _, d := range resp.Deployments {
		if d.RollbackEligible {
			t.Fatalf("release %d (offset=6) wrongly marked rollback_eligible=true", d.ReleaseNumber)
		}
	}

	// Assert retained releases 9, 8, and 7 ARE rollback_eligible=true on ?limit=3&offset=3.
	rrMid := doAPIReq(srv, http.MethodGet, "/api/apps/"+app.ID+"/deployments?limit=3&offset=3", token, nil)
	if rrMid.Code != http.StatusOK {
		t.Fatalf("GET mid page: %d %s", rrMid.Code, rrMid.Body.String())
	}
	var midResp AppDeploymentsResponse
	if err := json.Unmarshal(rrMid.Body.Bytes(), &midResp); err != nil {
		t.Fatal(err)
	}
	if len(midResp.Deployments) != 3 {
		t.Fatalf("mid page len=%d, want 3", len(midResp.Deployments))
	}
	for i, wantRel := range []int{9, 8, 7} {
		d := midResp.Deployments[i]
		if d.ReleaseNumber != wantRel || !d.RollbackEligible {
			t.Fatalf("mid[%d]: got release=%d eligible=%v, want %d/true", i, d.ReleaseNumber, d.RollbackEligible, wantRel)
		}
	}
}

func TestPagination_UI9_SubResourceEndpointsAndStableWalk(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	app := &store.App{ID: "app_sub", Name: "sub-app", RepoOwner: "acme", RepoName: "sub", Branch: "main", Port: 3000, HealthType: "none"}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	job := &store.Job{ID: "job_sub", AppID: app.ID, Name: "job1", Command: "echo ok", Schedule: "manual", TimeLimitSec: 60}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	db := &store.Database{
		ID:                   "db_sub",
		Name:                 "db-sub",
		EnvironmentID:        store.DefaultEnvironmentID,
		ProjectID:            store.DefaultProjectID,
		Engine:               "postgres",
		Version:              "18",
		ImageRef:             "docker.io/library/postgres:18@sha256:0000000000000000000000000000000000000000000000000000000000000001",
		VolumeID:             "vol_db_sub",
		VolumeName:           "db-sub-data",
		CredentialsEncrypted: "enc",
		DesiredState:         "running",
	}
	if err := st.CreateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		"/api/apps/" + app.ID + "/deployments",
		"/api/jobs/" + job.ID + "/runs",
		"/api/databases/" + db.ID + "/backups",
	} {
		if rr := doAPIReq(srv, http.MethodGet, path, "", nil); rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s without auth: got %d, want 401", path, rr.Code)
		}
		rr := doAPIReq(srv, http.MethodGet, path+"?limit=500&offset=0", token, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s?limit=500: got %d (%s)", path, rr.Code, rr.Body.String())
		}
		var meta struct {
			Limit int `json:"limit"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &meta); err != nil {
			t.Fatal(err)
		}
		if meta.Limit != 100 {
			t.Fatalf("%s clamp: got %d, want 100", path, meta.Limit)
		}
		for _, q := range []string{"?limit=abc", "?limit=0", "?offset=-1"} {
			bad := doAPIReq(srv, http.MethodGet, path+q, token, nil)
			if bad.Code != http.StatusBadRequest {
				t.Fatalf("%s%s: got %d, want 400", path, q, bad.Code)
			}
		}
	}

	// Stable walk with equal timestamps across multiple pages (no missing or duplicate rows).
	sameTS := "2026-12-23T10:00:00Z"
	for i := 0; i < 7; i++ {
		if err := st.RecordAudit(ctx, "panel", "admin", "test", fmt.Sprintf("entry %d", i), nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE audit_logs SET created_at = ?`, sameTS); err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	var ids []int64
	for offset := 0; ; offset += 3 {
		rr := doAPIReq(srv, http.MethodGet, fmt.Sprintf("/api/audit-logs?limit=3&offset=%d", offset), token, nil)
		var resp AuditLogsResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if len(resp.Logs) == 0 {
			break
		}
		for _, l := range resp.Logs {
			if seen[l.ID] {
				t.Fatalf("duplicate audit log id %d across pages", l.ID)
			}
			seen[l.ID] = true
			ids = append(ids, l.ID)
		}
	}
	if len(ids) < 7 {
		t.Fatalf("expected at least 7 audit logs across pages, got %d", len(ids))
	}

	// Stable walk helper for the remaining paginated lists (with tied timestamps/names).
	walkIDs := func(name string, pageSize int, fetch func(offset int) ([]string, int)) {
		t.Helper()
		seenKeys := map[string]bool{}
		var totalExpected int
		var order1 []string
		for offset := 0; ; offset += pageSize {
			pageKeys, total := fetch(offset)
			totalExpected = total
			if len(pageKeys) == 0 {
				break
			}
			for _, k := range pageKeys {
				if seenKeys[k] {
					t.Fatalf("%s: duplicate item %q across pages", name, k)
				}
				seenKeys[k] = true
				order1 = append(order1, k)
			}
		}
		if len(order1) != totalExpected {
			t.Fatalf("%s: walked %d items, want total %d", name, len(order1), totalExpected)
		}
		// Second walk must return identical order.
		var order2 []string
		for offset := 0; ; offset += pageSize {
			pageKeys, _ := fetch(offset)
			if len(pageKeys) == 0 {
				break
			}
			order2 = append(order2, pageKeys...)
		}
		for i := range order1 {
			if order1[i] != order2[i] {
				t.Fatalf("%s: unstable order at index %d: %q vs %q", name, i, order1[i], order2[i])
			}
		}
	}

	for i := 0; i < 6; i++ {
		_ = st.CreateProject(ctx, &store.Project{ID: fmt.Sprintf("pw_prj_%d", i), Name: fmt.Sprintf("same-grp-%d", i)})
		_ = st.CreateVolume(ctx, &store.Volume{ID: fmt.Sprintf("pw_vol_%d", i), Name: fmt.Sprintf("same-vol-%d", i)})
		_ = st.CreateSession(ctx, fmt.Sprintf("pw_sess_%d", i), "admin", time.Now().UTC().Add(time.Hour))
		_ = st.CreateDeployment(ctx, &store.Deployment{ID: fmt.Sprintf("pw_dep_%d", i), AppID: app.ID, ReleaseNumber: i + 1, Status: "inactive", Trigger: "manual", CommitHash: "c", CommitMessage: "m"})
		_ = st.CreateDomain(ctx, &store.Domain{ID: fmt.Sprintf("pw_dom_%d", i), AppID: app.ID, Domain: fmt.Sprintf("d%d.example.test", i)})
		_, _ = st.DB().ExecContext(ctx, `INSERT INTO job_runs (id, job_id, trigger, status, started_at, output) VALUES (?, ?, 'manual', 'succeeded', ?, '')`, fmt.Sprintf("pw_jr_%d", i), job.ID, sameTS)
	}
	_, _ = st.DB().ExecContext(ctx, `UPDATE sessions SET last_seen_at = ?, created_at = ?`, sameTS, sameTS)
	_, _ = st.DB().ExecContext(ctx, `UPDATE deployments SET started_at = ?`, sameTS)
	_, _ = st.DB().ExecContext(ctx, `UPDATE projects SET created_at = ?, updated_at = ?`, sameTS, sameTS)
	_, _ = st.DB().ExecContext(ctx, `UPDATE volumes SET created_at = ?`, sameTS)

	walkIDs("projects", 2, func(off int) ([]string, int) {
		var r ProjectsListResponse
		_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, fmt.Sprintf("/api/projects?limit=2&offset=%d", off), token, nil).Body.Bytes(), &r)
		keys := make([]string, len(r.Projects))
		for i, x := range r.Projects {
			keys[i] = x.ID
		}
		return keys, r.Total
	})
	walkIDs("volumes", 2, func(off int) ([]string, int) {
		var r VolumesListResponse
		_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, fmt.Sprintf("/api/volumes?limit=2&offset=%d", off), token, nil).Body.Bytes(), &r)
		keys := make([]string, len(r.Volumes))
		for i, x := range r.Volumes {
			keys[i] = x.ID
		}
		return keys, r.Total
	})
	walkIDs("sessions", 2, func(off int) ([]string, int) {
		var r ActiveSessionsResponse
		_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, fmt.Sprintf("/api/auth/sessions?limit=2&offset=%d", off), token, nil).Body.Bytes(), &r)
		keys := make([]string, len(r.Sessions))
		for i, x := range r.Sessions {
			keys[i] = x.ID
		}
		return keys, r.Total
	})
	walkIDs("app-deployments", 2, func(off int) ([]string, int) {
		var r AppDeploymentsResponse
		_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, fmt.Sprintf("/api/apps/%s/deployments?limit=2&offset=%d", app.ID, off), token, nil).Body.Bytes(), &r)
		keys := make([]string, len(r.Deployments))
		for i, x := range r.Deployments {
			keys[i] = x.ID
		}
		return keys, r.Total
	})
	walkIDs("global-deployments", 2, func(off int) ([]string, int) {
		var r GlobalDeploymentsResponse
		_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, fmt.Sprintf("/api/deployments?limit=2&offset=%d", off), token, nil).Body.Bytes(), &r)
		keys := make([]string, len(r.Deployments))
		for i, x := range r.Deployments {
			keys[i] = x.ID
		}
		return keys, r.Total
	})
	walkIDs("global-domains", 2, func(off int) ([]string, int) {
		var r GlobalDomainsResponse
		_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, fmt.Sprintf("/api/domains?limit=2&offset=%d", off), token, nil).Body.Bytes(), &r)
		keys := make([]string, len(r.Domains))
		for i, x := range r.Domains {
			keys[i] = x.Domain
		}
		return keys, r.Total
	})
	walkIDs("job-runs", 2, func(off int) ([]string, int) {
		var r JobRunsResponse
		_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, fmt.Sprintf("/api/jobs/%s/runs?limit=2&offset=%d", job.ID, off), token, nil).Body.Bytes(), &r)
		keys := make([]string, len(r.Runs))
		for i, x := range r.Runs {
			keys[i] = x.ID
		}
		return keys, r.Total
	})
}

// The list of all addresses is filtered in SQL: total counts what matches, and the panel's own address
// is in it without an app.
func TestGlobalDomainFilters_UI9(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339)
	acmePath := filepath.Join(t.TempDir(), "acme.json")
	writeTestACME(t, acmePath, map[string]time.Time{
		"good.example.test":  now.Add(60 * 24 * time.Hour),
		"soon.example.test":  now.Add(5 * 24 * time.Hour),
		"moved.example.test": now.Add(60 * 24 * time.Hour),
		"panel.example.test": now.Add(60 * 24 * time.Hour),
	})
	raw, err := os.ReadFile(acmePath)
	if err != nil {
		t.Fatal(err)
	}
	fh.Files[acmePath] = raw
	srv.cfg.Deploy = deploy.NewEngine(st, fh, nil, nil, deploy.Config{ACMEPath: acmePath})
	_ = st.DeleteSetting(ctx, access.SettingPanelDomain)

	blog := &store.Project{ID: "prj_blog", Name: "blog"}
	if err := st.CreateProject(ctx, blog); err != nil {
		t.Fatal(err)
	}
	add := func(id, project string, live bool, domains ...store.Domain) {
		t.Helper()
		env, err := st.ProjectEnvironmentID(ctx, project)
		if err != nil {
			t.Fatal(err)
		}
		a := &store.App{ID: id, Name: id, EnvironmentID: env, RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none"}
		if err := st.CreateApp(ctx, a); err != nil {
			t.Fatal(err)
		}
		if err := st.ReplaceDomains(ctx, id, domains); err != nil {
			t.Fatal(err)
		}
		if live {
			d := &store.Deployment{ID: "dep_" + id, AppID: id, ReleaseNumber: 1, Status: "active", StartedAt: stamp}
			if err := st.CreateDeployment(ctx, d); err != nil {
				t.Fatal(err)
			}
			if err := st.SetActiveRelease(ctx, id, d.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("web", store.DefaultProjectID, true,
		store.Domain{ID: "d1", Domain: "good.example.test", IsPrimary: true, DNSVerifiedAt: &stamp},
		store.Domain{ID: "d2", Domain: "soon.example.test", DNSVerifiedAt: &stamp},
		store.Domain{ID: "d3", Domain: "moved.example.test"}) // an old certificate, but the name points elsewhere
	add("site", blog.ID, true, store.Domain{ID: "d4", Domain: "fail.example.test", IsPrimary: true, DNSVerifiedAt: &stamp, CertFailedAt: &stamp})
	add("draft", blog.ID, false, store.Domain{ID: "d5", Domain: "draft.example.test", IsPrimary: true})

	list := func(query, want string) {
		t.Helper()
		rr := doAPIReq(srv, http.MethodGet, "/api/domains?limit=2&"+query, token, nil)
		var resp GlobalDomainsResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, rr.Code, rr.Body)
		}
		var hosts []string
		for _, d := range resp.Domains {
			hosts = append(hosts, d.Domain)
			if (d.Role == "panel") != (d.AppID == "") {
				t.Errorf("%s: only the panel's row has no app: %+v", query, d)
			}
		}
		if got := fmt.Sprint(resp.Total, hosts); got != want {
			t.Errorf("%s: got %s, want %s", query, got, want)
		}
	}
	list("offset=4", "5 [fail.example.test]") // Default first; the panel has no address yet
	_ = st.SetSetting(ctx, access.SettingPanelDomain, "Panel.example.test")
	list("offset=5", "6 [panel.example.test]")
	list("status=works", "2 [good.example.test panel.example.test]")
	list("status=attention", "3 [moved.example.test soon.example.test]") // not the draft: it has no version yet
	list("project=prj_blog", "2 [draft.example.test fail.example.test]")
	list("project=prj_blog&status=attention", "1 [fail.example.test]")
	list("q=OO", "2 [good.example.test soon.example.test]")
	list("q=%25", "0 []") // a plain character, not a pattern
	for _, q := range []string{"status=broken", "project=prj_none", "q=" + strings.Repeat("a", 300)} {
		if rr := doAPIReq(srv, http.MethodGet, "/api/domains?"+q, token, nil); rr.Code != http.StatusBadRequest {
			t.Errorf("%.40s: %d, want 400", q, rr.Code)
		}
	}
}
