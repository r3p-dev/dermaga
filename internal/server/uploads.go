package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

// isUploadPartPath: a part is the file's raw bytes (VOL-9), not JSON; the Origin check still applies.
func isUploadPartPath(path string) bool {
	return strings.HasPrefix(path, "/api/uploads/") && strings.HasSuffix(path, "/parts")
}

// writeUploadError maps an upload error to a response.
func writeUploadError(w http.ResponseWriter, err error) {
	var offset *deploy.UploadOffsetError
	switch {
	case errors.As(err, &offset):
		writeJSON(w, http.StatusConflict, UploadPartResponse{Received: offset.Received, Error: err.Error()})
	case errors.Is(err, deploy.ErrUploadInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, deploy.ErrNotEnoughDisk):
		writeError(w, http.StatusInsufficientStorage, err.Error())
	case errors.Is(err, store.ErrUploadActive), errors.Is(err, deploy.ErrUploadState), errors.Is(err, deploy.ErrAppBusy),
		errors.Is(err, deploy.ErrDatabaseNotRunning), errors.Is(err, deploy.ErrVolumeDownloadBusy):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func uploadInfo(u *store.Upload, resumed bool) UploadInfo {
	var o deploy.UploadOptions
	_ = json.Unmarshal([]byte(u.Options), &o)
	return UploadInfo{
		ID: u.ID, TargetKind: u.TargetKind, TargetID: u.TargetID, FileName: u.FileName, FileSize: u.FileSize, FileMtime: u.FileMtime,
		Received: u.Received, Status: u.Status, LastError: u.LastError, SHA256: u.SHA256, Format: o.Format, Folder: o.Folder, Keep: o.Keep,
		Restart: o.Restart, Schema: o.Schema, Clean: o.Clean, Resumed: resumed, PartMaxBytes: deploy.UploadPartMax, UpdatedAt: u.UpdatedAt,
	}
}

func (s *Server) handleCreateUpload(w http.ResponseWriter, r *http.Request) {
	var req CreateUploadRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	u, resumed, err := s.cfg.Deploy.StartUpload(r.Context(), deploy.NewUpload{
		TargetKind: req.TargetKind, TargetID: req.TargetID, FileName: req.FileName, FileSize: req.FileSize, FileMtime: req.FileMtime,
		Options: deploy.UploadOptions{AppID: req.AppID, Format: req.Format, Folder: req.Folder, Keep: req.Keep, Restart: req.Restart, Schema: req.Schema, Clean: req.Clean},
	})
	if err != nil {
		writeUploadError(w, err)
		return
	}
	status := http.StatusCreated
	if resumed {
		status = http.StatusOK
	}
	writeJSON(w, status, uploadInfo(u, resumed))
}

func (s *Server) handleActiveUpload(w http.ResponseWriter, r *http.Request) {
	u, err := s.cfg.Store.ActiveUpload(r.Context(), r.URL.Query().Get("target_kind"), r.URL.Query().Get("target_id"))
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, ActiveUploadResponse{})
		return
	}
	if err != nil {
		writeUploadError(w, err)
		return
	}
	info := uploadInfo(u, false)
	writeJSON(w, http.StatusOK, ActiveUploadResponse{Upload: &info})
}

func (s *Server) handleGetUpload(w http.ResponseWriter, r *http.Request) {
	u, err := s.cfg.Store.GetUpload(r.Context(), r.PathValue("id"))
	if err != nil {
		writeUploadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, uploadInfo(u, false))
}

// handleUploadPart stores one part: the body is its bytes, X-Part-SHA256 their hash, ?offset= where they
// start. The read limit is raised past the proxy's 60 s, so a slow part ends there, not here.
func (s *Server) handleUploadPart(w http.ResponseWriter, r *http.Request) {
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "offset is required")
		return
	}
	if r.ContentLength <= 0 {
		writeError(w, http.StatusLengthRequired, "a part needs its Content-Length")
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Minute))
	received, err := s.cfg.Deploy.WriteUploadPart(r.Context(), r.PathValue("id"), offset, r.ContentLength, r.Header.Get("X-Part-SHA256"), r.Body)
	if err != nil {
		writeUploadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, UploadPartResponse{Received: received})
}

func (s *Server) handleCompleteUpload(w http.ResponseWriter, r *http.Request) {
	u, err := s.cfg.Deploy.CompleteUpload(r.Context(), r.PathValue("id"))
	if err != nil {
		writeUploadError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, uploadInfo(u, false))
}

func (s *Server) handleCancelUpload(w http.ResponseWriter, r *http.Request) {
	if err := s.cfg.Deploy.CancelUpload(r.Context(), r.PathValue("id")); err != nil {
		writeUploadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// handleDownloadVolume streams an app volume as .tar.gz (VOL-10), like Download dump: a form POST, so the
// browser saves it as it arrives, and a failure midway cuts the connection.
func (s *Server) handleDownloadVolume(w http.ResponseWriter, r *http.Request) {
	app, ok := s.loadAppForRequest(w, r)
	if !ok {
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	_ = rc.SetReadDeadline(time.Time{})
	out := &dumpWriter{w: w, filename: fmt.Sprintf("%s-%s.tar.gz", app.Name, s.now().UTC().Format("20060102-150405"))}
	err := s.cfg.Deploy.DownloadVolume(r.Context(), app.ID, r.PathValue("volumeId"), out)
	if err == nil {
		return
	}
	if out.started {
		panic(http.ErrAbortHandler)
	}
	writeUploadError(w, err)
}

func (s *Server) handleListRestores(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	list, err := s.cfg.Store.ListRestores(r.Context(), db.ID)
	if err != nil {
		writeDatabaseError(w, err, "failed to list restores")
		return
	}
	resp := RestoresResponse{Restores: make([]RestoreInfo, 0, len(list))}
	for _, x := range list {
		resp.Restores = append(resp.Restores, RestoreInfo{ID: x.ID, FileName: x.FileName, FileSize: x.FileSize, Status: x.Status,
			Output: x.Output, PreDumpBytes: x.PreDumpBytes, StartedAt: x.StartedAt, FinishedAt: x.FinishedAt})
	}
	if n, err := s.cfg.Deploy.CountTables(r.Context(), db); err == nil {
		resp.Tables = &n
	}
	if fi, err := os.Stat(s.cfg.Deploy.PreRestoreDumpPath(db.ID)); err == nil {
		resp.PreRestoreDump = &PreRestoreDumpInfo{Bytes: fi.Size(), CreatedAt: fi.ModTime().UTC().Format(time.RFC3339)}
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleDownloadPreRestoreDump sends the kept pre-restore dump (DB-10); it is audited like a dump.
func (s *Server) handleDownloadPreRestoreDump(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	f, err := os.Open(s.cfg.Deploy.PreRestoreDumpPath(db.ID))
	if err != nil {
		writeError(w, http.StatusNotFound, "this database has no pre-restore dump")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditDatabase(r, db, "db_pre_restore_download", fmt.Sprintf("Downloaded the pre-restore dump of database %s (%d bytes)", db.Name, fi.Size()))
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-pre-restore-%s.dump"`, db.Name, fi.ModTime().UTC().Format("20060102-150405")))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}
