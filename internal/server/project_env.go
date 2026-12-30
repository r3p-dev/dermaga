package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

type badEnvRequestError struct{ msg string }

func (e badEnvRequestError) Error() string { return e.msg }

func (s *Server) buildProjectEnvViews(ctx context.Context, project *store.Project, pv *store.ProjectEnvVersion) ([]ProjectEnvVarView, []AffectedAppInfo, error) {
	apps, err := s.cfg.Store.ListAppsByProject(ctx, project.ID)
	if err != nil {
		return nil, nil, err
	}
	affected := make([]AffectedAppInfo, 0, len(apps))
	appNames := make([]string, 0, len(apps))
	appOwned := make(map[string]map[string]bool, len(apps))
	for i := range apps {
		a := &apps[i]
		affected = append(affected, AffectedAppInfo{ID: a.ID, Name: a.Name})
		appNames = append(appNames, a.Name)
		rt, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "env_encrypted", a.EnvEncrypted)
		bt, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "build_env_encrypted", a.BuildEnvEncrypted)
		refs, _ := s.cfg.Store.ListEnvReferences(ctx, a.ID)
		owned := make(map[string]bool, len(rt)+len(bt)+len(refs))
		for k := range rt {
			owned[k] = true
		}
		for k := range bt {
			owned[k] = true
		}
		for _, r := range refs {
			owned[r.VarName] = true
		}
		appOwned[a.Name] = owned
	}
	slices.Sort(appNames)

	rtMap := map[string]string{}
	btMap := map[string]string{}
	if pv != nil {
		rtMap, err = deploy.OpenEnvMap(s.cfg.MasterKey, "project_env_encrypted", pv.EnvEncrypted)
		if err != nil {
			return nil, nil, err
		}
		btMap, err = deploy.OpenEnvMap(s.cfg.MasterKey, "project_build_env_encrypted", pv.BuildEnvEncrypted)
		if err != nil {
			return nil, nil, err
		}
	}

	keys := make(map[string]bool, len(rtMap)+len(btMap))
	for k := range rtMap {
		keys[k] = true
	}
	for k := range btMap {
		keys[k] = true
	}
	sortedKeys := make([]string, 0, len(keys))
	for k := range keys {
		sortedKeys = append(sortedKeys, k)
	}
	slices.Sort(sortedKeys)

	views := make([]ProjectEnvVarView, 0, len(sortedKeys))
	for _, k := range sortedKeys {
		_, inRT := rtMap[k]
		_, inBT := btMap[k]
		overridden := []string{}
		for _, name := range appNames {
			if appOwned[name][k] {
				overridden = append(overridden, name)
			}
		}
		sharedWith := make([]string, len(appNames))
		copy(sharedWith, appNames)
		views = append(views, ProjectEnvVarView{
			Key:          k,
			Runtime:      inRT,
			BuildTime:    inBT,
			SharedWith:   sharedWith,
			OverriddenBy: overridden,
		})
	}
	return views, affected, nil
}

func (s *Server) appEnvMetadata(ctx context.Context, app *store.App, runtimeEnv, buildEnv map[string]string) []EnvVarMetadata {
	own := s.withReferences(ctx, app.ID, mergeEnvMetadata(runtimeEnv, buildEnv))
	ownedKeys := make(map[string]bool, len(own))
	for i := range own {
		ownedKeys[own[i].Key] = true
		if own[i].Reference != nil {
			own[i].Source = "reference"
		} else {
			own[i].Source = "app"
		}
	}
	if app.ProjectID == "" {
		return own
	}
	pv, err := s.cfg.Store.GetProjectEnvVersion(ctx, app.ProjectID)
	if err != nil || pv == nil {
		return own
	}
	projRT, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "project_env_encrypted", pv.EnvEncrypted)
	projBT, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "project_build_env_encrypted", pv.BuildEnvEncrypted)
	projKeys := make(map[string]bool, len(projRT)+len(projBT))
	for k := range projRT {
		projKeys[k] = true
	}
	for k := range projBT {
		projKeys[k] = true
	}
	sorted := make([]string, 0, len(projKeys))
	for k := range projKeys {
		sorted = append(sorted, k)
	}
	slices.Sort(sorted)
	for _, k := range sorted {
		_, inRT := projRT[k]
		_, inBT := projBT[k]
		own = append(own, EnvVarMetadata{
			Key:        k,
			Runtime:    inRT,
			BuildTime:  inBT,
			Source:     "project",
			SourceName: app.ProjectName,
			Overridden: ownedKeys[k],
		})
	}
	return own
}

