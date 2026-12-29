package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Reference targets and fields (APP-13); migration 0011's triggers allow exactly these.
const (
	RefTargetDatabase = "database"
	RefTargetApp      = "app"
)

// ErrServiceReferenced is returned when deleting an app or database that other apps' variables reference.
var ErrServiceReferenced = errors.New("other services' variables refer to it")

// EnvReference is a variable whose value is a field of another service, resolved at deploy (APP-13).
type EnvReference struct {
	AppID      string `json:"app_id"`
	VarName    string `json:"var_name"`
	TargetKind string `json:"target_kind"` // database, app
	TargetID   string `json:"target_id"`
	Field      string `json:"field"`
	// TargetName is the target's current name; "" when the target no longer exists.
	TargetName string `json:"target_name"`
}

func replaceEnvReferences(ctx context.Context, tx *sql.Tx, appID string, refs []EnvReference) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM env_references WHERE app_id = ?`, appID); err != nil {
		return fmt.Errorf("removing variable references: %w", err)
	}
	for _, r := range refs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO env_references (app_id, var_name, target_kind, target_id, field) VALUES (?, ?, ?, ?, ?)`,
			appID, r.VarName, r.TargetKind, r.TargetID, r.Field); err != nil {
			return fmt.Errorf("saving the reference of %s: %w", r.VarName, err)
		}
	}
	return nil
}

// ListEnvReferences returns an app's variable references by name, with each target's current name.
func (s *Store) ListEnvReferences(ctx context.Context, appID string) ([]EnvReference, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.app_id, r.var_name, r.target_kind, r.target_id, r.field, COALESCE(a.name, d.name, '')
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

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// ReferencingApps returns the names of the other apps whose variables refer to the target (APP-13).
func (s *Store) ReferencingApps(ctx context.Context, targetKind, targetID string) ([]string, error) {
	return referencingApps(ctx, s.db, targetKind, targetID)
}

func referencingApps(ctx context.Context, q querier, targetKind, targetID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT DISTINCT a.name FROM env_references r JOIN apps a ON a.id = r.app_id
		WHERE r.target_kind = ? AND r.target_id = ? AND r.app_id != ? ORDER BY a.name`, targetKind, targetID, targetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// RefuseReferenced returns ErrServiceReferenced naming the apps that refer to the target, or nil.
func (s *Store) RefuseReferenced(ctx context.Context, targetKind, targetID string) error {
	return refuseReferenced(ctx, s.db, targetKind, targetID)
}

func refuseReferenced(ctx context.Context, q querier, targetKind, targetID string) error {
	names, err := referencingApps(ctx, q, targetKind, targetID)
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return fmt.Errorf("%w: %s", ErrServiceReferenced, strings.Join(names, ", "))
	}
	return nil
}

// ServiceLink says that an app uses another service of its project: through a variable reference
// (APP-13) or a database link (DB-6).
type ServiceLink struct {
	FromAppID string
	ToKind    string // RefTargetApp or RefTargetDatabase
	ToID      string
	Variable  string // the first by name; DATABASE_URL for a linked database
}

// ListServiceLinks returns the links of a project's apps to services that still exist, each once.
func (s *Store) ListServiceLinks(ctx context.Context, projectID string) ([]ServiceLink, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.app_id, l.kind, l.target_id, MIN(l.var_name) FROM (
			SELECT app_id, target_kind AS kind, target_id, var_name FROM env_references
			UNION
			SELECT app_id, 'database', database_id, 'DATABASE_URL' FROM app_database_links
		) l
		JOIN apps a ON a.id = l.app_id
		JOIN environments e ON e.id = a.environment_id
		WHERE e.project_id = ? AND (
			(l.kind = 'app' AND EXISTS (SELECT 1 FROM apps t WHERE t.id = l.target_id))
			OR (l.kind = 'database' AND EXISTS (SELECT 1 FROM databases d WHERE d.id = l.target_id)))
		GROUP BY l.app_id, l.kind, l.target_id
		ORDER BY a.name, l.kind, l.target_id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("listing service links: %w", err)
	}
	defer rows.Close()
	var out []ServiceLink
	for rows.Next() {
		var l ServiceLink
		if err := rows.Scan(&l.FromAppID, &l.ToKind, &l.ToID, &l.Variable); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
