// Package update checks for a new dermaga release when the user asks, downloads and verifies it,
// and replaces the running binary under a supervising job that restores the previous version
// when the new one does not start (UPD-1–UPD-4, SEC-22).
package update

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"dermaga/internal/name"
)

// DefaultReleasesURL is the only place dermaga contacts on its own behalf, and only when the user
// clicks "Check for updates" (NFR-8).
const DefaultReleasesURL = "https://api.github.com/repos/r3p-dev/" + name.ProjectName + "/releases"

// ReleasesURLEnv points the check at a test release source (set by a drop-in on dermaga-vm only);
// doctor warns while it is set, like the DNS resolver override (DEC-44).
const ReleasesURLEnv = "DERMAGA_RELEASES_URL"

const (
	maxBinaryBytes    = 256 << 20
	maxChecksumsBytes = 64 << 10
	maxListBytes      = 8 << 20
)

var (
	ErrNotARelease = errors.New("this dermaga is a development build; updates are for release builds")
	ErrChecksum    = errors.New("checksum not verified")
)

// Release is one published release of dermaga.
type Release struct {
	Tag         string
	Prerelease  bool
	Notes       string
	URL         string
	PublishedAt time.Time
	assets      map[string]string // asset name -> download URL
}

// Source reads releases from GitHub's REST API (or a test source with the same shape).
type Source struct {
	ReleasesURL string
	HTTP        *http.Client
}

// ValidateReleasesURL allows https, and plain http only to this machine (the VM's test source).
func ValidateReleasesURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%s is not a URL", raw)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if h := u.Hostname(); h == "localhost" || net.ParseIP(h).IsLoopback() {
			return nil
		}
	}
	return fmt.Errorf("%s: only https, or http to this machine, is allowed", raw)
}

func (s Source) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{
		Timeout: 5 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 {
				return errors.New("too many redirects")
			}
			if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
				return errors.New("refusing a redirect from https to " + req.URL.Scheme)
			}
			return nil
		},
	}
}

func (s Source) get(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", name.ProjectName)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", req.URL.Host, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", rawURL, limit)
	}
	return data, nil
}

// Latest returns the newest release above current, or nil when current is the newest. A server
// running a pre-release is offered pre-releases too; a stable one only stable releases.
func (s Source) Latest(ctx context.Context, current string) (*Release, error) {
	if !semver.IsValid(current) {
		return nil, ErrNotARelease
	}
	data, err := s.get(ctx, s.ReleasesURL+"?per_page=50", maxListBytes)
	if err != nil {
		return nil, fmt.Errorf("could not reach the release page: %w", err)
	}
	var list []struct {
		Tag         string    `json:"tag_name"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
		Body        string    `json:"body"`
		HTMLURL     string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
		Assets      []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("reading the release list: %w", err)
	}
	allowPre := semver.Prerelease(current) != ""
	var best *Release
	for _, r := range list {
		if r.Draft || !semver.IsValid(r.Tag) || (semver.Prerelease(r.Tag) != "" && !allowPre) {
			continue
		}
		if semver.Compare(r.Tag, current) <= 0 || (best != nil && semver.Compare(r.Tag, best.Tag) <= 0) {
			continue
		}
		best = &Release{Tag: r.Tag, Prerelease: r.Prerelease, Notes: r.Body, URL: r.HTMLURL, PublishedAt: r.PublishedAt,
			assets: map[string]string{}}
		for _, a := range r.Assets {
			best.assets[a.Name] = a.URL
		}
	}
	return best, nil
}

// Download fetches the binary for arch and returns it only when its SHA-256 matches the line for
// it in the same release's checksums.txt (SEC-22).
func (s Source) Download(ctx context.Context, r *Release, arch string) ([]byte, string, error) {
	asset := "dermaga-linux-" + arch
	binURL, sumsURL := r.assets[asset], r.assets["checksums.txt"]
	if binURL == "" {
		return nil, "", fmt.Errorf("%s has no %s", r.Tag, asset)
	}
	if sumsURL == "" {
		return nil, "", fmt.Errorf("%w: %s has no checksums.txt", ErrChecksum, r.Tag)
	}
	sums, err := s.get(ctx, sumsURL, maxChecksumsBytes)
	if err != nil {
		return nil, "", fmt.Errorf("%w: downloading checksums.txt: %v", ErrChecksum, err)
	}
	want := checksumFor(sums, asset)
	if want == "" {
		return nil, "", fmt.Errorf("%w: checksums.txt of %s has no line for %s", ErrChecksum, r.Tag, asset)
	}
	data, err := s.get(ctx, binURL, maxBinaryBytes)
	if err != nil {
		return nil, "", fmt.Errorf("downloading %s: %w", asset, err)
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != want {
		return nil, "", fmt.Errorf("%w: %s of %s has SHA-256 %s, checksums.txt says %s", ErrChecksum, asset, r.Tag,
			hex.EncodeToString(got[:]), want)
	}
	return data, want, nil
}

// checksumFor reads a sha256sum-style file ("<hex>  <name>" or "<hex> *<name>"), like the installer.
func checksumFor(sums []byte, asset string) string {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && (f[1] == asset || f[1] == "*"+asset) && len(f[0]) == 64 {
			if _, err := hex.DecodeString(f[0]); err == nil {
				return strings.ToLower(f[0])
			}
		}
	}
	return ""
}

// UpgradeNotes returns the body of the "### Upgrade" section of a release's notes (the CHANGELOG
// section that says, among other things, whether Traefik restarts).
func UpgradeNotes(notes string) string {
	var out []string
	in := false
	for _, line := range strings.Split(notes, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") {
			if in {
				break
			}
			in = strings.EqualFold(strings.TrimSpace(strings.TrimLeft(t, "#")), "upgrade")
			continue
		}
		if in {
			out = append(out, strings.TrimRight(line, "\r "))
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
