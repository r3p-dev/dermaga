package deploy

import (
	"context"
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

func toQuadletVolumes(vols []store.AppVolume) []quadlet.VolumeMount {
	if len(vols) == 0 {
		return nil
	}
	out := make([]quadlet.VolumeMount, len(vols))
	for i, v := range vols {
		out[i] = quadlet.VolumeMount{
			VolumeName: v.VolumeName,
			MountPath:  v.MountPath,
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
// The reconciler leaves such a unit stopped at boot: the unit's start timeout is its health timeout.
func (e *Engine) PullAndStart(ctx context.Context, ref, service string) error {
	_, digest, _ := strings.Cut(ref, "@")
	err := e.pullImageWithRetry(ctx, ref, digest, func(string) {})
	if err == nil {
		_, err = e.host.RunCommand(ctx, "systemctl", "--user", "start", service)
	}
	if err != nil {
		fmt.Fprintf(e.stderr, "Warning: %s did not start, its image %s is missing: %v\n", service, ref, err)
	}
	return err
}
