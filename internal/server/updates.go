package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"dermaga/internal/update"
)

// HealthResponse is the version the running daemon reports; the update job and the installer
// wait for the new version here before they call an update done (UPD-2, UPD-3).
type HealthResponse struct {
	Version string `json:"version"`
}

// UpdateRelease is the release found by "Check for updates" (UPD-1).
type UpdateRelease struct {
	Tag          string    `json:"tag"`
	Prerelease   bool      `json:"prerelease"`
	PublishedAt  time.Time `json:"published_at"`
	URL          string    `json:"url"`
	Notes        string    `json:"notes"`
	UpgradeNotes string    `json:"upgrade_notes"`
}

// UpdateResult is how the last update or rollback ended (UPD-3).
type UpdateResult struct {
	Outcome          string    `json:"outcome"`
	From             string    `json:"from"`
	To               string    `json:"to"`
	Reason           string    `json:"reason"`
	DatabaseRestored bool      `json:"database_restored"`
	FinishedAt       time.Time `json:"finished_at"`
}

// UpdateStatusResponse is the Settings → Updates tab's state.
type UpdateStatusResponse struct {
	State      string         `json:"state"` // idle, checking, downloading, restarting, failed
	Current    string         `json:"current"`
	Arch       string         `json:"arch"`
	CheckedAt  *time.Time     `json:"checked_at"`
	Available  *UpdateRelease `json:"available"`
	Message    string         `json:"message"`
	LastResult *UpdateResult  `json:"last_result"`
}

// UpdateApplyRequest names the release to install; it must be the one the last check found.
type UpdateApplyRequest struct {
	Tag string `json:"tag"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, HealthResponse{Version: s.cfg.Version})
}

func updateStatusResponse(st update.Status) UpdateStatusResponse {
	resp := UpdateStatusResponse{State: string(st.State), Current: st.Current, Arch: st.Arch, Message: st.Message}
	if !st.CheckedAt.IsZero() {
		t := st.CheckedAt
		resp.CheckedAt = &t
	}
	if a := st.Available; a != nil {
		resp.Available = &UpdateRelease{Tag: a.Tag, Prerelease: a.Prerelease, PublishedAt: a.PublishedAt, URL: a.URL,
			Notes: a.Notes, UpgradeNotes: update.UpgradeNotes(a.Notes)}
	}
	if r := st.LastResult; r != nil {
		resp.LastResult = &UpdateResult{Outcome: string(r.Outcome), From: r.From, To: r.To, Reason: r.Reason,
			DatabaseRestored: r.DatabaseRestored, FinishedAt: r.FinishedAt}
	}
	return resp
}

func (s *Server) handleGetUpdates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, updateStatusResponse(s.cfg.Updates.Status(r.Context())))
}

func (s *Server) handleCheckUpdates(w http.ResponseWriter, r *http.Request) {
	st, err := s.cfg.Updates.Check(r.Context())
	var refused *update.RefusedError
	switch {
	case errors.As(err, &refused):
		writeError(w, http.StatusConflict, refused.Reason)
	case err != nil:
		writeError(w, http.StatusBadGateway, err.Error()) // NFR-4: only this tab degrades
	default:
		writeJSON(w, http.StatusOK, updateStatusResponse(st))
	}
}

func (s *Server) handleApplyUpdate(w http.ResponseWriter, r *http.Request) {
	var req UpdateApplyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	err := s.cfg.Updates.Start(r.Context(), req.Tag)
	var refused *update.RefusedError
	if errors.As(err, &refused) {
		writeError(w, http.StatusConflict, refused.Reason)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, updateStatusResponse(s.cfg.Updates.Status(r.Context())))
}
