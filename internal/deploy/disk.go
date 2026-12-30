package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/store"
)

// ErrDiskFull is returned by Enqueue when filesystem usage reaches 95% (DISK-3).
var ErrDiskFull = errors.New("disk usage at or above 95%")

const keepBuildLogsPerApp = 20

const (
	// DiskWarnPercent is the use of the disk at which the owner gets one alert (DISK-3).
	DiskWarnPercent = 80
	// DiskCleanupPercent is the use at which the daemon cleans up by itself, without waiting for the daily round.
	DiskCleanupPercent = 85
)

// DiskCategory describes one of the five DISK-3 storage categories.
type DiskCategory struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	SizeBytes int64  `json:"size_bytes"`
}

// DiskReport summarizes filesystem usage and the five DISK-3 categories.
type DiskReport struct {
	TotalBytes  int64          `json:"total_bytes"`
	UsedBytes   int64          `json:"used_bytes"`
	AvailBytes  int64          `json:"avail_bytes"`
	UsedPercent int            `json:"used_percent"`
	Categories  []DiskCategory `json:"categories"`
}

// CleanupResult reports disk usage before and after RunCleanup.
type CleanupResult struct {
	BeforeUsedBytes int64 `json:"before_used_bytes"`
	AfterUsedBytes  int64 `json:"after_used_bytes"`
	FreedBytes      int64 `json:"freed_bytes"`
}

func (e *Engine) storageTargetPath() string {
	for _, c := range []string{e.cfg.MirrorsDir, e.cfg.QuadletDir} {
		if c != "" {
			if p := nearestExistingDir(c); p != "" {
				return p
			}
		}
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		if p := nearestExistingDir(h); p != "" {
			return p
		}
	}
	return "/"
}

