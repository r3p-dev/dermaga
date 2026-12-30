package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrEnvVersionConflict is returned when an optimistic-lock version does not match the current row.
var ErrEnvVersionConflict = errors.New("environment variables changed; reload and try again")

// ProjectEnvVersion is one immutable encrypted snapshot of a project's shared variables (PRJ-8).
type ProjectEnvVersion struct {
	ID                string `json:"id"`
	ProjectID         string `json:"project_id"`
	Version           int    `json:"version"`
	EnvEncrypted      string `json:"-"`
	BuildEnvEncrypted string `json:"-"`
	UpdatedAt         string `json:"updated_at"`
}

// GetProjectEnvVersion returns the project's current env version (nil when none has been saved yet).
func (s *Store) GetProjectEnvVersion(ctx context.Context, projectID string) (*ProjectEnvVersion, error) {
	return s.getProjectEnvVersion(ctx, s.db, projectID)
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) getProjectEnvVersion(ctx context.Context, q queryRower, projectID string) (*ProjectEnvVersion, error) {
	var exists int
	if err := q.QueryRowContext(ctx, `SELECT 1 FROM projects WHERE id = ?`, projectID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("checking project: %w", err)
	}
	var v ProjectEnvVersion
	err := q.QueryRowContext(ctx, `
		SELECT pv.id, pv.project_id, pv.version, pv.env_encrypted, pv.build_env_encrypted, pv.updated_at
		FROM projects p
		JOIN project_env_versions pv ON pv.id = p.env_version_id
		WHERE p.id = ?`, projectID).Scan(
		&v.ID, &v.ProjectID, &v.Version, &v.EnvEncrypted, &v.BuildEnvEncrypted, &v.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("loading project env version: %w", err)
	}
	return &v, nil
}

// GetProjectEnvVersionByID loads a specific immutable project env version by ID.
func (s *Store) GetProjectEnvVersionByID(ctx context.Context, id string) (*ProjectEnvVersion, error) {
	var v ProjectEnvVersion
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, version, env_encrypted, build_env_encrypted, updated_at
		FROM project_env_versions WHERE id = ?`, id).Scan(
		&v.ID, &v.ProjectID, &v.Version, &v.EnvEncrypted, &v.BuildEnvEncrypted, &v.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("loading project env version by id: %w", err)
	}
	return &v, nil
}

// SaveProjectEnvTx checks expectedVersion and writes a new immutable project_env_versions row inside
// one BEGIN IMMEDIATE transaction. mutate receives the current version (nil if none yet) and returns
// the new sealed runtime and build maps.
func (s *Store) SaveProjectEnvTx(
	ctx context.Context,
	projectID string,
	expectedVersion *int,
	mutate func(cur *ProjectEnvVersion) (runtimeSealed, buildSealed string, err error),
) (*ProjectEnvVersion, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	cur, err := s.getProjectEnvVersion(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	curVer := 0
	if cur != nil {
		curVer = cur.Version
	}
	if expectedVersion != nil && *expectedVersion != curVer {
		return nil, ErrEnvVersionConflict
	}

	runtimeSealed, buildSealed, err := mutate(cur)
	if err != nil {
		return nil, err
	}

	var maxVer int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM project_env_versions WHERE project_id = ?`, projectID).Scan(&maxVer); err != nil {
		return nil, err
	}
	nextVer := maxVer + 1
	id := newID("penv_")
	now := time.Now().UTC().Format(time.RFC3339)

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO project_env_versions (id, project_id, version, env_encrypted, build_env_encrypted, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		id, projectID, nextVer, runtimeSealed, buildSealed, now,
	); err != nil {
		return nil, fmt.Errorf("inserting project env version: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET env_version_id = ?, updated_at = ? WHERE id = ?`, id, now, projectID); err != nil {
		return nil, fmt.Errorf("updating project env pointer: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &ProjectEnvVersion{
		ID:                id,
		ProjectID:         projectID,
		Version:           nextVer,
		EnvEncrypted:      runtimeSealed,
		BuildEnvEncrypted: buildSealed,
		UpdatedAt:         now,
	}, nil
}

// GetAppEnvVersionNumber returns the version number of the row apps.env_version_id points to (NOT
// MAX(version), because deploys also insert env_versions rows).
func (s *Store) GetAppEnvVersionNumber(ctx context.Context, appID string) (int, error) {
	var ver int
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(ev.version, 0)
		FROM apps a
		LEFT JOIN env_versions ev ON ev.id = a.env_version_id
		WHERE a.id = ?`, appID).Scan(&ver)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return ver, err
}

// SaveAppEnvTx checks expectedVersion (against apps.env_version_id's row, NOT MAX(version)) and
// updates the app's encrypted env, build env, env_version_id, and references inside one transaction.
func (s *Store) SaveAppEnvTx(
	ctx context.Context,
	appID string,
	expectedVersion *int,
	mutate func(curRuntimeSealed, curBuildSealed string, curRefs []EnvReference) (newRuntimeSealed, newBuildSealed string, newRefs []EnvReference, err error),
) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var curRuntime, curBuild string
	var curVer sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT a.env_encrypted, a.build_env_encrypted, ev.version
		FROM apps a
		LEFT JOIN env_versions ev ON ev.id = a.env_version_id
		WHERE a.id = ?`, appID).Scan(&curRuntime, &curBuild, &curVer)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	verNum := 0
	if curVer.Valid {
		verNum = int(curVer.Int64)
	}
	if expectedVersion != nil && *expectedVersion != verNum {
		return 0, ErrEnvVersionConflict
	}

	curRefs, err := listEnvReferencesTx(ctx, tx, appID)
	if err != nil {
		return 0, err
	}

	newRuntime, newBuild, newRefs, err := mutate(curRuntime, curBuild, curRefs)
	if err != nil {
		return 0, err
	}

	evID, err := insertEnvVersion(ctx, tx, appID, newRuntime)
	if err != nil {
		return 0, err
	}
	var newVer int
	if err := tx.QueryRowContext(ctx, `SELECT version FROM env_versions WHERE id = ?`, evID).Scan(&newVer); err != nil {
		return 0, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `
		UPDATE apps SET env_encrypted = ?, build_env_encrypted = ?, env_version_id = ?, updated_at = ?
		WHERE id = ?`, newRuntime, newBuild, evID, now, appID); err != nil {
		return 0, err
	}
	if newRefs == nil {
		newRefs = []EnvReference{}
	}
	if err := replaceEnvReferences(ctx, tx, appID, newRefs); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return newVer, nil
}

