package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/deploy"
	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

func writeFieldErrors(w http.ResponseWriter, status int, fields map[string]string) {
	writeJSON(w, status, map[string]any{"error": "validation failed", "fields": fields})
}

// writeDatabaseError maps an error of database work to a response; the store's and engine's own texts are for the owner.
func writeDatabaseError(w http.ResponseWriter, err error, fallback string) {
	for _, conflict := range []error{deploy.ErrAppBusy, deploy.ErrDatabaseNotRunning, deploy.ErrMajorVersion,
		store.ErrDatabaseLinked, store.ErrEngineLinked, store.ErrServiceReferenced} {
		if errors.Is(err, conflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	writeError(w, http.StatusInternalServerError, fallback)
}

// loadDatabase returns the database of the request path; ok=false means a response was written.
func (s *Server) loadDatabase(w http.ResponseWriter, r *http.Request) (*store.Database, bool) {
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
		return nil, false
	}
	db, err := s.cfg.Store.GetDatabase(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDatabaseError(w, err, "failed to load database")
		return nil, false
	}
	return db, true
}

func (s *Server) auditDatabase(r *http.Request, db *store.Database, event, description string, more ...string) {
	details := map[string]any{"database_id": db.ID, "project_id": db.ProjectID, "name": db.Name}
	for i := 0; i+1 < len(more); i += 2 {
		details[more[i]] = more[i+1]
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", event, description, nil, details)
}

func (s *Server) databaseNameTaken(ctx context.Context, n string) (bool, error) {
	dbs, err := s.cfg.Store.ListDatabases(ctx)
	return slices.ContainsFunc(dbs, func(d store.Database) bool { return d.Name == n }), err
}

func (s *Server) buildDatabaseSummaries(r *http.Request, dbs []store.Database) []DatabaseSummary {
	out := make([]DatabaseSummary, 0, len(dbs))
	for i := range dbs {
		out = append(out, s.databaseSummary(r, &dbs[i]))
	}
	return out
}

func (s *Server) databaseSummary(r *http.Request, d *store.Database) DatabaseSummary {
	sum := DatabaseSummary{
		ID: d.ID, Name: d.Name, ProjectID: d.ProjectID, ProjectName: d.ProjectName,
		Engine: d.Engine, Version: d.Version, ImageRef: d.ImageRef, ImageDigest: d.ImageDigest, IsCustomImage: d.IsCustomImage,
		DesiredState: d.DesiredState, LastError: d.LastError, CreatedAt: d.CreatedAt,
	}
	if s.cfg.Deploy != nil {
		sum.Operation = s.cfg.Deploy.DatabaseOperation(d.ID)
		info := AppRuntimeInfo(s.cfg.Deploy.DatabaseRuntimeStatus(r.Context(), d))
		sum.Runtime = &info
	}
	return sum
}

func (s *Server) handleDatabaseOptions(w http.ResponseWriter, _ *http.Request) {
	resp := DatabaseOptionsResponse{DefaultVersion: deploy.DefaultPostgresVersion, MaxNameLength: name.MaxDatabaseNameLen}
	for _, v := range deploy.PostgresVersions {
		resp.Versions = append(resp.Versions, v.Version)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListDatabases(w http.ResponseWriter, r *http.Request) {
	dbs, err := s.cfg.Store.ListDatabases(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list databases")
		return
	}
	writeJSON(w, http.StatusOK, DatabasesListResponse{Databases: s.buildDatabaseSummaries(r, dbs)})
}

func (s *Server) handleCreateDatabase(w http.ResponseWriter, r *http.Request) {
	var req CreateDatabaseRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
		return
	}
	fields := map[string]string{}
	in := deploy.NewDatabase{
		Name:     strings.TrimSpace(req.Name),
		DBName:   strings.TrimSpace(req.DatabaseName),
		Username: strings.TrimSpace(req.Username),
	}
	if in.DBName == "" {
		in.DBName = "app"
	}
	if in.Username == "" {
		in.Username = "dermaga"
	}
	if err := name.ValidateDatabase(in.Name); err != nil {
		fields["name"] = err.Error()
	} else if why := name.AliasConflict(in.Name); why != "" { // NET-3
		fields["name"] = fmt.Sprintf("name %q cannot be used: %s", in.Name, why)
	}
	if err := quadlet.ValidateDatabaseIdent(in.DBName); err != nil {
		fields["database_name"] = err.Error()
	}
	if err := quadlet.ValidateDatabaseIdent(in.Username); err != nil {
		fields["username"] = err.Error()
	}
	envID, err := s.cfg.Store.ProjectEnvironmentID(r.Context(), strings.TrimSpace(req.ProjectID))
	if errors.Is(err, store.ErrNotFound) {
		fields["project_id"] = "project not found"
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to look up project")
		return
	}
	in.EnvironmentID = envID

	ref, imageField := strings.TrimSpace(req.ImageRef), "image_ref"
	if in.IsCustomImage = ref != ""; !in.IsCustomImage {
		version := strings.TrimSpace(req.Version)
		if version == "" {
			version = deploy.DefaultPostgresVersion
		}
		imageField = "version"
		if ref = deploy.PostgresImageRef(version); ref == "" {
			fields["version"] = fmt.Sprintf("PostgreSQL %q is not offered; choose a listed version or a custom image", version)
		}
	}
	if len(fields) > 0 {
		writeFieldErrors(w, http.StatusBadRequest, fields)
		return
	}
	rctx, cancel := registryContext(w, r)
	defer cancel()
	if in.Image, err = s.cfg.Registry.InspectPostgresImage(rctx, ref); err != nil {
		writeFieldErrors(w, http.StatusBadRequest, map[string]string{imageField: err.Error()})
		return
	}
	db, err := s.cfg.Deploy.CreateDatabase(r.Context(), in)
	if errors.Is(err, store.ErrNameTaken) || errors.Is(err, store.ErrVolumeExists) {
		msg := err.Error()
		if errors.Is(err, store.ErrVolumeExists) {
			msg += ": delete that volume or choose another name"
		}
		writeFieldErrors(w, http.StatusConflict, map[string]string{"name": msg})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create database")
		return
	}
	if stored, err := s.cfg.Store.GetDatabase(r.Context(), db.ID); err == nil {
		db = stored // with its project
	}
	s.auditDatabase(r, db, "database_create", fmt.Sprintf("Creating database %s (%s)", db.Name, db.ImageRef))
	writeJSON(w, http.StatusAccepted, s.databaseSummary(r, db))
}

func (s *Server) handleGetDatabase(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if ok {
		s.writeDatabaseDetail(w, r, db)
	}
}

func (s *Server) writeDatabaseDetail(w http.ResponseWriter, r *http.Request, db *store.Database) {
	// The state first, then the row: work that ends in between must not show as idle with the old values.
	operation := s.cfg.Deploy.DatabaseOperation(db.ID)
	if operation == "" {
		fresh, err := s.cfg.Store.GetDatabase(r.Context(), db.ID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "database not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load the database")
			return
		}
		db = fresh
	}
	apps, err := s.cfg.Store.ListLinkedApps(r.Context(), db.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load linked apps")
		return
	}
	env, err := deploy.OpenDatabaseEnv(s.cfg.MasterKey, db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the database's variables")
		return
	}
	address := "" // NET-1
	if name.NetworkAlias(db.Name) != "" {
		address = fmt.Sprintf("%s:%d", db.Name, deploy.DatabasePort)
	}
	cred, err := deploy.OpenDatabaseCredentials(s.cfg.MasterKey, db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the database's credentials")
		return
	}
	safety, err := s.backupSafety(r.Context(), db.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the database's backups")
		return
	}
	resp := DatabaseDetailResponse{
		Username: cred.Username, DatabaseName: cred.Database,
		CacheMemory: db.CacheMemory, MaxConnections: db.MaxConnections, LocalPort: db.LocalPort,
		FreeBytes: s.cfg.Deploy.UsableDiskBytes(r.Context()), Backup: safety,
		Database: s.databaseSummary(r, db),
		Host:     name.DatabaseContainerName(db.Name), Port: deploy.DatabasePort,
		InternalAddress: address,
		AliasProblem:    name.AliasConflict(db.Name),
		VolumeID:        db.VolumeID, VolumeName: db.VolumeName, MountPath: db.MountPath,
		SizeBytes:   s.cfg.Deploy.VolumeSizeBytes(r.Context(), db.VolumeName),
		MemoryLimit: db.MemoryLimit, CPULimit: db.CPULimit, PidsLimit: db.PidsLimit,
		EnvKeys: []string{}, LinkedApps: []LinkedAppInfo{},
	}
	resp.Database.Operation = operation
	for k := range env {
		resp.EnvKeys = append(resp.EnvKeys, k)
	}
	slices.Sort(resp.EnvKeys)
	for _, a := range apps {
		resp.LinkedApps = append(resp.LinkedApps, LinkedAppInfo{ID: a.ID, Name: a.Name, Connected: s.cfg.Deploy.AppHasPassword(r.Context(), a.ID, cred.Password)})
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdateDatabase(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	var req UpdateDatabaseRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	next := deploy.DatabaseSettings{
		MemoryLimit: strings.TrimSpace(req.MemoryLimit), CPULimit: strings.TrimSpace(req.CPULimit), PidsLimit: req.PidsLimit,
		CacheMemory: strings.TrimSpace(req.CacheMemory), MaxConnections: req.MaxConnections, LocalAccess: req.LocalAccess,
	}
	if err := quadlet.ValidateDatabaseLimits(quadlet.Limits{Memory: next.MemoryLimit, CPUs: next.CPULimit, PidsLimit: next.PidsLimit}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := deploy.ValidateDatabaseTuning(next.MemoryLimit, next.CacheMemory, next.MaxConnections, next.PidsLimit); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref := strings.TrimSpace(req.ImageRef)
	if current := customImageRef(db); ref != current {
		next.CustomImage = ref != ""
		if ref == "" {
			if ref = deploy.PostgresImageRef(strconv.Itoa(db.MajorVersion)); ref == "" {
				writeFieldErrors(w, http.StatusBadRequest, map[string]string{"image_ref": fmt.Sprintf("dermaga has no image of its own for PostgreSQL %d", db.MajorVersion)})
				return
			}
		}
		rctx, cancel := registryContext(w, r)
		defer cancel()
		img, err := s.cfg.Registry.InspectPostgresImage(rctx, ref)
		if err != nil {
			writeFieldErrors(w, http.StatusBadRequest, map[string]string{"image_ref": err.Error()})
			return
		}
		next.Image = &img
	}
	same := next.Image == nil && next.MemoryLimit == db.MemoryLimit && next.CPULimit == db.CPULimit && next.PidsLimit == db.PidsLimit &&
		next.CacheMemory == db.CacheMemory && next.MaxConnections == db.MaxConnections && next.LocalAccess == (db.LocalPort != 0)
	if !same { // nothing changed: no restart
		if err := s.cfg.Deploy.ChangeDatabaseSettings(r.Context(), db.ID, next); errors.Is(err, deploy.ErrImageUnfit) || errors.Is(err, deploy.ErrMajorVersion) {
			writeFieldErrors(w, http.StatusBadRequest, map[string]string{"image_ref": err.Error()})
			return
		} else if err != nil {
			writeDatabaseError(w, err, "failed to save the settings: "+err.Error())
			return
		}
	}
	s.writeDatabaseDetail(w, r, db)
}

// customImageRef is the image the owner chose, "" for one of dermaga's own.
func customImageRef(db *store.Database) string {
	if db.IsCustomImage {
		return db.ImageRef
	}
	return ""
}

func (s *Server) handleChangeDatabasePassword(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	var req DatabasePasswordRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.cfg.Deploy.ChangeDatabasePassword(r.Context(), db.ID, req.Password); errors.Is(err, deploy.ErrPasswordRefused) {
		writeFieldErrors(w, http.StatusBadRequest, map[string]string{"password": err.Error()})
		return
	} else if err != nil {
		writeDatabaseError(w, err, "failed to change the password")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"success": true})
}

// handleRawDatabaseFiles sends the database's own files, copied while it was stopped.
func (s *Server) handleRawDatabaseFiles(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	rc := http.NewResponseController(w) // past the panel's 15 s limits (SEC-15)
	_ = rc.SetWriteDeadline(time.Time{})
	_ = rc.SetReadDeadline(time.Time{})
	path, err := s.cfg.Deploy.CopyRawFiles(r.Context(), db.ID)
	if err != nil {
		writeDatabaseError(w, err, "copying the files failed: "+err.Error())
		return
	}
	defer func() { _ = os.Remove(path) }()
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to open the copied files")
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", "application/x-tar")
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-raw-%s.tar"`, db.Name, s.now().UTC().Format("20060102-150405")))
	h.Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", time.Time{}, f)
}

func (s *Server) handlePutOldDataBack(w http.ResponseWriter, r *http.Request) {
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
		writeFieldErrors(w, http.StatusBadRequest, map[string]string{"confirm_name": fmt.Sprintf("type %q to confirm", db.Name)})
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(deploy.RestoreTimeout + 30*time.Second))
	rec, err := s.cfg.Deploy.PutOldDataBack(r.Context(), db.ID)
	if err != nil {
		writeDatabaseError(w, err, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

var (
	slowQueryLine = regexp.MustCompile(`\bLOG:  duration: [0-9.]+ ms`)
	errorLine     = regexp.MustCompile(`\b(ERROR|FATAL|PANIC):  `)
)

// handleDatabaseLogSummary counts the slow queries and errors in a database's log, over the whole period
// and not only over the lines the page shows.
func (s *Server) handleDatabaseLogSummary(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	since, ok := logSince[r.URL.Query().Get("since")]
	if !ok {
		writeError(w, http.StatusBadRequest, logSinceProblem)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	resp := DatabaseLogSummary{SlowMS: deploy.SlowQueryMS}
	if err := s.cfg.Host.StreamCommandWithEnv(ctx, nil, func(line string) {
		if slowQueryLine.MatchString(line) {
			resp.Slow++
		} else if errorLine.MatchString(line) {
			resp.Errors++
		}
	}, "journalctl", "--user", "-u", name.DatabaseServiceName(db.Name), "--no-pager", "-o", "cat", "--since="+since); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the log")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDeleteDatabase(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	var req DeleteDatabaseRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ConfirmName != db.Name {
		writeFieldErrors(w, http.StatusBadRequest, map[string]string{"confirm_name": fmt.Sprintf("type %q to confirm deletion", db.Name)})
		return
	}
	if err := s.cfg.Deploy.DeleteDatabase(r.Context(), db.ID, req.DeleteVolume); err != nil {
		writeDatabaseError(w, err, "failed to delete database")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"success": true})
}

func (s *Server) handleStartDatabase(w http.ResponseWriter, r *http.Request) {
	s.databaseAction(w, r, (*deploy.Engine).StartDatabase)
}

func (s *Server) handleStopDatabase(w http.ResponseWriter, r *http.Request) {
	s.databaseAction(w, r, (*deploy.Engine).StopDatabase)
}

func (s *Server) handleRestartDatabase(w http.ResponseWriter, r *http.Request) {
	s.databaseAction(w, r, (*deploy.Engine).RestartDatabase)
}

// databaseAction starts background work on a database; the engine audits its outcome.
func (s *Server) databaseAction(w http.ResponseWriter, r *http.Request, action func(*deploy.Engine, context.Context, string) error) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	if err := action(s.cfg.Deploy, r.Context(), db.ID); err != nil {
		writeDatabaseError(w, err, "failed to change the database's state")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"success": true})
}

func (s *Server) handleUpdateDatabaseEnv(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	var req UpdateDatabaseEnvRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	stored, err := deploy.OpenDatabaseEnv(s.cfg.MasterKey, db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the database's variables")
		return
	}
	vars := make(map[string]string, len(req.Env))
	for _, v := range req.Env {
		key := strings.TrimSpace(v.Key)
		if v.KeepValue {
			old, ok := stored[key]
			if !ok {
				writeError(w, http.StatusConflict, fmt.Sprintf("%s is gone, so its value cannot be kept", key))
				return
			}
			v.Value = old
		}
		vars[key] = v.Value
	}
	sealed, err := deploy.SealDatabaseEnv(s.cfg.MasterKey, vars)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.cfg.Store.SetDatabaseEnv(r.Context(), db.ID, sealed); err != nil {
		writeDatabaseError(w, err, "failed to save the variables")
		return
	}
	db.EnvEncrypted = sealed
	s.auditDatabase(r, db, "env_change", fmt.Sprintf("Updated the variables of database %s (%d)", db.Name, len(vars)))
	s.writeDatabaseDetail(w, r, db)
}

func (s *Server) handleStreamDatabaseLogs(w http.ResponseWriter, r *http.Request) {
	if db, ok := s.loadDatabase(w, r); ok {
		s.streamUnitLogs(w, r, name.DatabaseServiceName(db.Name), func() []string {
			return deploy.DatabaseSecretValues(s.cfg.MasterKey, db)
		})
	}
}

// dumpWriter sends the download headers with the first byte, so a dump that fails before it can still
// answer with a JSON error.
type dumpWriter struct {
	w        http.ResponseWriter
	filename string
	started  bool
}

func (d *dumpWriter) Write(p []byte) (int, error) {
	if !d.started {
		d.started = true
		h := d.w.Header()
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", `attachment; filename="`+d.filename+`"`)
		h.Set("Cache-Control", "no-store")
		d.w.WriteHeader(http.StatusOK)
	}
	return d.w.Write(p)
}

func (s *Server) handleDumpDatabase(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	// past the panel's 15 s limits (SEC-15); the engine ends the dump before the write deadline
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(deploy.DatabaseDumpTimeout + 10*time.Second))
	_ = rc.SetReadDeadline(time.Time{})

	out := &dumpWriter{w: w, filename: fmt.Sprintf("%s-%s.dump", db.Name, s.now().UTC().Format("20060102-150405"))}
	err := s.cfg.Deploy.DumpDatabase(r.Context(), db.ID, out)
	if err == nil {
		return
	}
	if out.started {
		// cuts the connection without a normal end, so the browser reports a failed download (DB-7)
		panic(http.ErrAbortHandler)
	}
	writeDatabaseError(w, err, "the dump failed: "+err.Error())
}

// inspectDatabaseImage resolves the database's tag again and refuses another major version (DB-8).
func (s *Server) inspectDatabaseImage(w http.ResponseWriter, r *http.Request) (*store.Database, deploy.PostgresImage, bool) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return nil, deploy.PostgresImage{}, false
	}
	if ref, err := deploy.ParseImageRef(db.ImageRef); err != nil || ref.Tag == "" {
		writeError(w, http.StatusBadRequest, "this database uses an image without a tag, so there is nothing newer to look for")
		return nil, deploy.PostgresImage{}, false
	}
	rctx, cancel := registryContext(w, r)
	defer cancel()
	img, err := s.cfg.Registry.InspectPostgresImage(rctx, db.ImageRef)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return nil, deploy.PostgresImage{}, false
	}
	if img.MajorVersion != db.MajorVersion {
		writeDatabaseError(w, fmt.Errorf("%w (this database is PostgreSQL %d, the image is now %d)", deploy.ErrMajorVersion, db.MajorVersion, img.MajorVersion), "")
		return nil, deploy.PostgresImage{}, false
	}
	return db, img, true
}

