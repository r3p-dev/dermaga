package deploy

import (
	"context"
	"errors"
	"fmt"

	"dermaga/internal/name"
	"dermaga/internal/store"
)

// ErrAppStopped refuses work on an app the owner stopped (RUN-4).
var ErrAppStopped = errors.New("the app is stopped; start it first")

// ErrNotDeployed refuses to stop, start or copy an app that has no live release.
var ErrNotDeployed = errors.New("the app has no live release yet")

func (e *Engine) deployPending(appID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, queued := e.pending[appID]
	return queued || e.activeAppID == appID
}

// StopApp stops an app until StartApp (RUN-4). Its unit goes away, so neither a reboot nor the
// reconciler starts it; its route stays, so visitors get Traefik's error page.
func (e *Engine) StopApp(ctx context.Context, appID, by string) error {
	if err := e.lockAppFor(appID, LockState); err != nil {
		return err
	}
	defer e.unlockApp(appID)
	if e.deployPending(appID) {
		return ErrBuildRunning
	}
	app, live, err := e.liveRelease(ctx, appID)
	if err != nil {
		return err
	}
	if app.Stopped() {
		return nil
	}
	ctx = context.WithoutCancel(ctx) // a closed browser must not leave it half stopped
	// The wanted state first: a crash after this line is finished by the reconciler.
	if err := e.store.SetAppDesiredState(ctx, appID, store.StateStopped); err != nil {
		return err
	}
	e.cancelBootPull(appID)
	e.stopRelease(ctx, app.UnitName, live.ReleaseNumber)
	e.forgetCrashes(name.AppServiceName(app.UnitName, live.ReleaseNumber))
	e.clearAppDown(appID)
	_ = e.store.RecordAudit(ctx, "panel", by, "app_stop", fmt.Sprintf("Stopped %s.", app.Name),
		&app.ID, map[string]any{"release_number": live.ReleaseNumber})
	return nil
}

// StartApp brings a stopped app's same release back. It returns when systemd has the start job; the
// app's state shows whether it came up.
func (e *Engine) StartApp(ctx context.Context, appID, by string) error {
	if err := e.lockAppFor(appID, LockState); err != nil {
		return err
	}
	defer e.unlockApp(appID)
	app, live, err := e.liveRelease(ctx, appID)
	if err != nil {
		return err
	}
	if !app.Stopped() {
		return nil
	}
	rc, err := ReleaseRuntimeConfig(app, live)
	if err != nil {
		return err
	}
	if err := e.requireMemory(rc.MemoryLimit); err != nil {
		return err
	}
	env, err := e.releaseEnv(ctx, live)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	if _, err := e.writeReleaseUnit(ctx, app, live, live.ImageRef, rc, env); err != nil {
		_ = RemoveReleaseUnit(ctx, e.host, e.cfg.QuadletDir, e.cfg.EnvDir, app.UnitName, live.ReleaseNumber)
		return err
	}
	if err := e.store.SetAppDesiredState(ctx, appID, store.StateRunning); err != nil {
		_ = RemoveReleaseUnit(ctx, e.host, e.cfg.QuadletDir, e.cfg.EnvDir, app.UnitName, live.ReleaseNumber)
		return err
	}
	if _, err := e.host.RunCommand(ctx, "podman", "image", "exists", live.ImageRef); err != nil && app.SourceType == store.SourceTypeImage {
		// not ctx: the download outlives the request
		go func() { _ = e.PullAndStart(e.baseCtx, appID, live.ID, live.ImageRef) }()
	} else if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "start", "--no-block", name.AppServiceName(app.UnitName, live.ReleaseNumber)); err != nil {
		return fmt.Errorf("starting container service: %w", err)
	}
	_ = e.store.RecordAudit(ctx, "panel", by, "app_start", fmt.Sprintf("Started %s again, with the same version r%d.", app.Name, live.ReleaseNumber),
		&app.ID, map[string]any{"release_number": live.ReleaseNumber})
	return nil
}

