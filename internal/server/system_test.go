package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"dermaga/internal/store"
)

func TestSystemAndHealthAPIs_DASH1_DASH3_DOC1(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	ctx := context.Background()

	// Unauthenticated -> 401.
	if rr := doAPIReq(srv, http.MethodGet, "/api/system", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("/api/system unauth = %d, want 401", rr.Code)
	}
	if rr := doAPIReq(srv, http.MethodPost, "/api/system/cleanup", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("/api/system/cleanup unauth = %d, want 401", rr.Code)
	}
	if rr := doAPIReq(srv, http.MethodGet, "/api/settings/health", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("/api/settings/health unauth = %d, want 401", rr.Code)
	}

	_ = fh.WriteFileAtomic("/var/run/reboot-required", []byte("*** System restart required ***\n"), 0644)
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			if len(args) > 0 && args[0] == "--output=pcent" {
				return []byte("Use%\n 88%\n"), nil
			}
			return []byte("100000000 88000000 12000000 88%\n"), nil
		}
		if name == "podman" && len(args) >= 1 && args[0] == "version" {
			return []byte("5.4.2\n"), nil
		}
		if name == "podman" && len(args) >= 2 && args[0] == "system" && args[1] == "df" {
			return []byte(`{"Images":[{"Size":1000,"Reclaimable":200}],"Containers":[],"BuildCache":[]}`), nil
		}
		if name == "systemctl" && len(args) >= 2 && args[1] == "is-active" {
			return []byte("active\n"), nil
		}
		if name == "apt-get" {
			return []byte("Inst libssl3 (3.5.0-1 Debian-Security:13/stable)\n"), nil
		}
		return nil, nil
	}

	// GET /api/system
	rr := doAPIReq(srv, http.MethodGet, "/api/system", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/system = %d: %s", rr.Code, rr.Body.String())
	}
	var sys SystemInfoResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &sys)
	if sys.CPUCores <= 0 || sys.MemTotalBytes <= 0 || sys.MemAvailableBytes <= 0 || !sys.RebootRequired || sys.Disk.UsedPercent != 88 {
		t.Fatalf("unexpected system info: %+v", sys)
	}

	// The slow part has its own answer, so the page does not wait for apt or Podman.
	for _, c := range fh.Calls() {
		if c.Name == "apt-get" || c.Name == "podman" && c.Args[0] == "system" {
			t.Errorf("GET /api/system waits for %s %v", c.Name, c.Args)
		}
	}
	if rr := doAPIReq(srv, http.MethodGet, "/api/system/details", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("/api/system/details unauth = %d, want 401", rr.Code)
	}
	rr = doAPIReq(srv, http.MethodGet, "/api/system/details", token, nil)
	var details SystemDetailsResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &details)
	if rr.Code != http.StatusOK || details.PendingSecurityUpdates != 1 || len(details.Categories) != 5 {
		t.Fatalf("GET /api/system/details = %d: %s", rr.Code, rr.Body.String())
	}

	// POST /api/system/cleanup
	rr = doAPIReq(srv, http.MethodPost, "/api/system/cleanup", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/system/cleanup = %d: %s", rr.Code, rr.Body.String())
	}

	// GET /api/settings/health
	rr = doAPIReq(srv, http.MethodGet, "/api/settings/health", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/settings/health = %d: %s", rr.Code, rr.Body.String())
	}
	var health HealthChecksResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &health)
	if len(health.Checks) == 0 {
		t.Fatalf("expected doctor checks, got 0")
	}

	// GET /api/server/status includes DASH-3 warnings (88% disk warning).
	_ = s.CreateApp(ctx, &store.App{ID: "app_1", Name: "web", RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none"})
	rr = doAPIReq(srv, http.MethodGet, "/api/server/status", token, nil)
	var st ServerStatus
	_ = json.Unmarshal(rr.Body.Bytes(), &st)
	foundDiskWarn := false
	for _, w := range st.Warnings {
		if w.Category == "disk" && w.Severity == "warn" {
			foundDiskWarn = true
		}
	}
	if !foundDiskWarn {
		t.Fatalf("expected disk warning in server status warnings, got %+v", st.Warnings)
	}
}
