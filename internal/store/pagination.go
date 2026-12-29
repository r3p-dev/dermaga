package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// GlobalDeployment is a deployment row enriched with app/project metadata and without log blobs.
type GlobalDeployment struct {
	Deployment
	AppName     string
	DisplayName string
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
	Live        bool // the app has a version online, or this is the panel's own address
	Panel       bool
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
			p.env_version_id, p.created_at, p.updated_at, p.color, p.network, p.network_note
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
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.AppCount, &p.DatabaseCount, &p.EnvVersionID, &p.CreatedAt, &p.UpdatedAt, &p.Color, &p.Network, &p.NetworkNote); err != nil {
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
		SELECT v.id, v.name, v.created_at, av.app_id, `+nameSQL("a", "p.name")+`, COALESCE(av.mount_path, d.mount_path), `+nameSQL("d", "p.name")+`, v.description
		FROM volumes v
		LEFT JOIN app_volumes av ON av.volume_id = v.id
		LEFT JOIN apps a ON a.id = av.app_id
		LEFT JOIN databases d ON d.volume_id = v.id
		LEFT JOIN environments e ON e.id = COALESCE(a.environment_id, d.environment_id)
		LEFT JOIN projects p ON p.id = e.project_id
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
		if err := rows.Scan(&v.ID, &v.Name, &v.CreatedAt, &appID, &appName, &mountPath, &dbName, &v.Description); err != nil {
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
		SELECT id, user_id, user_agent, ip, last_seen_at, expires_at, created_at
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
		if err := rows.Scan(&sess.ID, &sess.UserID, &sess.UserAgent, &sess.IP, &lastSeenStr, &expStr, &createdStr); err != nil {
			return nil, 0, fmt.Errorf("scanning session: %w", err)
		}
		sess.ExpiresAt, _ = time.Parse(time.RFC3339, expStr)
		sess.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		sess.LastSeenAt, _ = time.Parse(time.RFC3339, lastSeenStr)
		out = append(out, sess)
	}
	return out, total, rows.Err()
}

// Results a list of deployments can be filtered by (UI-9). ResultSkipped also covers pushes that
// deployed nothing, which exist only in Activity; ResultVersions is everything except those pushes.
const (
	ResultOnline   = "online"
	ResultFailed   = "failed"
	ResultSkipped  = "skipped"
	ResultVersions = "versions"
)

// resultStatuses is the condition on the status column that each result stands for.
var resultStatuses = map[string]string{
	ResultOnline:   `= 'active'`,
	ResultFailed:   `= 'failed'`,
	ResultSkipped:  `IN ('cancelled', 'superseded', 'skipped')`,
	ResultVersions: `<> 'skipped'`,
}

// ValidResult reports whether result is a filter value; "" means any.
func ValidResult(result string) bool {
	_, ok := resultStatuses[result]
	return ok || result == ""
}

