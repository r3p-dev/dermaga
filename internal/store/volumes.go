package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrVolumeAttached is returned when deleting a volume that is attached to an app (VOL-4).
	ErrVolumeAttached = errors.New("volume is attached to an app")
	// ErrVolumeAlreadyAttached is returned when attaching a volume that is already attached to another app (VOL-2).
	ErrVolumeAlreadyAttached = errors.New("volume is already attached to an app")
	// ErrMountPathInUse is returned when an app already has a volume at the same mount path (VOL-2).
	ErrMountPathInUse = errors.New("mount path is already in use on this app")
)

// Volume represents a named Podman volume managed by dermaga (VOL-1..VOL-6).
type Volume struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Description says what the folder holds, in the owner's words; "" = none.
	Description string  `json:"description"`
	CreatedAt   string  `json:"created_at"`
	AppID       *string `json:"app_id,omitempty"`
	AppName     *string `json:"app_name,omitempty"`
	MountPath   *string `json:"mount_path,omitempty"`
	// DatabaseName is set when the volume holds a database's data; MountPath is then the database's (DB-3).
	DatabaseName *string `json:"database_name,omitempty"`
}

// AppVolume represents a volume attached to an app at a container mount path (VOL-2).
type AppVolume struct {
	ID          string `json:"id"`
	AppID       string `json:"app_id"`
	VolumeID    string `json:"volume_id"`
	VolumeName  string `json:"volume_name"`
	Description string `json:"description"`
	MountPath   string `json:"mount_path"`
	ReadOnly    bool   `json:"read_only"` // VOL-8: read-only in the container only
	CreatedAt   string `json:"created_at"`
}

