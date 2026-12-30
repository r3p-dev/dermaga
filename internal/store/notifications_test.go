package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestNotifications_StorePaginationReadDedupeAndRetention(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()

	app := &App{
		ID: "app_ntf", Name: "ntf-app", RepoOwner: "octo", RepoName: "ntf",
		Branch: "main", Port: 3000, HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
	}
	if err := s.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}

	// Insert an expired notification (>90 days old) and verify it is pruned.
	oldTime := time.Now().UTC().Add(-91 * 24 * time.Hour).Format(time.RFC3339)
	if err := s.CreateNotification(ctx, &Notification{
		Event: "disk_high", Severity: "warning", Title: "very old", CreatedAt: oldTime,
	}); err != nil {
		t.Fatal(err)
	}
	rows, total, unread, err := s.ListNotificationsPage(ctx, 25, 0)
	if err != nil || total != 0 || unread != 0 || len(rows) != 0 {
		t.Fatalf("expired notification should be pruned: rows=%d total=%d unread=%d err=%v", len(rows), total, unread, err)
	}

	// Insert an active app notification, then delete the app: notification stays readable with nil app_id.
	appID := app.ID
	if err := s.CreateNotification(ctx, &Notification{
		ID: "ntf_del_app", Event: "deploy_failed", Severity: "error", Title: "Deploy failed",
		Link: "/apps/app_ntf", AppID: &appID, DedupeKey: "deploy:app_ntf",
	}); err != nil {
		t.Fatal(err)
	}
	open, err := s.GetOpenNotificationByDedupeKey(ctx, "deploy:app_ntf")
	if err != nil || open == nil || open.ID != "ntf_del_app" {
		t.Fatalf("expected open notification for dedupe key: %+v err=%v", open, err)
	}
	if n, err := s.ResolveNotificationsByDedupeKey(ctx, "deploy:app_ntf", time.Now().UTC()); err != nil || n != 1 {
		t.Fatalf("ResolveNotificationsByDedupeKey: n=%d err=%v", n, err)
	}
	if openAfter, _ := s.GetOpenNotificationByDedupeKey(ctx, "deploy:app_ntf"); openAfter != nil {
		t.Fatalf("expected no open notification after resolve, got %+v", openAfter)
	}
	if err := s.DeleteApp(ctx, app.ID); err != nil {
		t.Fatal(err)
	}
	rows, total, unread, err = s.ListNotificationsPage(ctx, 25, 0)
	if err != nil || total != 1 || unread != 1 || rows[0].AppID != nil {
		t.Fatalf("notification after app delete: rows=%+v total=%d unread=%d err=%v", rows, total, unread, err)
	}

	// Mark read.
	if n, err := s.MarkNotificationsRead(ctx, []string{"ntf_del_app"}); err != nil || n != 1 {
		t.Fatalf("MarkNotificationsRead: n=%d err=%v", n, err)
	}
	_, _, unread, _ = s.ListNotificationsPage(ctx, 25, 0)
	if unread != 0 {
		t.Fatalf("expected unread=0 after mark read, got %d", unread)
	}

	// Cap at 500 rows.
	now := time.Now().UTC()
	for i := 0; i < 505; i++ {
		if err := s.CreateNotification(ctx, &Notification{
			ID:        fmt.Sprintf("ntf_cap_%03d", i),
			Event:     "deploy_succeeded",
			Severity:  "info",
			Title:     fmt.Sprintf("ok %d", i),
			CreatedAt: now.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
		}); err != nil {
			t.Fatal(err)
		}
	}
	_, total, _, err = s.ListNotificationsPage(ctx, 25, 0)
	if err != nil || total != MaxNotificationRows {
		t.Fatalf("expected capped total=%d, got %d (err=%v)", MaxNotificationRows, total, err)
	}

	// Unresolved problems must NOT be deleted by the 500-row cap or 90-day age rule.
	if err := s.CreateNotification(ctx, &Notification{
		ID: "ntf_open_old", Event: "disk_high", Severity: "warning",
		Title: "disk still high", DedupeKey: "disk:high",
		CreatedAt: now.Add(-120 * 24 * time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateNotification(ctx, &Notification{
		ID: "ntf_trigger_prune", Event: "deploy_succeeded", Severity: "info",
		Title: "new row", CreatedAt: now.Add(1000 * time.Second).Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	if open, err := s.GetOpenNotificationByDedupeKey(ctx, "disk:high"); err != nil || open == nil || open.ID != "ntf_open_old" {
		t.Fatalf("unresolved notification must survive pruning: %+v err=%v", open, err)
	}

	// RecordKnownDevice: first device is never flagged as new; second device IS flagged as new.
	isNew, err := s.RecordKnownDevice(ctx, "hash-laptop-1", "Firefox/130", now)
	if err != nil || isNew {
		t.Fatalf("first device: isNew=%v err=%v, want false", isNew, err)
	}
	isNew, err = s.RecordKnownDevice(ctx, "hash-laptop-1", "Firefox/131", now.Add(time.Minute))
	if err != nil || isNew {
		t.Fatalf("same device: isNew=%v err=%v, want false", isNew, err)
	}
	isNew, err = s.RecordKnownDevice(ctx, "hash-phone-2", "Safari/18", now.Add(2*time.Minute))
	if err != nil || !isNew {
		t.Fatalf("second device: isNew=%v err=%v, want true", isNew, err)
	}
}
