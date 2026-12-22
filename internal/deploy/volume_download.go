package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"dermaga/internal/host"
	"dermaga/internal/name"
	"dermaga/internal/store"
)

// ErrVolumeDownloadBusy refuses a second download of the same volume (VOL-10).
var ErrVolumeDownloadBusy = errors.New("this volume is already being downloaded")

// DownloadVolume streams an app volume as a .tar.gz to w; nothing is written on the server (VOL-10).
// The app keeps running, so files it writes meanwhile may be caught half-written.
func (e *Engine) DownloadVolume(ctx context.Context, appID, volumeID string, w io.Writer) error {
	app, vol, err := e.appVolume(ctx, appID, volumeID)
	if err != nil {
		return err
	}
	e.mu.Lock()
	if e.volumeDownloads[volumeID] {
		e.mu.Unlock()
		return ErrVolumeDownloadBusy
	}
	e.volumeDownloads[volumeID] = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.volumeDownloads, volumeID)
		e.mu.Unlock()
	}()
	out, err := e.host.RunCommand(ctx, "podman", "volume", "inspect", name.VolumePodmanName(vol.VolumeName), "--format", "{{.Mountpoint}}")
	mp := strings.TrimSpace(string(out))
	if err != nil || mp == "" {
		return fmt.Errorf("%w: volume %s does not exist yet", store.ErrNotFound, vol.VolumeName)
	}
	audit := func(msg, outcome string, n int64) {
		_ = e.store.RecordAudit(context.WithoutCancel(ctx), "panel", "admin", "volume_download", msg, &app.ID,
			map[string]any{"volume": vol.VolumeName, "outcome": outcome, "bytes": n})
	}
	audit(fmt.Sprintf("Started a download of volume %s of %s", vol.VolumeName, app.Name), "started", 0)
	cw := &countingWriter{w: w}
	// in Podman's user namespace, where the files of a container user can be read
	err = e.host.StreamOutput(ctx, cw, "podman", "unshare", "tar", "--numeric-owner", "--warning=no-file-changed", "-czf", "-", "-C", mp, ".")
	if code, ok := host.ExitCode(err); ok && code == 1 && ctx.Err() == nil {
		err = nil // GNU tar: a file changed while it was read; the archive is complete
	}
	if err != nil {
		audit(fmt.Sprintf("Aborted a download of volume %s of %s after %d bytes: %v", vol.VolumeName, app.Name, cw.n, err), "aborted", cw.n)
		return err
	}
	audit(fmt.Sprintf("Completed a download of volume %s of %s (%d bytes)", vol.VolumeName, app.Name, cw.n), "completed", cw.n)
	return nil
}
