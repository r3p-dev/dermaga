package deploy

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

var defaultPullBackoffs = []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second}

func (e *Engine) pullImageWithRetry(ctx context.Context, pinnedRef, expectedDigest string, logf func(string)) error {
	if pinnedRef == "" {
		return fmt.Errorf("image reference is empty")
	}
	if expectedDigest != "" && !sha256DigestRegex.MatchString(expectedDigest) {
		return fmt.Errorf("invalid pinned digest %q", expectedDigest)
	}

	// Never contact the registry for a pinned digest that is already present and verified locally
	// (avoids hanging or failing redeploys when the registry is unreachable).
	if expectedDigest != "" {
		inspCtx, inspCancel := context.WithTimeout(ctx, 15*time.Second)
		inspOut, inspErr := e.host.RunCommand(inspCtx, "podman", "image", "inspect", pinnedRef, "--format", "{{.Digest}}")
		inspCancel()
		if inspErr == nil && strings.TrimSpace(string(inspOut)) == expectedDigest {
			logf(fmt.Sprintf("==> Image %s is already present locally", pinnedRef))
			return nil
		}
	}

	backoffs := e.cfg.PullBackoffs
	if len(backoffs) == 0 {
		backoffs = defaultPullBackoffs
	}

	var lastErr error
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		if attempt > 0 {
			delay := backoffs[attempt-1]
			logf(fmt.Sprintf("==> Pull failed (%v); retrying in %s", lastErr, delay))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}

		logf(fmt.Sprintf("==> Pulling image %s (attempt %d/%d)", pinnedRef, attempt+1, len(backoffs)+1))
		pullCtx, cancel := context.WithTimeout(ctx, e.cfg.PullTimeout)
		out, err := e.host.RunCommand(pullCtx, "podman", "pull", pinnedRef)
		timedOut := pullCtx.Err() != nil && ctx.Err() == nil
		cancel()
		if err != nil {
			if timedOut {
				return fmt.Errorf("the image download did not finish within %s; the server's connection to the registry may be too slow", e.cfg.PullTimeout)
			}
			lastErr = mapPodmanPullError(err, string(out))
			if isNonRetryablePullError(lastErr) {
				return lastErr
			}
			continue
		}

		if expectedDigest != "" {
			inspCtx, inspCancel := context.WithTimeout(ctx, 15*time.Second)
			inspOut, inspErr := e.host.RunCommand(inspCtx, "podman", "image", "inspect", pinnedRef, "--format", "{{.Digest}}")
			inspCancel()
			if inspErr != nil {
				return fmt.Errorf("verifying pulled image digest: %w", inspErr)
			}
			gotDigest := strings.TrimSpace(string(inspOut))
			if gotDigest != expectedDigest {
				return fmt.Errorf("pulled image digest %q does not match pinned digest %q", gotDigest, expectedDigest)
			}
		}

		logf(fmt.Sprintf("==> Pulled and verified %s", pinnedRef))
		return nil
	}
	return lastErr
}

// Whole words only: podman lists layer digests, and those contain "403" or "404" by chance.
var (
	pullAuthRegex      = regexp.MustCompile(`unauthorized|authentication required|\b40[13]\b`)
	pullNotFoundRegex  = regexp.MustCompile(`manifest unknown|not found|\b404\b`)
	pullRateLimitRegex = regexp.MustCompile(`toomanyrequests|rate limit|\b429\b`)
)

func mapPodmanPullError(err error, out string) error {
	low := strings.ToLower(out + " " + err.Error())
	switch {
	case pullAuthRegex.MatchString(low):
		return fmt.Errorf("registry authentication required (private images are not supported)")
	case pullNotFoundRegex.MatchString(low):
		return fmt.Errorf("image or digest not found in registry")
	case pullRateLimitRegex.MatchString(low):
		return fmt.Errorf("registry rate limit exceeded")
	default:
		return fmt.Errorf("podman pull failed: %w", err)
	}
}

func isNonRetryablePullError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "authentication required") || strings.Contains(msg, "not found")
}

func (e *Engine) ensureVolumeUnits(ctx context.Context, vols []store.AppVolume) error {
	for _, v := range vols {
		unitBytes, err := quadlet.RenderVolume(quadlet.VolumeSpec{VolumeName: v.VolumeName})
		if err != nil {
			return fmt.Errorf("rendering volume unit %s: %w", v.VolumeName, err)
		}
		unitName := name.VolumeQuadletFilename(v.VolumeName)
		if err := e.host.WriteFileAtomic(filepath.Join(e.cfg.QuadletDir, unitName), unitBytes, 0644); err != nil {
			return fmt.Errorf("writing volume unit %s: %w", unitName, err)
		}
	}
	return nil
}

