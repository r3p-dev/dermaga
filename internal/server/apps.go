package server

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/builder"
	"dermaga/internal/deploy"
	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func probeTimesProblem(intervalSec, tryTimeoutSec int) string {
	if intervalSec < 0 || intervalSec > 300 {
		return "The wait between two tries must be between 1 and 300 seconds."
	}
	if tryTimeoutSec < 0 || tryTimeoutSec > 300 {
		return "The time for one try must be between 1 and 300 seconds."
	}
	return ""
}

func (s *Server) handleListRepoBranches(w http.ResponseWriter, r *http.Request) {
	owner := r.PathValue("owner")
	repo := r.PathValue("repo")
	repoRec, err := s.cfg.Store.GetGitHubRepositoryByFullName(r.Context(), owner+"/"+repo)
	if err != nil {
		writeError(w, http.StatusNotFound, "repository is not accessible to the GitHub App")
		return
	}
	appID, pemBytes, err := s.loadGitHubCredentials(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	branches, err := s.githubClient().ListBranches(r.Context(), appID, pemBytes, repoRec.InstallationID, owner, repo)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	names := make([]string, 0, len(branches))
	for _, b := range branches {
		names = append(names, b.Name)
	}
	writeJSON(w, http.StatusOK, RepoBranchesResponse{Branches: names})
}

func (s *Server) handleInspectRepo(w http.ResponseWriter, r *http.Request) {
	owner := r.PathValue("owner")
	repo := r.PathValue("repo")
	branch := strings.TrimSpace(r.URL.Query().Get("branch"))
	repoRec, err := s.cfg.Store.GetGitHubRepositoryByFullName(r.Context(), owner+"/"+repo)
	if err != nil {
		writeError(w, http.StatusNotFound, "repository is not accessible to the GitHub App")
		return
	}
	if branch == "" {
		branch = repoRec.DefaultBranch
	}
	appID, pemBytes, err := s.loadGitHubCredentials(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	insp, err := s.githubClient().InspectRepo(r.Context(), appID, pemBytes, repoRec.InstallationID, owner, repo, branch)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	cands := make([]RepoContainerfileCandidate, 0, len(insp.Candidates))
	for _, c := range insp.Candidates {
		cands = append(cands, RepoContainerfileCandidate{
			Path:         c.Path,
			BuildContext: c.BuildContext,
			ExposedPort:  c.ExposedPort,
		})
	}
	writeJSON(w, http.StatusOK, RepoInspectResponse{
		Branch:           insp.Branch,
		HasContainerfile: insp.HasContainerfile,
		Containerfile:    insp.Containerfile,
		BuildContext:     insp.BuildContext,
		SuggestedPort:    insp.SuggestedPort,
		Candidates:       cands,
		HasSubmodules:    insp.HasSubmodules,
		HasLFS:           insp.HasLFS,
		TreeTruncated:    insp.TreeTruncated,
	})
}

func (s *Server) handleCheckDomainDNS(w http.ResponseWriter, r *http.Request) {
	var req DomainCheckRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	if domain == "" {
		writeError(w, http.StatusBadRequest, "domain is required")
		return
	}
	if panelDomain, _ := s.cfg.Store.GetSetting(r.Context(), access.SettingPanelDomain); panelDomain != "" && strings.EqualFold(strings.TrimSuffix(domain, "."), panelDomain) {
		writeError(w, http.StatusBadRequest, panelDomainReserved)
		return
	}
	info, errMsg := s.checkHookDomainDNS(r.Context(), domain)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, DomainCheckResponse{
		Domain:     domain,
		Matches:    info.AMatches,
		ExpectedIP: info.ServerIP,
		ResolvedIP: info.ARecords,
		Message:    info.Warning,
	})
}

func (s *Server) handleListApps(w http.ResponseWriter, r *http.Request) {
	apps, err := s.cfg.Store.ListApps(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list apps")
		return
	}
	writeJSON(w, http.StatusOK, AppsListResponse{Apps: s.buildAppSummaries(r, apps)})
}

func (s *Server) handleCreateApp(w http.ResponseWriter, r *http.Request) {
	var req CreateAppRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	fields := make(map[string]string)
	appName := strings.TrimSpace(req.Name)
	if err := name.ValidateNewService(appName); err != nil {
		fields["name"] = err.Error()
	} else if _, err := s.cfg.Store.GetAppByName(r.Context(), appName); err == nil {
		fields["name"] = fmt.Sprintf("app name %q already exists", appName)
	} else if taken, err := s.databaseNameTaken(r.Context(), appName); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check the app name")
		return
	} else if taken {
		fields["name"] = fmt.Sprintf("a database is already named %q", appName)
	}

	desc, descMsg := checkDescription(req.Description)
	if descMsg != "" {
		fields["description"] = descMsg
	}

	sourceType := strings.TrimSpace(req.SourceType)
	if sourceType == "" {
		sourceType = store.SourceTypeGitHub
	}
	if sourceType != store.SourceTypeGitHub && sourceType != store.SourceTypeImage {
		fields["source_type"] = "source type must be github or image"
	}

	var owner, repoName, branch, repoFull string
	var imageRef, imageDigest string
	if sourceType == store.SourceTypeImage {
		rawImg := strings.TrimSpace(req.ImageRef)
		parsed, err := deploy.ParseImageRef(rawImg)
		if err != nil {
			fields["image_ref"] = err.Error()
		} else {
			imageRef = parsed.Normalized
			imageDigest = strings.TrimSpace(req.ImageDigest)
			if imageDigest == "" {
				imageDigest = parsed.Digest
			}
			if imageDigest == "" {
				rctx, cancel := registryContext(w, r)
				defer cancel()
				insp, inspErr := s.cfg.Registry.InspectImage(rctx, rawImg)
				if inspErr != nil {
					fields["image_ref"] = inspErr.Error()
				} else {
					imageRef = insp.ImageRef
					imageDigest = insp.Digest
				}
			} else if !strings.HasPrefix(imageDigest, "sha256:") || len(imageDigest) != 71 {
				fields["image_digest"] = "image digest must be sha256:<64 hex chars>"
			}
		}
	} else {
		repoFull = strings.TrimSpace(req.RepoFullName)
		var ok bool
		owner, repoName, ok = strings.Cut(repoFull, "/")
		if !ok || owner == "" || repoName == "" {
			fields["repo_full_name"] = "select a valid repository"
		} else if _, err := s.cfg.Store.GetGitHubRepositoryByFullName(r.Context(), repoFull); err != nil {
			fields["repo_full_name"] = "repository is not accessible to the connected GitHub App"
		}

		branch = strings.TrimSpace(req.Branch)
		if branch == "" {
			fields["branch"] = "branch is required"
		} else if msg := branchError(branch); msg != "" {
			fields["branch"] = msg
		}
	}
	if req.Port < 1 || req.Port > 65535 {
		fields["port"] = "port must be between 1 and 65535"
	}

	healthType := strings.TrimSpace(req.HealthType)
	if healthType == "" {
		healthType = "http"
	}
	if healthType != "http" && healthType != "cmd" && healthType != "none" {
		fields["health_type"] = "health check type must be http, cmd, or none"
	}
	if healthType == "http" && strings.TrimSpace(req.HealthPath) == "" {
		fields["health_path"] = "health check path is required for HTTP health checks"
	}
	if healthType == "cmd" && strings.TrimSpace(req.HealthCmd) == "" {
		fields["health_cmd"] = "health check command is required for command health checks"
	}

	command, cmdErr := commandSetting(req.Command)
	if cmdErr != nil {
		fields["command"] = cmdErr.Error()
	}
	releaseCommand, relCmdErr := commandSetting(req.ReleaseCommand)
	if relCmdErr != nil {
		fields["release_command"] = relCmdErr.Error()
	}

	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	if req.InternalOnly {
		if domain != "" {
			fields["domain"] = "An internal-only app has no domain."
		}
	} else if domain == "" {
		fields["domain"] = "primary domain is required"
	} else if traefik.ValidateDomain(domain) != nil || !strings.Contains(domain, ".") {
		fields["domain"] = "This is not a valid domain name, for example app.example.com."
	} else {
		if panelDomain, _ := s.cfg.Store.GetSetting(r.Context(), access.SettingPanelDomain); panelDomain != "" && strings.EqualFold(strings.TrimSuffix(domain, "."), panelDomain) {
			fields["domain"] = panelDomainReserved
		} else if hookDomain, _ := s.cfg.Store.GetSetting(r.Context(), "hook_domain"); hookDomain != "" && strings.EqualFold(domain, hookDomain) {
			fields["domain"] = "domain cannot equal the reserved hook domain"
		} else if exists, err := s.cfg.Store.DomainExists(r.Context(), domain); err == nil && exists {
			fields["domain"] = fmt.Sprintf("domain %q is already assigned to another app", domain)
		}
	}

	runtimeEnv, buildEnv, envErr := splitAndValidateEnv(req.Env)
	if envErr != nil {
		fields["env"] = envErr.Error()
	} else if slices.ContainsFunc(req.Env, func(v EnvVarInput) bool { return v.Reference != nil }) {
		fields["env"] = "References can be added in Variables once the app exists."
	}

	envID := store.DefaultEnvironmentID
	if pid := strings.TrimSpace(req.ProjectID); pid != "" {
		resolved, err := s.cfg.Store.ProjectEnvironmentID(r.Context(), pid)
		if errors.Is(err, store.ErrNotFound) {
			fields["project_id"] = "project not found"
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to look up project")
			return
		} else {
			envID = resolved
		}
	}

	if len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  "validation failed",
			"fields": fields,
		})
		return
	}

	envSealed, err := deploy.SealEnvMap(s.cfg.MasterKey, "env_encrypted", runtimeEnv)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encrypt runtime environment")
		return
	}
	buildEnvSealed, err := deploy.SealEnvMap(s.cfg.MasterKey, "build_env_encrypted", buildEnv)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encrypt build environment")
		return
	}

	cfPath := strings.TrimSpace(req.ContainerfilePath)
	if cfPath == "" {
		cfPath = "Containerfile"
	}
	buildCtx := strings.TrimSpace(req.BuildContext)
	if buildCtx == "" {
		buildCtx = "."
	}
	if msg := probeTimesProblem(req.HealthIntervalSec, req.HealthTryTimeoutSec); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	timeoutSec := req.HealthTimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 30
	}
	consecutive := req.HealthConsecutive
	if consecutive <= 0 {
		consecutive = 3
	}

	var hpPtr, hcPtr *string
	if healthType == "http" {
		hp := strings.TrimSpace(req.HealthPath)
		if !strings.HasPrefix(hp, "/") {
			hp = "/" + hp
		}
		hpPtr = &hp
	} else if healthType == "cmd" {
		hc := strings.TrimSpace(req.HealthCmd)
		hcPtr = &hc
	}

	appID := "app_" + newRandomHex(12)
	limits := deploy.BuiltinDefaults() // APP-11: new apps start with the server defaults
	if s.cfg.Deploy != nil {
		limits, _ = s.cfg.Deploy.Defaults(r.Context())
	}
	app := &store.App{
		ID:                  appID,
		Name:                appName,
		SourceType:          sourceType,
		ImageRef:            imageRef,
		ImageDigest:         imageDigest,
		RepoOwner:           owner,
		RepoName:            repoName,
		Branch:              branch,
		ContainerfilePath:   cfPath,
		BuildContext:        buildCtx,
		Port:                req.Port,
		HealthType:          healthType,
		HealthPath:          hpPtr,
		HealthCmd:           hcPtr,
		HealthTimeoutSec:    timeoutSec,
		HealthConsecutive:   consecutive,
		HealthIntervalSec:   req.HealthIntervalSec,
		HealthTryTimeoutSec: req.HealthTryTimeoutSec,
		MemoryLimit:         limits.MemoryLimit,
		CPULimit:            limits.CPULimit,
		PidsLimit:           limits.PidsLimit,
		EnvEncrypted:        envSealed,
		BuildEnvEncrypted:   buildEnvSealed,
		AutoDeploy:          sourceType == store.SourceTypeGitHub,
		EnvironmentID:       envID,
		InternalOnly:        req.InternalOnly,
		Command:             command,
		ReleaseCommand:      releaseCommand,
		Description:         desc,
	}
	if err := s.cfg.Store.CreateApp(r.Context(), app); errors.Is(err, store.ErrNameTaken) {
		// an app that was renamed keeps its first name for its containers (APP-17)
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": map[string]string{"name": fmt.Sprintf("%q is already in use", appName)}})
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create app")
		return
	}
	if !app.InternalOnly {
		dom := &store.Domain{
			ID:        "dom_" + newRandomHex(12),
			AppID:     appID,
			Domain:    domain,
			IsPrimary: true,
		}
		// DNS gate (DEC-38): routed at the first deploy only if its DNS already points here.
		if info, _ := s.checkHookDomainDNS(r.Context(), domain); info.AMatches && !info.AAAAMismatch {
			now := time.Now().UTC().Format(time.RFC3339)
			dom.DNSVerifiedAt, dom.CertRequestedAt = &now, &now
		}
		if err := s.cfg.Store.CreateDomain(r.Context(), dom); err != nil {
			_ = s.cfg.Store.DeleteApp(r.Context(), appID)
			writeError(w, http.StatusInternalServerError, "failed to create primary domain")
			return
		}
	}

	commitSHA := ""
	commitMsg := "Initial deploy"
	sourceLabel := repoFull
	if sourceType == store.SourceTypeImage {
		commitSHA = imageDigest
		commitMsg = "Initial deploy (" + imageRef + ")"
		sourceLabel = imageRef
	} else if appIDNum, pemBytes, credErr := s.loadGitHubCredentials(r.Context()); credErr == nil {
		if repoRec, rErr := s.cfg.Store.GetGitHubRepositoryByFullName(r.Context(), repoFull); rErr == nil {
			if ci, cErr := s.githubClient().GetCommit(r.Context(), appIDNum, pemBytes, repoRec.InstallationID, owner, repoName, branch); cErr == nil {
				commitSHA = ci.SHA
				if ci.Message != "" {
					commitMsg = ci.Message
				}
			}
		}
	}

	var di *DeploymentInfo
	if !req.SkipDeploy {
		if s.cfg.Deploy == nil {
			_ = s.cfg.Store.DeleteApp(r.Context(), appID)
			writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
			return
		}
		dep, err := s.cfg.Deploy.Enqueue(r.Context(), appID, "manual", commitSHA, commitMsg, panelUser)
		if err != nil {
			_ = s.cfg.Deploy.RemoveApp(r.Context(), appID)
			if errors.Is(err, deploy.ErrDiskFull) {
				writeError(w, http.StatusInsufficientStorage, err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to enqueue deployment: %v", err))
			return
		}
		info := toDeploymentInfo(*dep, false)
		di = &info
	}

	where := "on " + domain
	if app.InternalOnly {
		where = "internal only"
	}
	auditSuffix := ""
	if req.SkipDeploy {
		auditSuffix = " (without deploying)"
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "app_create",
		fmt.Sprintf("Created app %s (%s) %s%s", app.Name, sourceLabel, where, auditSuffix), &app.ID, nil)

	writeJSON(w, http.StatusCreated, CreateAppResponse{
		App: AppSummary{
			ID:             app.ID,
			Name:           app.Name,
			ProjectID:      app.ProjectID,
			ProjectName:    app.ProjectName,
			SourceType:     app.SourceType,
			ImageRef:       app.ImageRef,
			ImageDigest:    app.ImageDigest,
			RepoFullName:   repoFull,
			Branch:         app.Branch,
			PrimaryDomain:  domain,
			InternalOnly:   app.InternalOnly,
			Port:           app.Port,
			HealthType:     app.HealthType,
			LastDeployment: di,
			Description:    app.Description,
			DesiredState:   app.DesiredState,
			ProjectColor:   app.ProjectColor,
			DisplayName:    app.DisplayName,
			CreatedAt:      app.CreatedAt,
		},
		Deployment: di,
	})
}

func (s *Server) appRuntimeInfo(ctx context.Context, app store.App, live *store.Deployment) *AppRuntimeInfo {
	if s.cfg.Deploy == nil {
		return nil
	}
	st := s.cfg.Deploy.AppRuntimeStatus(ctx, app, live)
	info := AppRuntimeInfo(st)
	return &info
}

func (s *Server) handleRestartApp(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}
	if app.ActiveReleaseID == nil || *app.ActiveReleaseID == "" {
		writeError(w, http.StatusBadRequest, "app has no live release to restart")
		return
	}
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusServiceUnavailable, "deploy engine is unavailable")
		return
	}
	if err := s.cfg.Deploy.RestartApp(r.Context(), app.ID); err != nil {
		writeAppStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "restarted"})
}

