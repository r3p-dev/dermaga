package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

func newProjectID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "prj_" + hex.EncodeToString(b[:])
}

func validateProjectFields(name, description, color string) map[string]string {
	fields := make(map[string]string)
	n := strings.TrimSpace(name)
	if n == "" {
		fields["name"] = "project name is required"
	} else if len(n) > 64 {
		fields["name"] = "project name must be 64 characters or fewer"
	} else if strings.ContainsAny(n, "\r\n\x00") {
		fields["name"] = "project name contains invalid characters"
	}
	if len(strings.TrimSpace(description)) > 256 {
		fields["description"] = "description must be 256 characters or fewer"
	} else if strings.ContainsAny(description, "\r\n\x00") {
		fields["description"] = "description contains invalid characters"
	}
	if color != "" && !slices.Contains(store.ProjectColors, color) {
		fields["color"] = "choose one of " + strings.Join(store.ProjectColors, ", ")
	}
	return fields
}

func (s *Server) toProjectSummary(p store.Project, running int) ProjectSummary {
	return ProjectSummary{
		ID:           p.ID,
		Name:         p.Name,
		Description:  p.Description,
		AppCount:     p.AppCount,
		RunningCount: running,

		DatabaseCount: p.DatabaseCount,
		IsDefault:     p.ID == store.DefaultProjectID,
		Color:         p.EffectiveColor(),
		Network:       s.projectNetwork(p),
		CreatedAt:     p.CreatedAt,
		UpdatedAt:     p.UpdatedAt,
	}
}