// CreateVolume inserts a new named volume.
func (s *Store) CreateVolume(ctx context.Context, v *Volume) error {
	if v.CreatedAt == "" {
		v.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO volumes (id, name, created_at, description) VALUES (?, ?, ?, ?)`,
		v.ID, v.Name, v.CreatedAt, v.Description,
	)
	return err
}

// SetVolumeDescription changes what a folder is said to hold.
func (s *Store) SetVolumeDescription(ctx context.Context, id, description string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE volumes SET description = ? WHERE id = ?`, description, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetVolume retrieves a volume by ID along with its current attachment if any.
func (s *Store) GetVolume(ctx context.Context, id string) (*Volume, error) {
	return s.scanVolume(s.db.QueryRowContext(ctx, `
		SELECT v.id, v.name, v.created_at, av.app_id, a.shown_name, COALESCE(av.mount_path, d.mount_path), d.shown_name, v.description
		FROM volumes v
		LEFT JOIN app_volumes av ON av.volume_id = v.id
		LEFT JOIN apps a ON a.id = av.app_id
		LEFT JOIN databases d ON d.volume_id = v.id
		WHERE v.id = ?
	`, id))
}

// GetVolumeByName retrieves a volume by name along with its current attachment if any.
func (s *Store) GetVolumeByName(ctx context.Context, name string) (*Volume, error) {
	return s.scanVolume(s.db.QueryRowContext(ctx, `
		SELECT v.id, v.name, v.created_at, av.app_id, a.shown_name, COALESCE(av.mount_path, d.mount_path), d.shown_name, v.description
		FROM volumes v
		LEFT JOIN app_volumes av ON av.volume_id = v.id
		LEFT JOIN apps a ON a.id = av.app_id
		LEFT JOIN databases d ON d.volume_id = v.id
		WHERE v.name = ?
	`, name))
}

// ListVolumes returns all named volumes ordered by name, with attachment info if any.
func (s *Store) ListVolumes(ctx context.Context) ([]Volume, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT v.id, v.name, v.created_at, av.app_id, a.shown_name, COALESCE(av.mount_path, d.mount_path), d.shown_name, v.description
		FROM volumes v
		LEFT JOIN app_volumes av ON av.volume_id = v.id
		LEFT JOIN apps a ON a.id = av.app_id
		LEFT JOIN databases d ON d.volume_id = v.id
		ORDER BY v.name ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("listing volumes: %w", err)
	}
	defer rows.Close()

	var out []Volume
	for rows.Next() {
		v, err := s.scanVolume(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

func (s *Store) scanVolume(row rowScanner) (*Volume, error) {
	var v Volume
	var appID, appName, mountPath, dbName sql.NullString
	err := row.Scan(&v.ID, &v.Name, &v.CreatedAt, &appID, &appName, &mountPath, &dbName, &v.Description)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning volume: %w", err)
	}
	if appID.Valid {
		v.AppID = &appID.String
	}
	if appName.Valid {
		v.AppName = &appName.String
	}
	if mountPath.Valid {
		v.MountPath = &mountPath.String
	}
	if dbName.Valid {
		v.DatabaseName = &dbName.String
	}
	return &v, nil
}

// ListAppVolumes returns all volumes attached to an app ordered by mount_path.
func (s *Store) ListAppVolumes(ctx context.Context, appID string) ([]AppVolume, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT av.id, av.app_id, av.volume_id, v.name, av.mount_path, av.read_only, av.created_at, v.description
		FROM app_volumes av
		JOIN volumes v ON v.id = av.volume_id
		WHERE av.app_id = ?
		ORDER BY av.mount_path ASC
	`, appID)
	if err != nil {
		return nil, fmt.Errorf("listing app volumes: %w", err)
	}
	defer rows.Close()

	var out []AppVolume
	for rows.Next() {
		var av AppVolume
		if err := rows.Scan(&av.ID, &av.AppID, &av.VolumeID, &av.VolumeName, &av.MountPath, &av.ReadOnly, &av.CreatedAt, &av.Description); err != nil {
			return nil, fmt.Errorf("scanning app volume: %w", err)
		}
		out = append(out, av)
	}
	return out, rows.Err()
}

// AttachVolume attaches a volume to an app at mount_path.
// Enforces at most one app per volume (VOL-2) and unique mount_path per app.
func (s *Store) AttachVolume(ctx context.Context, av *AppVolume) error {
	if av.CreatedAt == "" {
		av.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var volName string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM volumes WHERE id = ?`, av.VolumeID).Scan(&volName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	if err := databaseOfVolume(ctx, tx, av.VolumeID); err != nil {
		return err
	}

	var existingAppName string
	err = tx.QueryRowContext(ctx, `
		SELECT a.shown_name
		FROM app_volumes av
		JOIN apps a ON a.id = av.app_id
		WHERE av.volume_id = ?
	`, av.VolumeID).Scan(&existingAppName)
	if err == nil {
		return fmt.Errorf("%w: %s", ErrVolumeAlreadyAttached, existingAppName)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	var dummy int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM app_volumes WHERE app_id = ? AND mount_path = ?`, av.AppID, av.MountPath).Scan(&dummy)
	if err == nil {
		return ErrMountPathInUse
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO app_volumes (id, app_id, volume_id, mount_path, read_only, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, av.ID, av.AppID, av.VolumeID, av.MountPath, av.ReadOnly, av.CreatedAt); err != nil {
		return err
	}
	av.VolumeName = volName
	return tx.Commit()
}

// DetachVolume removes the volume attachment from an app while keeping the volume on disk (VOL-3).
func (s *Store) DetachVolume(ctx context.Context, appID, volumeID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM app_volumes WHERE app_id = ? AND volume_id = ?`, appID, volumeID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteVolume deletes a volume only when no app has it attached (VOL-4) and no database uses it (DB-3).
func (s *Store) DeleteVolume(ctx context.Context, volumeID string) error {
	if err := databaseOfVolume(ctx, s.db, volumeID); err != nil {
		return err
	}
	var appName string
	err := s.db.QueryRowContext(ctx, `
		SELECT a.shown_name
		FROM app_volumes av
		JOIN apps a ON a.id = av.app_id
		WHERE av.volume_id = ?
	`, volumeID).Scan(&appName)
	if err == nil {
		return fmt.Errorf("%w: %s", ErrVolumeAttached, appName)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	res, err := s.db.ExecContext(ctx, `DELETE FROM volumes WHERE id = ?`, volumeID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
