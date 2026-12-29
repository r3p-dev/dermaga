package server

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"dermaga/internal/doctor"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

func activityOf(t *testing.T, srv *Server, token, query string) AuditLogsResponse {
	t.Helper()
	rr := doAPIReq(srv, http.MethodGet, "/api/audit-logs?"+query, token, nil)
	var resp AuditLogsResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil || rr.Code != http.StatusOK {
		t.Fatalf("GET /api/audit-logs?%s: %d %v %s", query, rr.Code, err, rr.Body)
	}
	return resp
}

func titles(resp AuditLogsResponse) []string {
	var out []string
	for _, l := range resp.Logs {
		out = append(out, l.Title+" | "+l.Note+" | "+l.Where)
	}
	return out
}

// Who, project, period and search filter in SQL; the total counts the filtered rows on every page.
func TestActivity_FiltersCountAndSentences_AUD2(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	app := &store.App{ID: "app_web", Name: "web", RepoOwner: "octo", RepoName: "portfolio", Port: 80, HealthType: "none", EnvEncrypted: "e"}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	other := &store.Project{ID: "prj_blog", Name: "blog"}
	if err := st.CreateProject(ctx, other); err != nil {
		t.Fatal(err)
	}
	record := func(origin, actor, event, desc string, appID *string, details map[string]any) {
		if err := st.RecordAudit(ctx, origin, actor, event, desc, appID, details); err != nil {
			t.Fatal(err)
		}
	}
	record("webhook", "github", "push_deploy", "queued", &app.ID, map[string]any{"message": "Add checkout page\n\nlong", "pushed_by": "acme-dev"})
	record("webhook", "github", "deploy_failed", "Release r2 of web failed", &app.ID, map[string]any{"message": "Move to Node 24", "pushed_by": "acme-dev", "outcome": "kept"})
	record("panel", "admin", "env_change", "Updated", &app.ID, map[string]any{"variables": []string{"UPLOAD_MAX_MB"}})
	record("panel", "admin", "project_env_change", "Updated shared", nil, map[string]any{"project_id": other.ID})
	record("panel", "admin", "job_failed", "Job x failed", &app.ID, map[string]any{"job": "mail"})
	record("daemon", "system", "cleanup", "Ran disk cleanup", nil, map[string]any{"outcome": "full", "used_percent": 87, "freed_bytes": 10})
	record("panel", "admin", "from_the_future", "Something new happened", nil, nil)
	record("panel", "203.0.113.9", "login_failed", "Failed admin login attempt", nil, nil)

	all := activityOf(t, srv, token, "limit=100")
	want := []string{
		"Someone could not sign in | Wrong password or code | Server",
		"Something new happened | You | Server",
		"Removed old app versions | dermaga itself. The server was 87% full | Server",
		"The task mail failed | dermaga itself | web in Default",
		"Changed the shared variables of blog | You | blog",
		"Changed the variable UPLOAD_MAX_MB | You | web in Default",
		"A new version of web failed | acme-dev pushed “Move to Node 24”. The old version stayed online | web in Default",
		"A new version of web started | acme-dev pushed “Add checkout page” | web in Default",
	}
	if got := titles(all); !slices.Equal(got, want) || all.Total != 8 {
		t.Fatalf("total %d:\n%s", all.Total, strings.Join(got, "\n"))
	}
	for query, n := range map[string]int{
		"who=github": 2, "who=dermaga": 2, "who=you": 3, "project_id=" + other.ID: 1, "project_id=" + store.DefaultProjectID: 4,
		"who=github&project_id=" + other.ID: 0, "q=checkout": 1, "q=NEW+VERSION": 2, "q=acme-dev": 2, "q=%25": 0, "q=203.0.113": 0,
		"since=" + time.Now().Add(time.Hour).UTC().Format(time.RFC3339): 0,
	} {
		if resp := activityOf(t, srv, token, "limit=1&"+query); resp.Total != n || len(resp.Logs) != min(n, 1) {
			t.Errorf("%s: total %d with %d rows, want %d", query, resp.Total, len(resp.Logs), n)
		}
	}
	for _, bad := range []string{"who=nobody", "since=yesterday"} {
		if rr := doAPIReq(srv, http.MethodGet, "/api/audit-logs?"+bad, token, nil); rr.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rr.Code)
		}
	}
	if rr := doAPIReq(srv, http.MethodGet, "/api/audit-logs?limit=100", token, nil); strings.Contains(rr.Body.String(), "203.0.113.9") {
		t.Error("the address of a wrong sign-in left the server")
	}

	// the app is gone: its name comes from the stored description
	if err := st.DeleteApp(ctx, app.ID); err != nil {
		t.Fatal(err)
	}
	if got := titles(activityOf(t, srv, token, "limit=1&q=queued")); !slices.Equal(got, []string{"queued | acme-dev pushed “Add checkout page” | Server"}) {
		t.Fatalf("after the app is gone: %q", got)
	}
}