func (s *Server) buildAppSummaries(r *http.Request, apps []store.App) []AppSummary {
	out := make([]AppSummary, 0, len(apps))
	pics := s.pictures(r.Context())
	for _, a := range apps {
		deps, _ := s.cfg.Store.ListDeploymentsByApp(r.Context(), a.ID)
		domains, _ := s.cfg.Store.ListDomainsByApp(r.Context(), a.ID)
		primary := ""
		for _, d := range domains {
			if d.IsPrimary {
				primary = d.Domain
				break
			}
		}
		var lastDep *DeploymentInfo
		if len(deps) > 0 {
			di := toDeploymentInfo(deps[0], false)
			lastDep = &di
		}
		var liveDep *store.Deployment
		var liveNum *int
		if a.ActiveReleaseID != nil {
			for i := range deps {
				if deps[i].ID == *a.ActiveReleaseID {
					liveDep = &deps[i]
					n := deps[i].ReleaseNumber
					liveNum = &n
					break
				}
			}
		}
		appVols, _ := s.cfg.Store.ListAppVolumes(r.Context(), a.ID)
		repoFull := ""
		if a.RepoOwner != "" || a.RepoName != "" {
			repoFull = a.RepoOwner + "/" + a.RepoName
		}
		out = append(out, AppSummary{
			ID:                a.ID,
			Name:              a.Name,
			ProjectID:         a.ProjectID,
			ProjectName:       a.ProjectName,
			SourceType:        a.SourceType,
			ImageRef:          a.ImageRef,
			ImageDigest:       a.ImageDigest,
			VolumeCount:       len(appVols),
			RepoFullName:      repoFull,
			Branch:            a.Branch,
			PrimaryDomain:     primary,
			InternalOnly:      a.InternalOnly,
			Port:              a.Port,
			HealthType:        a.HealthType,
			LiveReleaseNumber: liveNum,
			Runtime:           s.appRuntimeInfo(r.Context(), a, liveDep),
			LastDeployment:    lastDep,
			Description:       a.Description,
			DesiredState:      a.DesiredState,
			ProjectColor:      a.ProjectColor,
			Picture:           pictureURL(pics, a),
			DisplayName:       a.DisplayName,
			CreatedAt:         a.CreatedAt,
		})
	}
	return out
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	projects, total, err := s.cfg.Store.ListProjectsPage(r.Context(), page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list projects")
		return
	}
	apps, err := s.cfg.Store.ListApps(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list apps")
		return
	}
	runningByProject := make(map[string]int)
	for _, sum := range s.buildAppSummaries(r, apps) {
		if sum.Runtime != nil && sum.Runtime.State == "running" {
			runningByProject[sum.ProjectID]++
		}
	}
	dbs, err := s.cfg.Store.ListDatabases(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list databases")
		return
	}
	for _, d := range s.buildDatabaseSummaries(r, dbs) {
		if d.Runtime != nil && d.Runtime.State == "running" {
			runningByProject[d.ProjectID]++
		}
	}
	out := make([]ProjectSummary, 0, len(projects))
	for _, p := range projects {
		out = append(out, s.toProjectSummary(p, runningByProject[p.ID]))
	}
	writeJSON(w, http.StatusOK, ProjectsListResponse{
		Projects: out,
		Total:    total,
		Limit:    page.Limit,
		Offset:   page.Offset,
	})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req CreateProjectRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	fields := validateProjectFields(req.Name, req.Description, req.Color)
	if len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": fields})
		return
	}
	p := store.Project{
		ID:          newProjectID(),
		Name:        strings.TrimSpace(req.Name),
		Description: strings.TrimSpace(req.Description),
		Color:       req.Color,
	}
	if err := s.cfg.Store.CreateProject(r.Context(), &p); err != nil {
		if errors.Is(err, store.ErrDuplicateName) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":  fmt.Sprintf("project %q already exists", p.Name),
				"fields": map[string]string{"name": fmt.Sprintf("project %q already exists", p.Name)},
			})
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create project")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "project_created", fmt.Sprintf("Created project %s", p.Name), nil, map[string]any{"name": p.Name, "project_id": p.ID})
	writeJSON(w, http.StatusCreated, s.toProjectSummary(p, 0))
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.cfg.Store.GetProject(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project")
		return
	}
	apps, err := s.cfg.Store.ListAppsByProject(r.Context(), p.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project apps")
		return
	}
	summaries := s.buildAppSummaries(r, apps)
	running := 0
	for _, a := range summaries {
		if a.Runtime != nil && a.Runtime.State == "running" {
			running++
		}
	}
	dbs, err := s.cfg.Store.ListDatabasesByProject(r.Context(), p.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project databases")
		return
	}
	databases := s.buildDatabaseSummaries(r, dbs)
	for _, d := range databases {
		if d.Runtime != nil && d.Runtime.State == "running" {
			running++
		}
	}
	found, err := s.cfg.Store.ListServiceLinks(r.Context(), p.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load the links between the project's apps")
		return
	}
	links := make([]ServiceLinkInfo, 0, len(found))
	for _, l := range found {
		links = append(links, ServiceLinkInfo(l))
	}
	writeJSON(w, http.StatusOK, ProjectDetailResponse{
		Links:     links,
		Project:   s.toProjectSummary(*p, running),
		Apps:      summaries,
		Databases: databases,
	})
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req UpdateProjectRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	fields := validateProjectFields(req.Name, req.Description, req.Color)
	if len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": fields})
		return
	}
	name := strings.TrimSpace(req.Name)
	desc := strings.TrimSpace(req.Description)
	color := req.Color
	if color == "" {
		// the shown colour stays, also when a new name would give another one (PRJ-3)
		if p, err := s.cfg.Store.GetProject(r.Context(), id); err == nil {
			color = p.EffectiveColor()
		}
	}
	if err := s.cfg.Store.UpdateProject(r.Context(), id, name, desc, color); err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "project not found")
		case errors.Is(err, store.ErrDuplicateName):
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":  fmt.Sprintf("project %q already exists", name),
				"fields": map[string]string{"name": fmt.Sprintf("project %q already exists", name)},
			})
		default:
			writeError(w, http.StatusInternalServerError, "failed to update project")
		}
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "project_updated", fmt.Sprintf("Updated project %s", name), nil, map[string]any{"name": name, "project_id": id})
	p, err := s.cfg.Store.GetProject(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reload project")
		return
	}
	writeJSON(w, http.StatusOK, s.toProjectSummary(*p, 0))
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := s.cfg.Store.GetProject(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project")
		return
	}
	if p.ID == store.DefaultProjectID {
		writeError(w, http.StatusConflict, "The Default project cannot be deleted.")
		return
	}
	if p.AppCount+p.DatabaseCount > 0 {
		writeError(w, http.StatusConflict, "Remove or move all apps and delete all databases in this project before deleting it.")
		return
	}
	var req DeleteProjectRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.ConfirmName) != p.Name {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  fmt.Sprintf("type %q to confirm deletion", p.Name),
			"fields": map[string]string{"confirm_name": fmt.Sprintf("type %q to confirm deletion", p.Name)},
		})
		return
	}
	if err := s.cfg.Store.DeleteProject(r.Context(), id); err != nil {
		var inUse *store.ProjectInUseError
		switch {
		case errors.Is(err, store.ErrCannotDeleteDefault):
			writeError(w, http.StatusConflict, "The Default project cannot be deleted.")
		case errors.Is(err, store.ErrProjectNotEmpty):
			writeError(w, http.StatusConflict, "Remove or move all apps and delete all databases in this project before deleting it.")
		case errors.As(err, &inUse):
			writeError(w, http.StatusConflict, inUse.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to delete project")
		}
		return
	}
	if s.cfg.Deploy != nil {
		if err := s.cfg.Deploy.RemoveProjectNetwork(r.Context(), id); err != nil {
			slog.Warn("removing the network of a deleted project", "project", p.Name, "err", err)
		}
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "project_deleted", fmt.Sprintf("Deleted project %s", p.Name), nil, map[string]any{"name": p.Name, "project_id": id})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleMoveApp(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}

	var req MoveAppRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	targetID := strings.TrimSpace(req.ProjectID)
	if targetID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  "project_id is required",
			"fields": map[string]string{"project_id": "select a target project"},
		})
		return
	}
	target, err := s.cfg.Store.GetProject(r.Context(), targetID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "target project not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load target project")
		return
	}

	if targetID == app.ProjectID {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed",
			"fields": map[string]string{"project_id": "It is already in this project."}})
		return
	}
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
		return
	}
	move, dep, err := s.cfg.Deploy.MoveApp(r.Context(), app.ID, target.ID, panelUser)
	if err == store.ErrNameTaken {
		writeError(w, http.StatusConflict, fmt.Sprintf("%s already has a part that is called %s. Rename one of them first.", target.Name, app.Name))
		return
	}
	if errors.Is(err, store.ErrNameTaken) { // by another project, which the error names
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeAppStateError(w, err)
		return
	}

	oldKeys := s.projectEnvKeyNames(r.Context(), app.ProjectID)
	newKeys := s.projectEnvKeyNames(r.Context(), target.ID)
	appRT, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "env_encrypted", app.EnvEncrypted)
	appBT, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "build_env_encrypted", app.BuildEnvEncrypted)
	appRefs, _ := s.cfg.Store.ListEnvReferences(r.Context(), app.ID)
	appOwned := make(map[string]bool, len(appRT)+len(appBT)+len(appRefs))
	for k := range appRT {
		appOwned[k] = true
	}
	for k := range appBT {
		appOwned[k] = true
	}
	for _, ref := range appRefs {
		appOwned[ref.VarName] = true
	}
	lost := []string{}
	gained := []string{}
	for k := range oldKeys {
		if !newKeys[k] && !appOwned[k] {
			lost = append(lost, k)
		}
	}
	for k := range newKeys {
		if !oldKeys[k] && !appOwned[k] {
			gained = append(gained, k)
		}
	}
	slices.Sort(lost)
	slices.Sort(gained)

	_ = s.cfg.Store.RecordAudit(
		r.Context(),
		"panel",
		"admin",
		"app_moved",
		fmt.Sprintf("Moved %s from %s to %s", app.Name, app.ProjectName, target.Name),
		&app.ID,
		map[string]any{"name": app.Name, "from_project_id": app.ProjectID, "to_project_id": target.ID, "from_project": app.ProjectName, "to_project": target.Name},
	)
	resp := MoveAppResponse{
		Status:            "ok",
		ProjectID:         target.ID,
		ProjectName:       target.Name,
		ProjectVarsLost:   lost,
		ProjectVarsGained: gained,
		ConnectionsLost:   move.Lost(),
	}
	if dep != nil {
		info := toDeploymentInfo(*dep, false)
		resp.Deployment = &info
	}
	writeJSON(w, http.StatusOK, resp)
}

