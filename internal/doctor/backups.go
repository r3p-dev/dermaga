package doctor

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"dermaga/internal/store"
)

// databaseBackups warns when an enabled backup schedule has no recent successful backup
// (older than 2 × schedule interval), and reports local backup disk usage.
func (c Checker) databaseBackups(ctx context.Context) Result {
	localBytes := dirSizeBytes(filepath.Join(c.Home, ".local", "share", "dermaga", "backups"))
	schedules, err := c.Store.ListEnabledBackupSchedules(ctx)
	if err != nil {
		return Result{
			Name:   "database backups",
			Status: Warn,
			Detail: fmt.Sprintf("could not read backup schedules: %v", err),
			Fix:    "Check the dermaga database and logs.",
		}
	}
	if len(schedules) == 0 {
		detail := "no scheduled backups enabled"
		if localBytes > 0 {
			detail = fmt.Sprintf("no scheduled backups enabled (%s in local backups)", formatBytesSimple(localBytes))
		}
		return Result{Name: "database backups", Status: OK, Detail: detail}
	}

	now := time.Now().UTC()
	var stale []string
	for _, sc := range schedules {
		interval := 24 * time.Hour
		if sc.ScheduleKind == store.BackupScheduleInterval && sc.IntervalHours >= 1 {
			interval = time.Duration(sc.IntervalHours) * time.Hour
		}
		maxAge := 2 * interval

		dbName := sc.DatabaseID
		if db, err := c.Store.GetDatabase(ctx, sc.DatabaseID); err == nil {
			dbName = db.DisplayName
		}
		last, err := c.Store.LastSuccessfulBackupRun(ctx, sc.DatabaseID)
		if err != nil {
			stale = append(stale, fmt.Sprintf("%s (check failed)", dbName))
			continue
		}
		if last == nil || last.FinishedAt == nil {
			stale = append(stale, fmt.Sprintf("%s (no successful backup yet)", dbName))
			continue
		}
		t, err := time.Parse(time.RFC3339, *last.FinishedAt)
		if err != nil {
			stale = append(stale, fmt.Sprintf("%s (invalid timestamp)", dbName))
			continue
		}
		if age := now.Sub(t); age > maxAge {
			stale = append(stale, fmt.Sprintf("%s (last ok %s ago, expected every %s)", dbName, age.Round(time.Minute), interval))
		}
	}
	localNote := ""
	if localBytes > 0 {
		localNote = fmt.Sprintf("; local backups %s", formatBytesSimple(localBytes))
	}
	if len(stale) > 0 {
		return Result{
			Name:   "database backups",
			Status: Warn,
			Detail: "stale or missing backups: " + strings.Join(stale, ", ") + localNote,
			Fix:    "Open the database's Backups tab, check the latest failure reason and destination connection, then run Back up now.",
		}
	}
	return Result{
		Name:   "database backups",
		Status: OK,
		Detail: fmt.Sprintf("%d scheduled backup(s) healthy%s", len(schedules), localNote),
	}
}

func dirSizeBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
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

func formatBytesSimple(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
