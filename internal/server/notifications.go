package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"dermaga/internal/store"
)

// NotificationItem matches the approved bell API contract in docs/v018-contract.md (NOTIF-1).
type NotificationItem struct {
	ID         string  `json:"id"`
	Event      string  `json:"event"`
	Severity   string  `json:"severity"`
	Title      string  `json:"title"`
	Detail     string  `json:"detail"`
	Href       string  `json:"href,omitempty"`
	AppID      *string `json:"app_id,omitempty"`
	ProjectID  *string `json:"project_id,omitempty"`
	Read       bool    `json:"read"`
	ResolvedAt *string `json:"resolved_at,omitempty"`
	CreatedAt  string  `json:"created_at"`
}

// NotificationsFeedResponse is returned by GET /api/notifications.
type NotificationsFeedResponse struct {
	Items       []NotificationItem `json:"items"`
	UnreadCount int                `json:"unread_count"`
	Total       int                `json:"total"`
	Limit       int                `json:"limit"`
	Offset      int                `json:"offset"`
}

// MarkNotificationsReadRequest marks selected IDs (or all unread when empty) as read.
type MarkNotificationsReadRequest struct {
	IDs []string `json:"ids,omitempty"`
}

func (s *Server) handleListNotifications(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rows, total, unread, err := s.cfg.Store.ListNotificationsPage(r.Context(), page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load notifications")
		return
	}
	items := make([]NotificationItem, 0, len(rows))
	for _, n := range rows {
		items = append(items, NotificationItem{
			ID:         n.ID,
			Event:      n.Event,
			Severity:   n.Severity,
			Title:      n.Title,
			Detail:     n.Body,
			Href:       notificationHref(n),
			AppID:      n.AppID,
			ProjectID:  n.ProjectID,
			Read:       n.ReadAt != nil,
			ResolvedAt: n.ResolvedAt,
			CreatedAt:  n.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, NotificationsFeedResponse{
		Items:       items,
		UnreadCount: unread,
		Total:       total,
		Limit:       page.Limit,
		Offset:      page.Offset,
	})
}

// notificationHref omits app links once the app has been deleted (app_id set to NULL by FK),
// keeping the notification readable without a dead link. Database crash notifications keep their
// /databases/... link even though app_id is NULL.
func notificationHref(n store.Notification) string {
	if n.AppID == nil && (n.Event == "deploy_failed" || n.Event == "deploy_succeeded") {
		return ""
	}
	if n.AppID == nil && n.Event == "app_crash" && strings.HasPrefix(n.Link, "/apps/") {
		return ""
	}
	return n.Link
}

func (s *Server) handleMarkNotificationsRead(w http.ResponseWriter, r *http.Request) {
	var req MarkNotificationsReadRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	updated, err := s.cfg.Store.MarkNotificationsRead(r.Context(), req.IDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update notifications")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated})
}