func (s *Server) handleGetApp(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}

	domains, _ := s.cfg.Store.ListDomainsByApp(r.Context(), app.ID)
	primary := ""
	for _, d := range domains {
		if d.IsPrimary {
			primary = d.Domain
			break
		}
	}
	deps, _ := s.cfg.Store.ListDeploymentsByApp(r.Context(), app.ID)
	depInfos := deploymentInfos(deps, app.ActiveReleaseID)
	for i := range deps {
		depInfos[i].Steps = s.deploymentSteps(app, &deps[i])
	}

	runtimeEnv, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "env_encrypted", app.EnvEncrypted)
	buildEnv, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "build_env_encrypted", app.BuildEnvEncrypted)
	envMeta := s.appEnvMetadata(r.Context(), app, runtimeEnv, buildEnv)
	envVer, _ := s.cfg.Store.GetAppEnvVersionNumber(r.Context(), app.ID)

	var caps []string
	for _, c := range strings.Split(app.AddCapabilities, ",") {
		c = strings.TrimSpace(c)
		if c != "" {
			caps = append(caps, c)
		}
	}
	hp, hc := "", ""
	if app.HealthPath != nil {
		hp = *app.HealthPath
	}
	if app.HealthCmd != nil {
		hc = *app.HealthCmd
	}

	var liveDep *store.Deployment
	if app.ActiveReleaseID != nil {
		for i := range deps {
			if deps[i].ID == *app.ActiveReleaseID {
				liveDep = &deps[i]
				break
			}
		}
	}

	appVols, _ := s.cfg.Store.ListAppVolumes(r.Context(), app.ID)
	repoFullName := ""
	if app.RepoOwner != "" || app.RepoName != "" {
		repoFullName = app.RepoOwner + "/" + app.RepoName
	}

	writeJSON(w, http.StatusOK, AppDetailResponse{
		ID:                  app.ID,
		Name:                app.Name,
		ProjectID:           app.ProjectID,
		ProjectName:         app.ProjectName,
		SourceType:          app.SourceType,
		ImageRef:            app.ImageRef,
		ImageDigest:         app.ImageDigest,
		VolumeCount:         len(appVols),
		RepoFullName:        repoFullName,
		Branch:              app.Branch,
		ContainerfilePath:   app.ContainerfilePath,
		BuildContext:        app.BuildContext,
		Port:                app.Port,
		HealthType:          app.HealthType,
		HealthPath:          hp,
		HealthCmd:           hc,
		HealthTimeoutSec:    app.HealthTimeoutSec,
		HealthConsecutive:   app.HealthConsecutive,
		HealthIntervalSec:   cmp.Or(app.HealthIntervalSec, deploy.DefaultProbeIntervalSec),
		HealthTryTimeoutSec: cmp.Or(app.HealthTryTimeoutSec, deploy.DefaultProbeTimeoutSec),
		MemoryLimit:         app.MemoryLimit,
		CPULimit:            app.CPULimit,
		PidsLimit:           app.PidsLimit,
		ReadOnlyRoot:        app.ReadOnlyRoot,
		AddCapabilities:     caps,
		AutoDeploy:          app.AutoDeploy,
		WatchPaths:          app.WatchPaths,
		PrimaryDomain:       primary,
		InternalOnly:        app.InternalOnly,
		Command:             ptrValue(app.Command),
		ReleaseCommand:      ptrValue(app.ReleaseCommand),
		InternalAddress:     internalAddress(app.Name, app.Port),
		AliasProblem:        name.AliasConflict(app.Name),
		ActiveReleaseID:     app.ActiveReleaseID,
		Runtime:             s.appRuntimeInfo(r.Context(), *app, liveDep),
		EnvVersion:          envVer,
		Env:                 envMeta,
		Deployments:         depInfos,
		Description:         app.Description,
		DesiredState:        app.DesiredState,
		ProjectColor:        app.ProjectColor,
		DisplayName:         app.DisplayName,
		CreatedAt:           app.CreatedAt,
		UpdatedAt:           app.UpdatedAt,
	})
}

