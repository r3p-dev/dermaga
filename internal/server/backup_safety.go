package server

import (
	"context"
	"slices"
	"time"

	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

// backupGrace is how long after its planned time a backup may still be running before it counts as late.
const backupGrace = time.Hour

// backupTimes returns the last planned backup that must be done by now and the next planned one, in the
// server's own time zone, as systemd's timer uses it.
func backupTimes(sc *store.BackupSchedule, now time.Time) (due, next time.Time) {
	now = now.Local()
	at := func(day, hour, minute int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+day, hour, minute, 0, 0, time.Local)
	}
	var plan []time.Time
	for _, day := range []int{-1, 0, 1} {
		if sc.ScheduleKind == store.BackupScheduleInterval && sc.IntervalHours >= 1 {
			for h := 0; h < 24; h += sc.IntervalHours {
				plan = append(plan, at(day, h, 0))
			}
		} else if t, err := time.Parse("15:04", sc.DailyTime); err == nil {
			plan = append(plan, at(day, t.Hour(), t.Minute()))
		}
	}
	for _, t := range plan {
		if t.After(now) {
			return due, t
		}
		if !t.After(now.Add(-backupGrace)) {
			due = t
		}
	}
	return due, time.Time{}
}

// backupSafety says whether a database's data is safe, and what is wrong when it is not.
func (s *Server) backupSafety(ctx context.Context, id string) (BackupSafety, error) {
	var out BackupSafety
	sc, err := s.cfg.Store.GetBackupSchedule(ctx, id)
	if err != nil {
		return out, err
	}
	runs, _, err := s.cfg.Store.ListBackupRuns(ctx, id, 2, 0)
	if err != nil {
		return out, err
	}
	runs = slices.DeleteFunc(runs, func(r store.BackupRun) bool { return r.Status == store.BackupStatusRunning })
	good, err := s.cfg.Store.LastSuccessfulBackupRun(ctx, id)
	if err != nil {
		return out, err
	}
	kept := false
	if good != nil && good.FinishedAt != nil {
		if good, err = s.cfg.Store.GetBackupRun(ctx, good.ID); err != nil {
			return out, err
		}
		for _, t := range good.Targets {
			if t.Status == store.BackupStatusSucceeded && t.PrunedAt == nil {
				kept = true
				out.Elsewhere = out.Elsewhere || t.DestinationKind != store.BackupDestKindLocal
			}
		}
		if kept {
			out.LastGoodAt = good.FinishedAt
		}
	}
	now := s.now()
	var due time.Time
	if sc.Enabled {
		var next time.Time
		if due, next = backupTimes(sc, now); !next.IsZero() {
			out.NextAt = next.UTC().Format(time.RFC3339)
		}
	}
	switch {
	case len(runs) > 0 && runs[0].Status == store.BackupStatusFailed:
		out.State, out.Problem = "failed", runs[0].ErrorMessage
	case !kept:
		out.State = "none"
	case !sc.Enabled:
		out.State = "off"
	case backupIsLate(sc, *good.FinishedAt, due, now):
		out.State = "late"
	case !out.Elsewhere:
		out.State = "local"
	default:
		out.State = "safe"
	}
	return out, nil
}

// backupIsLate: the last good backup is from before the one that must be done by now. A schedule saved
// after that time has not had its turn yet, so then only the age counts.
func backupIsLate(sc *store.BackupSchedule, goodAt string, due, now time.Time) bool {
	good, err := time.Parse(time.RFC3339, goodAt)
	if err != nil {
		return true
	}
	if !good.Before(due) {
		return false
	}
	saved, err := time.Parse(time.RFC3339, sc.UpdatedAt)
	return err != nil || saved.Before(due) || now.Sub(good) > deploy.BackupScheduleIntervalDuration(sc)+backupGrace
}
