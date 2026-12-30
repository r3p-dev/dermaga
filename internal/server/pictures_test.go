package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"dermaga/internal/auth"
	"dermaga/internal/picture"
	"dermaga/internal/store"
)

// A picture after each new version and once a day; only a signed-in browser gets it; the tile when
// there is none.
func TestWebsitePictures(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	var raw bytes.Buffer
	_ = png.Encode(&raw, image.NewGray(image.Rect(0, 0, 8, 4)))
	asked, status, tag := 0, http.StatusOK, `<meta property="og:image" content="/share.png">`
	web := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/share.png" {
			_, _ = w.Write(raw.Bytes())
			return
		}
		asked++
		w.WriteHeader(status)
		_, _ = w.Write([]byte(tag))
	}))
	defer web.Close()
	srv.cfg.Pictures, srv.cfg.PicturesDir = picture.NewFetcher(web.Listener.Addr().String()), "/data/pictures"
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	srv.cfg.Now = func() time.Time { return now }

	const id = "app_shop"
	stamp := now.Format(time.RFC3339)
	if err := st.CreateApp(ctx, &store.App{ID: id, Name: "shop", RepoOwner: "octo", RepoName: "portfolio", Port: 80, HealthType: "none"}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceDomains(ctx, id, []store.Domain{{ID: "d1", Domain: "shop.example.com", IsPrimary: true, DNSVerifiedAt: &stamp}}); err != nil {
		t.Fatal(err)
	}
	online := func(release string) {
		t.Helper()
		if err := st.CreateDeployment(ctx, &store.Deployment{ID: release, AppID: id, ReleaseNumber: len(release), Status: "active", StartedAt: stamp}); err != nil {
			t.Fatal(err)
		}
		if err := st.SetActiveRelease(ctx, id, release); err != nil {
			t.Fatal(err)
		}
	}
	shown := func() string {
		t.Helper()
		token, _ = auth.GenerateSessionToken() // days pass here, a session does not last that long
		_ = st.CreateSession(ctx, auth.HashSessionToken(token), "admin", now.Add(time.Hour))
		var list AppsListResponse
		_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, "/api/apps", token, nil).Body.Bytes(), &list)
		if len(list.Apps) != 1 {
			t.Fatalf("%+v", list)
		}
		return list.Apps[0].Picture
	}
	step := func(what string, wantAsked int, wantPicture bool) {
		t.Helper()
		srv.refreshPictures(ctx)
		if asked != wantAsked || (shown() != "") != wantPicture {
			t.Fatalf("%s: asked %d times, picture %q", what, asked, shown())
		}
	}
	if shown() != "" || asked != 0 {
		t.Fatal("opening a page must not start a fetch")
	}
	step("not online yet", 0, false)
	online("d")
	step("the first version", 1, true)
	step("a minute later", 1, true)

	url := shown()
	rr := doAPIReq(srv, http.MethodGet, url, token, nil)
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "image/jpeg" || rr.Header().Get("X-Content-Type-Options") != "nosniff" || rr.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("%d %v", rr.Code, rr.Header())
	}
	if rr := doAPIReq(srv, http.MethodGet, url, "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("without sign-in: %d", rr.Code)
	}
	if rr := doAPIReq(srv, http.MethodGet, "/api/apps/..%2f..%2fdermaga.db/picture", token, nil); rr.Code != http.StatusNotFound {
		t.Fatalf("a path as an ID: %d", rr.Code)
	}

	now = now.Add(23 * time.Hour)
	step("within a day", 1, true)
	now = now.Add(time.Hour)
	step("the next day", 2, true)
	if shown() == url {
		t.Fatal("a new picture keeps the old address, so the browser shows the old one")
	}

	// Stopped: no visit, and the last picture stays.
	setState := func(state string) {
		t.Helper()
		if err := st.SetAppDesiredState(ctx, id, state); err != nil {
			t.Fatal(err)
		}
	}
	setState(store.StateStopped)
	now = now.Add(48 * time.Hour)
	step("stopped", 2, true)
	setState(store.StateRunning)

	// In trouble: the picture stays, and the website is asked again after an hour.
	url = shown()
	status = http.StatusBadGateway
	step("an error page", 3, true)
	now = now.Add(59 * time.Minute)
	step("a failed try is a try", 3, true)
	now = now.Add(time.Minute)
	step("still in trouble", 4, true)
	online("d2")
	step("a new version in trouble", 5, true)
	if shown() != url {
		t.Fatal("the same picture got another address")
	}
	status = http.StatusOK
	now = now.Add(time.Hour)
	step("well again", 6, true)

	tag = "<p>no picture any more</p>"
	online("d33")
	step("a website without one", 7, false)
	if _, err := fh.ReadFile("/data/pictures/" + id); err == nil {
		t.Fatal("the old picture is still there")
	}
	now = now.Add(23 * time.Hour)
	step("no reason to hurry", 7, false)
	now = now.Add(time.Hour)
	tag = `<meta property="og:image" content="/share.png">`
	step("it has one again", 8, true)

	if err := st.DeleteApp(ctx, id); err != nil {
		t.Fatal(err)
	}
	srv.refreshPictures(ctx)
	if _, err := fh.ReadFile("/data/pictures/" + id); err == nil || len(srv.pictures(ctx)) != 0 {
		t.Fatalf("a deleted app leaves its picture: %v", srv.pictures(ctx))
	}
}
