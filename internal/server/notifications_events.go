package server

import (
	"context"
	"fmt"
	"sync"
	"time"

	"dermaga/internal/deploy"
	"dermaga/internal/notify"
	"dermaga/internal/store"
)

// NewNotificationFailHandler returns a Dispatcher onFail callback that records one Activity entry
// per failed (or shutdown-dropped) delivery with fixed text and never includes URLs or passwords.
func NewNotificationFailHandler(st *store.Store) func(channel, event, reason string) {
	return func(channel, event, reason string) {
		if st == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = st.RecordAudit(ctx, "daemon", "system", "notification_delivery_failed",
			fmt.Sprintf("Notification delivery failed (%s)", channel),
			nil,
			map[string]any{
				"channel": channel,
				"event":   event,
				"reason":  reason,
			})
	}
}

// EventBuffer captures deploy/backup events emitted before Server is constructed (for example
// FailInFlightDeployments inside depEng.Start) and replays them once Attach is called.
type EventBuffer struct {
	mu     sync.Mutex
	sink   deploy.EventSink
	queued []func(deploy.EventSink)
}

// NewEventBuffer creates a thread-safe deploy.EventSink buffer.
func NewEventBuffer() *EventBuffer {
	return &EventBuffer{}
}

// Attach connects the real sink and flushes any buffered events non-blockingly.
func (b *EventBuffer) Attach(sink deploy.EventSink) {
	b.mu.Lock()
	b.sink = sink
	pending := b.queued
	b.queued = nil
	b.mu.Unlock()
	for _, fn := range pending {
		fn(sink)
	}
}

func (b *EventBuffer) emit(fn func(deploy.EventSink)) {
	b.mu.Lock()
	sink := b.sink
	if sink == nil {
		b.queued = append(b.queued, fn)
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()
	fn(sink)
}

func (b *EventBuffer) OnDeployFailed(ev deploy.DeployEvent) {
	b.emit(func(s deploy.EventSink) { s.OnDeployFailed(ev) })
}

func (b *EventBuffer) OnDeploySucceeded(ev deploy.DeployEvent) {
	b.emit(func(s deploy.EventSink) { s.OnDeploySucceeded(ev) })
}

func (b *EventBuffer) OnBackupFailed(ev deploy.BackupEvent) {
	b.emit(func(s deploy.EventSink) { s.OnBackupFailed(ev) })
}

func (b *EventBuffer) OnBackupSucceeded(ev deploy.BackupEvent) {
	b.emit(func(s deploy.EventSink) { s.OnBackupSucceeded(ev) })
}

// displayName is how the alerts name an app, the same as Home does (store.App.DisplayName).
func (s *Server) displayName(ctx context.Context, appID, fallback string) string {
	if app, err := s.cfg.Store.GetApp(ctx, appID); err == nil {
		return app.DisplayName
	}
	return fallback
}

func (s *Server) OnDeployFailed(ev deploy.DeployEvent) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	detail := fmt.Sprintf("Version %d of %s did not go online.", ev.ReleaseNumber, ev.AppName)
	if ev.Reason != "" {
		detail = fmt.Sprintf("Version %d of %s did not go online: %s", ev.ReleaseNumber, ev.AppName, ev.Reason)
	}
	appID := ev.AppID
	var projID *string
	if ev.ProjectID != "" {
		p := ev.ProjectID
		projID = &p
	}
	s.emitNotification(ctx, notify.Event{
		Event:     "deploy_failed",
		Severity:  "error",
		Title:     s.displayName(ctx, ev.AppID, ev.AppName) + " could not update",
		Detail:    detail,
		Href:      "/deployments/" + ev.DeploymentID,
		AppID:     &appID,
		ProjectID: projID,
		LogTail:   ev.LogTail,
	}, "", 0)
}

func (s *Server) OnDeploySucceeded(ev deploy.DeployEvent) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	appID := ev.AppID
	var projID *string
	if ev.ProjectID != "" {
		p := ev.ProjectID
		projID = &p
	}
	s.emitNotification(ctx, notify.Event{
		Event:     "deploy_succeeded",
		Severity:  "info",
		Title:     s.displayName(ctx, ev.AppID, ev.AppName) + " got a new version",
		Detail:    fmt.Sprintf("Version %d of %s is online.", ev.ReleaseNumber, ev.AppName),
		Href:      "/deployments/" + ev.DeploymentID,
		AppID:     &appID,
		ProjectID: projID,
	}, "", 0)
}

func (s *Server) OnBackupFailed(ev deploy.BackupEvent) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var projID *string
	if ev.ProjectID != "" {
		p := ev.ProjectID
		projID = &p
	}
	// Never include raw backup error text in notifications (may contain URLs with credentials).
	detail := fmt.Sprintf("A %s backup of database %s failed. Check Backups for details.", ev.Trigger, ev.DatabaseName)
	if ev.Trigger == "" {
		detail = fmt.Sprintf("A backup of database %s failed. Check Backups for details.", ev.DatabaseName)
	}
	s.emitNotification(ctx, notify.Event{
		Event:     "backup_failed",
		Severity:  "error",
		Title:     "The backup of " + ev.DatabaseName + " failed",
		Detail:    detail,
		Href:      "/databases/" + ev.DatabaseID + "/backups",
		ProjectID: projID,
	}, "backup:"+ev.DatabaseID, 0)
}

func (s *Server) OnBackupSucceeded(ev deploy.BackupEvent) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = s.cfg.Store.ResolveNotificationsByDedupeKey(ctx, "backup:"+ev.DatabaseID, s.now().UTC())
}