// PruneProjectEnvVersions deletes obsolete project_env_versions rows for projectID inside one
// BEGIN IMMEDIATE transaction. It decides what to keep from EVERY deployment that references a
// version of projectID, regardless of which project the deployment's app is in now, using
// lightweight metadata without loading logs. If any query fails, nothing is deleted.
func (s *Store) PruneProjectEnvVersions(
	ctx context.Context,
	projectID string,
	retainedFn func(deps []Deployment, activeID string) []Deployment,
) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	appRows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT d.app_id, COALESCE(a.active_release_id, '')
		FROM deployments d
		JOIN project_env_versions pv ON pv.id = d.project_env_version_id
		JOIN apps a ON a.id = d.app_id
		WHERE pv.project_id = ?`, projectID)
	if err != nil {
		return 0, fmt.Errorf("finding apps referencing project env versions: %w", err)
	}
	type appRef struct {
		id       string
		activeID string
	}
	var apps []appRef
	for appRows.Next() {
		var ar appRef
		if err := appRows.Scan(&ar.id, &ar.activeID); err != nil {
			_ = appRows.Close()
			return 0, fmt.Errorf("scanning app ref for pruning: %w", err)
		}
		apps = append(apps, ar)
	}
	if err := appRows.Err(); err != nil {
		_ = appRows.Close()
		return 0, err
	}
	_ = appRows.Close()

	keepSet := map[string]bool{}
	for _, ar := range apps {
		depRows, err := tx.QueryContext(ctx, `
			SELECT id, app_id, release_number, status, env_version_id, project_env_version_id, image_ref
			FROM deployments
			WHERE app_id = ?
			ORDER BY release_number DESC`, ar.id)
		if err != nil {
			return 0, fmt.Errorf("loading deployment metadata for app %s: %w", ar.id, err)
		}
		var deps []Deployment
		for depRows.Next() {
			var d Deployment
			if err := depRows.Scan(&d.ID, &d.AppID, &d.ReleaseNumber, &d.Status, &d.EnvVersionID, &d.ProjectEnvVersionID, &d.ImageRef); err != nil {
				_ = depRows.Close()
				return 0, fmt.Errorf("scanning deployment metadata for app %s: %w", ar.id, err)
			}
			deps = append(deps, d)
		}
		if err := depRows.Err(); err != nil {
			_ = depRows.Close()
			return 0, err
		}
		_ = depRows.Close()

		for _, d := range retainedFn(deps, ar.activeID) {
			if d.ProjectEnvVersionID != nil && *d.ProjectEnvVersionID != "" {
				keepSet[*d.ProjectEnvVersionID] = true
			}
		}
		for _, d := range deps {
			switch d.Status {
			case "queued", "building", "starting", "probing", "switching":
				if d.ProjectEnvVersionID != nil && *d.ProjectEnvVersionID != "" {
					keepSet[*d.ProjectEnvVersionID] = true
				}
			}
		}
	}

	args := []any{projectID, projectID}
	placeholders := make([]string, 0, len(keepSet))
	for id := range keepSet {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	query := `DELETE FROM project_env_versions WHERE project_id = ?
		AND id IS NOT (SELECT env_version_id FROM projects WHERE id = ?)`
	if len(placeholders) > 0 {
		query += ` AND id NOT IN (` + strings.Join(placeholders, ", ") + `)`
	}
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("pruning project env versions: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func listEnvReferencesTx(ctx context.Context, q querier, appID string) ([]EnvReference, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT r.app_id, r.var_name, r.target_kind, r.target_id, r.field, COALESCE(a.shown_name, d.shown_name, '')
		FROM env_references r
		LEFT JOIN apps a ON r.target_kind = 'app' AND a.id = r.target_id
		LEFT JOIN databases d ON r.target_kind = 'database' AND d.id = r.target_id
		WHERE r.app_id = ? ORDER BY r.var_name`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EnvReference
	for rows.Next() {
		var r EnvReference
		if err := rows.Scan(&r.AppID, &r.VarName, &r.TargetKind, &r.TargetID, &r.Field, &r.TargetName); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