// The file holds the filtered rows, and no cell of it runs as a formula.
func TestActivity_File_AUD2(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	for _, desc := range []string{"=HYPERLINK(1)", "+1", "-1", "@x", "\tx", "\rx", "plain, \"quoted\""} {
		_ = st.RecordAudit(ctx, "panel", "admin", "unknown", desc, nil, nil)
	}
	_ = st.RecordAudit(ctx, "webhook", "github", "unknown", "from GitHub", nil, nil)
	rr := doAPIReq(srv, http.MethodGet, "/api/audit-logs/file?who=you", token, nil)
	if rr.Code != http.StatusOK || !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/csv") || !strings.Contains(rr.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("%d %v", rr.Code, rr.Header())
	}
	rows, err := csv.NewReader(rr.Body).ReadAll()
	if err != nil || len(rows) != 8 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	var cells []string
	for _, row := range rows[1:] {
		cells = append(cells, row[1])
	}
	if want := []string{`plain, "quoted"`, "'\rx", "'\tx", "'@x", "'-1", "'+1", "'=HYPERLINK(1)"}; !slices.Equal(cells, want) {
		t.Fatalf("cells %q", cells)
	}
	if rr := doAPIReq(srv, http.MethodGet, "/api/audit-logs/file", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("without sign-in: %d", rr.Code)
	}
}

// Every event the code records has a sentence, so the stored description is only for events from elsewhere.
func TestActivity_EveryEventHasASentence_AUD1(t *testing.T) {
	known := map[string]bool{}
	for key := range activityTexts {
		event, _, _ := strings.Cut(key, ".")
		known[event] = true
	}
	call := regexp.MustCompile(`(?s)(?:RecordAudit\([^"]*"[a-z_]+",\s*(?:"[a-z]*"|[A-Za-z.]+),\s*|auditDatabase\((?:ctx|r|bg|[a-z]+[A-Za-z.()]*), [a-z]+, |auditJob\([^"]*|logDomainEvent\([^"]*|beginDatabaseWork\([^"]*|changeDatabase\([^"]*)"([a-z_]+)"`)
	found := 0
	for _, dir := range []string{"../server", "../deploy", "../auth", "../update", "../reconciler", "../../cmd/dermaga"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			calls := regexp.MustCompile(`(?ms)^func [^\n]*(auditDatabase|auditJob|logDomainEvent|beginDatabaseWork|changeDatabase)\(.*?^}`).ReplaceAllString(string(src), "")
			for _, m := range call.FindAllStringSubmatch(calls, -1) {
				found++
				if ev := m[1]; !known[ev] && ev != "update_" {
					t.Errorf("%s records %q, which has no sentence", f, ev)
				}
			}
		}
	}
	if found < 80 {
		t.Fatalf("found only %d recorded events: the pattern no longer fits the code", found)
	}
}

