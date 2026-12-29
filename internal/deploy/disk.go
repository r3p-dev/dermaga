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
)

// ErrDiskFull is returned by Enqueue when filesystem usage reaches 95% (DISK-3).
var ErrDiskFull = errors.New("disk usage at or above 95%")

const keepBuildLogsPerApp = 20

// DiskCategory describes one of the five DISK-3 storage categories.
type DiskCategory struct {
	Key              string `json:"key"`
	Label            string `json:"label"`
	SizeBytes        int64  `json:"size_bytes"`
	ReclaimableBytes int64  `json:"reclaimable_bytes"`
	Detail           string `json:"detail,omitempty"`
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

// DiskBreakdown returns filesystem usage and the five DISK-3 categories.
func (e *Engine) DiskBreakdown(ctx context.Context) DiskReport {
	total, used, avail, pct, _ := e.dfStats(ctx)

	podmanSize, podmanReclaim := e.podmanDF(ctx)
	oldRelCount := e.countOldReleases(ctx)

	mirrorsSize, buildsSize, orphanMirrorsSize := e.mirrorsAndBuildsSize(ctx)
	mirrorsAndBuildsTotal := mirrorsSize + buildsSize
	mirrorsAndBuildsReclaim := orphanMirrorsSize + buildsSize

	dbSize := fileSize(e.store.Path())
	buildLogsSize, _ := e.store.BuildLogsBytes(ctx)
	localBackupsSize := e.LocalBackupsSizeBytes()
	logsAndDBTotal := dbSize + buildLogsSize + localBackupsSize
	logsAndDBReclaim := e.reclaimableBuildLogsBytes(ctx)
	logsAndDBDetail := ""
	if localBackupsSize > 0 {
		logsAndDBDetail = fmt.Sprintf("includes %d bytes of local database backups", localBackupsSize)
	}

	known := podmanSize + mirrorsAndBuildsTotal + logsAndDBTotal
	other := used - known
	if other < 0 {
		other = 0
	}

	oldRelDetail := "none"
	if oldRelCount > 0 {
		oldRelDetail = strconv.Itoa(oldRelCount) + " releases outside retention (counted in Podman images)"
	}

	return DiskReport{
		TotalBytes:  total,
		UsedBytes:   used,
		AvailBytes:  avail,
		UsedPercent: pct,
		Categories: []DiskCategory{
			{
				Key:              "podman",
				Label:            "Podman images, containers, and build cache",
				SizeBytes:        podmanSize,
				ReclaimableBytes: podmanReclaim,
			},
			{
				Key:              "old_releases",
				Label:            "Old releases beyond retention",
				SizeBytes:        0,
				ReclaimableBytes: 0,
				Detail:           oldRelDetail,
			},
			{
				Key:              "mirrors_and_builds",
				Label:            "Git mirrors and leftover build workspaces",
				SizeBytes:        mirrorsAndBuildsTotal,
				ReclaimableBytes: mirrorsAndBuildsReclaim,
			},
			{
				Key:              "logs_and_db",
				Label:            "Build logs, database, and local backups",
				SizeBytes:        logsAndDBTotal,
				ReclaimableBytes: logsAndDBReclaim,
				Detail:           logsAndDBDetail,
			},
			{
				Key:              "other",
				Label:            "Other space outside dermaga",
				SizeBytes:        other,
				ReclaimableBytes: 0,
			},
		},
	}
}

func (e *Engine) podmanDF(ctx context.Context) (sizeBytes, reclaimBytes int64) {
	queryCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := e.host.RunCommand(queryCtx, "podman", "system", "df", "--format", "json")
	trimmed := bytes.TrimSpace(out)
	if err != nil || len(trimmed) == 0 {
		return 0, 0
	}
	if trimmed[0] == '[' {
		var rows []struct {
			Type           string `json:"Type"`
			RawSize        int64  `json:"RawSize"`
			RawReclaimable int64  `json:"RawReclaimable"`
		}
		if json.Unmarshal(trimmed, &rows) == nil {
			for _, r := range rows {
				if strings.EqualFold(r.Type, "Local Volumes") {
					continue // VOL-5: named volumes are never reclaimable or pruned
				}
				sizeBytes += r.RawSize
				reclaimBytes += r.RawReclaimable
			}
		}
		return sizeBytes, reclaimBytes
	}
	var parsed struct {
		Images []struct {
			Size        int64 `json:"Size"`
			Reclaimable int64 `json:"Reclaimable"`
		} `json:"Images"`
		Containers []struct {
			Size        int64 `json:"Size"`
			Reclaimable int64 `json:"Reclaimable"`
		} `json:"Containers"`
		BuildCache []struct {
			Size        int64 `json:"Size"`
			Reclaimable int64 `json:"Reclaimable"`
		} `json:"BuildCache"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return 0, 0
	}
	for _, x := range parsed.Images {
		sizeBytes += x.Size
		reclaimBytes += x.Reclaimable
	}
	for _, x := range parsed.Containers {
		sizeBytes += x.Size
		reclaimBytes += x.Reclaimable
	}
	for _, x := range parsed.BuildCache {
		sizeBytes += x.Size
		reclaimBytes += x.Reclaimable
	}
	return sizeBytes, reclaimBytes
}

func (e *Engine) countOldReleases(ctx context.Context) int {
	apps, err := e.store.ListApps(ctx)
	if err != nil {
		return 0
	}
	count := 0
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
				count++
			}
		}
	}
	return count
}

func (e *Engine) mirrorsAndBuildsSize(ctx context.Context) (mirrors, builds, orphanMirrors int64) {
	known := map[string]bool{}
	if apps, err := e.store.ListApps(ctx); err == nil {
		for _, a := range apps {
			known[a.Name+".git"] = true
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

func (e *Engine) reclaimableBuildLogsBytes(ctx context.Context) int64 {
	apps, err := e.store.ListApps(ctx)
	if err != nil {
		return 0
	}
	var reclaim int64
	for _, a := range apps {
		deps, err := e.store.ListDeploymentsByApp(ctx, a.ID)
		if err != nil {
			continue
		}
		for i, d := range deps {
			if i >= keepBuildLogsPerApp {
				reclaim += int64(len(d.BuildLogs))
			}
		}
	}
	return reclaim
}

// RunCleanup safely removes unused images beyond retention, dangling layers, build cache,
// old build logs (>20 per app), orphan git mirrors, and idle build workspaces (DISK-1, DISK-2, DISK-3).
func (e *Engine) RunCleanup(ctx context.Context, origin string) (CleanupResult, error) {
	_, beforeUsed, _, _, _ := e.dfStats(ctx)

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
	_ = e.store.RecordAudit(ctx, origin, actor, "cleanup",
		"Ran disk cleanup (unused images, build cache, old build logs, orphan mirrors).",
		nil, map[string]any{"before_bytes": beforeUsed, "after_bytes": afterUsed, "freed_bytes": freed})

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