// projectNetwork is what the panel says about a project that still shares its network (NET-1).
func (s *Server) projectNetwork(p store.Project) ProjectNetworkInfo {
	info := ProjectNetworkInfo{Own: p.Network != store.NetworkShared, Links: []NetworkLinkInfo{}}
	if info.Own || s.cfg.Deploy == nil {
		return info
	}
	info.Checking = s.cfg.Deploy.NetworksMoving()
	if note := p.Note(); note != nil {
		info.Reason = note.Reason
		for _, l := range note.Links {
			info.Links = append(info.Links, NetworkLinkInfo(l))
		}
	}
	return info
}

// handleRetryNetwork looks again whether a project can get its own network (NET-1). It answers at once: the
// look takes ten minutes.
func (s *Server) handleRetryNetwork(w http.ResponseWriter, r *http.Request) {
	p, err := s.cfg.Store.GetProject(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil || s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "failed to load project")
		return
	}
	if p.Network == store.NetworkShared {
		s.cfg.Deploy.RetryNetworks()
		_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "project_network_check",
			fmt.Sprintf("Checked again whether %s can have its own network", p.Name), nil, map[string]any{"name": p.Name, "project_id": p.ID})
	}
	writeJSON(w, http.StatusAccepted, s.projectNetwork(*p))
}
