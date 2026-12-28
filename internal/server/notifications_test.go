package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"dermaga/internal/store"
)

func TestNotificationsBellAPI(t *testing.T) {
	srv, st, _, token := setupAppsTestServer(t)
	ctx := context.Background()

	// Unauthenticated -> 401.
	rr := doAPIReq(srv, http.MethodGet, "/api/notifications", "", nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
	}

	// Bad pagination -> 400.
	rr = doAPIReq(srv, http.MethodGet, "/api/notifications?limit=0", token, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rr.Code)
	}

	// Create one notification for a deleted app (app_id nil) -> link must be omitted.
	if err := st.CreateNotification(ctx, &store.Notification{
		ID: "ntf_1", Event: "deploy_failed", Severity: "error",
		Title: "Deploy failed", Body: "boom", Link: "/apps/gone",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateNotification(ctx, &store.Notification{
		ID: "ntf_2", Event: "update_available", Severity: "info",
		Title: "Update available", Body: "v0.18.0", Link: "/settings/updates",
	}); err != nil {
		t.Fatal(err)
	}

	rr = doAPIReq(srv, http.MethodGet, "/api/notifications?limit=200&offset=0", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET notifications: %d %s", rr.Code, rr.Body.String())
	}
	var feed NotificationsFeedResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &feed)
	if feed.Limit != 100 || feed.Total != 2 || feed.UnreadCount != 2 || len(feed.Items) != 2 {
		t.Fatalf("unexpected feed: %+v", feed)
	}
	for _, n := range feed.Items {
		if n.ID == "ntf_1" && n.Href != "" {
			t.Fatalf("deleted app notification should omit dead href, got %q", n.Href)
		}
		if n.ID == "ntf_2" && n.Href != "/settings/updates" {
			t.Fatalf("update_available href lost: %q", n.Href)
		}
		if n.Read {
			t.Fatalf("expected unread notification: %+v", n)
		}
	}

	// Mark ntf_1 read -> unread_count becomes 1.
	rr = doAPIReq(srv, http.MethodPost, "/api/notifications/read", token, MarkNotificationsReadRequest{IDs: []string{"ntf_1"}})
	if rr.Code != http.StatusOK {
		t.Fatalf("POST read: %d %s", rr.Code, rr.Body.String())
	}
	rr = doAPIReq(srv, http.MethodGet, "/api/notifications", token, nil)
	_ = json.Unmarshal(rr.Body.Bytes(), &feed)
	if feed.UnreadCount != 1 {
		t.Fatalf("expected unread_count=1, got %d", feed.UnreadCount)
	}

	// Empty body marks all remaining unread as read.
	rr = doAPIReq(srv, http.MethodPost, "/api/notifications/read", token, map[string]any{})
	if rr.Code != http.StatusOK {
		t.Fatalf("POST read all: %d %s", rr.Code, rr.Body.String())
	}
	rr = doAPIReq(srv, http.MethodGet, "/api/notifications", token, nil)
	_ = json.Unmarshal(rr.Body.Bytes(), &feed)
	if feed.UnreadCount != 0 {
		t.Fatalf("expected unread_count=0, got %d", feed.UnreadCount)
	}
}