func (s *Server) handleCheckDatabaseImage(w http.ResponseWriter, r *http.Request) {
	if db, img, ok := s.inspectDatabaseImage(w, r); ok {
		writeJSON(w, http.StatusOK, CheckDigestResponse{ImageRef: img.ImageRef, CurrentDigest: db.ImageDigest, LatestDigest: img.Digest, HasUpdate: img.Digest != db.ImageDigest})
	}
}

func (s *Server) handleApplyDatabaseImage(w http.ResponseWriter, r *http.Request) {
	var req ApplyDatabaseImageRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	db, img, ok := s.inspectDatabaseImage(w, r)
	if !ok {
		return
	}
	if req.Digest != img.Digest {
		writeError(w, http.StatusConflict, "the image changed since it was checked; check for a new digest again")
		return
	}
	if img.Digest == db.ImageDigest {
		writeError(w, http.StatusConflict, "the database already uses this digest")
		return
	}
	if err := s.cfg.Deploy.RefreshDatabaseImage(r.Context(), db.ID, img); err != nil {
		writeDatabaseError(w, err, "failed to start the update")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"success": true})
}

func (s *Server) handleListAppDatabases(w http.ResponseWriter, r *http.Request) {
	app, ok := s.loadAppForRequest(w, r)
	if !ok {
		return
	}
	s.writeAppDatabases(w, r, app, http.StatusOK)
}

