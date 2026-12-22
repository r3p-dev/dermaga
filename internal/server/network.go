package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// handleUpdateNetwork switches an app between public and internal only (NET-2). Going internal removes
// its domains and route after the typed name; going public needs a domain set, proven like APP-10.
func (s *Server) handleUpdateNetwork(w http.ResponseWriter, r *http.Request) {
	app, ok := s.appFromPath(w, r)
	if !ok {
		return
	}
	var req UpdateNetworkRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
		return
	}
	if req.InternalOnly == app.InternalOnly {
		s.handleGetApp(w, r)
		return
	}
	if req.InternalOnly {
		if req.ConfirmName != app.Name {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed",
				"fields": map[string]string{"confirm_name": "Type the app's name to confirm."}})
			return
		}
		err := s.cfg.Deploy.MakeInternal(r.Context(), app.ID, func(ctx context.Context) error {
			return s.cfg.Store.SetNetwork(ctx, app.ID, true, nil)
		})
		if s.writeRouteError(w, err) {
			return
		}
		_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "app_network_update",
			fmt.Sprintf("App %s is internal only; its domains and route were removed", app.Name), &app.ID, nil)
		s.handleGetApp(w, r)
		return
	}

	set, fields := s.buildDomainSet(r.Context(), app.ID, UpdateDomainsRequest{Domains: req.Domains, PathPrefix: req.PathPrefix, StripPrefix: req.StripPrefix})
	if len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": fields})
		return
	}
	err := s.cfg.Deploy.ApplyRoute(r.Context(), app.ID, set, nil, func(ctx context.Context) error {
		return s.cfg.Store.SetNetwork(ctx, app.ID, false, set)
	})
	if s.writeRouteError(w, err) {
		return
	}
	names := make([]string, 0, len(set))
	for _, d := range set {
		names = append(names, d.Domain)
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "app_network_update",
		fmt.Sprintf("App %s is public on %s", app.Name, strings.Join(names, ", ")), &app.ID, nil)
	s.handleGetApp(w, r)
}
