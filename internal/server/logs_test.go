package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dermaga/internal/auth"
	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

// shortTimeoutServer serves srv over a real connection with the panel's timeouts scaled down.
func shortTimeoutServer(t *testing.T, srv *Server) *httptest.Server {
	t.Helper()
	ts := httptest.NewUnstartedServer(srv.httpServer.Handler)
	ts.Config.ReadTimeout, ts.Config.WriteTimeout = 150*time.Millisecond, 150*time.Millisecond
	ts.Start()
	t.Cleanup(ts.Close)
	return ts
}

func sendReal(t *testing.T, ts *httptest.Server, method, path, token string, body ...string) (*http.Response, []byte, error) {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(strings.Join(body, "")))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", ts.URL)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: token})
	resp, err := ts.Client().Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	return resp, got, err
}

func seedLiveApp(t *testing.T, srv *Server, st *store.Store, env map[string]string) {
	t.Helper()
	ctx := context.Background()
	sealed, err := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", env)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateApp(ctx, &store.App{ID: "app_live", Name: "live", Port: 80, HealthType: "none", EnvEncrypted: sealed}); err != nil {
		t.Fatal(err)
	}
	dep, err := srv.cfg.Deploy.Enqueue(ctx, "app_live", "manual", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishSwitch(ctx, "app_live", dep.ID, "", ""); err != nil {
		t.Fatal(err)
	}
}

// The live release still prints the value it was started with after the variable changed (SEC-9).
func TestRuntimeLogsMaskTheReleasesOwnSecrets_SEC9(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	seedLiveApp(t, srv, st, map[string]string{"KEY": "started-with-this"})
	app, _ := st.GetApp(ctx, "app_live")
	sealedLater, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"KEY": "changed-later"})
	if _, err := st.SaveAppEnvTx(ctx, app.ID, nil, func(_, bt string, refs []store.EnvReference) (string, string, []store.EnvReference, error) {
		return sealedLater, bt, refs, nil
	}); err != nil {
		t.Fatal(err)
	}
	fh.StreamMock = func(_ context.Context, _ []string, onLine func(string), _ string, _ ...string) error {
		onLine("key=started-with-this next=changed-later")
		return nil
	}
	rr := doAPIReq(srv, http.MethodGet, "/api/apps/app_live/logs/stream?follow=false", token, nil)
	if body := rr.Body.String(); !strings.Contains(body, "key=") || strings.Contains(body, "started-with-this") || strings.Contains(body, "changed-later") {
		t.Fatalf("log not masked:\n%s", body)
	}
}

// The panel's read timeout must not end a live log stream (LOG-2).
func TestLogStreamOutlivesReadTimeout_LOG2(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	seedLiveApp(t, srv, st, nil)
	fh.StreamMock = func(ctx context.Context, _ []string, onLine func(string), _ string, _ ...string) error {
		for i := range 10 {
			onLine(fmt.Sprintf("line %d", i))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
		return nil
	}
	_, body, err := sendReal(t, shortTimeoutServer(t, srv), http.MethodGet, "/api/apps/app_live/logs/stream", token)
	if err != nil || !strings.Contains(string(body), "line 9") {
		t.Fatalf("stream cut (%v):\n%s", err, body)
	}
}
