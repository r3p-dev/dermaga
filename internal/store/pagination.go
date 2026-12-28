package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// GlobalDeployment is a deployment row enriched with app/project metadata and without log blobs.
type GlobalDeployment struct {
	Deployment
	AppName     string
	ProjectID   string
	ProjectName string
	SourceType  string
	Branch      string
}

// GlobalDomain is a domain row enriched with app/project metadata from a single SQL query.
type GlobalDomain struct {
	Domain
	AppName     string
	ProjectID   string
	ProjectName string
}

// ListProjectsPage returns one page of projects (Default first, then name, then id) and the total count.
func (s *Store) ListProjectsPage(ctx context.Context, limit, offset int) ([]Project, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting projects: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.name, p.description, COUNT(a.id) AS app_count,
			(SELECT COUNT(*) FROM databases d JOIN environments de ON de.id = d.environment_id WHERE de.project_id = p.id),
			p.env_version_id, p.created_at, p.updated_at
		FROM projects p
		LEFT JOIN environments e ON e.project_id = p.id
		LEFT JOIN apps a ON a.environment_id = e.id
		GROUP BY p.id
		ORDER BY (p.id = ?) DESC, p.name ASC, p.id ASC
		LIMIT ? OFFSET ?
	`, DefaultProjectID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing projects page: %w", err)
	}
	defer rows.Close()

	var out []Project
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.AppCount, &p.DatabaseCount, &p.EnvVersionID, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("scanning project: %w", err)
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// ListVolumesPage returns one page of volumes ordered by name, then id, and the total count.
func (s *Store) ListVolumesPage(ctx context.Context, limit, offset int) ([]Volume, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM volumes`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting volumes: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT v.id, v.name, v.created_at, av.app_id, a.name, COALESCE(av.mount_path, d.mount_path), d.name
		FROM volumes v
		LEFT JOIN app_volumes av ON av.volume_id = v.id
		LEFT JOIN apps a ON a.id = av.app_id
		LEFT JOIN databases d ON d.volume_id = v.id
		ORDER BY v.name ASC, v.id ASC
		LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing volumes page: %w", err)
	}
	defer rows.Close()

	var out []Volume
	for rows.Next() {
		var v Volume
		var appID, appName, mountPath, dbName sql.NullString
		if err := rows.Scan(&v.ID, &v.Name, &v.CreatedAt, &appID, &appName, &mountPath, &dbName); err != nil {
			return nil, 0, fmt.Errorf("scanning volume: %w", err)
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
		out = append(out, v)
	}
	return out, total, rows.Err()
}

// ListActiveSessionsPage filters out expired sessions in SQL before counting and paging.
func (s *Store) ListActiveSessionsPage(ctx context.Context, now, absCutoff time.Time, limit, offset int) ([]Session, int, error) {
	nowStr := now.UTC().Format(time.RFC3339)
	cutoffStr := absCutoff.UTC().Format(time.RFC3339)
	// Normalize SQLite timestamps via julianday so 'Z' and '+00:00' compare consistently.
	const where = `WHERE julianday(expires_at) >= julianday(?) AND julianday(created_at) >= julianday(?)`

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions `+where, nowStr, cutoffStr).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting active sessions: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, user_agent, last_seen_at, expires_at, created_at
		FROM sessions `+where+`
		ORDER BY last_seen_at DESC, created_at DESC, id ASC
		LIMIT ? OFFSET ?
	`, nowStr, cutoffStr, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing active sessions: %w", err)
	}
	defer rows.Close()

	var out []Session
	for rows.Next() {
		var sess Session
		var expStr, createdStr, lastSeenStr string
		if err := rows.Scan(&sess.ID, &sess.UserID, &sess.UserAgent, &lastSeenStr, &expStr, &createdStr); err != nil {
			return nil, 0, fmt.Errorf("scanning session: %w", err)
		}
		sess.ExpiresAt, _ = time.Parse(time.RFC3339, expStr)
		sess.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		sess.LastSeenAt, _ = time.Parse(time.RFC3339, lastSeenStr)
		out = append(out, sess)
	}
	return out, total, rows.Err()
}