func nearestExistingDir(target string) string {
	cur := filepath.Clean(target)
	for cur != "" && cur != "." {
		if info, err := os.Stat(cur); err == nil && info.IsDir() {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

// DiskUsedPercent returns the used percentage of the filesystem holding Podman/dermaga storage.
func (e *Engine) DiskUsedPercent(ctx context.Context) (int, bool) {
	_, _, _, pct, err := e.dfStatsErr(ctx)
	return pct, err == nil
}

func (e *Engine) diskUsedPercentErr(ctx context.Context) (int, error) {
	_, _, _, pct, err := e.dfStatsErr(ctx)
	return pct, err
}

func (e *Engine) dfStats(ctx context.Context) (total, used, avail int64, pct int, ok bool) {
	total, used, avail, pct, err := e.dfStatsErr(ctx)
	return total, used, avail, pct, err == nil
}

func (e *Engine) dfStatsErr(ctx context.Context) (total, used, avail int64, pct int, err error) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := e.host.RunCommand(queryCtx, "df", "-B1", "--output=size,used,avail,pcent", e.storageTargetPath())
	if err != nil {
		return 0, 0, 0, 0, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 {
		return 0, 0, 0, 0, fmt.Errorf("empty df output")
	}
	last := strings.Fields(lines[len(lines)-1])
	if len(last) != 4 {
		return 0, 0, 0, 0, fmt.Errorf("unexpected df output %q", strings.TrimSpace(string(out)))
	}
	total, err1 := strconv.ParseInt(last[0], 10, 64)
	used, err2 := strconv.ParseInt(last[1], 10, 64)
	avail, err3 := strconv.ParseInt(last[2], 10, 64)
	pctVal, err4 := strconv.Atoi(strings.TrimSuffix(last[3], "%"))
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return 0, 0, 0, 0, fmt.Errorf("parsing df numbers from %q", strings.Join(last, " "))
	}
	return total, used, avail, pctVal, nil
}

// DiskUsage returns filesystem usage without the categories, which take Podman longer.
func (e *Engine) DiskUsage(ctx context.Context) DiskReport {
	total, used, avail, pct, _ := e.dfStats(ctx)
	return DiskReport{TotalBytes: total, UsedBytes: used, AvailBytes: avail, UsedPercent: pct}
}

// DiskBreakdown returns filesystem usage and the five DISK-3 categories, which add up to what is used.
func (e *Engine) DiskBreakdown(ctx context.Context) DiskReport {
	total, used, avail, pct, _ := e.dfStats(ctx)
	images, volumes := e.podmanDF(ctx)
	mirrors, builds, _ := e.mirrorsAndBuildsSize(ctx)
	files := volumes + e.LocalBackupsSizeBytes()
	logs := fileSize(e.store.Path()) // build logs are in the panel's own database
	system := max(used-images-files-mirrors-builds-logs, 0)
	return DiskReport{
		TotalBytes: total, UsedBytes: used, AvailBytes: avail, UsedPercent: pct,
		Categories: []DiskCategory{
			{Key: "app_versions", Label: "App versions", SizeBytes: images},
			{Key: "system", Label: "System", SizeBytes: system},
			{Key: "files", Label: "Your files", SizeBytes: files},
			{Key: "leftovers", Label: "Build leftovers", SizeBytes: mirrors + builds},
			{Key: "logs", Label: "Logs", SizeBytes: logs},
		},
	}
}

// podmanDF sizes images with containers, and named volumes.
func (e *Engine) podmanDF(ctx context.Context) (images, volumes int64) {
	queryCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := e.host.RunCommand(queryCtx, "podman", "system", "df", "--format", "json")
	var rows []struct {
		Type    string `json:"Type"`
		RawSize int64  `json:"RawSize"`
	}
	if err != nil || json.Unmarshal(out, &rows) != nil {
		return 0, 0
	}
	for _, r := range rows {
		if strings.EqualFold(r.Type, "Local Volumes") {
			volumes += r.RawSize
		} else {
			images += r.RawSize
		}
	}
	return images, volumes
}

// CleanupEstimate measures what RunCleanup would free: versions outside retention, images without a name,
// and leftovers of builds. Layers that two removed images share are not counted, so it is a lower bound.
func (e *Engine) CleanupEstimate(ctx context.Context) (int64, error) {
	refs := map[string]bool{}
	for _, d := range e.oldReleases(ctx) {
		if used, err := e.isImageInUse(ctx, d.AppID, d.ReleaseNumber, d.ImageRef); err == nil && !used {
			refs[d.ImageRef] = true
		}
	}
	queryCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := e.host.RunCommand(queryCtx, "podman", "images", "--format", "json")
	if err != nil {
		return 0, fmt.Errorf("listing images: %w", err)
	}
	var images []struct {
		ID          string   `json:"Id"`
		Names       []string `json:"Names"`
		RepoDigests []string `json:"RepoDigests"`
		Containers  int      `json:"Containers"`
	}
	if len(bytes.TrimSpace(out)) > 0 {
		if err := json.Unmarshal(out, &images); err != nil {
			return 0, fmt.Errorf("reading the list of images: %w", err)
		}
	}
	goes := map[string]bool{} // by the 12 characters `system df -v` shows
	for _, img := range images {
		if img.Containers > 0 || len(img.ID) < 12 {
			continue
		}
		remove := len(img.Names) == 0 && len(img.RepoDigests) == 0
		for _, ref := range append(img.Names, img.RepoDigests...) {
			remove = remove || refs[ref]
		}
		if remove {
			goes[img.ID[:12]] = true
		}
	}
	// Podman 5.4.2 crashes in the next table on a container that has no image (hook-relay); the images are complete then
	out, err = e.host.RunCommand(queryCtx, "podman", "system", "df", "-v")
	table, _, complete := strings.Cut(string(out), "\nContainers space usage:")
	if !complete {
		if err == nil {
			err = errors.New("the list is not complete")
		}
		return 0, fmt.Errorf("measuring images: %w", err)
	}
	_, builds, orphans := e.mirrorsAndBuildsSize(ctx)
	free := builds + orphans
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line) // … IMAGE ID, CREATED (two words), SIZE, SHARED SIZE, UNIQUE SIZE, CONTAINERS
		if len(f) >= 9 && goes[f[2]] {
			free += parseSize(f[len(f)-2])
		}
	}
	return free, nil
}

