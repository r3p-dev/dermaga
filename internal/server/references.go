package server

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"dermaga/internal/deploy"
	"dermaga/internal/name"
	"dermaga/internal/store"
)

// referenceFields are the fields a reference may name, per target kind (APP-13; migration 0011 agrees).
var referenceFields = map[string][]string{
	store.RefTargetDatabase: {"host", "port", "user", "password", "database", "url"},
	store.RefTargetApp:      {"address", "host", "port"},
}

// referenceTargets lists the services of app's project that its variables can refer to, other than itself.
func (s *Server) referenceTargets(ctx context.Context, app *store.App) ([]ReferenceTarget, error) {
	out := []ReferenceTarget{}
	dbs, err := s.cfg.Store.ListDatabases(ctx)
	if err != nil {
		return nil, err
	}
	for _, db := range dbs {
		if db.ProjectID == app.ProjectID {
			out = append(out, ReferenceTarget{TargetKind: store.RefTargetDatabase, TargetID: db.ID, Name: db.Name, Port: deploy.DatabasePort, Fields: referenceFields[store.RefTargetDatabase]})
		}
	}
	apps, err := s.cfg.Store.ListApps(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range apps {
		if a.ProjectID != app.ProjectID || a.ID == app.ID {
			continue
		}
		t := ReferenceTarget{TargetKind: store.RefTargetApp, TargetID: a.ID, Name: a.Name, Port: a.Port, Fields: referenceFields[store.RefTargetApp]}
		if why := name.AliasConflict(a.Name); why != "" { // NET-3: no internal address to refer to
			t.Fields, t.Problem = []string{}, why
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Server) handleReferenceOptions(w http.ResponseWriter, r *http.Request) {
	app, ok := s.appFromPath(w, r)
	if !ok {
		return
	}
	targets, err := s.referenceTargets(r.Context(), app)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list services")
		return
	}
	writeJSON(w, http.StatusOK, ReferenceOptionsResponse{Targets: targets})
}

// envReferences validates the reference items of an env update against the app's project (APP-13).
func (s *Server) envReferences(ctx context.Context, app *store.App, items []EnvVarInput) ([]store.EnvReference, error) {
	var targets []ReferenceTarget
	var refs []store.EnvReference
	for _, item := range items {
		if item.Reference == nil {
			continue
		}
		if targets == nil {
			var err error
			if targets, err = s.referenceTargets(ctx, app); err != nil {
				return nil, err
			}
		}
		k := strings.TrimSpace(item.Key)
		if err := deploy.ValidateEnvKey(k); err != nil {
			return nil, err
		}
		if item.BuildTime || item.Value != "" {
			return nil, fmt.Errorf("variable %q is a reference: it has no typed value and applies at runtime only", k)
		}
		ref := *item.Reference
		i := slices.IndexFunc(targets, func(t ReferenceTarget) bool { return t.TargetKind == ref.TargetKind && t.TargetID == ref.TargetID })
		if i < 0 {
			return nil, fmt.Errorf("variable %q can only refer to another part of this project, because each project has its own network", k)
		}
		if !slices.Contains(targets[i].Fields, ref.Field) {
			if targets[i].Problem != "" {
				return nil, fmt.Errorf("variable %q: %s has no internal address: %s", k, targets[i].Name, targets[i].Problem)
			}
			return nil, fmt.Errorf("variable %q: %s has no field %q", k, targets[i].Name, ref.Field)
		}
		refs = append(refs, store.EnvReference{VarName: k, TargetKind: ref.TargetKind, TargetID: ref.TargetID, Field: ref.Field})
	}
	return refs, nil
}

// withReferences adds an app's references to its variables' metadata, sorted by key.
func (s *Server) withReferences(ctx context.Context, appID string, meta []EnvVarMetadata) []EnvVarMetadata {
	refs, _ := s.cfg.Store.ListEnvReferences(ctx, appID)
	for _, r := range refs {
		meta = append(meta, EnvVarMetadata{Key: r.VarName, Runtime: true,
			Reference: &EnvReferenceView{TargetKind: r.TargetKind, TargetID: r.TargetID, TargetName: r.TargetName, Field: r.Field}})
	}
	slices.SortFunc(meta, func(a, b EnvVarMetadata) int { return strings.Compare(a.Key, b.Key) })
	return meta
}
