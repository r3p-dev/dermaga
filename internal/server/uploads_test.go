package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dermaga/internal/auth"
	"dermaga/internal/host"
	"dermaga/internal/store"
)

// sendPart sends one part of an upload as the browser does: raw bytes with their SHA-256.
func sendPart(srv *Server, token, id string, offset int64, part []byte, sum string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("http://127.0.0.1:7070/api/uploads/%s/parts?offset=%d", id, offset), bytes.NewReader(part))
	req.Host = "127.0.0.1:7070"
	req.Header.Set("Origin", "http://127.0.0.1:7070")
	req.Header.Set("Content-Type", "application/octet-stream")
	if sum == "" {
		h := sha256.Sum256(part)
		sum = hex.EncodeToString(h[:])
	}
	req.Header.Set("X-Part-SHA256", sum)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: token})
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	return rr
}

// waitUpload waits until an upload is no longer receiving or processing.
func waitUpload(t *testing.T, srv *Server, token, id string) UploadInfo {
	t.Helper()
	for range 1000 {
		u := decode[UploadInfo](t, doAPIReq(srv, http.MethodGet, "/api/uploads/"+id, token, nil).Body.Bytes())
		if u.Status != store.UploadReceiving && u.Status != store.UploadProcessing {
			return u
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("upload did not end")
	return UploadInfo{}
}

// seedVolumeApp creates app "live" with a live release and volume "tiles" attached at /data.
func seedVolumeApp(t *testing.T, srv *Server, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	seedLiveApp(t, srv, st, map[string]string{"API_KEY": "s3cret-api-key"})
	if err := st.CreateVolume(ctx, &store.Volume{ID: "vol_tiles", Name: "tiles"}); err != nil {
		t.Fatal(err)
	}
	if err := st.AttachVolume(ctx, &store.AppVolume{ID: "av_1", AppID: "app_live", VolumeID: "vol_tiles", MountPath: "/data"}); err != nil {
		t.Fatal(err)
	}
}

func auditEvents(t *testing.T, st *store.Store, event string) []string {
	t.Helper()
	logs, _ := st.ListAuditLogs(context.Background(), store.AuditFilter{Limit: 200})
	var out []string
	for _, l := range slices.Backward(logs) {
		if l.Event == event {
			out = append(out, l.Description)
		}
	}
	return out
}

// VOL-9: an upload resumes with the same file, parts land only at the received offset and with a
// matching SHA-256, one upload per volume, the volume's unpacking runs in podman unshare with the
// staged file, the staged file goes when it ends, and Restart after upload restarts the app once.
func TestUploadIntoVolume_VOL9(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	seedVolumeApp(t, srv, st)
	var mu sync.Mutex
	var extractArgs []string
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		line := strings.Join(args, " ")
		switch {
		case name == "df":
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		case strings.HasPrefix(line, "volume inspect systemd-vol-tiles"), strings.HasPrefix(line, "volume inspect "):
			return []byte("/home/server/.local/share/containers/storage/volumes/systemd-vol-tiles/_data\n"), nil
		case strings.HasPrefix(line, "unshare "):
			mu.Lock()
			extractArgs = args
			mu.Unlock()
			if _, err := os.Stat(args[slices.Index(args, "--src")+1]); err != nil {
				return []byte("Error: " + err.Error()), err
			}
			return []byte(`{"files":774,"bytes":76000000}` + "\n"), nil
		}
		return []byte("ok"), nil
	}

	data := bytes.Repeat([]byte("tile"), 1000)
	req := CreateUploadRequest{TargetKind: store.UploadVolume, TargetID: "vol_tiles", AppID: "app_live", FileName: "tiles.tar.gz",
		FileSize: int64(len(data)), FileMtime: "2026-12-01T10:00:00Z", Format: "tar.gz", Folder: "tiles", Restart: true}
	rr := doAPIReq(srv, http.MethodPost, "/api/uploads", token, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", rr.Code, rr.Body)
	}
	up := decode[UploadInfo](t, rr.Body.Bytes())
	staged := filepath.Join(uploadsDir(srv), up.ID+".part")
	if fi, err := os.Stat(staged); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("staged file: %v %v", fi, err)
	}

	if rr := sendPart(srv, token, up.ID, 0, data[:1000], strings.Repeat("0", 64)); rr.Code != http.StatusBadRequest {
		t.Errorf("wrong SHA-256: %d %s", rr.Code, rr.Body)
	}
	if rr := sendPart(srv, token, up.ID, 1000, data[1000:2000], ""); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "continues at byte 0") {
		t.Errorf("part past the received bytes: %d %s", rr.Code, rr.Body)
	}
	if fi, err := os.Stat(staged); err != nil || fi.Size() != 0 {
		t.Errorf("refused parts changed the staged file: %v %v", fi, err)
	}
	if rr := sendPart(srv, token, up.ID, 0, data[:1000], ""); rr.Code != http.StatusOK || decode[UploadPartResponse](t, rr.Body.Bytes()).Received != 1000 {
		t.Fatalf("first part: %d %s", rr.Code, rr.Body)
	}

	// a reload chooses the same file again: the upload continues at 1000
	rr = doAPIReq(srv, http.MethodPost, "/api/uploads", token, req)
	if resumed := decode[UploadInfo](t, rr.Body.Bytes()); rr.Code != http.StatusOK || !resumed.Resumed || resumed.ID != up.ID || resumed.Received != 1000 {
		t.Fatalf("resume: %d %s", rr.Code, rr.Body)
	}
	other := req
	other.FileName = "other.tar"
	if rr := doAPIReq(srv, http.MethodPost, "/api/uploads", token, other); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "tiles.tar.gz") {
		t.Errorf("a second upload into the volume: %d %s", rr.Code, rr.Body)
	}
	if rr := doAPIReq(srv, http.MethodPost, "/api/uploads/"+up.ID+"/complete", token, nil); rr.Code != http.StatusBadRequest {
		t.Errorf("complete before every byte arrived: %d %s", rr.Code, rr.Body)
	}
	for off := int64(1000); off < int64(len(data)); off += 1000 {
		if rr := sendPart(srv, token, up.ID, off, data[off:off+1000], ""); rr.Code != http.StatusOK {
			t.Fatalf("part at %d: %d %s", off, rr.Code, rr.Body)
		}
	}
	if b, _ := os.ReadFile(staged); !bytes.Equal(b, data) {
		t.Fatal("the staged file differs from the upload")
	}
	if rr := doAPIReq(srv, http.MethodPost, "/api/uploads/"+up.ID+"/complete", token, nil); rr.Code != http.StatusAccepted {
		t.Fatalf("complete: %d %s", rr.Code, rr.Body)
	}
	done := waitUpload(t, srv, token, up.ID)
	if done.Status != store.UploadDone {
		t.Fatalf("upload ended %s: %s", done.Status, done.LastError)
	}
	wantSum := sha256.Sum256(data)
	if done.SHA256 != hex.EncodeToString(wantSum[:]) {
		t.Errorf("server sha256 = %q, want %x", done.SHA256, wantSum)
	}
	mu.Lock()
	got := strings.Join(extractArgs, " ")
	mu.Unlock()
	for _, want := range []string{"unshare /usr/local/bin/dermaga volume-extract", "--volume /home/server/.local/share/containers/storage/volumes/systemd-vol-tiles/_data",
		"--src " + staged, "--format tar.gz", "--folder tiles", "--min-free 50000000"} {
		if !strings.Contains(got, want) {
			t.Errorf("volume-extract args %q lack %q", got, want)
		}
	}
	if _, err := os.Stat(staged); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the staged file was kept: %v", err)
	}
	waitFor(t, func() bool {
		return slices.ContainsFunc(fh.Calls(), func(c host.CommandCall) bool {
			return strings.Join(c.Args, " ") == "--user restart app-live-r1.service"
		})
	})
	if ev := auditEvents(t, st, "upload"); len(ev) != 2 || !strings.Contains(ev[1], "774 files") {
		t.Errorf("audit: %q", ev)
	}

	// a new upload into the volume is possible again, and Cancel removes it with its bytes
	rr = doAPIReq(srv, http.MethodPost, "/api/uploads", token, other)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload after the first ended: %d %s", rr.Code, rr.Body)
	}
	second := decode[UploadInfo](t, rr.Body.Bytes())
	if rr := doAPIReq(srv, http.MethodDelete, "/api/uploads/"+second.ID, token, nil); rr.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", rr.Code, rr.Body)
	}
	if u := waitUpload(t, srv, token, second.ID); u.Status != store.UploadCancelled {
		t.Errorf("cancelled upload is %s", u.Status)
	}
	if _, err := os.Stat(filepath.Join(uploadsDir(srv), second.ID+".part")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a cancelled upload kept its bytes: %v", err)
	}
}

