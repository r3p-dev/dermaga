package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dermaga/internal/store"
	"dermaga/internal/update"
)

func releaseServer(t *testing.T, bin []byte) *httptest.Server {
	t.Helper()
	sum := sha256.Sum256(bin)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"tag_name": "v0.10.0", "body": "### Added\n- Updates\n\n### Upgrade\n- **No Traefik restart**",
				"html_url": "https://github.com/r3p-dev/dermaga/releases/tag/v0.10.0", "published_at": "2026-12-03T10:00:00Z",
				"assets": []map[string]any{
					{"name": "dermaga-linux-amd64", "browser_download_url": srv.URL + "/bin"},
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/sums"},
				},
			}})
		case r.URL.Path == "/bin":
			_, _ = w.Write(bin)
		case r.URL.Path == "/sums":
			_, _ = w.Write([]byte(hex.EncodeToString(sum[:]) + "  dermaga-linux-amd64\n"))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHealthIsPublicAndReportsVersionUPD3(t *testing.T) {
	srv, _, _, _ := setupAppsTestServer(t)
	srv.cfg.Version = "v0.10.0"
	rr := doAPIReq(srv, http.MethodGet, "/api/health", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d", rr.Code)
	}
	var h HealthResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &h); err != nil || h.Version != "v0.10.0" {
		t.Fatalf("body %s (%v)", rr.Body.String(), err)
	}
}

func TestUpdatesAPI_UPD1_UPD2(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	rel := releaseServer(t, []byte("new dermaga"))
	m := &update.Manager{
		Source: update.Source{ReleasesURL: rel.URL + "/releases", HTTP: rel.Client()}, Host: fh, Store: s,
		Current: "v0.9.0", Arch: "amd64", Bin: "/home/server/.local/bin/dermaga", ResultPath: "/tmp/update-result.json",
		Busy: srv.cfg.Deploy.Busy,
	}
	srv.cfg.Updates = m

	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/api/updates"}, {http.MethodPost, "/api/updates/check"}, {http.MethodPost, "/api/updates/apply"},
	} {
		if rr := doAPIReq(srv, c.method, c.path, "", nil); rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s unauthenticated = %d", c.method, c.path, rr.Code)
		}
	}

	rr := doAPIReq(srv, http.MethodGet, "/api/updates", token, nil)
	var st UpdateStatusResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &st)
	if rr.Code != http.StatusOK || st.State != "idle" || st.Current != "v0.9.0" || st.Available != nil || st.CheckedAt != nil {
		t.Fatalf("before a check: %d %s", rr.Code, rr.Body.String())
	}

	if rr := doAPIReq(srv, http.MethodPost, "/api/updates/apply", token, UpdateApplyRequest{Tag: "v0.10.0"}); rr.Code != http.StatusConflict {
		t.Fatalf("apply before check = %d %s", rr.Code, rr.Body.String())
	}

	rr = doAPIReq(srv, http.MethodPost, "/api/updates/check", token, nil)
	st = UpdateStatusResponse{}
	_ = json.Unmarshal(rr.Body.Bytes(), &st)
	if rr.Code != http.StatusOK || st.Available == nil || st.Available.Tag != "v0.10.0" ||
		st.Available.UpgradeNotes != "- **No Traefik restart**" || !strings.Contains(st.Available.Notes, "### Added") || st.CheckedAt == nil {
		t.Fatalf("after check: %d %s", rr.Code, rr.Body.String())
	}

	if rr := doAPIReq(srv, http.MethodPost, "/api/updates/apply", token, UpdateApplyRequest{Tag: "v0.10.0"}); rr.Code != http.StatusAccepted {
		t.Fatalf("apply = %d %s", rr.Code, rr.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		st = UpdateStatusResponse{}
		_ = json.Unmarshal(doAPIReq(srv, http.MethodGet, "/api/updates", token, nil).Body.Bytes(), &st)
		if st.State == "restarting" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("state %q message %q", st.State, st.Message)
		}
		time.Sleep(10 * time.Millisecond)
	}
	logs, _ := s.ListAuditLogs(context.Background(), store.AuditFilter{Limit: 20})
	found := false
	for _, l := range logs {
		found = found || l.Event == "update_started"
	}
	if !found {
		t.Fatal("update_started missing from the audit log")
	}
}

func TestUpdatesAPICheckFailureIs502NFR4(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	srv.cfg.Updates = &update.Manager{Source: update.Source{ReleasesURL: "http://127.0.0.1:1/releases"}, Host: fh, Store: s, Current: "v0.9.0"}
	rr := doAPIReq(srv, http.MethodPost, "/api/updates/check", token, nil)
	if rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "could not reach the release page") {
		t.Fatalf("got %d %s", rr.Code, rr.Body.String())
	}
}
