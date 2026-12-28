package server

import (
	"net/http"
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
	rows, total, err := s.cfg.Store.ListGlobalDeploymentsPage(r.Context(), page.Limit, page.Offset)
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
		})
	}
	writeJSON(w, http.StatusOK, GlobalDeploymentsResponse{
		Deployments: out,
		Total:       total,
		Limit:       page.Limit,
		Offset:      page.Offset,
	})
}

func (s *Server) handleListGlobalDomains(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rows, total, err := s.cfg.Store.ListGlobalDomainsPage(r.Context(), page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list domains")
		return
	}
	var certs map[string]traefik.Certificate
	if s.cfg.Deploy != nil {
		certs = s.cfg.Deploy.Certificates()
	}
	now := time.Now()
	serverIP, _ := s.cfg.Store.GetSetting(r.Context(), access.SettingAddress)
	panelDomain, _ := s.cfg.Store.GetSetting(r.Context(), access.SettingPanelDomain)
	out := make([]GlobalDomainItem, 0, len(rows))
	for _, g := range rows {
		role := "alias"
		if g.IsPrimary {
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
