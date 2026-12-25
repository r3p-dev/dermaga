package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/deploy"
	"dermaga/internal/s3"
	"dermaga/internal/store"
)

// BackupDestinationView is the API representation of a backup destination (never includes secrets).
type BackupDestinationView struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Kind            string  `json:"kind"`
	Endpoint        string  `json:"endpoint"`
	Region          string  `json:"region"`
	Bucket          string  `json:"bucket"`
	Prefix          string  `json:"prefix"`
	HasCredentials  bool    `json:"has_credentials"`
	RequestSSE      bool    `json:"request_sse"`
	LocalKeepDays   int     `json:"local_keep_days"`
	LastTestAt      *string `json:"last_test_at,omitempty"`
	LastTestOK      *bool   `json:"last_test_ok,omitempty"`
	LastTestWarning string  `json:"last_test_warning,omitempty"`
	LastTestError   string  `json:"last_test_error,omitempty"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
}

func toBackupDestinationView(d store.BackupDestination) BackupDestinationView {
	return BackupDestinationView{
		ID:              d.ID,
		Name:            d.Name,
		Kind:            d.Kind,
		Endpoint:        d.Endpoint,
		Region:          d.Region,
		Bucket:          d.Bucket,
		Prefix:          d.Prefix,
		HasCredentials:  d.CredentialsEncrypted != "",
		RequestSSE:      d.RequestSSE,
		LocalKeepDays:   d.LocalKeepDays,
		LastTestAt:      d.LastTestAt,
		LastTestOK:      d.LastTestOK,
		LastTestWarning: d.LastTestWarning,
		LastTestError:   d.LastTestError,
		CreatedAt:       d.CreatedAt,
		UpdatedAt:       d.UpdatedAt,
	}
}

type CreateBackupDestinationRequest struct {
	Name       string `json:"name"`
	Endpoint   string `json:"endpoint"`
	Region     string `json:"region"`
	Bucket     string `json:"bucket"`
	Prefix     string `json:"prefix"`
	AccessKey  string `json:"access_key"`
	SecretKey  string `json:"secret_key"`
	RequestSSE *bool  `json:"request_sse"`
}

type UpdateBackupDestinationRequest struct {
	Name          string `json:"name"`
	Endpoint      string `json:"endpoint"`
	Region        string `json:"region"`
	Bucket        string `json:"bucket"`
	Prefix        string `json:"prefix"`
	AccessKey     string `json:"access_key"`
	SecretKey     string `json:"secret_key"`
	RequestSSE    *bool  `json:"request_sse"`
	LocalKeepDays int    `json:"local_keep_days"`
}

type SaveBackupScheduleRequest struct {
	Enabled        bool     `json:"enabled"`
	ScheduleKind   string   `json:"schedule_kind"`
	DailyTime      string   `json:"daily_time"`
	IntervalHours  int      `json:"interval_hours"`
	KeepCount      int      `json:"keep_count"`
	DestinationIDs []string `json:"destination_ids"`
}

type RestoreBackupRequest struct {
	ConfirmName string `json:"confirm_name"`
	Clean       bool   `json:"clean"`
}

type DatabaseBackupsResponse struct {
	Schedule         *store.BackupSchedule   `json:"schedule"`
	Destinations     []BackupDestinationView `json:"destinations"`
	Runs             []store.BackupRun       `json:"runs"`
	Total            int                     `json:"total"`
	Limit            int                     `json:"limit"`
	Offset           int                     `json:"offset"`
	LocalBackupsSize int64                   `json:"local_backups_bytes"`
	BusyOperation    string                  `json:"busy_operation,omitempty"`
}

func (s *Server) handleListBackupDestinations(w http.ResponseWriter, r *http.Request) {
	dests, err := s.cfg.Store.ListBackupDestinations(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list backup destinations")
		return
	}
	views := make([]BackupDestinationView, 0, len(dests))
	for _, d := range dests {
		views = append(views, toBackupDestinationView(d))
	}
	writeJSON(w, http.StatusOK, map[string]any{"destinations": views})
}

func (s *Server) handleCreateBackupDestination(w http.ResponseWriter, r *http.Request) {
	var req CreateBackupDestinationRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeFieldErrors(w, http.StatusBadRequest, map[string]string{"name": "destination name is required"})
		return
	}
	if _, err := s3.New(s3.Config{
		Endpoint:  req.Endpoint,
		Region:    req.Region,
		Bucket:    req.Bucket,
		Prefix:    req.Prefix,
		AccessKey: req.AccessKey,
		SecretKey: req.SecretKey,
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sealed, err := deploy.SealBackupS3Creds(s.cfg.MasterKey, deploy.BackupS3Creds{
		AccessKey: req.AccessKey,
		SecretKey: req.SecretKey,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sse := true
	if req.RequestSSE != nil {
		sse = *req.RequestSSE
	}
	d := &store.BackupDestination{
		Name:                 name,
		Kind:                 store.BackupDestKindS3,
		Endpoint:             strings.TrimRight(strings.TrimSpace(req.Endpoint), "/"),
		Region:               strings.TrimSpace(req.Region),
		Bucket:               strings.Trim(strings.TrimSpace(req.Bucket), "/"),
		Prefix:               s3.NormalizePrefix(req.Prefix),
		CredentialsEncrypted: sealed,
		RequestSSE:           sse,
	}
	if d.Region == "" {
		d.Region = "us-east-1"
	}
	if err := s.cfg.Store.CreateBackupDestination(r.Context(), d); err != nil {
		if errors.Is(err, store.ErrNameTaken) {
			writeFieldErrors(w, http.StatusConflict, map[string]string{"name": "a destination with this name already exists"})
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create destination")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "backup_destination_create",
		fmt.Sprintf("Created backup destination %s (%s/%s)", d.Name, d.Bucket, d.Prefix), nil, map[string]any{"destination_id": d.ID})
	writeJSON(w, http.StatusCreated, toBackupDestinationView(*d))
}

func (s *Server) handleUpdateBackupDestination(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	d, err := s.cfg.Store.GetBackupDestination(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "destination not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load destination")
		return
	}
	var req UpdateBackupDestinationRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if d.Kind == store.BackupDestKindLocal {
		if req.LocalKeepDays < 1 || req.LocalKeepDays > deploy.MaxLocalKeepDays {
			writeFieldErrors(w, http.StatusBadRequest, map[string]string{
				"local_keep_days": fmt.Sprintf("must be between 1 and %d days", deploy.MaxLocalKeepDays),
			})
			return
		}
		d.LocalKeepDays = req.LocalKeepDays
	} else {
		if n := strings.TrimSpace(req.Name); n != "" {
			d.Name = n
		}
		if ep := strings.TrimRight(strings.TrimSpace(req.Endpoint), "/"); ep != "" {
			d.Endpoint = ep
		}
		if rg := strings.TrimSpace(req.Region); rg != "" {
			d.Region = rg
		}
		if bk := strings.Trim(strings.TrimSpace(req.Bucket), "/"); bk != "" {
			d.Bucket = bk
		}
		d.Prefix = s3.NormalizePrefix(req.Prefix)
		if req.RequestSSE != nil {
			d.RequestSSE = *req.RequestSSE
		}
		if strings.TrimSpace(req.AccessKey) != "" || req.SecretKey != "" {
			existing, _ := deploy.OpenBackupS3Creds(s.cfg.MasterKey, d)
			ak := strings.TrimSpace(req.AccessKey)
			if ak == "" {
				ak = existing.AccessKey
			}
			sk := req.SecretKey
			if sk == "" {
				sk = existing.SecretKey
			}
			sealed, err := deploy.SealBackupS3Creds(s.cfg.MasterKey, deploy.BackupS3Creds{AccessKey: ak, SecretKey: sk})
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			d.CredentialsEncrypted = sealed
		}
	}
	if err := s.cfg.Store.UpdateBackupDestination(r.Context(), d); err != nil {
		if errors.Is(err, store.ErrNameTaken) {
			writeFieldErrors(w, http.StatusConflict, map[string]string{"name": "a destination with this name already exists"})
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update destination")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "backup_destination_update",
		fmt.Sprintf("Updated backup destination %s", d.Name), nil, map[string]any{"destination_id": d.ID})
	writeJSON(w, http.StatusOK, toBackupDestinationView(*d))
}

func (s *Server) handleDeleteBackupDestination(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	d, err := s.cfg.Store.GetBackupDestination(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "destination not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load destination")
		return
	}
	if err := s.cfg.Store.DeleteBackupDestination(r.Context(), id); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "backup_destination_delete",
		fmt.Sprintf("Deleted backup destination %s", d.Name), nil, map[string]any{"destination_id": d.ID})
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *Server) handleTestBackupDestination(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
		return
	}
	res, err := s.cfg.Deploy.TestBackupDestination(r.Context(), r.PathValue("id"), nil)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "destination not found")
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGetDatabaseBackups(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}
	sc, err := s.cfg.Store.GetBackupSchedule(r.Context(), db.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load backup schedule")
		return
	}
	dests, err := s.cfg.Store.ListBackupDestinations(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load backup destinations")
		return
	}
	views := make([]BackupDestinationView, 0, len(dests))
	for _, d := range dests {
		views = append(views, toBackupDestinationView(d))
	}
	runs, total, err := s.cfg.Store.ListBackupRuns(r.Context(), db.ID, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load backup runs")
		return
	}
	writeJSON(w, http.StatusOK, DatabaseBackupsResponse{
		Schedule:         sc,
		Destinations:     views,
		Runs:             runs,
		Total:            total,
		Limit:            limit,
		Offset:           offset,
		LocalBackupsSize: s.cfg.Deploy.LocalBackupsSizeBytes(),
		BusyOperation:    s.cfg.Deploy.DatabaseOperation(db.ID),
	})
}

func (s *Server) handleSaveBackupSchedule(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	var req SaveBackupScheduleRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sc := &store.BackupSchedule{
		DatabaseID:     db.ID,
		Enabled:        req.Enabled,
		ScheduleKind:   strings.TrimSpace(req.ScheduleKind),
		DailyTime:      strings.TrimSpace(req.DailyTime),
		IntervalHours:  req.IntervalHours,
		KeepCount:      req.KeepCount,
		DestinationIDs: req.DestinationIDs,
	}
	if sc.ScheduleKind == "" {
		sc.ScheduleKind = store.BackupScheduleDaily
	}
	if sc.DailyTime == "" {
		sc.DailyTime = "03:00"
	}
	if sc.IntervalHours == 0 {
		sc.IntervalHours = 6
	}
	if sc.KeepCount == 0 {
		sc.KeepCount = store.DefaultKeepCount
	}
	if err := s.cfg.Deploy.SaveBackupSchedule(r.Context(), sc); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sc)
}

func (s *Server) handleRunBackupNow(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	run, err := s.cfg.Deploy.RunDatabaseBackup(r.Context(), db.ID, store.BackupTriggerManual)
	if err != nil {
		writeDatabaseError(w, err, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(deploy.DatabaseDumpTimeout + 10*time.Second))
	stream, filename, size, err := s.cfg.Deploy.OpenBackupDownload(r.Context(), db.ID, r.PathValue("runId"), r.PathValue("targetId"), nil)
	if err != nil {
		writeDatabaseError(w, err, err.Error())
		return
	}
	defer stream.Close()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	h.Set("Cache-Control", "no-store")
	if size > 0 {
		h.Set("Content-Length", strconv.FormatInt(size, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, stream)
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	var req RestoreBackupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ConfirmName != db.Name {
		writeFieldErrors(w, http.StatusBadRequest, map[string]string{
			"confirm_name": fmt.Sprintf("type %q to confirm restore", db.Name),
		})
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(deploy.RestoreTimeout + 30*time.Second))
	rec, err := s.cfg.Deploy.RestoreFromBackup(r.Context(), db.ID, r.PathValue("runId"), r.PathValue("targetId"), req.Clean, nil)
	if err != nil {
		if errors.Is(err, deploy.ErrAppBusy) || errors.Is(err, deploy.ErrDatabaseNotRunning) {
			writeDatabaseError(w, err, err.Error())
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error":   err.Error(),
			"restore": rec,
		})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}