// EnsureVolumeReady writes the Quadlet .volume unit, reloads systemd, and starts the volume service
// idempotently so data can be uploaded before the app's first deploy (VOL-9).
func (e *Engine) EnsureVolumeReady(ctx context.Context, volName string) error {
	if err := e.ensureVolumeUnits(ctx, []store.AppVolume{{VolumeName: volName}}); err != nil {
		return err
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return fmt.Errorf("systemd daemon-reload: %w", err)
	}
	svc := name.VolumeServiceName(volName)
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "start", svc); err != nil {
		return fmt.Errorf("starting volume service %s: %w", svc, err)
	}
	return nil
}

// VolumeMounts maps an app's attachments to the unit's mounts; deploy and the startup reconciler share it.
func VolumeMounts(vols []store.AppVolume) []quadlet.VolumeMount {
	if len(vols) == 0 {
		return nil
	}
	out := make([]quadlet.VolumeMount, len(vols))
	for i, v := range vols {
		out[i] = quadlet.VolumeMount{
			VolumeName: v.VolumeName,
			MountPath:  v.MountPath,
			ReadOnly:   v.ReadOnly,
		}
	}
	return out
}

// VolumeSizeBytes returns the on-disk size in bytes of a named Podman volume (VOL-5), 0 if unknown. Files
// of a container that does not run as root are closed to dermaga, so du runs in Podman's user namespace.
func (e *Engine) VolumeSizeBytes(ctx context.Context, volName string) int64 {
	qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := e.host.RunCommand(qCtx, "podman", "volume", "inspect", name.VolumePodmanName(volName), "--format", "{{.Mountpoint}}")
	if err != nil {
		return 0
	}
	mp := strings.TrimSpace(string(out))
	if mp == "" {
		return 0
	}
	// du reports files that vanish meanwhile as an error, but still prints the total on its last line
	out, _ = e.host.RunCommand(qCtx, "podman", "unshare", "du", "-s", "--block-size=1", mp)
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	size, _, _ := strings.Cut(lines[len(lines)-1], "\t")
	n, _ := strconv.ParseInt(size, 10, 64)
	return n
}

// PullAndStart pulls the missing image of a live release under the pull limit, then starts its unit.
// The reconciler leaves such a unit stopped at boot, so it does not wait for the pull (DEC-57).
// A deploy or rollback of the app cancels the pull; the unit starts only under the app's lock and only
// while this release is still the live one, so it never runs beside a newer release or its volume.
func (e *Engine) PullAndStart(ctx context.Context, appID, deploymentID, ref string) error {
	pullCtx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	e.bootPulls[appID] = cancel
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.bootPulls, appID)
		e.mu.Unlock()
		cancel()
	}()

	service := deploymentID
	_, digest, _ := strings.Cut(ref, "@")
	err := e.pullImageWithRetry(pullCtx, ref, digest, func(string) {})
	if err == nil && pullCtx.Err() != nil {
		err = errors.New("a deploy of this app started during the pull")
	}
	if err == nil {
		service, err = e.startIfLive(ctx, appID, deploymentID)
	}
	if err != nil {
		fmt.Fprintf(e.stderr, "Warning: %s was not started after the pull of its missing image %s: %v\n", service, ref, err)
	}
	return err
}

// startIfLive starts the unit of deploymentID if it is still the app's live release and no deploy of
// the app is queued or running. It returns the unit's name.
func (e *Engine) startIfLive(ctx context.Context, appID, deploymentID string) (string, error) {
	if err := e.tryLockApp(appID, LockBootPull); err != nil {
		return deploymentID, err
	}
	defer e.unlockApp(appID)
	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return deploymentID, err
	}
	dep, err := e.store.GetDeployment(ctx, deploymentID)
	if err != nil {
		return deploymentID, err
	}
	service := name.AppServiceName(app.Name, dep.ReleaseNumber)
	if app.ActiveReleaseID == nil || *app.ActiveReleaseID != deploymentID {
		return service, errors.New("it is no longer the live release")
	}
	e.mu.Lock()
	_, queued := e.pending[appID]
	building := e.activeAppID == appID
	e.mu.Unlock()
	if queued || building {
		return service, errors.New("a deploy of this app is running")
	}
	_, err = e.host.RunCommand(ctx, "systemctl", "--user", "start", service)
	return service, err
}

// cancelBootPull stops PullAndStart's pull for appID: a deploy or rollback replaces that release.
func (e *Engine) cancelBootPull(appID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if cancel, ok := e.bootPulls[appID]; ok {
		cancel()
	}
}
