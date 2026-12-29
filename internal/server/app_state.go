package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dermaga/internal/deploy"
	"dermaga/internal/name"
	"dermaga/internal/store"
)

// panelUser is who a panel action is recorded for; dermaga has one user (ADM-1).
const panelUser = "admin"

const maxDescriptionLen = 60

// tidyLimit is how long the last step may show as running once a version is online; draining takes 10 s.
const tidyLimit = 2 * time.Minute

// checkDescription trims what an app or folder is for (APP-17); msg says what is wrong with it.
func checkDescription(raw string) (desc, msg string) {
	desc = strings.TrimSpace(raw)
	if utf8.RuneCountInString(desc) > maxDescriptionLen {
		return "", "use 60 characters or fewer"
	}
	if strings.ContainsFunc(desc, unicode.IsControl) || !utf8.ValidString(desc) {
		return "", "use plain text on one line"
	}
	return desc, ""
}

// writeAppStateError maps the refusals of an app's lifecycle to 409, anything else to 500.
func writeAppStateError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, deploy.ErrBuildRunning):
		writeError(w, http.StatusConflict, "Cancel the running build first")
	case errors.Is(err, deploy.ErrAppStopped):
		writeError(w, http.StatusConflict, "This app is stopped. Start it first.")
	case errors.Is(err, deploy.ErrNotDeployed):
		writeError(w, http.StatusConflict, "This app has no version online yet.")
	case errors.Is(err, deploy.ErrAppBusy):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// handleStopApp stops an app until it is started again (RUN-4).
func (s *Server) handleStopApp(w http.ResponseWriter, r *http.Request) {
	s.changeAppState(w, r, (*deploy.Engine).StopApp)
}

// handleStartApp brings a stopped app's same version back (RUN-4).
func (s *Server) handleStartApp(w http.ResponseWriter, r *http.Request) {
	s.changeAppState(w, r, (*deploy.Engine).StartApp)
}

func (s *Server) changeAppState(w http.ResponseWriter, r *http.Request, change func(*deploy.Engine, context.Context, string, string) error) {
	app, ok := s.loadAppForRequest(w, r)
	if !ok {
		return
	}
	if err := change(s.cfg.Deploy, r.Context(), app.ID, panelUser); err != nil {
		writeAppStateError(w, err)
		return
	}
	s.handleGetApp(w, r)
}

// handleCopyApp starts a fresh copy of the version that is online (DEP-1), without a build.
func (s *Server) handleCopyApp(w http.ResponseWriter, r *http.Request) {
	app, ok := s.loadAppForRequest(w, r)
	if !ok {
		return
	}
	dep, err := s.cfg.Deploy.FreshCopy(r.Context(), app.ID, panelUser)
	if err != nil {
		writeAppStateError(w, err)
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", panelUser, "fresh_copy",
		"Started a fresh copy of "+app.Name+".", &app.ID, map[string]any{"deployment_id": dep.ID})
	writeJSON(w, http.StatusAccepted, toDeploymentInfo(*dep, false))
}

// handleRenameApp changes an app's name and what it does (APP-17). The answer names the deployment that
// gives the running container its new name, if there is one.
func (s *Server) handleRenameApp(w http.ResponseWriter, r *http.Request) {
	app, ok := s.loadAppForRequest(w, r)
	if !ok {
		return
	}
	var req RenameAppRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	fields := map[string]string{}
	newName := strings.TrimSpace(req.Name)
	if newName != app.Name { // an app from before a naming rule keeps its name
		if err := name.ValidateNewService(newName); err != nil {
			fields["name"] = err.Error()
		}
	}
	desc, msg := checkDescription(req.Description)
	if msg != "" {
		fields["description"] = msg
	}
	if len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": fields})
		return
	}
	dep, err := s.cfg.Deploy.RenameApp(r.Context(), app.ID, newName, desc, panelUser)
	if errors.Is(err, store.ErrNameTaken) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "validation failed", "fields": map[string]string{"name": err.Error()}})
		return
	}
	if err != nil {
		writeAppStateError(w, err)
		return
	}
	resp := RenameAppResponse{Name: newName, Description: desc}
	if dep != nil {
		info := toDeploymentInfo(*dep, false)
		resp.Deployment = &info
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleUpdateVolume changes what a kept folder is said to hold (VOL-1).
func (s *Server) handleUpdateVolume(w http.ResponseWriter, r *http.Request) {
	var req UpdateVolumeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	desc, msg := checkDescription(req.Description)
	if msg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": map[string]string{"description": msg}})
		return
	}
	id := r.PathValue("id")
	if err := s.cfg.Store.SetVolumeDescription(r.Context(), id, desc); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "volume not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save the description")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", panelUser, "volume_update", "Changed what a kept folder holds.", nil, map[string]any{"volume_id": id})
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

// deploymentSteps gives a version's steps with the state the panel shows (DEP-10).
func (s *Server) deploymentSteps(app *store.App, d *store.Deployment) []DeploymentStep {
	steps := deploy.StepsOf(app, d)
	out := make([]DeploymentStep, 0, len(steps))
	ended := isTerminalDeployment(d.Status)
	online := d.Status == "active" || d.Status == "inactive" || d.Status == "rolled_back"
	for _, st := range steps {
		state := "waiting"
		switch {
		case st.EndedAt != "" || online && st.StartedAt == "":
			state = "done"
		case st.StartedAt != "" && online:
			// the old version drains after the switch; a daemon stopped meanwhile never writes the end
			state = "done"
			if t, err := time.Parse(time.RFC3339, st.StartedAt); err == nil && s.now().Sub(t) < tidyLimit {
				state = "running"
			}
		case st.StartedAt != "" && ended:
			state = "stopped"
		case st.StartedAt != "":
			state = "running"
		case ended:
			state = "not_reached"
		}
		out = append(out, DeploymentStep{Key: st.Key, State: state, StartedAt: st.StartedAt, EndedAt: st.EndedAt, Try: st.Try, Tries: st.Tries})
	}
	return out
}