func (s *Server) projectEnvKeyNames(ctx context.Context, projectID string) map[string]bool {
	out := map[string]bool{}
	if projectID == "" {
		return out
	}
	pv, err := s.cfg.Store.GetProjectEnvVersion(ctx, projectID)
	if err != nil || pv == nil {
		return out
	}
	rt, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "project_env_encrypted", pv.EnvEncrypted)
	bt, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "project_build_env_encrypted", pv.BuildEnvEncrypted)
	for k := range rt {
		out[k] = true
	}
	for k := range bt {
		out[k] = true
	}
	return out
}

func (s *Server) handleGetProjectEnv(w http.ResponseWriter, r *http.Request) {
	project, err := s.cfg.Store.GetProject(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project")
		return
	}
	pv, err := s.cfg.Store.GetProjectEnvVersion(r.Context(), project.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, "failed to load project variables")
		return
	}
	ver := 0
	updatedAt := ""
	if pv != nil {
		ver = pv.Version
		updatedAt = pv.UpdatedAt
	}
	views, affected, err := s.buildProjectEnvViews(r.Context(), project, pv)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project variables")
		return
	}
	writeJSON(w, http.StatusOK, ProjectEnvResponse{
		Version:      ver,
		UpdatedAt:    updatedAt,
		Variables:    views,
		AffectedApps: affected,
	})
}