func TestSigninBlocks_ReplayTheFirewall_HOST8(t *testing.T) {
	now := time.Date(2026, 12, 23, 16, 30, 0, 0, time.UTC)
	every := func(start time.Time, step time.Duration, n int) (out []time.Time) {
		for i := range n {
			out = append(out, start.Add(time.Duration(i)*step))
		}
		return out
	}
	blocked, today := firewallBlocks(map[string][]time.Time{
		"198.51.100.1": every(now.Add(-20*time.Minute), 30*time.Second, 12),           // the 10th at -15.5 min
		"198.51.100.2": every(now.Add(-20*time.Minute), 30*time.Second, 9),            // one too few
		"198.51.100.3": every(now.Add(-3*time.Hour), 2*time.Minute, 60),               // never 10 in 10 minutes
		"198.51.100.4": every(now.Add(-2*time.Hour), time.Second, 10),                 // over an hour ago
		"127.0.0.1":    every(now.Add(-time.Minute), time.Second, 20),                 // the tunnel is never blocked
		"198.51.100.5": every(now.Add(-24*time.Hour-30*time.Minute), time.Second, 10), // yesterday
	}, now)
	if today != 2 || len(blocked) != 1 {
		t.Fatalf("today %d, blocked %+v", today, blocked)
	}
	b := blocked[0]
	if b.Address != "198.51.100.1" || b.Tries != 12 || !b.ByFirewall || !b.Until.Equal(now.Add(-20*time.Minute+270*time.Second+time.Hour)) {
		t.Fatalf("blocked %+v", b)
	}
}

func TestSigninBlocks_ListAndUnblock_ADM2(t *testing.T) {
	srv, _, _, token := setupAppsTestServer(t)
	for range 4 {
		srv.rateLimiter.RecordFailure("198.51.100.7")
	}
	var resp SigninProtectionResponse
	_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, "/api/settings/signin-blocks", token, nil).Body.Bytes(), &resp)
	if resp.Tries != 10 || resp.WindowMinutes != 10 || resp.BlockMinutes != 60 || len(resp.Blocked) != 1 || resp.Blocked[0].Address != "198.51.100.7" || resp.Blocked[0].ByFirewall {
		t.Fatalf("%+v", resp)
	}
	if rr := doAPIReq(srv, http.MethodDelete, "/api/settings/signin-blocks", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("without sign-in: %d", rr.Code)
	}
	_ = json.Unmarshal(doAPIReq(srv, http.MethodDelete, "/api/settings/signin-blocks", token, nil).Body.Bytes(), &resp)
	if len(resp.Blocked) != 0 {
		t.Fatalf("still blocked: %+v", resp.Blocked)
	}
	if _, ok := srv.rateLimiter.Begin("198.51.100.7"); !ok {
		t.Fatal("the address still has to wait")
	}
}

// The numbers in the panel are the ones the installer writes for fail2ban.
func TestSigninBlocks_NumbersMatchTheInstaller_HOST8(t *testing.T) {
	src, err := os.ReadFile("../../install/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, jail, _ := strings.Cut(string(src), "[dermaga-panel]\nenabled = true")
	jail, _, _ = strings.Cut(jail, "\n\n")
	for _, line := range []string{"maxretry = 10", "findtime = 10m", "bantime = 1h", "bantime.increment = false"} {
		if !strings.Contains(jail, "\n"+line) {
			t.Errorf("the jail no longer says %q: change signinBlock* too", line)
		}
	}
	if signinBlockTries != 10 || signinBlockWindow != 10*time.Minute || signinBlockFor != time.Hour {
		t.Error("signinBlock* differ from the jail")
	}
}

func TestAutomaticChecks_SaveAndHideRestart(t *testing.T) {
	srv, _, fh, token := setupAppsTestServer(t)
	_ = fh.WriteFileAtomic(doctor.RestartFlag, nil, 0644)
	restart := func() string {
		var resp HealthChecksResponse
		_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, "/api/settings/health", token, nil).Body.Bytes(), &resp)
		for _, c := range resp.Checks {
			if c.Name == doctor.RestartCheck {
				return c.Status
			}
		}
		return "hidden"
	}
	if got := restart(); got != "warn" {
		t.Fatalf("a waiting restart shows as %q", got)
	}
	if rr := doAPIReq(srv, http.MethodPut, "/api/settings/checks", token, map[string]bool{"restart": false}); rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if got := srv.automaticChecks(context.Background()); !got.Disk || !got.Certificates || got.Restart {
		t.Fatalf("saved %+v", got)
	}
	if got := restart(); got != "hidden" {
		t.Fatalf("a check that is off shows as %q", got)
	}
}