func (s *Server) handleUpdateAppSettings(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}

	var req UpdateAppSettingsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Port < 1 || req.Port > 65535 {
		writeError(w, http.StatusBadRequest, "port must be between 1 and 65535")
		return
	}
	if req.HealthType != "http" && req.HealthType != "cmd" && req.HealthType != "none" {
		writeError(w, http.StatusBadRequest, "health_type must be http, cmd, or none")
		return
	}
	if app.SourceType != store.SourceTypeImage {
		if strings.TrimSpace(req.Branch) == "" {
			writeError(w, http.StatusBadRequest, "branch is required")
			return
		}
		if msg := branchError(strings.TrimSpace(req.Branch)); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		app.Branch = strings.TrimSpace(req.Branch)
		if cf := strings.TrimSpace(req.ContainerfilePath); cf != "" {
			app.ContainerfilePath = cf
		}
		if bc := strings.TrimSpace(req.BuildContext); bc != "" {
			app.BuildContext = bc
		}
	}
	if msg := probeTimesProblem(req.HealthIntervalSec, req.HealthTryTimeoutSec); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	app.Port = req.Port
	app.HealthType = req.HealthType
	if req.HealthType == "http" {
		hp := strings.TrimSpace(req.HealthPath)
		if hp == "" {
			writeError(w, http.StatusBadRequest, "health_path is required for HTTP health checks")
			return
		}
		if !strings.HasPrefix(hp, "/") {
			hp = "/" + hp
		}
		app.HealthPath = &hp
		app.HealthCmd = nil
	} else if req.HealthType == "cmd" {
		hc := strings.TrimSpace(req.HealthCmd)
		if hc == "" {
			writeError(w, http.StatusBadRequest, "health_cmd is required for command health checks")
			return
		}
		app.HealthCmd = &hc
		app.HealthPath = nil
	} else {
		app.HealthPath = nil
		app.HealthCmd = nil
	}
	if req.HealthTimeoutSec > 0 {
		app.HealthTimeoutSec = req.HealthTimeoutSec
	}
	if req.HealthConsecutive > 0 {
		app.HealthConsecutive = req.HealthConsecutive
	}
	if req.HealthIntervalSec > 0 {
		app.HealthIntervalSec = req.HealthIntervalSec
	}
	if req.HealthTryTimeoutSec > 0 {
		app.HealthTryTimeoutSec = req.HealthTryTimeoutSec
	}
	if strings.TrimSpace(req.MemoryLimit) != "" {
		app.MemoryLimit = strings.TrimSpace(req.MemoryLimit)
	}
	if strings.TrimSpace(req.CPULimit) != "" {
		app.CPULimit = strings.TrimSpace(req.CPULimit)
	}
	if req.PidsLimit > 0 {
		app.PidsLimit = req.PidsLimit
	}
	if err := quadlet.ValidateAllowedCapabilities(req.AddCapabilities); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	app.ReadOnlyRoot = req.ReadOnlyRoot
	app.AddCapabilities = strings.Join(req.AddCapabilities, ",")
	if req.Command != nil {
		command, err := commandSetting(*req.Command)
		if err != nil {
			writeError(w, http.StatusBadRequest, "start command: "+err.Error())
			return
		}
		app.Command = command
	}
	if req.ReleaseCommand != nil {
		releaseCommand, err := commandSetting(*req.ReleaseCommand)
		if err != nil {
			writeError(w, http.StatusBadRequest, "release command: "+err.Error())
			return
		}
		app.ReleaseCommand = releaseCommand
	}
	if app.SourceType == store.SourceTypeImage {
		if newRef := strings.TrimSpace(req.ImageRef); newRef != "" && (newRef != app.ImageRef || req.ImageDigest != "") {
			rctx, cancel := registryContext(w, r)
			defer cancel()
			insp, err := s.cfg.Registry.InspectImage(rctx, newRef)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			app.ImageRef = insp.ImageRef
			app.ImageDigest = insp.Digest
		}
		app.AutoDeploy = false
	} else {
		if req.AutoDeploy != nil {
			app.AutoDeploy = *req.AutoDeploy
		}
		if req.WatchPaths != nil {
			wp, err := deploy.NormalizeWatchPaths(*req.WatchPaths)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			app.WatchPaths = wp
		}
	}

	if err := s.cfg.Store.UpdateAppSettings(r.Context(), app); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update app settings")
		return
	}

	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "app_settings_update",
		fmt.Sprintf("Updated settings for app %s", app.Name), &app.ID, nil)

	s.handleGetApp(w, r)
}