// parseSize reads Podman's sizes, such as 461.1MB: units of 1000.
func parseSize(s string) int64 {
	i := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	if i < 0 {
		return 0
	}
	n, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0
	}
	return int64(n * map[string]float64{"B": 1, "kB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12}[s[i:]])
}

// oldReleases lists the versions outside retention that still name an image.
func (e *Engine) oldReleases(ctx context.Context) []store.Deployment {
	apps, err := e.store.ListApps(ctx)
	if err != nil {
		return nil
	}
	var old []store.Deployment
	for _, app := range apps {
		deps, err := e.store.ListDeploymentsByApp(ctx, app.ID)
		if err != nil {
			continue
		}
		activeID := ""
		if app.ActiveReleaseID != nil {
			activeID = *app.ActiveReleaseID
		}
		keep := map[string]bool{}
		for _, d := range RetainedSet(deps, activeID) {
			keep[d.ID] = true
		}
		for _, d := range deps {
			if d.ImageRef != "" && !keep[d.ID] && (d.Status == "inactive" || d.Status == "rolled_back") {
				old = append(old, d)
			}
		}
	}
	return old
}

func (e *Engine) mirrorsAndBuildsSize(ctx context.Context) (mirrors, builds, orphanMirrors int64) {
	known := map[string]bool{}
	if apps, err := e.store.ListApps(ctx); err == nil {
		for _, a := range apps {
			known[string(a.UnitName)+".git"] = true
		}
	}
	if e.cfg.MirrorsDir != "" {
		if entries, err := os.ReadDir(e.cfg.MirrorsDir); err == nil {
			for _, ent := range entries {
				sz := dirSize(filepath.Join(e.cfg.MirrorsDir, ent.Name()))
				mirrors += sz
				if !known[ent.Name()] {
					orphanMirrors += sz
				}
			}
		}
	}
	if e.cfg.BuildsDir != "" {
		builds = dirSize(e.cfg.BuildsDir)
	}
	return mirrors, builds, orphanMirrors
}

// RunCleanup safely removes unused images beyond retention, dangling layers, build cache,
// old build logs (>20 per app), orphan git mirrors, and idle build workspaces (DISK-1, DISK-2, DISK-3).
func (e *Engine) RunCleanup(ctx context.Context, origin string) (CleanupResult, error) {
	_, beforeUsed, _, beforePct, _ := e.dfStats(ctx)

	apps, err := e.store.ListApps(ctx)
	if err == nil {
		knownMirrors := make(map[string]bool, len(apps))
		for i := range apps {
			app := apps[i]
			knownMirrors[string(app.UnitName)+".git"] = true
			activeID := ""
			if app.ActiveReleaseID != nil {
				activeID = *app.ActiveReleaseID
			}
			e.applyRetention(ctx, &app, activeID)
			_, _ = e.store.PruneOldBuildLogs(ctx, app.ID, keepBuildLogsPerApp)
		}
		if e.cfg.MirrorsDir != "" {
			if entries, err := os.ReadDir(e.cfg.MirrorsDir); err == nil {
				for _, ent := range entries {
					if !knownMirrors[ent.Name()] {
						_ = os.RemoveAll(filepath.Join(e.cfg.MirrorsDir, ent.Name()))
					}
				}
			}
		}
	}

	// Only clear leftover build directories when no build is currently running.
	e.mu.Lock()
	idle := e.activeDepID == ""
	e.mu.Unlock()
	if idle && e.cfg.BuildsDir != "" {
		if entries, err := os.ReadDir(e.cfg.BuildsDir); err == nil {
			for _, ent := range entries {
				_ = os.RemoveAll(filepath.Join(e.cfg.BuildsDir, ent.Name()))
			}
		}
	}

	pruneCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, _ = e.host.RunCommand(pruneCtx, "podman", "image", "prune", "-f")
	_, _ = e.host.RunCommand(pruneCtx, "podman", "builder", "prune", "-f")

	_, afterUsed, _, _, _ := e.dfStats(ctx)
	freed := beforeUsed - afterUsed
	if freed < 0 {
		freed = 0
	}

	actor := "system"
	if origin == "panel" {
		actor = "admin"
	}
	details := map[string]any{"before_bytes": beforeUsed, "after_bytes": afterUsed, "freed_bytes": freed, "used_percent": beforePct}
	if origin == "daemon" && beforePct > DiskCleanupPercent {
		details["outcome"] = "full"
	}
	_ = e.store.RecordAudit(ctx, origin, actor, "cleanup",
		"Ran disk cleanup (unused images, build cache, old build logs, orphan mirrors).",
		nil, details)

	return CleanupResult{
		BeforeUsedBytes: beforeUsed,
		AfterUsedBytes:  afterUsed,
		FreedBytes:      freed,
	}, nil
}

func (e *Engine) dailyCleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.stopCh:
			return
		case <-ticker.C:
			_, _ = e.RunCleanup(ctx, "daemon")
		}
	}
}

func dirSize(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func fileSize(path string) int64 {
	if path == "" {
		return 0
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// RetainedSet is unchanged; postDeployCleanup runs after a release switches or fails.
func (e *Engine) postDeployCleanup(ctx context.Context, appID string) {
	_, _ = e.store.PruneOldBuildLogs(ctx, appID, keepBuildLogsPerApp)
	pruneCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, _ = e.host.RunCommand(pruneCtx, "podman", "image", "prune", "-f")
	_, _ = e.host.RunCommand(pruneCtx, "podman", "builder", "prune", "-f")
}