// ListDeploymentsByAppPage returns one page of an app's deployments ordered newest first with id tie-breaker.
func (s *Store) ListDeploymentsByAppPage(ctx context.Context, appID string, limit, offset int) ([]Deployment, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deployments WHERE app_id = ?`, appID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting app deployments: %w", err)
	}
	deps, err := s.queryDeployments(ctx, `WHERE app_id = ? ORDER BY release_number DESC, id DESC LIMIT ? OFFSET ?`, appID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	return deps, total, nil
}

// ListJobRunsPage returns one page of a job's runs ordered newest first with id tie-breaker.
func (s *Store) ListJobRunsPage(ctx context.Context, jobID string, limit, offset int) ([]JobRun, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM job_runs WHERE job_id = ?`, jobID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting job runs: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, job_id, trigger, status, started_at, finished_at, exit_code, output
		FROM job_runs WHERE job_id = ?
		ORDER BY started_at DESC, id DESC
		LIMIT ? OFFSET ?
	`, jobID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing job runs page: %w", err)
	}
	defer rows.Close()

	var out []JobRun
	for rows.Next() {
		var r JobRun
		var fin sql.NullString
		var code sql.NullInt64
		if err := rows.Scan(&r.ID, &r.JobID, &r.Trigger, &r.Status, &r.StartedAt, &fin, &code, &r.Output); err != nil {
			return nil, 0, err
		}
		if fin.Valid {
			r.FinishedAt = &fin.String
		}
		if code.Valid {
			v := int(code.Int64)
			r.ExitCode = &v
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// ListGlobalDeploymentsPage returns one page of deployments across all apps without build/startup logs.
func (s *Store) ListGlobalDeploymentsPage(ctx context.Context, limit, offset int) ([]GlobalDeployment, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deployments`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting deployments: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.id, d.app_id, d.release_number, d.status, d.trigger, d.commit_hash, d.commit_message,
			d.error_message, d.started_at, d.finished_at,
			a.name, e.project_id, p.name, a.source_type, a.branch
		FROM deployments d
		JOIN apps a ON a.id = d.app_id
		JOIN environments e ON e.id = a.environment_id
		JOIN projects p ON p.id = e.project_id
		ORDER BY d.started_at DESC, d.id DESC
		LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing global deployments: %w", err)
	}
	defer rows.Close()

	var out []GlobalDeployment
	for rows.Next() {
		var g GlobalDeployment
		var fin sql.NullString
		if err := rows.Scan(
			&g.ID, &g.AppID, &g.ReleaseNumber, &g.Status, &g.Trigger,
			&g.CommitHash, &g.CommitMessage, &g.ErrorMessage, &g.StartedAt, &fin,
			&g.AppName, &g.ProjectID, &g.ProjectName, &g.SourceType, &g.Branch,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning global deployment: %w", err)
		}
		if fin.Valid {
			g.FinishedAt = &fin.String
		}
		out = append(out, g)
	}
	return out, total, rows.Err()
}

// ListGlobalDomainsPage returns one page of domains across all apps in a single query.
func (s *Store) ListGlobalDomainsPage(ctx context.Context, limit, offset int) ([]GlobalDomain, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM domains`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting domains: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT dom.id, dom.app_id, dom.domain, dom.is_primary, dom.redirect_to, dom.path_prefix, dom.strip_prefix,
			dom.dns_verified_at, dom.cert_requested_at, dom.cert_failed_at, dom.cert_error, dom.created_at,
			a.name, e.project_id, p.name
		FROM domains dom
		JOIN apps a ON a.id = dom.app_id
		JOIN environments e ON e.id = a.environment_id
		JOIN projects p ON p.id = e.project_id
		ORDER BY dom.domain ASC, dom.id ASC
		LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing global domains: %w", err)
	}
	defer rows.Close()

	var out []GlobalDomain
	for rows.Next() {
		var g GlobalDomain
		var isPrimary, stripPrefix int
		var redirectTo, pathPrefix, dnsVerified, certRequested, certFailed sql.NullString
		if err := rows.Scan(
			&g.ID, &g.AppID, &g.Domain.Domain, &isPrimary, &redirectTo, &pathPrefix, &stripPrefix,
			&dnsVerified, &certRequested, &certFailed, &g.CertError, &g.CreatedAt,
			&g.AppName, &g.ProjectID, &g.ProjectName,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning global domain: %w", err)
		}
		g.IsPrimary = isPrimary != 0
		g.StripPrefix = stripPrefix != 0
		if redirectTo.Valid {
			g.RedirectTo = &redirectTo.String
		}
		if pathPrefix.Valid {
			g.PathPrefix = &pathPrefix.String
		}
		if dnsVerified.Valid {
			g.DNSVerifiedAt = &dnsVerified.String
		}
		if certRequested.Valid {
			g.CertRequestedAt = &certRequested.String
		}
		if certFailed.Valid {
			g.CertFailedAt = &certFailed.String
		}
		out = append(out, g)
	}
	return out, total, rows.Err()
}

// ListAppDeploymentMeta returns lightweight metadata (no logs) for all of an app's deployments,
// ordered newest first, so rollback retention can be computed accurately across paginated views.
func (s *Store) ListAppDeploymentMeta(ctx context.Context, appID string) ([]Deployment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, app_id, release_number, status, env_version_id, image_ref
		FROM deployments
		WHERE app_id = ?
		ORDER BY release_number DESC, id DESC
	`, appID)
	if err != nil {
		return nil, fmt.Errorf("listing deployment metadata: %w", err)
	}
	defer rows.Close()

	var out []Deployment
	for rows.Next() {
		var d Deployment
		var envVer sql.NullString
		if err := rows.Scan(&d.ID, &d.AppID, &d.ReleaseNumber, &d.Status, &envVer, &d.ImageRef); err != nil {
			return nil, fmt.Errorf("scanning deployment metadata: %w", err)
		}
		if envVer.Valid {
			d.EnvVersionID = &envVer.String
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
