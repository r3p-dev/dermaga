package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"dermaga/internal/deploy"
	"dermaga/internal/envfile"
	"dermaga/internal/github"
	"dermaga/internal/store"
)

func (s *Server) handleGetRepoEnvExample(w http.ResponseWriter, r *http.Request) {
	owner := strings.TrimSpace(r.PathValue("owner"))
	repo := strings.TrimSpace(r.PathValue("repo"))
	if owner == "" || repo == "" {
		writeError(w, http.StatusBadRequest, "owner and repo are required")
		return
	}
	rawCtx := r.URL.Query().Get("context")
	if _, err := github.ValidateBuildContext(rawCtx); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	fullName := owner + "/" + repo
	repoRec, err := s.cfg.Store.GetGitHubRepositoryByFullName(r.Context(), fullName)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "repository not found in connected GitHub App")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to look up repository")
		return
	}

	branch := strings.TrimSpace(r.URL.Query().Get("branch"))
	if branch == "" {
		branch = repoRec.DefaultBranch
	}
	if branch == "" {
		branch = "main"
	}

	s.serveEnvExample(w, r, repoRec.InstallationID, owner, repo, branch, rawCtx, nil)
}

func (s *Server) handleGetAppEnvExample(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}
	if app.SourceType == store.SourceTypeImage {
		writeError(w, http.StatusBadRequest, "image-based apps have no repository")
		return
	}
	if _, err := github.ValidateBuildContext(app.BuildContext); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	fullName := app.RepoOwner + "/" + app.RepoName
	repoRec, err := s.cfg.Store.GetGitHubRepositoryByFullName(r.Context(), fullName)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "repository not found in connected GitHub App")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to look up repository")
		return
	}

	owned := s.appOwnedKeySet(r.Context(), app)
	s.serveEnvExample(w, r, repoRec.InstallationID, app.RepoOwner, app.RepoName, app.Branch, app.BuildContext, owned)
}

func (s *Server) appOwnedKeySet(ctx context.Context, app *store.App) map[string]bool {
	rt, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "env_encrypted", app.EnvEncrypted)
	bt, _ := deploy.OpenEnvMap(s.cfg.MasterKey, "build_env_encrypted", app.BuildEnvEncrypted)
	refs, _ := s.cfg.Store.ListEnvReferences(ctx, app.ID)
	owned := make(map[string]bool, len(rt)+len(bt)+len(refs))
	for k := range rt {
		owned[k] = true
	}
	for k := range bt {
		owned[k] = true
	}
	for _, ref := range refs {
		owned[ref.VarName] = true
	}
	return owned
}

func (s *Server) serveEnvExample(
	w http.ResponseWriter,
	r *http.Request,
	installationID int64,
	owner, repo, branch, buildContext string,
	appOwned map[string]bool,
) {
	appID, pemBytes, err := s.loadGitHubCredentials(r.Context())
	if err != nil {
		writeError(w, http.StatusConflict, "GitHub App is not connected")
		return
	}
	file, err := s.githubClient().ReadEnvExample(r.Context(), appID, pemBytes, installationID, owner, repo, branch, buildContext)
	if err != nil {
		var apiErr *github.APIError
		switch {
		case errors.Is(err, github.ErrInvalidBuildContext):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, github.ErrEnvExampleTooLarge), errors.Is(err, github.ErrEnvExampleNotFile):
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		case errors.Is(err, github.ErrBranchNotFound):
			writeError(w, http.StatusBadGateway, "branch not found")
		case errors.Is(err, github.ErrRepoNoAccess):
			writeError(w, http.StatusBadGateway, "no access to the repository")
		case errors.Is(err, github.ErrRateLimited):
			writeError(w, http.StatusBadGateway, "GitHub rate limit (try later)")
		case errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusTooManyRequests || apiErr.StatusCode == http.StatusForbidden):
			if apiErr.StatusCode == http.StatusTooManyRequests || strings.Contains(strings.ToLower(apiErr.Message), "rate limit") {
				writeError(w, http.StatusBadGateway, "GitHub rate limit (try later)")
			} else {
				writeError(w, http.StatusBadGateway, "no access to the repository")
			}
		default:
			writeError(w, http.StatusBadGateway, "GitHub not reachable")
		}
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	if !file.Found {
		writeJSON(w, http.StatusOK, EnvExampleResponse{
			Found:   false,
			Path:    "",
			Entries: []EnvExampleEntry{},
			Skipped: []EnvExampleLineIssue{},
			Invalid: []EnvExampleLineIssue{},
		})
		return
	}

	parsed := envfile.Parse(file.Content)
	entries := make([]EnvExampleEntry, 0, len(parsed.Entries))
	for _, e := range parsed.Entries {
		entries = append(entries, EnvExampleEntry{
			Key:        e.Key,
			Value:      e.Value,
			AlreadySet: appOwned[e.Key],
		})
	}
	skipped := make([]EnvExampleLineIssue, 0, len(parsed.Skipped))
	for _, sk := range parsed.Skipped {
		skipped = append(skipped, EnvExampleLineIssue{Line: sk.Line, Reason: sk.Reason})
	}
	invalid := make([]EnvExampleLineIssue, 0, len(parsed.Invalid))
	for _, inv := range parsed.Invalid {
		invalid = append(invalid, EnvExampleLineIssue{Line: inv.Line, Reason: inv.Reason})
	}
	writeJSON(w, http.StatusOK, EnvExampleResponse{
		Found:   true,
		Path:    file.Path,
		Entries: entries,
		Skipped: skipped,
		Invalid: invalid,
	})
}
