package reconciler

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"dermaga/internal/deploy"
	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

// databaseStart is one database to start or restart after the systemd reload.
type databaseStart struct{ service, action string }

// reconcileDatabases restores each database's unit, env file and password secret from its row and says
// which to start (DB-9, DEP-10). A problem with one database is reported and does not stop the rest.
func (r *Reconciler) reconcileDatabases(ctx context.Context, dbs []store.Database, report *Report) (reload bool, starts []databaseStart) {
	for i := range dbs {
		changed, start, err := r.reconcileDatabase(ctx, &dbs[i], report)
		reload = reload || changed
		if err != nil {
			report.DatabaseErrors = append(report.DatabaseErrors, dbs[i].Name+": "+err.Error())
			continue
		}
		if start != nil {
			starts = append(starts, *start)
		}
	}
	return reload, starts
}

func (r *Reconciler) reconcileDatabase(ctx context.Context, db *store.Database, report *Report) (reload bool, start *databaseStart, err error) {
	fname := name.DatabaseQuadletFilename(db.UnitName)
	path := filepath.Join(r.cfg.QuadletDir, fname)
	old, readErr := r.host.ReadFile(path)
	if readErr == nil && !quadlet.HasDatabaseMarker(string(old), db.UnitName) {
		report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
		return false, nil, nil
	}
	unit, err := deploy.RenderDatabaseUnit(r.cfg.MasterKey, r.cfg.EnvDir, db)
	if err != nil {
		return false, nil, err
	}
	if err := deploy.WriteDatabaseEnvFile(r.host, r.cfg.MasterKey, r.cfg.EnvDir, db); err != nil {
		return false, nil, err
	}
	if !deploy.DatabaseSecretExists(ctx, r.host, db.UnitName) {
		if err := deploy.CreateDatabaseSecret(ctx, r.host, r.cfg.MasterKey, db); err != nil {
			return false, nil, err
		}
	}
	if string(old) != string(unit) {
		if err := r.host.WriteFileAtomic(path, unit, 0644); err != nil {
			return false, nil, fmt.Errorf("writing %s: %w", fname, err)
		}
		report.FilesReRendered = append(report.FilesReRendered, fname)
		reload = true
	}
	if db.DesiredState != store.DatabaseRunning {
		return reload, nil, nil
	}
	service := name.DatabaseServiceName(db.UnitName)
	if readErr == nil && quadlet.UnitImage(string(old)) != quadlet.UnitImage(string(unit)) {
		return reload, &databaseStart{service, "restart"}, nil // a digest change that did not finish (DB-8)
	}
	if out, err := r.host.RunCommand(ctx, "systemctl", "--user", "is-active", service); err != nil || strings.TrimSpace(string(out)) != "active" {
		return reload, &databaseStart{service, "start"}, nil
	}
	return reload, nil, nil
}

// ownsDatabaseOrVolumeFile reports whether a Quadlet file belongs to a stored database or volume; the
// steps that write those files check the marker themselves.
func (r *Reconciler) ownsDatabaseOrVolumeFile(fname string, dbs []store.Database, vols []store.Volume) bool {
	if slices.ContainsFunc(dbs, func(d store.Database) bool { return fname == name.DatabaseQuadletFilename(d.UnitName) }) {
		return true
	}
	return slices.ContainsFunc(vols, func(v store.Volume) bool {
		if fname != name.VolumeQuadletFilename(v.Name) {
			return false
		}
		content, err := r.host.ReadFile(filepath.Join(r.cfg.QuadletDir, fname))
		return err == nil && quadlet.HasVolumeMarker(string(content), v.Name)
	})
}
