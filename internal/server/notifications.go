package server

import (
	"encoding/json"
	"net/http"

	"dermaga/internal/store"
)

// NotificationItem is one entry in the top-bar bell feed (NOTIF-1).
type NotificationItem struct {
	ID         string  `json:"id"`
	Event      string  `json:"event"`
	Severity   string  `json:"severity"`
	Title      string  `json:"title"`
	Body       string  `json:"body"`
	Link       string  `json:"link,omitempty"`
	AppID      *string `json:"app_id,omitempty"`
	ReadAt     *string `json:"read_at,omitempty"`
	ResolvedAt *string `json:"resolved_at,omitempty"`
	CreatedAt  string  `json:"created_at"`
}

// NotificationsFeedResponse is returned by GET /api/notifications.
type NotificationsFeedResponse struct {
	Notifications []NotificationItem `json:"notifications"`
	UnreadCount   int                `json:"unread_count"`
	Total         int                `json:"total"`
	Limit         int                `json:"limit"`
	Offset        int                `json:"offset"`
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
			Body:       n.Body,
			Link:       notificationLink(n),
			AppID:      n.AppID,
			ReadAt:     n.ReadAt,
			ResolvedAt: n.ResolvedAt,
			CreatedAt:  n.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, NotificationsFeedResponse{
		Notifications: items,
		UnreadCount:   unread,
		Total:         total,
		Limit:         page.Limit,
		Offset:        page.Offset,
	})
}

// notificationLink omits app links once the app has been deleted (app_id set to NULL by FK),
// keeping the notification readable without a dead link.
func notificationLink(n store.Notification) string {
	if n.AppID == nil && (n.Event == "deploy_failed" || n.Event == "deploy_succeeded" || n.Event == "app_crash") {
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