func (s *Server) handleUpdateProjectEnv(w http.ResponseWriter, r *http.Request) {
	project, err := s.cfg.Store.GetProject(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project")
		return
	}

	var raw struct {
		Version   *int                 `json:"version"`
		Mode      string               `json:"mode"`
		Variables []ProjectEnvVarInput `json:"variables"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&raw); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if raw.Version == nil {
		writeError(w, http.StatusBadRequest, "version is required")
		return
	}
	if *raw.Version < 0 {
		writeError(w, http.StatusBadRequest, "version must be >= 0")
		return
	}
	req := UpdateProjectEnvRequest{
		Version:   *raw.Version,
		Mode:      raw.Mode,
		Variables: raw.Variables,
	}
	versionPtr := raw.Version
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "replace"
	}
	if mode != "replace" && mode != "merge" {
		writeError(w, http.StatusBadRequest, "mode must be replace or merge")
		return
	}

	saved, err := s.cfg.Store.SaveProjectEnvTx(r.Context(), project.ID, versionPtr, func(cur *store.ProjectEnvVersion) (string, string, error) {
		curRT := map[string]string{}
		curBT := map[string]string{}
		if cur != nil {
			var openErr error
			if curRT, openErr = deploy.OpenEnvMap(s.cfg.MasterKey, "project_env_encrypted", cur.EnvEncrypted); openErr != nil {
				return "", "", openErr
			}
			if curBT, openErr = deploy.OpenEnvMap(s.cfg.MasterKey, "project_build_env_encrypted", cur.BuildEnvEncrypted); openErr != nil {
				return "", "", openErr
			}
		}

		nextRT := map[string]string{}
		nextBT := map[string]string{}
		if mode == "merge" {
			maps.Copy(nextRT, curRT)
			maps.Copy(nextBT, curBT)
		}

		seen := make(map[string]bool, len(req.Variables))
		for _, v := range req.Variables {
			key := strings.TrimSpace(v.Key)
			if err := deploy.ValidateEnvKey(key); err != nil {
				return "", "", badEnvRequestError{err.Error()}
			}
			if seen[key] {
				return "", "", badEnvRequestError{fmt.Sprintf("variable %q is listed twice", key)}
			}
			seen[key] = true
			if !v.Runtime && !v.BuildTime {
				return "", "", badEnvRequestError{fmt.Sprintf("variable %q must apply at runtime, build time, or both", key)}
			}

			valRT, valBT := v.Value, v.Value
			if !v.KeepValue {
				if err := deploy.ValidateEnvValue(key, v.Value); err != nil {
					return "", "", badEnvRequestError{err.Error()}
				}
			}
			if v.KeepValue {
				existingRT, okRT := curRT[key]
				existingBT, okBT := curBT[key]
				if (v.Runtime && !okRT) || (v.BuildTime && !okBT) {
					if !okRT && !okBT {
						return "", "", badEnvRequestError{fmt.Sprintf("cannot keep value for unknown variable %q", key)}
					}
					if v.Runtime && !okRT {
						existingRT = existingBT
					}
					if v.BuildTime && !okBT {
						existingBT = existingRT
					}
				}
				valRT, valBT = existingRT, existingBT
			}

			if v.Runtime {
				nextRT[key] = valRT
			} else if mode == "merge" {
				delete(nextRT, key)
			}
			if v.BuildTime {
				nextBT[key] = valBT
			} else if mode == "merge" {
				delete(nextBT, key)
			}
		}

		rtSealed, err := deploy.SealEnvMap(s.cfg.MasterKey, "project_env_encrypted", nextRT)
		if err != nil {
			return "", "", err
		}
		btSealed, err := deploy.SealEnvMap(s.cfg.MasterKey, "project_build_env_encrypted", nextBT)
		if err != nil {
			return "", "", err
		}
		return rtSealed, btSealed, nil
	})
	if err != nil {
		var bad badEnvRequestError
		switch {
		case errors.Is(err, store.ErrEnvVersionConflict):
			writeError(w, http.StatusConflict, err.Error())
		case errors.As(err, &bad):
			writeError(w, http.StatusBadRequest, bad.Error())
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "project not found")
		default:
			writeError(w, http.StatusInternalServerError, "failed to update project variables")
		}
		return
	}

	views, affected, err := s.buildProjectEnvViews(r.Context(), project, saved)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project variables")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "project_env_change",
		fmt.Sprintf("Updated shared variables for project %s (%d variables)", project.Name, len(views)), nil, map[string]any{"project_id": project.ID})
	writeJSON(w, http.StatusOK, UpdateProjectEnvResponse{
		Version:      saved.Version,
		UpdatedAt:    saved.UpdatedAt,
		Variables:    views,
		AffectedApps: affected,
	})
}

func (s *Server) handleDeleteProjectEnv(w http.ResponseWriter, r *http.Request) {
	project, err := s.cfg.Store.GetProject(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project")
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if err := deploy.ValidateEnvKey(key); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var expectedVersion *int
	if raw := strings.TrimSpace(r.URL.Query().Get("version")); raw != "" {
		v, convErr := strconv.Atoi(raw)
		if convErr != nil || v < 0 {
			writeError(w, http.StatusBadRequest, "invalid version parameter")
			return
		}
		expectedVersion = &v
	} else if r.ContentLength != 0 {
		var body struct {
			Version *int `json:"version"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		expectedVersion = body.Version
	}
	if expectedVersion == nil {
		writeError(w, http.StatusBadRequest, "version is required")
		return
	}

	saved, err := s.cfg.Store.SaveProjectEnvTx(r.Context(), project.ID, expectedVersion, func(cur *store.ProjectEnvVersion) (string, string, error) {
		curRT := map[string]string{}
		curBT := map[string]string{}
		if cur != nil {
			var openErr error
			if curRT, openErr = deploy.OpenEnvMap(s.cfg.MasterKey, "project_env_encrypted", cur.EnvEncrypted); openErr != nil {
				return "", "", openErr
			}
			if curBT, openErr = deploy.OpenEnvMap(s.cfg.MasterKey, "project_build_env_encrypted", cur.BuildEnvEncrypted); openErr != nil {
				return "", "", openErr
			}
		}
		_, inRT := curRT[key]
		_, inBT := curBT[key]
		if !inRT && !inBT {
			return "", "", store.ErrNotFound
		}
		delete(curRT, key)
		delete(curBT, key)
		rtSealed, err := deploy.SealEnvMap(s.cfg.MasterKey, "project_env_encrypted", curRT)
		if err != nil {
			return "", "", err
		}
		btSealed, err := deploy.SealEnvMap(s.cfg.MasterKey, "project_build_env_encrypted", curBT)
		if err != nil {
			return "", "", err
		}
		return rtSealed, btSealed, nil
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrEnvVersionConflict):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "environment variable not found")
		default:
			writeError(w, http.StatusInternalServerError, "failed to delete project variable")
		}
		return
	}

	views, affected, err := s.buildProjectEnvViews(r.Context(), project, saved)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project variables")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "project_env_change",
		fmt.Sprintf("Deleted shared variable %s from project %s", key, project.Name), nil, map[string]any{"project_id": project.ID})
	writeJSON(w, http.StatusOK, UpdateProjectEnvResponse{
		Version:      saved.Version,
		UpdatedAt:    saved.UpdatedAt,
		Variables:    views,
		AffectedApps: affected,
	})
}