func (s *Server) handleUpdateAppEnv(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}

	var req UpdateAppEnvRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "replace"
	}
	if mode != "replace" && mode != "merge" {
		writeError(w, http.StatusBadRequest, "mode must be replace or merge")
		return
	}

	var finalRT, finalBT map[string]string
	var finalRefs []store.EnvReference
	newVer, err := s.cfg.Store.SaveAppEnvTx(r.Context(), app.ID, req.Version, func(curRTSealed, curBTSealed string, curRefs []store.EnvReference) (string, string, []store.EnvReference, error) {
		curRT, openErr := deploy.OpenEnvMap(s.cfg.MasterKey, "env_encrypted", curRTSealed)
		if openErr != nil {
			return "", "", nil, openErr
		}
		curBT, openErr := deploy.OpenEnvMap(s.cfg.MasterKey, "build_env_encrypted", curBTSealed)
		if openErr != nil {
			return "", "", nil, openErr
		}
		curRefMap := make(map[string]store.EnvReference, len(curRefs))
		for _, cr := range curRefs {
			curRefMap[cr.VarName] = cr
		}

		resolved := make([]EnvVarInput, 0, len(req.Env))
		keepRT := make(map[string]string)
		keepBT := make(map[string]string)
		for _, item := range req.Env {
			key := strings.TrimSpace(item.Key)
			if item.KeepValue && item.Reference == nil {
				oldRT, okRT := curRT[key]
				oldBT, okBT := curBT[key]
				if !okRT && !okBT {
					return "", "", nil, badEnvRequestError{fmt.Sprintf("cannot keep value for unknown variable %q", key)}
				}
				// Preserve runtime and build_time values independently when both exist.
				if item.Runtime && okRT {
					keepRT[key] = oldRT
					item.Value = oldRT
				} else if item.Runtime && okBT {
					keepRT[key] = oldBT
					item.Value = oldBT
				}
				if item.BuildTime && okBT {
					keepBT[key] = oldBT
					if item.Value == "" {
						item.Value = oldBT
					}
				} else if item.BuildTime && okRT {
					keepBT[key] = oldRT
					if item.Value == "" {
						item.Value = oldRT
					}
				}
			}
			resolved = append(resolved, item)
		}

		inRT, inBT, err := splitAndValidateEnv(resolved)
		if err != nil {
			return "", "", nil, badEnvRequestError{err.Error()}
		}
		for k, v := range keepRT {
			inRT[k] = v
		}
		for k, v := range keepBT {
			inBT[k] = v
		}
		inRefs, err := s.envReferences(r.Context(), app, resolved)
		if err != nil {
			return "", "", nil, badEnvRequestError{err.Error()}
		}
		for _, ref := range inRefs {
			if _, typed := inRT[ref.VarName]; typed {
				return "", "", nil, badEnvRequestError{fmt.Sprintf("variable %q is listed twice", ref.VarName)}
			}
		}

		nextRT, nextBT := inRT, inBT
		nextRefs := inRefs
		if mode == "merge" {
			nextRT = make(map[string]string, len(curRT)+len(inRT))
			nextBT = make(map[string]string, len(curBT)+len(inBT))
			for k, v := range curRT {
				nextRT[k] = v
			}
			for k, v := range curBT {
				nextBT[k] = v
			}
			inKeys := make(map[string]bool, len(resolved))
			for _, item := range resolved {
				key := strings.TrimSpace(item.Key)
				inKeys[key] = true
				delete(nextRT, key)
				delete(nextBT, key)
			}
			for k, v := range inRT {
				nextRT[k] = v
			}
			for k, v := range inBT {
				nextBT[k] = v
			}
			mergedRefs := make([]store.EnvReference, 0, len(curRefs)+len(inRefs))
			for _, cr := range curRefs {
				if !inKeys[cr.VarName] {
					mergedRefs = append(mergedRefs, cr)
				}
			}
			mergedRefs = append(mergedRefs, inRefs...)
			nextRefs = mergedRefs
		}

		envSealed, err := deploy.SealEnvMap(s.cfg.MasterKey, "env_encrypted", nextRT)
		if err != nil {
			return "", "", nil, err
		}
		buildSealed, err := deploy.SealEnvMap(s.cfg.MasterKey, "build_env_encrypted", nextBT)
		if err != nil {
			return "", "", nil, err
		}
		finalRT, finalBT, finalRefs = nextRT, nextBT, nextRefs
		return envSealed, buildSealed, nextRefs, nil
	})
	if err != nil {
		var bad badEnvRequestError
		switch {
		case errors.Is(err, store.ErrEnvVersionConflict):
			writeError(w, http.StatusConflict, err.Error())
		case errors.As(err, &bad):
			writeError(w, http.StatusBadRequest, bad.Error())
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "app not found")
		default:
			writeError(w, http.StatusInternalServerError, "failed to update environment variables")
		}
		return
	}

	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "env_change",
		fmt.Sprintf("Updated environment variables for app %s (%d runtime, %d build-time, %d references)", app.Name, len(finalRT), len(finalBT), len(finalRefs)), &app.ID, nil)

	writeJSON(w, http.StatusOK, map[string]any{
		"env_version": newVer,
		"env":         s.appEnvMetadata(r.Context(), app, finalRT, finalBT),
	})
}

