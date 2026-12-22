package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

// uploadWhole starts an upload, sends it in one part and completes it.
func uploadWhole(t *testing.T, srv *Server, token string, req CreateUploadRequest, data []byte) UploadInfo {
	t.Helper()
	req.FileSize = int64(len(data))
	rr := doAPIReq(srv, http.MethodPost, "/api/uploads", token, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", rr.Code, rr.Body)
	}
	up := decode[UploadInfo](t, rr.Body.Bytes())
	if rr := sendPart(srv, token, up.ID, 0, data, ""); rr.Code != http.StatusOK {
		t.Fatalf("part: %d %s", rr.Code, rr.Body)
	}
	if rr := doAPIReq(srv, http.MethodPost, "/api/uploads/"+up.ID+"/complete", token, nil); rr.Code != http.StatusAccepted {
		t.Fatalf("complete: %d %s", rr.Code, rr.Body)
	}
	return up
}

// DB-10: before it restores, the current data is dumped and kept (0600, the last one only); the file
// goes to pg_restore or psql on standard input in one transaction as the generated user; options map to
// --clean --if-exists and -n; the output is kept with the password masked; the upload's bytes are removed.
func TestRestoreDump_DB10(t *testing.T) {
	srv, st, fh, token, _ := setupDatabaseServer(t)
	db := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"}).Database
	rr := doAPIReq(srv, http.MethodPost, "/api/databases/"+db.ID+"/reveal", token, nil)
	password := decode[RevealDatabaseResponse](t, rr.Body.Bytes()).Password
	if password == "" {
		t.Fatalf("reveal: %d %s", rr.Code, rr.Body)
	}

	var mu sync.Mutex
	var gotArgs []string
	var gotStdin []byte
	pre := "PGDMP-current-data"
	fh.OutputMock = func(_ context.Context, w io.Writer, _ string, _ ...string) error {
		_, err := w.Write([]byte(pre))
		return err
	}
	fail := false
	fh.InterruptibleMock = func(_ context.Context, stdin io.Reader, out io.Writer, _ string, args ...string) error {
		b, _ := io.ReadAll(stdin)
		mu.Lock()
		gotArgs, gotStdin = args, b
		mu.Unlock()
		_, _ = io.WriteString(out, "pg_restore: connecting with password "+password+"\n")
		if fail {
			return errors.New("command podman failed: exit status 1")
		}
		return nil
	}

	dump := []byte("PGDMP-osm-import")
	up := uploadWhole(t, srv, token, CreateUploadRequest{TargetKind: store.UploadRestore, TargetID: db.ID, FileName: "osm-import-261101.dump",
		FileMtime: "2026-11-01T00:00:00Z", Clean: true, Schema: "osm"}, dump)
	if done := waitUpload(t, srv, token, up.ID); done.Status != store.UploadDone {
		t.Fatalf("restore upload ended %s: %s", done.Status, done.LastError)
	}
	mu.Lock()
	args := strings.Join(gotArgs, " ")
	stdin := gotStdin
	mu.Unlock()
	if want := "exec -i db-main pg_restore --no-owner --single-transaction -U dermaga -d app --clean --if-exists -n osm"; args != want {
		t.Errorf("restore args\n got %q\nwant %q", args, want)
	}
	if strings.Contains(args, password) {
		t.Error("the password is in the command's arguments")
	}
	if !bytes.Equal(stdin, dump) {
		t.Errorf("stdin %q", stdin)
	}
	rr = doAPIReq(srv, http.MethodGet, "/api/databases/"+db.ID+"/restores", token, nil)
	res := decode[RestoresResponse](t, rr.Body.Bytes())
	if len(res.Restores) != 1 || res.Restores[0].Status != store.RestoreSucceeded || res.Restores[0].PreDumpBytes != int64(len(pre)) {
		t.Fatalf("restores %+v", res)
	}
	if strings.Contains(res.Restores[0].Output, password) || !strings.Contains(res.Restores[0].Output, "[MASKED]") {
		t.Errorf("output not masked: %q", res.Restores[0].Output)
	}
	if res.PreRestoreDump == nil || res.PreRestoreDump.Bytes != int64(len(pre)) {
		t.Fatalf("pre-restore dump %+v", res.PreRestoreDump)
	}
	if fi, err := os.Stat(srv.cfg.Deploy.PreRestoreDumpPath(db.ID)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("pre-restore dump file: %v %v", fi, err)
	}
	if _, err := os.Stat(srv.cfg.Deploy.UploadPath(up.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the uploaded file was kept: %v", err)
	}
	rr = doAPIReq(srv, http.MethodGet, "/api/databases/"+db.ID+"/pre-restore-dump", token, nil)
	if rr.Code != http.StatusOK || rr.Body.String() != pre || !strings.Contains(rr.Header().Get("Content-Disposition"), "main-pre-restore-") {
		t.Errorf("pre-restore download: %d %q", rr.Code, rr.Body)
	}

	// .sql.gz goes through psql, unpacked on the way; a failure is kept with its output
	sql := "CREATE TABLE osm_ways (id bigint);\n"
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(sql))
	_ = zw.Close()
	pre = "PGDMP-second"
	fail = true
	up = uploadWhole(t, srv, token, CreateUploadRequest{TargetKind: store.UploadRestore, TargetID: db.ID, FileName: "osm_build.sql.gz", FileMtime: "x"}, gz.Bytes())
	if done := waitUpload(t, srv, token, up.ID); done.Status != store.UploadFailed {
		t.Fatalf("failed restore ended %s", done.Status)
	}
	mu.Lock()
	args, stdin = strings.Join(gotArgs, " "), gotStdin
	mu.Unlock()
	if want := "exec -i db-main psql -X -q -v ON_ERROR_STOP=1 --single-transaction -U dermaga -d app"; args != want || string(stdin) != sql {
		t.Errorf("psql args %q stdin %q", args, stdin)
	}
	res = decode[RestoresResponse](t, doAPIReq(srv, http.MethodGet, "/api/databases/"+db.ID+"/restores", token, nil).Body.Bytes())
	if len(res.Restores) != 2 || res.Restores[0].Status != store.RestoreFailed || res.PreRestoreDump.Bytes != int64(len("PGDMP-second")) {
		t.Errorf("after a failed restore: %+v", res)
	}
	if ev := auditEvents(t, st, "db_restore"); len(ev) != 2 {
		t.Errorf("restore audit: %q", ev)
	}

	// options that do not fit the file are refused before a byte is stored
	for _, req := range []CreateUploadRequest{
		{TargetKind: store.UploadRestore, TargetID: db.ID, FileName: "a.sql", FileSize: 3, FileMtime: "x", Schema: "osm"},
		{TargetKind: store.UploadRestore, TargetID: db.ID, FileName: "a.sql", FileSize: 3, FileMtime: "x", Clean: true},
		{TargetKind: store.UploadRestore, TargetID: db.ID, FileName: "a.dump", FileSize: 3, FileMtime: "x", Schema: "osm; DROP"},
		{TargetKind: store.UploadRestore, TargetID: db.ID, FileName: "a.tar", FileSize: 3, FileMtime: "x"},
	} {
		if rr := doAPIReq(srv, http.MethodPost, "/api/uploads", token, req); rr.Code != http.StatusBadRequest {
			t.Errorf("%+v: %d %s", req, rr.Code, rr.Body)
		}
	}

	// Wait for the restore operation lock to release after the upload row finishes.
	if _, gone := waitIdle(t, srv, token, db.ID); gone {
		t.Fatal("database disappeared before delete")
	}
	// deleting the database deletes its pre-restore dump and its history
	if rr := doAPIReq(srv, http.MethodDelete, "/api/databases/"+db.ID, token, DeleteDatabaseRequest{ConfirmName: "main"}); rr.Code != http.StatusAccepted {
		t.Fatalf("delete: %d %s", rr.Code, rr.Body)
	}
	if _, gone := waitIdle(t, srv, token, db.ID); !gone {
		t.Fatal("database not deleted")
	}
	if _, err := os.Stat(srv.cfg.Deploy.PreRestoreDumpPath(db.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the pre-restore dump outlived its database: %v", err)
	}
}

// DB-10: Cancel stops a running restore with SIGTERM (the single transaction is not committed), and the
// database's lock refuses a dump meanwhile.
func TestRestoreCancelAndLock_DB10(t *testing.T) {
	srv, _, fh, token, _ := setupDatabaseServer(t)
	db := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"}).Database
	fh.OutputMock = func(_ context.Context, w io.Writer, _ string, _ ...string) error {
		_, err := w.Write([]byte("PGDMP"))
		return err
	}
	started := make(chan struct{})
	fh.InterruptibleMock = func(ctx context.Context, stdin io.Reader, _ io.Writer, _ string, _ ...string) error {
		_, _ = io.ReadAll(stdin)
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	up := uploadWhole(t, srv, token, CreateUploadRequest{TargetKind: store.UploadRestore, TargetID: db.ID, FileName: "a.dump", FileMtime: "x"}, []byte("PGDMP"))
	<-started
	if op := srv.cfg.Deploy.DatabaseOperation(db.ID); op != deploy.LockDBRestore {
		t.Errorf("database operation during a restore: %q", op)
	}
	if rr := doAPIReq(srv, http.MethodPost, "/api/databases/"+db.ID+"/dump", token, nil); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "restored") {
		t.Errorf("dump during a restore: %d %s", rr.Code, rr.Body)
	}
	if rr := doAPIReq(srv, http.MethodDelete, "/api/uploads/"+up.ID, token, nil); rr.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", rr.Code, rr.Body)
	}
	if done := waitUpload(t, srv, token, up.ID); done.Status != store.UploadCancelled {
		t.Errorf("cancelled restore ended %s (%s)", done.Status, done.LastError)
	}
	res := decode[RestoresResponse](t, doAPIReq(srv, http.MethodGet, "/api/databases/"+db.ID+"/restores", token, nil).Body.Bytes())
	if len(res.Restores) != 1 || res.Restores[0].Status != store.RestoreCancelled {
		t.Errorf("restores %+v", res.Restores)
	}
}