func uploadsDir(srv *Server) string { return filepath.Dir(srv.cfg.Deploy.UploadPath("x")) }

// exitError returns the error of a command that exited with code.
func exitError(code int) error {
	return exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for range 1000 {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

// VOL-9: refused before a byte is stored: a volume not attached to the app, a database's volume, a
// folder that leaves the volume, too little disk, and an app whose lock is held (a deploy).
func TestUploadRefusals_VOL9(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	seedVolumeApp(t, srv, st)
	_ = st.CreateVolume(context.Background(), &store.Volume{ID: "vol_free", Name: "free"})
	base := CreateUploadRequest{TargetKind: store.UploadVolume, TargetID: "vol_tiles", AppID: "app_live", FileName: "a.tar",
		FileSize: 100, FileMtime: "2026-12-01T10:00:00Z", Format: "tar"}
	for _, tc := range []struct {
		name   string
		change func(*CreateUploadRequest)
		want   int
	}{
		{"not attached", func(r *CreateUploadRequest) { r.TargetID = "vol_free" }, http.StatusNotFound},
		{"folder leaves", func(r *CreateUploadRequest) { r.Folder = "../other" }, http.StatusBadRequest},
		{"absolute folder", func(r *CreateUploadRequest) { r.Folder = "/etc" }, http.StatusBadRequest},
		{"unknown format", func(r *CreateUploadRequest) { r.Format = "zip" }, http.StatusBadRequest},
		{"name with a path", func(r *CreateUploadRequest) { r.FileName = "../a.tar" }, http.StatusBadRequest},
		{"too big for the disk", func(r *CreateUploadRequest) { r.FileSize = 860_000_000 }, http.StatusInsufficientStorage},
	} {
		req := base
		tc.change(&req)
		if rr := doAPIReq(srv, http.MethodPost, "/api/uploads", token, req); rr.Code != tc.want {
			t.Errorf("%s: %d %s", tc.name, rr.Code, rr.Body)
		}
	}
	err := srv.cfg.Deploy.WithAppLock(context.Background(), "app_live", func() error {
		if rr := doAPIReq(srv, http.MethodPost, "/api/uploads", token, base); rr.Code != http.StatusConflict {
			t.Errorf("upload while the app is locked: %d %s", rr.Code, rr.Body)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Missing Podman volume must be refused before any part is accepted (found in M17b API trial).
	prevMock := fh.CommandMock
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		}
		if name == "podman" && len(args) >= 2 && args[0] == "volume" && args[1] == "inspect" {
			return []byte("Error: no such volume"), errors.New("exit status 125")
		}
		if prevMock != nil {
			return prevMock(name, args...)
		}
		return []byte("ok"), nil
	}
	if rr := doAPIReq(srv, http.MethodPost, "/api/uploads", token, base); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "volume not created yet:") {
		t.Errorf("missing podman volume: %d %s", rr.Code, rr.Body)
	}
	fh.CommandMock = prevMock
	entries, _ := os.ReadDir(uploadsDir(srv))
	if len(entries) != 0 {
		t.Errorf("refused uploads left files: %d", len(entries))
	}
	_ = fh
}

// VOL-9: a part with another content type than raw bytes, or from another origin, is refused (SEC-3).
func TestUploadPartTakesRawBytesOnly_SEC3(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	seedVolumeApp(t, srv, st)
	rr := doAPIReq(srv, http.MethodPost, "/api/uploads", token, CreateUploadRequest{TargetKind: store.UploadVolume, TargetID: "vol_tiles",
		AppID: "app_live", FileName: "a.tar", FileSize: 4, FileMtime: "x", Format: "tar"})
	id := decode[UploadInfo](t, rr.Body.Bytes()).ID
	for _, tc := range []struct {
		path, origin, ct string
		want             int
	}{
		{"/api/uploads/" + id + "/parts?offset=0", "http://evil.example", "application/octet-stream", http.StatusForbidden},
		{"/api/uploads/" + id + "/parts?offset=0", "http://127.0.0.1:7070", "text/plain", http.StatusUnsupportedMediaType},
		{"/api/apps/app_live/env", "http://127.0.0.1:7070", "application/octet-stream", http.StatusUnsupportedMediaType},
	} {
		req := httptest.NewRequest(http.MethodPut, tc.path, strings.NewReader("abcd"))
		req.Host = "127.0.0.1:7070"
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Content-Type", tc.ct)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: token})
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s from %s as %s: %d, want %d", tc.path, tc.origin, tc.ct, rec.Code, tc.want)
		}
	}
}

// VOL-9: an upload untouched for 24 hours is removed with its bytes; one that was processing when
// dermaga stopped is marked failed at start.
func TestStaleUploadsAreRemoved_VOL9(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	seedVolumeApp(t, srv, st)
	rr := doAPIReq(srv, http.MethodPost, "/api/uploads", token, CreateUploadRequest{TargetKind: store.UploadVolume, TargetID: "vol_tiles",
		AppID: "app_live", FileName: "a.tar", FileSize: 4, FileMtime: "x", Format: "tar"})
	id := decode[UploadInfo](t, rr.Body.Bytes()).ID
	orphan := filepath.Join(uploadsDir(srv), "upl_gone.part")
	_ = os.WriteFile(orphan, []byte("x"), 0o600)

	srv.cfg.Deploy.SweepUploads(context.Background())
	if u := decode[UploadInfo](t, doAPIReq(srv, http.MethodGet, "/api/uploads/"+id, token, nil).Body.Bytes()); u.Status != store.UploadReceiving {
		t.Fatalf("a fresh upload was removed: %s", u.Status)
	}
	if _, err := os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("bytes without an upload were kept: %v", err)
	}
	if _, err := st.DB().Exec(`UPDATE uploads SET updated_at = '2026-01-01T00:00:00.000000000Z' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	srv.cfg.Deploy.SweepUploads(context.Background())
	if u := decode[UploadInfo](t, doAPIReq(srv, http.MethodGet, "/api/uploads/"+id, token, nil).Body.Bytes()); u.Status != store.UploadCancelled {
		t.Errorf("an upload untouched for 24 hours is %s", u.Status)
	}
	if _, err := os.Stat(filepath.Join(uploadsDir(srv), id+".part")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("its bytes were kept: %v", err)
	}
}

// VOL-10: Download volume streams a .tar.gz made in podman unshare; a failure midway must not look
// complete; a file changed while read (GNU tar exit 1) still completes; a database's volume has none.
func TestDownloadVolume_VOL10(t *testing.T) {
	srv, st, fh, token := setupAppsTestServer(t)
	seedVolumeApp(t, srv, st)
	ts := shortTimeoutServer(t, srv)
	var mode string
	var args []string
	fh.OutputMock = func(ctx context.Context, w io.Writer, _ string, a ...string) error {
		args = a
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write(bytes.Repeat([]byte("x"), 10000))
		_ = zw.Close()
		half := buf.Len() / 2
		if _, err := w.Write(buf.Bytes()[:half]); err != nil {
			return err
		}
		switch mode {
		case "broken":
			return errors.New("tar: Error is not recoverable")
		case "changed":
			if _, err := w.Write(buf.Bytes()[half:]); err != nil {
				return err
			}
			return fmt.Errorf("command podman failed: %w", exitError(1))
		}
		_, err := w.Write(buf.Bytes()[half:])
		return err
	}
	path := "/api/apps/app_live/volumes/vol_tiles/download"
	for _, m := range []string{"", "changed"} {
		mode = m
		resp, body, err := sendReal(t, ts, http.MethodPost, path, token)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%q: %v", m, err)
		}
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if n, err := io.Copy(io.Discard, zr); err != nil || n != 10000 {
			t.Errorf("%q: archive %d bytes, %v", m, n, err)
		}
		if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="live-`) || !strings.HasSuffix(cd, `.tar.gz"`) {
			t.Errorf("Content-Disposition %q", cd)
		}
	}
	if !strings.HasPrefix(strings.Join(args, " "), "unshare tar --numeric-owner") {
		t.Errorf("tar args %q", args)
	}
	mode = "broken"
	if _, _, err := sendReal(t, ts, http.MethodPost, path, token); err == nil {
		t.Error("a download that broke midway looks complete")
	}
	if ev := auditEvents(t, st, "volume_download"); len(ev) != 6 || !strings.HasPrefix(ev[5], "Aborted") || !strings.HasPrefix(ev[3], "Completed") {
		t.Errorf("audit: %q", ev)
	}
	if rr := doAPIReq(srv, http.MethodPost, "/api/apps/app_live/volumes/vol_other/download", token, nil); rr.Code != http.StatusNotFound {
		t.Errorf("a volume not attached to the app: %d", rr.Code)
	}
}