func (s *Server) handleRevealAppEnv(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}

	var req EnvRevealRequest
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
	if !ok && req.Scope == "runtime" && s.cfg.Deploy != nil { // a reference shows its current value (APP-13)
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

	// UI-5 / AUD-1: Record explicit secret reveal in audit log (never the value).
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "secret_reveal",
		fmt.Sprintf("Revealed %s variable %s for app %s", req.Scope, req.Key, app.Name), &app.ID, nil)

	writeJSON(w, http.StatusOK, EnvRevealResponse{
		Key:   req.Key,
		Scope: req.Scope,
		Value: val,
	})
}

func (s *Server) handleTriggerDeploy(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
		return
	}

	// Redeploy (DEP-*): latest commit of the branch, or a chosen commit from the dialog.
	var req struct {
		Commit string `json:"commit"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	commitSHA := ""
	commitMsg := "Manual deploy"
	if app.SourceType == store.SourceTypeImage {
		if req.Commit != "" {
			writeError(w, http.StatusBadRequest, "commit override is not supported for image apps")
			return
		}
		if app.ImageDigest == "" && s.cfg.Registry != nil {
			rctx, cancel := registryContext(w, r)
			defer cancel()
			insp, inspErr := s.cfg.Registry.InspectImage(rctx, app.ImageRef)
			if inspErr != nil {
				writeError(w, http.StatusBadGateway, fmt.Sprintf("failed to resolve image digest: %v", inspErr))
				return
			}
			app.ImageRef = insp.ImageRef
			app.ImageDigest = insp.Digest
			if err := s.cfg.Store.UpdateAppSettings(r.Context(), app); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to save resolved image digest")
				return
			}
		}
		commitSHA = app.ImageDigest
		commitMsg = "Manual deploy (" + app.ImageRef + ")"
	} else if req.Commit != "" {
		sha, msg, ok := s.resolveCommit(w, r, app, req.Commit)
		if !ok {
			return
		}
		commitSHA, commitMsg = sha, msg
	} else if appIDNum, pemBytes, credErr := s.loadGitHubCredentials(r.Context()); credErr == nil {
		fullName := app.RepoOwner + "/" + app.RepoName
		if repoRec, rErr := s.cfg.Store.GetGitHubRepositoryByFullName(r.Context(), fullName); rErr == nil {
			if ci, cErr := s.githubClient().GetCommit(r.Context(), appIDNum, pemBytes, repoRec.InstallationID, app.RepoOwner, app.RepoName, app.Branch); cErr == nil {
				commitSHA = ci.SHA
				if ci.Message != "" {
					commitMsg = ci.Message
				}
			}
		}
	}

	dep, err := s.cfg.Deploy.Enqueue(r.Context(), app.ID, "manual", commitSHA, commitMsg, panelUser)
	if err != nil {
		if errors.Is(err, deploy.ErrDiskFull) {
			writeError(w, http.StatusInsufficientStorage, err.Error())
			return
		}
		if errors.Is(err, deploy.ErrAppStopped) {
			writeAppStateError(w, err)
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to enqueue deployment")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "deploy",
		fmt.Sprintf("Triggered manual deploy r%d for app %s", dep.ReleaseNumber, app.Name), &app.ID, nil)

	writeJSON(w, http.StatusAccepted, toDeploymentInfo(*dep, false))
}

func (s *Server) handleListAppDeployments(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	appID, result := r.PathValue("id"), r.URL.Query().Get("result")
	if !store.ValidResult(result) {
		writeError(w, http.StatusBadRequest, "result must be online, failed, skipped or versions")
		return
	}
	deps, total, err := s.cfg.Store.ListDeploymentsByAppPage(r.Context(), appID, result, page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list deployments")
		return
	}
	eligible := map[string]bool{}
	if app, err := s.cfg.Store.GetApp(r.Context(), appID); err == nil && app.ActiveReleaseID != nil {
		if allMeta, err := s.cfg.Store.ListAppDeploymentMeta(r.Context(), appID); err == nil {
			for _, d := range deploy.RetainedSet(allMeta, *app.ActiveReleaseID) {
				eligible[d.ID] = d.ID != *app.ActiveReleaseID && d.EnvVersionID != nil && d.ImageRef != ""
			}
		}
	}
	out := make([]DeploymentInfo, 0, len(deps))
	for _, d := range deps {
		info := toDeploymentInfo(d, true)
		info.RollbackEligible = eligible[d.ID]
		out = append(out, info)
	}
	writeJSON(w, http.StatusOK, AppDeploymentsResponse{
		Deployments: out,
		Total:       total,
		Limit:       page.Limit,
		Offset:      page.Offset,
	})
}

func (s *Server) handleCancelDeployment(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
		return
	}
	depID := r.PathValue("id")
	dep, err := s.cfg.Store.GetDeployment(r.Context(), depID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "deployment not found")
		return
	}
	if err := s.cfg.Deploy.Cancel(r.Context(), depID); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "deploy_cancel",
		fmt.Sprintf("Cancelled deployment %s (r%d)", dep.ID, dep.ReleaseNumber), &dep.AppID, nil)
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handleDeleteApp(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}
	var req DeleteAppRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ConfirmName != app.Name {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("type %q to confirm deletion", app.Name))
		return
	}
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
		return
	}
	if err := s.cfg.Store.RefuseReferenced(r.Context(), store.RefTargetApp, app.ID); err != nil { // APP-13
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrServiceReferenced) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	if err := s.cfg.Deploy.RemoveAppWithOptions(r.Context(), app.ID, req.DeleteVolumes); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to remove app")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "app_delete",
		fmt.Sprintf("Removed app %s", app.Name), nil, nil)
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handleStreamBuildLogs(w http.ResponseWriter, r *http.Request) {
	depID := r.PathValue("id")
	dep, err := s.cfg.Store.GetDeployment(r.Context(), depID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "deployment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load deployment")
		return
	}

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	writeSSE := func(event, data string) {
		b, _ := json.Marshal(data)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		flusher.Flush()
	}

	if s.cfg.Deploy == nil || isTerminalDeployment(dep.Status) {
		if dep.BuildLogs != "" {
			writeSSE("log", dep.BuildLogs)
		}
		writeSSE("status", store.DeploymentStatusLabel(dep.Status))
		writeSSE("done", dep.ErrorMessage)
		return
	}

	snapshot, ch, done, cancel := s.cfg.Deploy.Logs().Subscribe(depID)
	defer cancel()

	if snapshot != "" {
		writeSSE("log", snapshot)
	}
	if done {
		latest, _ := s.cfg.Store.GetDeployment(r.Context(), depID)
		if latest != nil {
			writeSSE("status", store.DeploymentStatusLabel(latest.Status))
			writeSSE("done", latest.ErrorMessage)
		} else {
			writeSSE("done", "")
		}
		return
	}

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case line, open := <-ch:
			if !open {
				latest, _ := s.cfg.Store.GetDeployment(r.Context(), depID)
				if latest != nil {
					writeSSE("status", store.DeploymentStatusLabel(latest.Status))
					writeSSE("done", latest.ErrorMessage)
				} else {
					writeSSE("done", "")
				}
				return
			}
			writeSSE("log", line)
		case <-ticker.C:
			latest, err := s.cfg.Store.GetDeployment(r.Context(), depID)
			if err == nil {
				writeSSE("status", store.DeploymentStatusLabel(latest.Status))
				if isTerminalDeployment(latest.Status) {
					writeSSE("done", latest.ErrorMessage)
					return
				}
			}
		}
	}
}

func (s *Server) handleStreamRuntimeLogs(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}
	if app.ActiveReleaseID == nil || *app.ActiveReleaseID == "" {
		writeError(w, http.StatusConflict, "app has no live release")
		return
	}
	dep, err := s.cfg.Store.GetDeployment(r.Context(), *app.ActiveReleaseID)
	if err != nil {
		writeError(w, http.StatusNotFound, "active release not found")
		return
	}

	s.streamUnitLogs(w, r, name.AppServiceName(app.UnitName, dep.ReleaseNumber), func() []string {
		if s.cfg.Deploy == nil {
			return nil
		}
		return s.cfg.Deploy.AppLogSecrets(r.Context(), app, dep)
	})
}

// maxLogLines caps one log answer, also with since (LOG-1).
const maxLogLines = 2000

// logSince maps the since values of a log request to journalctl's; "today" is the server's midnight.
var logSince = map[string]string{"15m": "-15min", "1h": "-1h", "today": "today"}

// streamUnitLogs sends a unit's journal as server-sent events with the given secrets masked (LOG-1, LOG-2).
func (s *Server) streamUnitLogs(w http.ResponseWriter, r *http.Request, serviceName string, secrets func() []string) {
	lines := 200
	if q := r.URL.Query().Get("lines"); q != "" {
		if n, err := strconv.Atoi(q); err == nil && n > 0 && n <= maxLogLines {
			lines = n
		}
	}
	since := ""
	if q := r.URL.Query().Get("since"); q != "" {
		arg, ok := logSince[q]
		if !ok {
			writeError(w, http.StatusBadRequest, "since must be 15m, 1h or today")
			return
		}
		since, lines = "--since="+arg, maxLogLines
	}
	follow := r.URL.Query().Get("follow") != "false"

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	if s.cfg.Host == nil {
		writeError(w, http.StatusInternalServerError, "host runner is not configured")
		return
	}

	masker := builder.NewMasker(secrets())
	la := builder.NewLineAccumulator(func(maskedLine string) {
		b, _ := json.Marshal(maskedLine)
		_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", b)
		flusher.Flush()
	})
	sm := builder.NewStreamMasker(masker, la.Write)

	args := []string{"--user", "-u", serviceName, "-n", strconv.Itoa(lines), "--no-pager", "-o", "short-iso"}
	if since != "" {
		args = append(args, since)
	}
	if follow {
		args = append(args, "-f")
	}

	err := s.cfg.Host.StreamCommandWithEnv(r.Context(), nil, func(line string) {
		_, _ = sm.Write([]byte(line + "\n"))
	}, "journalctl", args...)
	sm.Flush()
	la.Flush()
	if err != nil && r.Context().Err() == nil {
		b, _ := json.Marshal(masker.MaskString(err.Error()))
		_, _ = fmt.Fprintf(w, "event: error\ndata: %s\n\n", b)
		flusher.Flush()
	}
	_, _ = fmt.Fprintf(w, "event: done\ndata: \"\"\n\n")
	flusher.Flush()
}

func splitAndValidateEnv(items []EnvVarInput) (map[string]string, map[string]string, error) {
	runtimeEnv := make(map[string]string)
	buildEnv := make(map[string]string)
	for _, item := range items {
		if item.Reference != nil { // checked by envReferences (APP-13)
			continue
		}
		k := strings.TrimSpace(item.Key)
		if err := deploy.ValidateEnvKey(k); err != nil {
			return nil, nil, err
		}
		if err := deploy.ValidateEnvValue(k, item.Value); err != nil {
			return nil, nil, err
		}
		if !item.Runtime && !item.BuildTime {
			return nil, nil, fmt.Errorf("variable %q must apply to runtime, build time, or both", k)
		}
		if item.Runtime {
			runtimeEnv[k] = item.Value
		}
		if item.BuildTime {
			buildEnv[k] = item.Value
		}
	}
	return runtimeEnv, buildEnv, nil
}

func mergeEnvMetadata(runtimeEnv, buildEnv map[string]string) []EnvVarMetadata {
	seen := make(map[string]EnvVarMetadata)
	for k := range runtimeEnv {
		seen[k] = EnvVarMetadata{Key: k, Runtime: true}
	}
	for k := range buildEnv {
		m := seen[k]
		m.Key = k
		m.BuildTime = true
		seen[k] = m
	}
	out := make([]EnvVarMetadata, 0, len(seen))
	for _, m := range seen {
		out = append(out, m)
	}
	// Deterministic order by key
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Key < out[i].Key {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// deploymentInfos maps an app's deployments (newest first) and marks the rollback targets:
// the last 5 releases that were live, other than the live one, with image and env kept (DEP-4).
func deploymentInfos(deps []store.Deployment, activeID *string) []DeploymentInfo {
	eligible := map[string]bool{}
	if activeID != nil {
		for _, d := range deploy.RetainedSet(deps, *activeID) {
			eligible[d.ID] = d.ID != *activeID && d.EnvVersionID != nil && d.ImageRef != ""
		}
	}
	out := make([]DeploymentInfo, 0, len(deps))
	for _, d := range deps {
		info := toDeploymentInfo(d, true)
		info.RollbackEligible = eligible[d.ID]
		out = append(out, info)
	}
	return out
}

func (s *Server) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	dep, err := s.cfg.Store.GetDeployment(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "deployment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load deployment")
		return
	}
	info := toDeploymentInfo(*dep, true)
	if app, err := s.cfg.Store.GetApp(r.Context(), dep.AppID); err == nil {
		info.Steps = s.deploymentSteps(app, dep)
	}
	writeJSON(w, http.StatusOK, info)
}

func toDeploymentInfo(d store.Deployment, includeLogs bool) DeploymentInfo {
	info := DeploymentInfo{
		ID:            d.ID,
		AppID:         d.AppID,
		ReleaseNumber: d.ReleaseNumber,
		Status:        d.Status,
		StatusLabel:   store.DeploymentStatusLabel(d.Status),
		Trigger:       d.Trigger,
		CommitHash:    d.CommitHash,
		CommitMessage: d.CommitMessage,
		StartupLogs:   d.StartupLogs,
		ErrorMessage:  d.ErrorMessage,
		StartedAt:     d.StartedAt,
		FinishedAt:    d.FinishedAt,
		TriggeredBy:   d.TriggeredBy,
	}
	if includeLogs {
		info.BuildLogs = d.BuildLogs
	}
	return info
}

func isTerminalDeployment(status string) bool {
	switch status {
	case "active", "inactive", "rolled_back", "failed", "cancelled", "superseded":
		return true
	default:
		return false
	}
}

func newRandomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// branchError applies git's branch-name rules (`git check-ref-format --branch`): the branch reaches git as an
// argument, so it must never look like an option or a revision expression. It returns "" for a valid name.
func branchError(b string) string {
	invalid := "branch is not a valid git branch name"
	if b == "@" || strings.HasPrefix(b, "-") || strings.HasPrefix(b, "/") || strings.HasSuffix(b, "/") ||
		strings.HasSuffix(b, ".") || strings.Contains(b, "..") || strings.Contains(b, "//") || strings.Contains(b, "@{") ||
		strings.ContainsAny(b, " ~^:?*[\\\x7f") {
		return invalid
	}
	for _, r := range b {
		if r < 0x20 {
			return invalid
		}
	}
	for part := range strings.SplitSeq(b, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return invalid
		}
	}
	return ""
}

// commandSetting checks a start command typed as one line (APP-12); empty means the image's default (nil).
func commandSetting(line string) (*string, error) {
	line = strings.TrimSpace(line)
	if line == "" {
		return nil, nil
	}
	args, err := quadlet.SplitCommand(line)
	if err == nil {
		err = quadlet.ValidateCommand(args)
	}
	if err != nil {
		return nil, err
	}
	return &line, nil
}

// internalAddress is where other containers on this server reach an app (NET-1), or "" without an alias (NET-3).
func internalAddress(appName string, port int) string {
	if name.NetworkAlias(appName) == "" {
		return ""
	}
	return fmt.Sprintf("http://%s:%d", appName, port)
}

func ptrValue(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