func (s *Server) writeAppDatabases(w http.ResponseWriter, r *http.Request, app *store.App, status int) {
	dbs, err := s.cfg.Store.ListDatabasesByApp(r.Context(), app.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list linked databases")
		return
	}
	own, err := deploy.OpenEnvMap(s.cfg.MasterKey, "env_encrypted", app.EnvEncrypted)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the app's environment")
		return
	}
	projRT := map[string]string{}
	if app.ProjectID != "" {
		if pv, err := s.cfg.Store.GetProjectEnvVersion(r.Context(), app.ProjectID); err == nil && pv != nil {
			if m, openErr := deploy.OpenEnvMap(s.cfg.MasterKey, "project_env_encrypted", pv.EnvEncrypted); openErr == nil {
				projRT = m
			}
		}
	}
	resp := AppDatabasesResponse{Databases: []AppDatabaseLink{}}
	for _, d := range dbs {
		link := AppDatabaseLink{DatabaseID: d.ID, DatabaseName: d.Name, Engine: d.Engine, Version: d.Version}
		for _, v := range deploy.DatabaseLinkVars {
			_, inOwn := own[v]
			_, inProj := projRT[v]
			link.Vars = append(link.Vars, AppDatabaseVar{Name: v, Shadowed: inOwn || inProj})
		}
		resp.Databases = append(resp.Databases, link)
	}
	writeJSON(w, status, resp)
}

