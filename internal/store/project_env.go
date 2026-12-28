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

// DeleteProjectEnvVersionsExcept removes obsolete project_env_versions rows for projectID, always
// keeping the project's current env_version_id and every ID in keep.
func (s *Store) DeleteProjectEnvVersionsExcept(ctx context.Context, projectID string, keep []string) (int64, error) {
	args := []any{projectID, projectID}
	placeholders := make([]string, 0, len(keep))
	for _, id := range keep {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	query := `DELETE FROM project_env_versions WHERE project_id = ?
		AND id IS NOT (SELECT env_version_id FROM projects WHERE id = ?)`
	if len(placeholders) > 0 {
		query += ` AND id NOT IN (` + strings.Join(placeholders, ", ") + `)`
	}
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("pruning project env versions: %w", err)
	}
	return res.RowsAffected()
}

func listEnvReferencesTx(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, appID string) ([]EnvReference, error) {
	rows, err := q.QueryContext(ctx, `SELECT var_name, target_kind, target_id, field FROM env_references WHERE app_id = ?`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EnvReference
	for rows.Next() {
		var r EnvReference
		r.AppID = appID
		if err := rows.Scan(&r.VarName, &r.TargetKind, &r.TargetID, &r.Field); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
