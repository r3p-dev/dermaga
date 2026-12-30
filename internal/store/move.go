package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Move is an app's move to another project, with what it takes to undo it (PRJ-5).
type Move struct {
	FromProjectID string         `json:"from_project_id"`
	FromProject   string         `json:"from_project"`
	ToProjectID   string         `json:"to_project_id"`
	ToProject     string         `json:"to_project"`
	Databases     []LinkedApp    `json:"databases,omitempty"`  // linked databases the app lost
	References    []EnvReference `json:"references,omitempty"` // variables that held an address of the old project
}

// Lost names the parts the app was connected to, "db and search".
func (m Move) Lost() string {
	var names []string
	for _, d := range m.Databases {
		names = append(names, d.Name)
	}
	for _, r := range m.References {
		if r.TargetName != "" && !slices.Contains(names, r.TargetName) {
			names = append(names, r.TargetName)
		}
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// MoveAppToProject moves an app to another project and takes away its connections to parts that stay
// behind: each project has its own network (NET-1). stopped marks it for a new version at its next start.
func (s *Store) MoveAppToProject(ctx context.Context, appID, projectID string, stopped bool) (*Move, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	app, err := s.scanApp(tx.QueryRowContext(ctx, `SELECT `+appSelectCols+appFromJoin+`WHERE apps.id = ?`, appID))
	if err != nil {
		return nil, err
	}
	m := &Move{FromProjectID: app.ProjectID, FromProject: app.ProjectName, ToProjectID: projectID}
	envID, err := projectEnvironment(ctx, tx, projectID, &m.ToProject)
	if err != nil {
		return nil, err
	}
	refs, err := listEnvReferencesTx(ctx, tx, appID)
	if err != nil {
		return nil, err
	}
	if m.Databases, err = linkedDatabases(ctx, tx, appID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE apps SET environment_id = ?, moved = ?, updated_at = ? WHERE id = ?`,
		envID, stopped, time.Now().UTC().Format(time.RFC3339), appID); err != nil {
		return nil, nameTakenErr(err)
	}
	if err := dropForeignLinks(ctx, tx, appID); err != nil {
		return nil, err
	}
	if err := refuseTakenName(ctx, tx, appID); err != nil {
		return nil, err
	}
	kept, err := listEnvReferencesTx(ctx, tx, appID)
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		if !slices.ContainsFunc(kept, func(k EnvReference) bool { return k.VarName == r.VarName }) {
			m.References = append(m.References, r)
		}
	}
	left, err := linkedDatabases(ctx, tx, appID)
	if err != nil {
		return nil, err
	}
	m.Databases = slices.DeleteFunc(m.Databases, func(d LinkedApp) bool { return slices.Contains(left, d) })
	return m, tx.Commit()
}

// UndoMove puts an app back in the project it came from, with its connections. It returns ErrNotFound
// when the app is no longer where the move put it.
func (s *Store) UndoMove(ctx context.Context, appID string, m Move) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	from, err := projectEnvironment(ctx, tx, m.FromProjectID, nil)
	if err != nil {
		return err
	}
	to, err := projectEnvironment(ctx, tx, m.ToProjectID, nil)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE apps SET environment_id = ?, moved = 0, updated_at = ? WHERE id = ? AND environment_id = ?`,
		from, time.Now().UTC().Format(time.RFC3339), appID, to)
	if err != nil {
		return nameTakenErr(err) // another part may have the name there now
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := dropForeignLinks(ctx, tx, appID); err != nil { // made in the new project meanwhile
		return err
	}
	for _, d := range m.Databases {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO app_database_links (app_id, database_id, engine)
			SELECT ?, id, engine FROM databases WHERE id = ?`, appID, d.ID); err != nil {
			return fmt.Errorf("connecting %s again: %w", d.Name, err)
		}
	}
	for _, r := range m.References {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO env_references (app_id, var_name, target_kind, target_id, field) VALUES (?, ?, ?, ?, ?)`,
			appID, r.VarName, r.TargetKind, r.TargetID, r.Field); err != nil {
			return fmt.Errorf("putting the reference of %s back: %w", r.VarName, err)
		}
	}
	if err := refuseTakenName(ctx, tx, appID); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearMoved records that a moved app has started with the variables of its new project.
func (s *Store) ClearMoved(ctx context.Context, appID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE apps SET moved = 0 WHERE id = ?`, appID)
	return err
}

func projectEnvironment(ctx context.Context, tx *sql.Tx, projectID string, projectName *string) (string, error) {
	var envID, n string
	err := tx.QueryRowContext(ctx, `SELECT e.id, p.name FROM environments e JOIN projects p ON p.id = e.project_id
		WHERE p.id = ? ORDER BY e.name LIMIT 1`, projectID).Scan(&envID, &n)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	if projectName != nil {
		*projectName = n
	}
	return envID, err
}

// dropForeignLinks removes an app's connections to parts of other projects.
func dropForeignLinks(ctx context.Context, tx *sql.Tx, appID string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_database_links WHERE app_id = ?1 AND database_id IN (
		SELECT id FROM databases WHERE environment_id != (SELECT environment_id FROM apps WHERE id = ?1))`, appID); err != nil {
		return fmt.Errorf("disconnecting databases: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM env_references WHERE app_id = ?1 AND target_id IN (
		SELECT id FROM (SELECT id, environment_id FROM databases UNION ALL SELECT id, environment_id FROM apps)
		WHERE environment_id != (SELECT environment_id FROM apps WHERE id = ?1))`, appID); err != nil {
		return fmt.Errorf("removing references: %w", err)
	}
	return nil
}

func linkedDatabases(ctx context.Context, tx *sql.Tx, appID string) ([]LinkedApp, error) {
	rows, err := tx.QueryContext(ctx, `SELECT d.id, d.shown_name FROM app_database_links l JOIN databases d ON d.id = l.database_id
		WHERE l.app_id = ? ORDER BY d.shown_name`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LinkedApp
	for rows.Next() {
		var d LinkedApp
		if err := rows.Scan(&d.ID, &d.Name); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