func (s *Server) handleLinkAppDatabase(w http.ResponseWriter, r *http.Request) {
	app, ok := s.loadAppForRequest(w, r)
	if !ok {
		return
	}
	var req LinkDatabaseRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	db, err := s.cfg.Store.GetDatabase(r.Context(), req.DatabaseID)
	if err == nil {
		err = s.cfg.Deploy.LinkDatabase(r.Context(), app.ID, db.ID)
	}
	if err != nil {
		writeDatabaseError(w, err, "failed to link the database")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "database_link",
		fmt.Sprintf("Linked database %s to app %s", db.Name, app.Name), &app.ID, map[string]any{"database_id": db.ID})
	s.writeAppDatabases(w, r, app, http.StatusCreated)
}

func (s *Server) handleUnlinkAppDatabase(w http.ResponseWriter, r *http.Request) {
	app, ok := s.loadAppForRequest(w, r)
	if !ok {
		return
	}
	db, err := s.cfg.Store.GetDatabase(r.Context(), r.PathValue("databaseId"))
	if err == nil {
		err = s.cfg.Deploy.UnlinkDatabase(r.Context(), app.ID, db.ID)
	}
	if err != nil {
		writeDatabaseError(w, err, "failed to unlink the database")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "database_unlink",
		fmt.Sprintf("Unlinked database %s from app %s", db.Name, app.Name), &app.ID, map[string]any{"database_id": db.ID})
	s.writeAppDatabases(w, r, app, http.StatusOK)
}
