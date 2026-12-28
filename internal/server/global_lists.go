package server

import (
	"net/http"

	"dermaga/internal/store"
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
	serverIP, _ := s.cfg.Store.GetSetting(r.Context(), "ssh_address")
	panelDomain, _ := s.cfg.Store.GetSetting(r.Context(), "panel_domain")
	out := make([]GlobalDomainItem, 0, len(rows))
	for _, g := range rows {
		role := "alias"
		if g.IsPrimary {
			role = "primary"
		} else if g.RedirectTo != nil && *g.RedirectTo != "" {
			role = "redirect"
		}
		cert := CertificateInfo{Status: "waiting_dns"}
		if g.DNSVerifiedAt != nil && *g.DNSVerifiedAt != "" {
			if g.CertFailedAt != nil && *g.CertFailedAt != "" {
				cert.Status = "failed"
				cert.Detail = g.CertError
			} else if g.CertRequestedAt != nil && *g.CertRequestedAt != "" {
				cert.Status = "active"
			} else {
				cert.Status = "requesting"
			}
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
			DNSVerified: g.DNSVerifiedAt != nil && *g.DNSVerifiedAt != "",
			Certificate: cert,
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
