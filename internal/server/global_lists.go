package server

import (
	"net/http"
	"strings"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/deploy"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

func (s *Server) handleListGlobalDeployments(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	filter, msg := s.deploymentFilter(r)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	working, waiting, err := s.cfg.Store.CountQueue(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count deployments")
		return
	}
	rows, total, err := s.cfg.Store.ListGlobalDeploymentsPage(r.Context(), filter, page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list deployments")
		return
	}
	out := make([]GlobalDeploymentItem, 0, len(rows))
	for _, g := range rows {
		out = append(out, GlobalDeploymentItem{
			ID:            g.ID,
			AppID:         g.AppID,
			AppName:       g.AppName,
			DisplayName:   g.DisplayName,
			ProjectID:     g.ProjectID,
			ProjectName:   g.ProjectName,
			SourceType:    g.SourceType,
			Branch:        g.Branch,
			ReleaseNumber: g.ReleaseNumber,
			Status:        g.Status,
			StatusLabel:   store.DeploymentStatusLabel(g.Status),
			Trigger:       g.Trigger,
			CommitHash:    g.CommitHash,
			CommitMessage: g.CommitMessage,
			ErrorMessage:  g.ErrorMessage,
			StartedAt:     g.StartedAt,
			FinishedAt:    g.FinishedAt,
			TriggeredBy:   g.TriggeredBy,
		})
	}
	writeJSON(w, http.StatusOK, GlobalDeploymentsResponse{
		Working:     working,
		Waiting:     waiting,
		Deployments: out,
		Total:       total,
		Limit:       page.Limit,
		Offset:      page.Offset,
	})
}

// deploymentPeriods are the values of ?period= on the list of all deployments.
var deploymentPeriods = map[string]time.Duration{"7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}

// deploymentFilter reads ?project=&result=&period=&q= (UI-9); msg says which value is not known.
func (s *Server) deploymentFilter(r *http.Request) (f store.DeploymentFilter, msg string) {
	q := r.URL.Query()
	f.Result, f.ProjectID, f.Search = q.Get("result"), q.Get("project"), strings.TrimSpace(q.Get("q"))
	if !store.ValidResult(f.Result) {
		return f, "result must be online, failed, skipped or versions"
	}
	if p := q.Get("period"); p != "" && p != "all" {
		d, ok := deploymentPeriods[p]
		if !ok {
			return f, "period must be 7d, 30d or all"
		}
		f.Since = s.now().Add(-d)
	}
	if f.ProjectID != "" {
		if _, err := s.cfg.Store.GetProject(r.Context(), f.ProjectID); err != nil {
			return f, "project not found"
		}
	}
	if len(f.Search) > 200 {
		return f, "the search text is too long"
	}
	return f, ""
}

func (s *Server) handleListGlobalDomains(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var certs map[string]traefik.Certificate
	if s.cfg.Deploy != nil {
		certs = s.cfg.Deploy.Certificates()
	}
	now := time.Now()
	serverIP, _ := s.cfg.Store.GetSetting(r.Context(), access.SettingAddress)
	panelDomain, _ := s.cfg.Store.GetSetting(r.Context(), access.SettingPanelDomain)
	q := r.URL.Query()
	f := store.DomainFilter{ProjectID: q.Get("project"), Status: q.Get("status"), Search: strings.TrimSpace(q.Get("q")),
		PanelDomain: strings.ToLower(panelDomain)}
	switch {
	case f.Status != "" && f.Status != store.DomainWorks && f.Status != store.DomainAttention:
		writeError(w, http.StatusBadRequest, "status must be works or attention")
		return
	case len(f.Search) > 253:
		writeError(w, http.StatusBadRequest, "the search text is too long")
		return
	case f.ProjectID != "":
		if _, err := s.cfg.Store.GetProject(r.Context(), f.ProjectID); err != nil {
			writeError(w, http.StatusBadRequest, "project not found")
			return
		}
	}
	for host, c := range certs {
		if !c.ExpiringSoon(now) {
			f.Secure = append(f.Secure, host)
		}
	}
	rows, total, err := s.cfg.Store.ListGlobalDomainsPage(r.Context(), f, page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list domains")
		return
	}
	out := make([]GlobalDomainItem, 0, len(rows))
	for _, g := range rows {
		role := "alias"
		if g.Panel {
			role = "panel"
		} else if g.IsPrimary {
			role = "primary"
		} else if g.RedirectTo != nil {
			role = "redirect"
		}
		var pathPrefix string
		if g.PathPrefix != nil {
			pathPrefix = *g.PathPrefix
		}
		out = append(out, GlobalDomainItem{
			AppID:       g.AppID,
			AppName:     g.AppName,
			ProjectID:   g.ProjectID,
			ProjectName: g.ProjectName,
			Domain:      g.Domain.Domain,
			Role:        role,
			DNSVerified: g.DNSVerifiedAt != nil,
			Certificate: certificateInfo(deploy.DomainStatusOf(g.Domain, certs, now), g.CertError),
			PathPrefix:  pathPrefix,
			Live:        g.Live,
		})
	}
	writeJSON(w, http.StatusOK, GlobalDomainsResponse{
		Domains:     out,
		Total:       total,
		Limit:       page.Limit,
		Offset:      page.Offset,
		ServerIP:    serverIP,
		PanelDomain: panelDomain,
	})
}
