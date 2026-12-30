package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"dermaga/internal/auth"
	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

func parse[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%v in %s", err, raw)
	}
	return v
}

func TestProjectColorAPI_PRJ3(t *testing.T) {
	srv, _, _, token := setupAppsTestServer(t)
	rr := doAPIReq(srv, "POST", "/api/projects", token, map[string]string{"name": "shop"})
	p := parse[ProjectSummary](t, rr.Body.Bytes())
	if rr.Code != http.StatusCreated || p.Color != "orange" {
		t.Fatalf("a new project without a colour: %d %+v", rr.Code, p)
	}
	path := "/api/projects/" + p.ID
	// a new name alone keeps the colour the project had
	if got := parse[ProjectSummary](t, doAPIReq(srv, "PATCH", path, token, map[string]string{"name": "blog"}).Body.Bytes()); got.Color != "orange" {
		t.Fatalf("after a rename: %s", got.Color)
	}
	if got := parse[ProjectSummary](t, doAPIReq(srv, "PATCH", path, token, map[string]string{"name": "blog", "color": "blue"}).Body.Bytes()); got.Color != "blue" {
		t.Fatalf("picked: %s", got.Color)
	}
	for _, bad := range []string{"#ff0000", "red", "Blue"} {
		for method, at := range map[string]string{"PATCH": path, "POST": "/api/projects"} {
			if rr := doAPIReq(srv, method, at, token, map[string]string{"name": "x", "color": bad}); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"color"`) {
				t.Errorf("%s color %q: %d %s", method, bad, rr.Code, rr.Body.String())
			}
		}
	}
}

func TestStopStartRenameAPI_RUN4_APP17(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	seedReleases(t, srv, st)
	for _, action := range []string{"stop", "start", "copy", "rename"} {
		if rr := doAPIReq(srv, "POST", "/api/apps/app_shop/"+action, "", nil); rr.Code != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", action, rr.Code)
		}
		if rr := doAPIReq(srv, "POST", "/api/apps/nope/"+action, token, map[string]string{"name": "abc"}); rr.Code != http.StatusNotFound {
			t.Errorf("%s of an unknown app: %d", action, rr.Code)
		}
	}
	rr := doAPIReq(srv, "POST", "/api/apps/app_shop/stop", token, nil)
	if got := parse[AppDetailResponse](t, rr.Body.Bytes()); rr.Code != http.StatusOK || got.DesiredState != "stopped" || got.Runtime.State != "stopped" {
		t.Fatalf("stop: %d %s", rr.Code, rr.Body.String())
	}
	for path, body := range map[string]any{"copy": nil, "deploy": nil, "restart": nil, "rollback": map[string]string{"deployment_id": "dep_1"}} {
		if rr := doAPIReq(srv, "POST", "/api/apps/app_shop/"+path, token, body); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "stopped") {
			t.Errorf("%s of a stopped app: %d %s", path, rr.Code, rr.Body.String())
		}
	}
	rr = doAPIReq(srv, "POST", "/api/apps/app_shop/start", token, nil)
	if got := parse[AppDetailResponse](t, rr.Body.Bytes()); rr.Code != http.StatusOK || got.DesiredState != "running" {
		t.Fatalf("start: %d %s", rr.Code, rr.Body.String())
	}

	for field, body := range map[string]map[string]string{
		"name":        {"name": "Not a name"},
		"description": {"name": "shop", "description": strings.Repeat("x", 61)},
	} {
		if rr := doAPIReq(srv, "POST", "/api/apps/app_shop/rename", token, body); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"`+field+`"`) {
			t.Errorf("rename with a bad %s: %d %s", field, rr.Code, rr.Body.String())
		}
	}
	if rr := doAPIReq(srv, "POST", "/api/apps/app_shop/rename", token, map[string]string{"name": "shop", "description": "a\nb"}); rr.Code != http.StatusBadRequest {
		t.Errorf("two lines: %d", rr.Code)
	}
	rr = doAPIReq(srv, "POST", "/api/apps/app_shop/rename", token, map[string]string{"name": "store", "description": strings.Repeat("é", 60)})
	res := parse[RenameAppResponse](t, rr.Body.Bytes())
	if rr.Code != http.StatusOK || res.Deployment == nil || res.Deployment.Trigger != "copy" || res.Deployment.TriggeredBy != "admin" {
		t.Fatalf("rename: %d %s", rr.Code, rr.Body.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if d, _ := st.GetDeployment(context.Background(), res.Deployment.ID); d.Status == "active" {
			break
		} else if time.Now().After(deadline) || d.Status == "failed" {
			t.Fatalf("the fresh copy ended as %s: %s", d.Status, d.ErrorMessage)
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := parse[AppDetailResponse](t, doAPIReq(srv, "GET", "/api/apps/app_shop", token, nil).Body.Bytes())
	if got.Name != "store" || got.InternalAddress != "http://store:8080" || got.Deployments[0].Steps[0].State != "done" {
		t.Fatalf("after the rename: %+v", got)
	}
	// the first name stays taken for a new app
	rr = doAPIReq(srv, "POST", "/api/apps", token, map[string]any{"name": "shop", "repo_full_name": "octo/portfolio", "branch": "main", "port": 80, "health_type": "none", "internal_only": true, "skip_deploy": true})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"name"`) {
		t.Fatalf("a new app with the first name: %d %s", rr.Code, rr.Body.String())
	}
}

func TestDeploymentFiltersAPI_UI9(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	seedReleases(t, srv, st)
	for path, want := range map[string]int{
		"/api/deployments":                                       3,
		"/api/deployments?result=failed":                         1,
		"/api/deployments?result=online&period=7d":               1,
		"/api/deployments?project=" + store.DefaultProjectID:     3,
		"/api/deployments?q=shop&period=all":                     3,
		"/api/apps/app_shop/deployments?result=online":           1,
		"/api/apps/app_shop/deployments?result=failed&limit=100": 1,
	} {
		rr := doAPIReq(srv, "GET", path, token, nil)
		if got := parse[GlobalDeploymentsResponse](t, rr.Body.Bytes()); rr.Code != http.StatusOK || got.Total != want || len(got.Deployments) != want {
			t.Errorf("%s: %d, %d of %d, want %d", path, rr.Code, len(got.Deployments), got.Total, want)
		}
	}
	for _, path := range []string{"/api/deployments?result=nope", "/api/deployments?period=1y", "/api/deployments?project=nope", "/api/apps/app_shop/deployments?result=active"} {
		if rr := doAPIReq(srv, "GET", path, token, nil); rr.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", path, rr.Code)
		}
	}
}

// "Latest changes" on Home asks for real versions only: a push that deployed nothing takes no place (UI-9).
func TestDeploymentVersionsLeaveOutIgnoredPushes_UI9(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	seedReleases(t, srv, st)
	id := "app_shop"
	for range 4 {
		if err := st.RecordAudit(t.Context(), "webhook", "octo", "push_ignored", "ignored", &id, map[string]any{"message": "Cart page", "reason": "the app is stopped"}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(q string) GlobalDeploymentsResponse {
		return parse[GlobalDeploymentsResponse](t, doAPIReq(srv, "GET", "/api/deployments?limit=3"+q, token, nil).Body.Bytes())
	}
	if all := get(""); all.Total != 7 {
		t.Fatalf("the list of all has the pushes: %+v", all)
	}
	got := get("&result=versions")
	if got.Total != 3 || len(got.Deployments) != 3 {
		t.Fatalf("versions: %d of %d, want 3 of 3", len(got.Deployments), got.Total)
	}
	for _, d := range got.Deployments {
		if d.ID == "" || d.Status == "skipped" {
			t.Errorf("not a version: %+v", d)
		}
	}
}

func TestDeploymentStepStates_DEP10(t *testing.T) {
	srv, _, _, _ := setupAppsTestServer(t)
	now := time.Now().UTC().Format(time.RFC3339)
	open := `[{"key":"code","started_at":"` + now + `","ended_at":"` + now + `"},{"key":"build","started_at":"` + now + `"},{"key":"test"}]`
	for status, want := range map[string]string{"building": "done running waiting", "failed": "done stopped not_reached", "cancelled": "done stopped not_reached"} {
		var got []string
		for _, s := range srv.deploymentSteps(&store.App{}, &store.Deployment{Status: status, Steps: open}) {
			got = append(got, s.State)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %v, want %s", status, got, want)
		}
	}
	// a daemon that stopped while the old version drained never wrote the end of the last step
	stale := `[{"key":"tidy","started_at":"2026-01-01T00:00:00Z"}]`
	if s := srv.deploymentSteps(&store.App{}, &store.Deployment{Status: "active", Steps: stale}); s[0].State != "done" {
		t.Errorf("stale tidy step: %s", s[0].State)
	}
}

func TestLogSince_LOG1(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	seedLiveApp(t, srv, st, map[string]string{"KEY": "s3cret-value"})
	fh.StreamMock = func(_ context.Context, _ []string, onLine func(string), _ string, args ...string) error {
		onLine("key=s3cret-value " + strings.Join(args, " "))
		return nil
	}
	for since, want := range map[string]string{"15m": "-n 2000 --no-pager -o short-iso --since=-15min", "1h": "--since=-1h", "today": "--since=today"} {
		body := doAPIReq(srv, "GET", "/api/apps/app_live/logs/stream?follow=false&since="+since, token, nil).Body.String()
		if !strings.Contains(body, want) || strings.Contains(body, "s3cret-value") {
			t.Errorf("since=%s:\n%s", since, body)
		}
	}
	if rr := doAPIReq(srv, "GET", "/api/apps/app_live/logs/stream?follow=false&since=2020-01-01", token, nil); rr.Code != http.StatusBadRequest {
		t.Errorf("an unknown since: %d", rr.Code)
	}
}

// The QR code needs no second password within 10 minutes of signing in, counted for this session only (ADM-4).
func TestTOTPInitFreshSession_ADM4(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	hash := auth.HashSessionToken(token)
	sess, err := st.GetSession(context.Background(), hash)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := auth.GenerateSessionToken()
	for age, want := range map[time.Duration]int{0: http.StatusOK, 10*time.Minute - time.Second: http.StatusOK, 10 * time.Minute: http.StatusUnauthorized, 30 * time.Minute: http.StatusUnauthorized} {
		srv.cfg.Now = func() time.Time { return sess.CreatedAt.Add(age) }
		if rr := doAPIReq(srv, "POST", "/api/settings/totp/init", token, map[string]string{}); rr.Code != want {
			t.Errorf("session of %s: %d, want %d (%s)", age, rr.Code, want, rr.Body.String())
		}
	}
	// a second session that has just signed in does not help the old one
	srv.cfg.Now = time.Now
	if _, err := st.DB().Exec(`UPDATE sessions SET created_at = ? WHERE id = ?`, time.Now().Add(-30*time.Minute).UTC().Format(time.RFC3339), hash); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(context.Background(), auth.HashSessionToken(other), "admin", time.Now().Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if rr := doAPIReq(srv, "POST", "/api/settings/totp/init", token, map[string]string{}); rr.Code != http.StatusUnauthorized {
		t.Errorf("the age of another session counted: %d", rr.Code)
	}
	if rr := doAPIReq(srv, "POST", "/api/settings/totp/init", token, map[string]string{"current_password": "StrongPassword!123"}); rr.Code != http.StatusOK {
		t.Errorf("an old session with the password: %d %s", rr.Code, rr.Body.String())
	}
	srv.cfg.Now = func() time.Time { return sess.CreatedAt }
	if rr := doAPIReq(srv, "POST", "/api/settings/totp/disable", token, map[string]string{}); rr.Code == http.StatusOK {
		t.Error("turning it off must always ask")
	}
}

func TestVolumeDescription_VOL1(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	if err := st.CreateVolume(ctx, &store.Volume{ID: "vol_1", Name: "uploads"}); err != nil {
		t.Fatal(err)
	}
	if rr := doAPIReq(srv, "PATCH", "/api/volumes/vol_1", token, map[string]string{"description": " Files your visitors send "}); rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}
	if v, _ := st.GetVolume(ctx, "vol_1"); v.Description != "Files your visitors send" {
		t.Fatalf("stored %q", v.Description)
	}
	if rr := doAPIReq(srv, "PATCH", "/api/volumes/vol_1", token, map[string]string{"description": strings.Repeat("x", 61)}); rr.Code != http.StatusBadRequest {
		t.Fatalf("too long: %d", rr.Code)
	}
	if rr := doAPIReq(srv, "PATCH", "/api/volumes/nope", token, map[string]string{}); rr.Code != http.StatusNotFound {
		t.Fatalf("unknown: %d", rr.Code)
	}
}

func TestAlertTitlesNameTheWebsite_PRJ3(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	seedReleases(t, srv, st)
	p := parse[ProjectSummary](t, doAPIReq(srv, "POST", "/api/projects", token, map[string]string{"name": "gallery"}).Body.Bytes())
	if _, err := st.MoveAppToProject(context.Background(), "app_shop", p.ID, false); err != nil {
		t.Fatal(err)
	}
	ev := deploy.DeployEvent{AppID: "app_shop", AppName: "shop", DeploymentID: "dep_x", ReleaseNumber: 3}
	srv.OnDeployFailed(ev)
	srv.OnDeploySucceeded(ev)
	body := doAPIReq(srv, "GET", "/api/notifications", token, nil).Body.String()
	for _, want := range []string{"gallery could not update", "gallery got a new version"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q is not in %s", want, body)
		}
	}
}

func TestProbeTimesAPI_DEP1(t *testing.T) {
	srv, _, _, token, _ := setupDatabaseServer(t) // its registry is a stand-in
	rr := doAPIReq(srv, "POST", "/api/apps", token, CreateAppRequest{Name: "shop", SourceType: "image", ImageRef: "docker.io/library/nginx:1.27", Port: 80, HealthType: "none", InternalOnly: true, SkipDeploy: true})
	if rr.Code != http.StatusCreated && rr.Code != http.StatusAccepted {
		t.Fatalf("create: %d %s", rr.Code, rr.Body.String())
	}
	apps := parse[AppsListResponse](t, doAPIReq(srv, "GET", "/api/apps", token, nil).Body.Bytes())
	path := "/api/apps/" + apps.Apps[0].ID
	if d := parse[AppDetailResponse](t, doAPIReq(srv, "GET", path, token, nil).Body.Bytes()); d.HealthIntervalSec != 1 || d.HealthTryTimeoutSec != 5 {
		t.Fatalf("the built-in times: %d, %d", d.HealthIntervalSec, d.HealthTryTimeoutSec)
	}
	put := func(interval, try int) int {
		return doAPIReq(srv, "PATCH", path, token, UpdateAppSettingsRequest{ImageRef: "docker.io/library/nginx:1.27", Port: 80, HealthType: "none", HealthIntervalSec: interval, HealthTryTimeoutSec: try}).Code
	}
	if put(301, 5) != http.StatusBadRequest || put(3, -1) != http.StatusBadRequest {
		t.Fatal("times out of range must be refused")
	}
	if c := put(3, 7); c != http.StatusOK {
		t.Fatalf("save: %d", c)
	}
	if d := parse[AppDetailResponse](t, doAPIReq(srv, "GET", path, token, nil).Body.Bytes()); d.HealthIntervalSec != 3 || d.HealthTryTimeoutSec != 7 {
		t.Fatalf("saved times: %d, %d", d.HealthIntervalSec, d.HealthTryTimeoutSec)
	}
}
