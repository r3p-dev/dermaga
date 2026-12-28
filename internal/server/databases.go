package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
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

func (s *Server) auditDatabase(r *http.Request, db *store.Database, event, description string) {
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", event, description, nil, map[string]any{"database_id": db.ID})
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
	if db, ok := s.loadDatabase(w, r); ok {
		s.writeDatabaseDetail(w, r, db)
	}
}

func (s *Server) writeDatabaseDetail(w http.ResponseWriter, r *http.Request, db *store.Database) {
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
	resp := DatabaseDetailResponse{
		Database: s.databaseSummary(r, db),
		Host:     name.DatabaseContainerName(db.Name), Port: deploy.DatabasePort,
		InternalAddress: address,
		AliasProblem:    name.AliasConflict(db.Name),
		VolumeID:        db.VolumeID, VolumeName: db.VolumeName, MountPath: db.MountPath,
		SizeBytes:   s.cfg.Deploy.VolumeSizeBytes(r.Context(), db.VolumeName),
		MemoryLimit: db.MemoryLimit, CPULimit: db.CPULimit, PidsLimit: db.PidsLimit,
		EnvKeys: []string{}, LinkedApps: []LinkedAppInfo{},
	}
	for k := range env {
		resp.EnvKeys = append(resp.EnvKeys, k)
	}
	slices.Sort(resp.EnvKeys)
	for _, a := range apps {
		resp.LinkedApps = append(resp.LinkedApps, LinkedAppInfo(a))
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
	db.MemoryLimit, db.CPULimit, db.PidsLimit = strings.TrimSpace(req.MemoryLimit), strings.TrimSpace(req.CPULimit), req.PidsLimit
	if err := quadlet.ValidateDatabaseLimits(quadlet.Limits{Memory: db.MemoryLimit, CPUs: db.CPULimit, PidsLimit: db.PidsLimit}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.cfg.Store.SetDatabaseLimits(r.Context(), db.ID, db.MemoryLimit, db.CPULimit, db.PidsLimit); err != nil {
		writeDatabaseError(w, err, "failed to save the limits")
		return
	}
	s.auditDatabase(r, db, "database_settings_update", fmt.Sprintf("Updated the limits of database %s", db.Name))
	s.writeDatabaseDetail(w, r, db)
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

func (s *Server) handleRevealDatabase(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	cred, err := deploy.OpenDatabaseCredentials(s.cfg.MasterKey, db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decrypt the credentials")
		return
	}
	s.auditDatabase(r, db, "secret_reveal", fmt.Sprintf("Revealed the credentials of database %s", db.Name))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, RevealDatabaseResponse{Username: cred.Username, Password: cred.Password, DatabaseName: cred.Database, URL: cred.URL(db.Name)})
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
	vars := make(map[string]string, len(req.Env))
	for _, v := range req.Env {
		vars[strings.TrimSpace(v.Key)] = v.Value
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

func (s *Server) handleRevealDatabaseEnv(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	var req DatabaseEnvKeyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	vars, err := deploy.OpenDatabaseEnv(s.cfg.MasterKey, db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the database's variables")
		return
	}
	val, ok := vars[req.Key]
	if !ok {
		writeError(w, http.StatusNotFound, "environment variable not found")
		return
	}
	s.auditDatabase(r, db, "secret_reveal", fmt.Sprintf("Revealed variable %s of database %s", req.Key, db.Name))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, EnvRevealResponse{Key: req.Key, Scope: "runtime", Value: val})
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
