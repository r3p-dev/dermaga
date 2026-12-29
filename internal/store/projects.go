package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	DefaultProjectID     = "prj_default"
	DefaultEnvironmentID = "env_default"
)

var (
	ErrProjectNotEmpty     = errors.New("project still has apps or databases")
	ErrCannotDeleteDefault = errors.New("default project cannot be deleted")
	ErrDuplicateName       = errors.New("name already exists")
)

// ProjectInUseError is returned when deleting a project whose env version is still referenced by
// an unfinished deployment (even if the app has moved to another project).
type ProjectInUseError struct {
	AppNames []string
}

func (e *ProjectInUseError) Error() string {
	return fmt.Sprintf("cannot delete project while an unfinished deployment uses its variables (%s)", strings.Join(e.AppNames, ", "))
}

// Project groups related apps under one name, each with one hidden production environment (PRJ-1..PRJ-5).
type Project struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	Color         string  `json:"color"` // one of ProjectColors; "" = ProjectColor's name rule
	AppCount      int     `json:"app_count"`
	DatabaseCount int     `json:"database_count"`
	EnvVersionID  *string `json:"env_version_id,omitempty"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
}

// ProjectColors are the six colours a project can have, in the panel's order (PRJ-3). The panel maps
// the names to its theme.
var ProjectColors = []string{"indigo", "teal", "orange", "berry", "blue", "grey"}

// EffectiveColor is the colour the user picked or, until then, the one the name gives: grey for
// Default, otherwise one of the first five. It is the rule the panel had before colours were stored.
func (p Project) EffectiveColor() string {
	if p.Color != "" {
		return p.Color
	}
	if p.ID == DefaultProjectID {
		return "grey"
	}
	var hash uint32
	for _, r := range p.Name {
		hash = hash*31 + uint32(r)
	}
	return ProjectColors[hash%5]
}

func isUniqueConstraintErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// CreateProject inserts a new project and its hidden production environment.
func (s *Store) CreateProject(ctx context.Context, p *Project) error {
	if p.CreatedAt == "" {
		p.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if p.UpdatedAt == "" {
		p.UpdatedAt = p.CreatedAt
	}
	envID := "env_" + strings.TrimPrefix(p.ID, "prj_")

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO projects (id, name, description, created_at, updated_at, color)
		VALUES (?, ?, ?, ?, ?, ?)
	`, p.ID, p.Name, p.Description, p.CreatedAt, p.UpdatedAt, p.Color); err != nil {
		if isUniqueConstraintErr(err) {
			return ErrDuplicateName
		}
		return fmt.Errorf("creating project: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO environments (id, project_id, name, created_at)
		VALUES (?, ?, 'production', ?)
	`, envID, p.ID, p.CreatedAt); err != nil {
		return fmt.Errorf("creating project environment: %w", err)
	}

	return tx.Commit()
}

// GetProject retrieves a project by ID along with its app count.
func (s *Store) GetProject(ctx context.Context, id string) (*Project, error) {
	var p Project
	err := s.db.QueryRowContext(ctx, `
		SELECT p.id, p.name, p.description, COUNT(a.id) AS app_count,
			(SELECT COUNT(*) FROM databases d JOIN environments de ON de.id = d.environment_id WHERE de.project_id = p.id),
			p.env_version_id, p.created_at, p.updated_at, p.color
		FROM projects p
		LEFT JOIN environments e ON e.project_id = p.id
		LEFT JOIN apps a ON a.environment_id = e.id
		WHERE p.id = ?
		GROUP BY p.id
	`, id).Scan(&p.ID, &p.Name, &p.Description, &p.AppCount, &p.DatabaseCount, &p.EnvVersionID, &p.CreatedAt, &p.UpdatedAt, &p.Color)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("getting project: %w", err)
	}
	return &p, nil
}

// ListProjects returns all projects ordered with Default first, then alphabetically by name.
func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.name, p.description, COUNT(a.id) AS app_count,
			(SELECT COUNT(*) FROM databases d JOIN environments de ON de.id = d.environment_id WHERE de.project_id = p.id),
			p.env_version_id, p.created_at, p.updated_at, p.color
		FROM projects p
		LEFT JOIN environments e ON e.project_id = p.id
		LEFT JOIN apps a ON a.environment_id = e.id
		GROUP BY p.id
		ORDER BY (p.id = ?) DESC, p.name ASC
	`, DefaultProjectID)
	if err != nil {
		return nil, fmt.Errorf("listing projects: %w", err)
	}
	defer rows.Close()

	var out []Project
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.AppCount, &p.DatabaseCount, &p.EnvVersionID, &p.CreatedAt, &p.UpdatedAt, &p.Color); err != nil {
			return nil, fmt.Errorf("scanning project: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpdateProject renames a project and updates its description and colour (PRJ-3, PRJ-3).
func (s *Store) UpdateProject(ctx context.Context, id, name, description, color string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
		UPDATE projects SET name = ?, description = ?, color = ?, updated_at = ? WHERE id = ?
	`, name, description, color, now, id)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return ErrDuplicateName
		}
		return fmt.Errorf("updating project: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteProject removes an empty project other than Default (PRJ-1, PRJ-4).
func (s *Store) DeleteProject(ctx context.Context, id string) error {
	if id == DefaultProjectID {
		return ErrCannotDeleteDefault
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE id = ?`, id).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}

	var services int
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM((SELECT COUNT(*) FROM apps a WHERE a.environment_id = e.id)
			+ (SELECT COUNT(*) FROM databases d WHERE d.environment_id = e.id)), 0)
		FROM environments e
		WHERE e.project_id = ?
	`, id).Scan(&services); err != nil {
		return err
	}
	if services > 0 {
		return ErrProjectNotEmpty
	}

	busyRows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT a.name
		FROM deployments d
		JOIN project_env_versions pv ON pv.id = d.project_env_version_id
		JOIN apps a ON a.id = d.app_id
		WHERE pv.project_id = ?
		  AND d.status IN ('queued', 'building', 'starting', 'probing', 'switching')
		ORDER BY a.name ASC`, id)
	if err != nil {
		return fmt.Errorf("checking unfinished deployments: %w", err)
	}
	var busyApps []string
	for busyRows.Next() {
		var name string
		if err := busyRows.Scan(&name); err != nil {
			_ = busyRows.Close()
			return err
		}
		busyApps = append(busyApps, name)
	}
	if err := busyRows.Err(); err != nil {
		_ = busyRows.Close()
		return err
	}
	_ = busyRows.Close()
	if len(busyApps) > 0 {
		return &ProjectInUseError{AppNames: busyApps}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM environments WHERE project_id = ?`, id); err != nil {
		return fmt.Errorf("deleting project environments: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id); err != nil {
		return fmt.Errorf("deleting project: %w", err)
	}
	return tx.Commit()
}

// ProjectEnvironmentID returns the hidden production environment ID for a project.
func (s *Store) ProjectEnvironmentID(ctx context.Context, projectID string) (string, error) {
	var envID string
	err := s.db.QueryRowContext(ctx, `
		SELECT id FROM environments WHERE project_id = ? ORDER BY name ASC LIMIT 1
	`, projectID).Scan(&envID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("looking up project environment: %w", err)
	}
	return envID, nil
}

// MoveAppToProject moves an app to another project's production environment (PRJ-5).
func (s *Store) MoveAppToProject(ctx context.Context, appID, projectID string) error {
	envID, err := s.ProjectEnvironmentID(ctx, projectID)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
		UPDATE apps SET environment_id = ?, updated_at = ? WHERE id = ?
	`, envID, now, appID)
	if err != nil {
		return fmt.Errorf("moving app: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