// ListDeploymentsByAppPage returns one page of an app's deployments ordered newest first with id
// tie-breaker; total counts what matches result.
func (s *Store) ListDeploymentsByAppPage(ctx context.Context, appID, result string, limit, offset int) ([]Deployment, int, error) {
	where := `WHERE app_id = ?`
	if cond, ok := resultStatuses[result]; ok {
		where += ` AND status ` + cond
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deployments `+where, appID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting app deployments: %w", err)
	}
	deps, err := s.queryDeployments(ctx, where+` ORDER BY release_number DESC, id DESC LIMIT ? OFFSET ?`, appID, limit, offset)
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

// DeploymentFilter narrows the list of all deployments; zero values match everything.
type DeploymentFilter struct {
	ProjectID string
	Result    string    // ResultOnline, ResultFailed or ResultSkipped
	Since     time.Time // started at or after
	Search    string    // part of the change, the commit or the app's name
}

// globalDeployments is every release plus every push that deployed nothing (APP-8), which has no
// release number and no ID, says why in error_message and has the branch that was pushed.
const globalDeployments = `(
	SELECT d.id, d.app_id, d.release_number, d.status, d.trigger, d.commit_hash, d.commit_message,
		d.error_message, d.triggered_by, d.started_at, d.finished_at, '' AS pushed_to
	FROM deployments d
	UNION ALL
	SELECT '', l.app_id, 0, 'skipped', 'push', COALESCE(json_extract(l.details, '$.commit'), ''),
		COALESCE(json_extract(l.details, '$.message'), ''), COALESCE(json_extract(l.details, '$.reason'), l.description),
		COALESCE(json_extract(l.details, '$.pushed_by'), ''), l.created_at, l.created_at,
		replace(COALESCE(json_extract(l.details, '$.ref'), ''), 'refs/heads/', '')
	FROM audit_logs l
	WHERE l.event = 'push_ignored' AND l.app_id IS NOT NULL
) d
JOIN apps ON apps.id = d.app_id
JOIN environments e ON e.id = apps.environment_id
JOIN projects p ON p.id = e.project_id`

func (f DeploymentFilter) where() (string, []any) {
	cond, args := []string{"1 = 1"}, []any{}
	if f.ProjectID != "" {
		cond, args = append(cond, `p.id = ?`), append(args, f.ProjectID)
	}
	if c, ok := resultStatuses[f.Result]; ok {
		cond = append(cond, `d.status `+c)
	}
	if !f.Since.IsZero() {
		cond, args = append(cond, `julianday(d.started_at) >= julianday(?)`), append(args, f.Since.UTC().Format(time.RFC3339))
	}
	if f.Search != "" {
		// instr, not LIKE: "%" and "_" are plain characters here
		cond = append(cond, `(instr(lower(d.commit_message), lower(?)) > 0 OR instr(lower(apps.shown_name), lower(?)) > 0 OR instr(d.commit_hash, lower(?)) = 1)`)
		args = append(args, f.Search, f.Search, f.Search)
	}
	return ` WHERE ` + strings.Join(cond, ` AND `), args
}

// ListGlobalDeploymentsPage returns one page of deployments across all apps, without build and startup
// logs; total counts what matches f.
func (s *Store) ListGlobalDeploymentsPage(ctx context.Context, f DeploymentFilter, limit, offset int) ([]GlobalDeployment, int, error) {
	where, args := f.where()
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+globalDeployments+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting deployments: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.id, d.app_id, d.release_number, d.status, d.trigger, d.commit_hash, d.commit_message,
			d.error_message, d.triggered_by, d.started_at, d.finished_at,
			apps.shown_name, e.project_id, p.name, apps.source_type, COALESCE(NULLIF(d.pushed_to, ''), apps.branch), `+displayNameSQL+`
		FROM `+globalDeployments+where+`
		ORDER BY d.started_at DESC, d.id DESC
		LIMIT ? OFFSET ?
	`, append(args, limit, offset)...)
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
			&g.CommitHash, &g.CommitMessage, &g.ErrorMessage, &g.TriggeredBy, &g.StartedAt, &fin,
			&g.AppName, &g.ProjectID, &g.ProjectName, &g.SourceType, &g.Branch, &g.DisplayName,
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

// CountQueue returns how many deployments are being worked on and how many wait for their turn (DEP-5).
func (s *Store) CountQueue(ctx context.Context) (working, waiting int, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE status != 'queued'), COUNT(*) FILTER (WHERE status = 'queued')
		FROM deployments WHERE status IN ('queued', 'building', 'starting', 'probing', 'switching')`).Scan(&working, &waiting)
	return working, waiting, err
}

// The values of ?status= on the list of all addresses.
const (
	DomainWorks     = "works"
	DomainAttention = "attention"
)

// DomainFilter narrows the list of all addresses (UI-9). Traefik keeps the certificates, not this
// database, so the caller says which hosts have a good one.
type DomainFilter struct {
	ProjectID   string
	Status      string // DomainWorks, DomainAttention or "" for all
	Search      string // part of the address
	Secure      []string
	PanelDomain string // "" when the panel has no address of its own
}

// globalDomains is every app's address plus the panel's own, which has no app and no project.
const globalDomains = `(
	SELECT dom.id, dom.app_id, dom.domain, dom.is_primary, dom.redirect_to, dom.path_prefix, dom.strip_prefix,
		dom.dns_verified_at, dom.cert_requested_at, dom.cert_failed_at, dom.cert_error, dom.created_at,
		a.shown_name AS app_name, e.project_id, p.name AS project_name, a.active_release_id IS NOT NULL AS live, 0 AS panel
	FROM domains dom
	JOIN apps a ON a.id = dom.app_id
	JOIN environments e ON e.id = a.environment_id
	JOIN projects p ON p.id = e.project_id
	UNION ALL
	SELECT '', '', ?1, 0, NULL, NULL, 0, '-', NULL, NULL, '', '', '', '', '', 1, 1 WHERE ?1 != ''
) WHERE (?2 = '' OR project_id = ?2)
	AND instr(domain, lower(?3)) > 0
	AND CASE ?4 WHEN '' THEN 1
		WHEN 'works' THEN live AND dns_verified_at IS NOT NULL AND domain IN (SELECT value FROM json_each(?5))
		ELSE live AND NOT (dns_verified_at IS NOT NULL AND domain IN (SELECT value FROM json_each(?5))) END`

// ListGlobalDomainsPage returns one page of the addresses that match f, by project and app with the main
// address first and the panel's own last; total counts what matches.
func (s *Store) ListGlobalDomainsPage(ctx context.Context, f DomainFilter, limit, offset int) ([]GlobalDomain, int, error) {
	secure, err := json.Marshal(append([]string{}, f.Secure...))
	if err != nil {
		return nil, 0, err
	}
	args := []any{f.PanelDomain, f.ProjectID, f.Search, f.Status, string(secure)}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+globalDomains, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting domains: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, app_id, domain, is_primary, redirect_to, path_prefix, strip_prefix,
			dns_verified_at, cert_requested_at, cert_failed_at, cert_error, created_at,
			app_name, project_id, project_name, live, panel
		FROM `+globalDomains+`
		ORDER BY panel, project_id = '`+DefaultProjectID+`' DESC, project_name, app_name, is_primary DESC, domain, id
		LIMIT ?6 OFFSET ?7
	`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing global domains: %w", err)
	}
	defer rows.Close()

	var out []GlobalDomain
	for rows.Next() {
		var g GlobalDomain
		if err := rows.Scan(
			&g.ID, &g.AppID, &g.Domain.Domain, &g.IsPrimary, &g.RedirectTo, &g.PathPrefix, &g.StripPrefix,
			&g.DNSVerifiedAt, &g.CertRequestedAt, &g.CertFailedAt, &g.CertError, &g.CreatedAt,
			&g.AppName, &g.ProjectID, &g.ProjectName, &g.Live, &g.Panel,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning global domain: %w", err)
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