func TestCertificates_NewAndRenewedAreRecorded(t *testing.T) {
	srv, st, _, _ := setupAppsTestServer(t)
	ctx := context.Background()
	day := func(n int) traefik.Certificate {
		return traefik.Certificate{NotAfter: time.Date(2027, 1, n, 0, 0, 0, 0, time.UTC)}
	}
	srv.noteCertificates(ctx, map[string]traefik.Certificate{"a.example.com": day(1)})                          // the first look is not news
	srv.noteCertificates(ctx, map[string]traefik.Certificate{"a.example.com": day(1), "b.example.com": day(2)}) // new
	srv.noteCertificates(ctx, map[string]traefik.Certificate{"a.example.com": day(9), "b.example.com": day(2)}) // renewed
	srv.noteCertificates(ctx, map[string]traefik.Certificate{"a.example.com": day(9), "b.example.com": day(2)})
	logs, _ := st.ListAuditLogs(ctx, store.AuditFilter{Who: "dermaga"})
	var got []string
	for _, l := range logs {
		got = append(got, l.Event+" "+l.Description)
	}
	if want := []string{"cert_renewed Renewed the certificate of a.example.com", "cert_created Made the certificate of b.example.com"}; !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

// A full disk is cleaned at once, but not every minute when that does not help.
func TestAutomaticChecks_CleansAFullDisk_DISK3(t *testing.T) {
	srv, _, fh, _ := setupAppsTestServer(t)
	now := time.Now()
	prunes := func() (n int) {
		for _, c := range fh.Calls() {
			if c.Name == "podman" && slices.Equal(c.Args, []string{"image", "prune", "-f"}) {
				n++
			}
		}
		return n
	}
	for _, step := range []struct {
		pct   int
		after time.Duration
		want  int
	}{{85, 0, 0}, {86, 0, 1}, {99, time.Minute, 1}, {99, 6 * time.Hour, 2}} {
		srv.cleanWhenFull(context.Background(), step.pct, now.Add(step.after))
		if got := prunes(); got != step.want {
			t.Fatalf("at %d%% after %s: %d clean-ups, want %d", step.pct, step.after, got, step.want)
		}
	}
}

func TestRestartTraefik(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	const path = "/api/system/traefik/restart"
	if rr := doAPIReq(srv, http.MethodPost, path, "", nil); rr.Code != http.StatusUnauthorized || len(fh.Calls()) != 0 {
		t.Fatalf("without sign-in: %d, %v", rr.Code, fh.Calls())
	}
	if rr := doAPIReq(srv, http.MethodPost, path, token, nil); rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if c := fh.Calls(); len(c) != 1 || c[0].Name != "systemctl" || !slices.Equal(c[0].Args, []string{"--user", "restart", "traefik.service"}) {
		t.Fatalf("ran %v", c)
	}
	fh.CommandMock = func(string, ...string) ([]byte, error) { return []byte("unit failed"), errors.New("exit 1") }
	if rr := doAPIReq(srv, http.MethodPost, path, token, nil); rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "unit failed") {
		t.Fatalf("a failed restart: %d %s", rr.Code, rr.Body)
	}
	logs, _ := st.ListAuditLogs(context.Background(), store.AuditFilter{})
	if len(logs) != 2 || logs[0].Event != "traefik_restart" || logs[1].Event != "traefik_restart" {
		t.Fatalf("recorded %+v", logs)
	}
}
