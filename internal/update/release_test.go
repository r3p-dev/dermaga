package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type fakeRelease struct {
	Tag        string
	Prerelease bool
	Draft      bool
	Body       string
}

// fakeGitHub serves a releases list and its assets like GitHub's REST API does.
func fakeGitHub(t *testing.T, releases []fakeRelease, binary []byte, checksums string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch {
		case r.URL.Path == "/releases":
			var out []map[string]any
			for _, rel := range releases {
				out = append(out, map[string]any{
					"tag_name": rel.Tag, "prerelease": rel.Prerelease, "draft": rel.Draft, "body": rel.Body,
					"html_url": "https://github.com/r3p-dev/dermaga/releases/tag/" + rel.Tag, "published_at": "2026-12-03T10:00:00Z",
					"assets": []map[string]any{
						{"name": "dermaga-linux-amd64", "browser_download_url": srv.URL + "/dl/" + rel.Tag + "/dermaga-linux-amd64"},
						{"name": "checksums.txt", "browser_download_url": srv.URL + "/dl/" + rel.Tag + "/checksums.txt"},
					},
				})
			}
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasSuffix(r.URL.Path, "/dermaga-linux-amd64"):
			_, _ = w.Write(binary)
		case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
			_, _ = w.Write([]byte(checksums))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestLatestPicksNewerStableForStableServerUPD1(t *testing.T) {
	srv, _ := fakeGitHub(t, []fakeRelease{
		{Tag: "v0.11.0-rc.1", Prerelease: true},
		{Tag: "v0.10.0"},
		{Tag: "v0.12.0", Draft: true},
		{Tag: "v0.9.0"},
	}, nil, "")
	src := Source{ReleasesURL: srv.URL + "/releases", HTTP: srv.Client()}
	rel, err := src.Latest(context.Background(), "v0.9.0")
	if err != nil {
		t.Fatal(err)
	}
	if rel == nil || rel.Tag != "v0.10.0" {
		t.Fatalf("want v0.10.0 (no drafts, no pre-releases for a stable server), got %+v", rel)
	}
}

func TestLatestOffersPreReleasesToPreReleaseServer(t *testing.T) {
	srv, _ := fakeGitHub(t, []fakeRelease{
		{Tag: "v0.10.0-rc.10", Prerelease: true},
		{Tag: "v0.10.0-rc.2", Prerelease: true},
		{Tag: "v0.9.0"},
	}, nil, "")
	src := Source{ReleasesURL: srv.URL + "/releases", HTTP: srv.Client()}
	rel, err := src.Latest(context.Background(), "v0.10.0-rc.1")
	if err != nil {
		t.Fatal(err)
	}
	if rel == nil || rel.Tag != "v0.10.0-rc.10" {
		t.Fatalf("want v0.10.0-rc.10 (numeric pre-release order), got %+v", rel)
	}
}

func TestLatestNoneWhenCurrent(t *testing.T) {
	srv, _ := fakeGitHub(t, []fakeRelease{{Tag: "v0.10.0"}, {Tag: "v0.9.0"}}, nil, "")
	src := Source{ReleasesURL: srv.URL + "/releases", HTTP: srv.Client()}
	rel, err := src.Latest(context.Background(), "v0.10.0")
	if err != nil || rel != nil {
		t.Fatalf("want no update, got %+v, %v", rel, err)
	}
}

func TestLatestRefusesDevBuild(t *testing.T) {
	src := Source{ReleasesURL: "http://127.0.0.1:1/releases"}
	if _, err := src.Latest(context.Background(), "dev"); !errors.Is(err, ErrNotARelease) {
		t.Fatalf("want ErrNotARelease, got %v", err)
	}
}

func TestLatestGitHubDownIsPlainError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	src := Source{ReleasesURL: srv.URL + "/releases", HTTP: srv.Client()}
	_, err := src.Latest(context.Background(), "v0.9.0")
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("want an error naming the status, got %v", err)
	}
}

func TestUpgradeNotes(t *testing.T) {
	body := "### Added\n- a\n\n### Upgrade\n- **No Traefik restart**: x\n- y\n\n### Fixed\n- z\n"
	if got := UpgradeNotes(body); got != "- **No Traefik restart**: x\n- y" {
		t.Fatalf("got %q", got)
	}
	if got := UpgradeNotes("### Added\n- a\n"); got != "" {
		t.Fatalf("want empty, got %q", got)
	}
}

func TestDownloadVerifiesChecksumSEC22(t *testing.T) {
	bin := []byte("new dermaga binary")
	good := fmt.Sprintf("%s  dermaga-linux-arm64\n%s  dermaga-linux-amd64\n", strings.Repeat("0", 64), sum(bin))
	srv, _ := fakeGitHub(t, []fakeRelease{{Tag: "v0.10.0"}}, bin, good)
	src := Source{ReleasesURL: srv.URL + "/releases", HTTP: srv.Client()}
	rel, err := src.Latest(context.Background(), "v0.9.0")
	if err != nil {
		t.Fatal(err)
	}
	data, digest, err := src.Download(context.Background(), rel, "amd64")
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if string(data) != string(bin) || digest != sum(bin) {
		t.Fatalf("got %q %s", data, digest)
	}
}

func TestDownloadRefusesTamperedBinarySEC22(t *testing.T) {
	bin := []byte("tampered binary")
	srv, _ := fakeGitHub(t, []fakeRelease{{Tag: "v0.10.0"}}, bin, sum([]byte("original"))+"  dermaga-linux-amd64\n")
	src := Source{ReleasesURL: srv.URL + "/releases", HTTP: srv.Client()}
	rel, _ := src.Latest(context.Background(), "v0.9.0")
	_, _, err := src.Download(context.Background(), rel, "amd64")
	if !errors.Is(err, ErrChecksum) {
		t.Fatalf("want ErrChecksum, got %v", err)
	}
}

func TestDownloadRefusesMissingChecksumSEC22(t *testing.T) {
	bin := []byte("binary")
	srv, _ := fakeGitHub(t, []fakeRelease{{Tag: "v0.10.0"}}, bin, sum(bin)+"  dermaga-linux-arm64\n")
	src := Source{ReleasesURL: srv.URL + "/releases", HTTP: srv.Client()}
	rel, _ := src.Latest(context.Background(), "v0.9.0")
	if _, _, err := src.Download(context.Background(), rel, "amd64"); !errors.Is(err, ErrChecksum) {
		t.Fatalf("want ErrChecksum for a release without our checksum, got %v", err)
	}
}

func TestDownloadRefusesMissingAsset(t *testing.T) {
	srv, _ := fakeGitHub(t, []fakeRelease{{Tag: "v0.10.0"}}, nil, "")
	src := Source{ReleasesURL: srv.URL + "/releases", HTTP: srv.Client()}
	rel, _ := src.Latest(context.Background(), "v0.9.0")
	if _, _, err := src.Download(context.Background(), rel, "riscv64"); err == nil || !strings.Contains(err.Error(), "dermaga-linux-riscv64") {
		t.Fatalf("want an error naming the missing asset, got %v", err)
	}
}

func TestValidateReleasesURL(t *testing.T) {
	for _, ok := range []string{DefaultReleasesURL, "http://127.0.0.1:8088/releases", "http://localhost:9/r"} {
		if err := ValidateReleasesURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://example.com/releases", "ftp://x", "", "https://"} {
		if err := ValidateReleasesURL(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}