func (s *Server) handleCopyProjectEnv(w http.ResponseWriter, r *http.Request) {
	project, err := s.cfg.Store.GetProject(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project")
		return
	}
	var req EnvCopyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	pv, err := s.cfg.Store.GetProjectEnvVersion(r.Context(), project.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, "failed to load project variables")
		return
	}
	if pv == nil {
		writeError(w, http.StatusNotFound, "environment variable not found")
		return
	}
	var vars map[string]string
	switch req.Scope {
	case "build_time":
		vars, err = deploy.OpenEnvMap(s.cfg.MasterKey, "project_build_env_encrypted", pv.BuildEnvEncrypted)
	case "runtime", "":
		req.Scope = "runtime"
		vars, err = deploy.OpenEnvMap(s.cfg.MasterKey, "project_env_encrypted", pv.EnvEncrypted)
	default:
		writeError(w, http.StatusBadRequest, "scope must be runtime or build_time")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decrypt environment")
		return
	}
	val, ok := vars[req.Key]
	if !ok {
		writeError(w, http.StatusNotFound, "environment variable not found")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "secret_copy",
		fmt.Sprintf("Copied %s variable %s for project %s", req.Scope, req.Key, project.Name), nil, map[string]any{"project_id": project.ID, "what": "the variable " + req.Key})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, EnvCopyResponse{Key: req.Key, Scope: req.Scope, Value: val})
}

func (s *Server) handleCopyAppEnv(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}
	var req EnvCopyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var vars map[string]string
	switch req.Scope {
	case "build_time":
		vars, err = deploy.OpenEnvMap(s.cfg.MasterKey, "build_env_encrypted", app.BuildEnvEncrypted)
	case "runtime", "":
		req.Scope = "runtime"
		vars, err = deploy.OpenEnvMap(s.cfg.MasterKey, "env_encrypted", app.EnvEncrypted)
	default:
		writeError(w, http.StatusBadRequest, "scope must be runtime or build_time")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decrypt environment")
		return
	}
	val, ok := vars[req.Key]
	if !ok && req.Scope == "runtime" && s.cfg.Deploy != nil {
		refs, _ := s.cfg.Store.ListEnvReferences(r.Context(), app.ID)
		if i := slices.IndexFunc(refs, func(ref store.EnvReference) bool { return ref.VarName == req.Key }); i >= 0 {
			if val, err = s.cfg.Deploy.ResolveReference(r.Context(), refs[i]); err != nil {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
			ok = true
		}
	}
	if !ok {
		writeError(w, http.StatusNotFound, "environment variable not found")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "secret_copy",
		fmt.Sprintf("Copied %s variable %s for app %s", req.Scope, req.Key, app.Name), &app.ID, map[string]any{"what": "the variable " + req.Key})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, EnvCopyResponse{Key: req.Key, Scope: req.Scope, Value: val})
}

func (s *Server) handleCopyDatabase(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	var req DatabaseCopyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Field != "password" && req.Field != "url" {
		writeError(w, http.StatusBadRequest, "field must be password or url")
		return
	}
	cred, err := deploy.OpenDatabaseCredentials(s.cfg.MasterKey, db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decrypt the credentials")
		return
	}
	val := cred.Password
	if req.Field == "url" {
		val = cred.URL(db.UnitName)
	}
	s.auditDatabase(r, db, "secret_copy", fmt.Sprintf("Copied %s of database %s", req.Field, db.Name), "what", map[string]string{"password": "the password", "url": "the address with the password"}[req.Field])
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, DatabaseCopyResponse{Field: req.Field, Value: val})
}

func (s *Server) handleCopyDatabaseEnv(w http.ResponseWriter, r *http.Request) {
	db, ok := s.loadDatabase(w, r)
	if !ok {
		return
	}
	var req DatabaseEnvCopyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	vars, err := deploy.OpenDatabaseEnv(s.cfg.MasterKey, db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the database's variables")
		return
	}
	val, exists := vars[req.Key]
	if !exists {
		writeError(w, http.StatusNotFound, "environment variable not found")
		return
	}
	s.auditDatabase(r, db, "secret_copy", fmt.Sprintf("Copied variable %s of database %s", req.Key, db.Name), "what", "the variable "+req.Key)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, DatabaseEnvCopyResponse{Key: req.Key, Value: val})
}