// RenameApp changes the name people and other services see, and what the app does (APP-17). Units,
// containers and files keep UnitName. A running app gets a fresh copy of its version, returned here,
// so its container also answers to the new name.
func (e *Engine) RenameApp(ctx context.Context, appID, newName, description, by string) (*store.Deployment, error) {
	if err := e.lockAppFor(appID, LockRollback); err != nil {
		return nil, err
	}
	locked := true
	defer func() {
		if locked {
			e.unlockApp(appID)
		}
	}()
	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	oldName, renamed := app.Name, app.Name != newName
	if renamed && e.deployPending(appID) {
		return nil, ErrBuildRunning
	}
	if err := e.store.RenameApp(ctx, appID, newName, description); err != nil {
		return nil, err
	}
	var dep *store.Deployment
	if renamed && app.ActiveReleaseID != nil && !app.Stopped() {
		app.Name = newName
		target, err := e.store.GetDeployment(ctx, *app.ActiveReleaseID)
		if err == nil {
			dep, err = e.restoreRelease(ctx, app, target, TriggerCopy, by, oldName)
		}
		if err != nil {
			_ = e.store.RenameApp(context.WithoutCancel(ctx), appID, oldName, app.Description)
			return nil, err
		}
		locked = false // restoreRelease unlocks when the copy is live or has failed
	}
	msg := fmt.Sprintf("Changed what %s does.", newName)
	if renamed {
		msg = fmt.Sprintf("Renamed %s to %s.", oldName, newName)
	}
	_ = e.store.RecordAudit(context.WithoutCancel(ctx), "panel", by, "app_rename", msg, &appID,
		map[string]any{"old_name": oldName, "new_name": newName})
	return dep, nil
}

// undoRename puts the old name back when dep, the fresh copy of a rename, did not come online: the old
// container still runs and answers only to that name (APP-17). It returns the sentence for the owner,
// or "" when there was nothing to undo.
func (e *Engine) undoRename(ctx context.Context, app *store.App, dep *store.Deployment) string {
	rc, err := ReleaseRuntimeConfig(app, dep)
	if err != nil || rc.RenamedFrom == "" {
		return ""
	}
	ctx = context.WithoutCancel(ctx)
	switch err := e.store.UndoRename(ctx, app.ID, rc.RenamedTo, rc.RenamedFrom); {
	case errors.Is(err, store.ErrNotFound):
		return "" // renamed again since
	case err != nil:
		return fmt.Sprintf("Its old name %s could not be put back (%v), so rename it again", rc.RenamedFrom, err)
	}
	_ = e.store.RecordAudit(ctx, "daemon", "system", "app_rename_undone",
		fmt.Sprintf("Put the name %s back: the fresh copy named %s did not come online.", rc.RenamedFrom, rc.RenamedTo),
		&app.ID, map[string]any{"name": rc.RenamedFrom, "tried_name": rc.RenamedTo, "deployment_id": dep.ID})
	return fmt.Sprintf("The app is called %s again", rc.RenamedFrom)
}

// FreshCopy starts the live release again next to itself and switches to the copy (DEP-1), without
// a build.
func (e *Engine) FreshCopy(ctx context.Context, appID, by string) (*store.Deployment, error) {
	if e.deployPending(appID) {
		return nil, ErrBuildRunning
	}
	if err := e.tryLockApp(appID, LockRollback); err != nil {
		return nil, err
	}
	app, live, err := e.liveRelease(ctx, appID)
	if err == nil && app.Stopped() {
		err = ErrAppStopped
	}
	var dep *store.Deployment
	if err == nil {
		dep, err = e.restoreRelease(ctx, app, live, TriggerCopy, by, "")
	}
	if err != nil {
		e.unlockApp(appID)
	}
	return dep, err
}

func (e *Engine) liveRelease(ctx context.Context, appID string) (*store.App, *store.Deployment, error) {
	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return nil, nil, err
	}
	if app.ActiveReleaseID == nil || *app.ActiveReleaseID == "" {
		return nil, nil, ErrNotDeployed
	}
	live, err := e.store.GetDeployment(ctx, *app.ActiveReleaseID)
	if err != nil {
		return nil, nil, fmt.Errorf("loading the live release: %w", err)
	}
	return app, live, nil
}
