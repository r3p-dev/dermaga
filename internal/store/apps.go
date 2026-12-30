// Package store provides SQLite persistence for dermaga.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/name"
)

// App source types (IMG-1).
const (
	SourceTypeGitHub = "github"
	SourceTypeImage  = "image"
)

// App represents an application managed by dermaga (APP-1, APP-5, APP-6, APP-7, IMG-1).
type App struct {
	ID   string `json:"id"`
	Name string `json:"name"` // shown, and the network alias
	// UnitName is what units, containers, route files, env files and images are named after; it is the
	// first name and never changes (APP-17).
	UnitName          name.Unit `json:"unit_name"`
	Description       string    `json:"description"`   // what the part does; "" = the panel says it by kind
	DesiredState      string    `json:"desired_state"` // StateRunning or StateStopped (RUN-4)
	SourceType        string    `json:"source_type"`
	ImageRef          string    `json:"image_ref"`
	ImageDigest       string    `json:"image_digest"`
	RepoOwner         string    `json:"repo_owner"`
	RepoName          string    `json:"repo_name"`
	Branch            string    `json:"branch"`
	ContainerfilePath string    `json:"containerfile_path"`
	BuildContext      string    `json:"build_context"`
	Command           *string   `json:"command"`
	ReleaseCommand    *string   `json:"release_command"`
	Port              int       `json:"port"`
	HealthType        string    `json:"health_type"` // 'http', 'cmd', 'none'
	HealthPath        *string   `json:"health_path"`
	HealthCmd         *string   `json:"health_cmd"`
	HealthTimeoutSec  int       `json:"health_timeout_sec"`
	HealthConsecutive int       `json:"health_consecutive"`
	// HealthIntervalSec waits between two tries, HealthTryTimeoutSec ends one try; 0 = built in.
	HealthIntervalSec   int     `json:"health_interval_sec"`
	HealthTryTimeoutSec int     `json:"health_try_timeout_sec"`
	MemoryLimit         string  `json:"memory_limit"`
	CPULimit            string  `json:"cpu_limit"`
	PidsLimit           int     `json:"pids_limit"`
	ReadOnlyRoot        bool    `json:"read_only_root"`
	AddCapabilities     string  `json:"add_capabilities"`
	EnvEncrypted        string  `json:"env_encrypted"`
	BuildEnvEncrypted   string  `json:"build_env_encrypted"`
	AutoDeploy          bool    `json:"auto_deploy"`
	WatchPaths          string  `json:"watch_paths"`    // APP-8: one path.Match glob per line
	EnvVersionID        *string `json:"env_version_id"` // current env version (DEC-32)
	ActiveReleaseID     *string `json:"active_release_id"`
	EnvironmentID       string  `json:"environment_id"`
	ProjectID           string  `json:"project_id"`
	ProjectName         string  `json:"project_name"`
	ProjectColor        string
	ProjectNetwork      string // how far its project is on its way to its own network (NET-1)
	WebName             bool   // from before v0.18: while its project shares web, it answers there to its unit name
	Moved               bool   // moved to another project while stopped: its next start is a new version (PRJ-5)
	DisplayName         string // how the panel and the alerts name it (displayName)
	InternalOnly        bool   `json:"internal_only"` // NET-2: no domains, no route, recreate
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
	// Routing holds password hashes, so it never goes out with the app; it is saved only by
	// SetAppRouting, after the route is proven (APP-10).
	Routing AppRouting `json:"-"`
}

// Desired states of an app (RUN-4).
const (
	StateRunning = "running"
	StateStopped = "stopped"
)

// Stopped reports whether the user stopped the app: nothing may start it but Start (RUN-4).
func (a *App) Stopped() bool { return a.DesiredState == StateStopped }

// Header is one response header; an empty Value removes the header from responses (APP-3).
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// BasicAuthUser is one basic-auth user with the bcrypt hash of their password (APP-4).
type BasicAuthUser struct {
	Username string `json:"username"`
	Hash     string `json:"hash"`
}

// Rate limit modes of an app (APP-4).
const (
	RateLimitDefault = "default" // the server default from Settings -> Defaults
	RateLimitCustom  = "custom"
	RateLimitOff     = "off"
)

// AppRouting is an app's response headers and middleware (apps.routing, migration 0007, DEC-42, DEC-43).
type AppRouting struct {
	OwnHeaders  bool            `json:"own_headers"` // false: the server defaults
	Headers     []Header        `json:"headers"`     // the app's own list; empty = no headers at all
	Compress    bool            `json:"compress"`
	RateLimit   string          `json:"rate_limit"`
	RateAverage int             `json:"rate_average"` // requests per second, custom only
	RateBurst   int             `json:"rate_burst"`
	BasicAuth   []BasicAuthUser `json:"basic_auth"`
	IPAllowList []string        `json:"ip_allowlist"`
	MaxBodyMB   int             `json:"max_body_mb"` // 0 = no limit
}

// DefaultRouting is what an app without saved routing gets: server header defaults, compression
// on, the server rate limit.
func DefaultRouting() AppRouting {
	return AppRouting{Compress: true, RateLimit: RateLimitDefault}
}

// Domain represents a routing domain for an application (APP-2).
type Domain struct {
	ID          string  `json:"id"`
	AppID       string  `json:"app_id"`
	Domain      string  `json:"domain"`
	IsPrimary   bool    `json:"is_primary"`
	RedirectTo  *string `json:"redirect_to"`
	PathPrefix  *string `json:"path_prefix"`
	StripPrefix bool    `json:"strip_prefix"`
	CreatedAt   string  `json:"created_at"`
	// DNS gate and certificate state (migration 0006, DEC-38)
	DNSVerifiedAt   *string `json:"dns_verified_at"`
	CertRequestedAt *string `json:"cert_requested_at"`
	CertFailedAt    *string `json:"cert_failed_at"`
	CertError       string  `json:"cert_error"`
}

// Routed reports whether the domain belongs in the route: its DNS passed once and its certificate
// order has not failed since it last entered the route (DEC-38).
func (d Domain) Routed() bool {
	return d.DNSVerifiedAt != nil && d.CertFailedAt == nil
}

// Deployment represents a deployment release of an application (DEP-9).
type Deployment struct {
	ID                   string  `json:"id"`
	AppID                string  `json:"app_id"`
	ReleaseNumber        int     `json:"release_number"`
	Status               string  `json:"status"`
	Trigger              string  `json:"trigger"`
	CommitHash           string  `json:"commit_hash"`
	CommitMessage        string  `json:"commit_message"`
	EnvSnapshotEncrypted string  `json:"-"`                      // pre-0005 releases only (migration 0005)
	EnvVersionID         *string `json:"env_version_id"`         // DEC-32
	ProjectEnvVersionID  *string `json:"project_env_version_id"` // PRJ-8: records project env version used at enqueue
	EnvEncrypted         string  `json:"-"`                      // only for CreateDeploymentWithNextRelease: stored as this release's own env version (DB-6)
	RuntimeConfig        string  `json:"runtime_config"`         // JSON without secrets (DEP-4)
	SourceDeploymentID   *string `json:"source_deployment_id"`   // set on trigger=rollback
	BuildLogs            string  `json:"build_logs"`
	StartupLogs          string  `json:"startup_logs"`
	ErrorMessage         string  `json:"error_message"`
	ImageRef             string  `json:"image_ref"`
	Steps                string  `json:"-"`            // JSON of deploy.Step; "" for releases from before 0020
	TriggeredBy          string  `json:"triggered_by"` // GitHub login or panel user; "" when not known
	StartedAt            string  `json:"started_at"`
	FinishedAt           *string `json:"finished_at"`
}

// DeploymentStatusLabel maps internal deployment status values to PRD DEP-9 labels.
func DeploymentStatusLabel(status string) string {
	switch status {
	case "probing":
		return "healthy"
	case "active":
		return "live"
	case "superseded":
		return "replaced by a newer deploy"
	case "switching":
		return "Switching traffic"
	case "inactive":
		return "Previous release"
	case "rolled_back":
		return "Rolled back"
	default:
		return status
	}
}

// ActiveAppRecord encapsulates an active application with its active release and domains for reconciliation (DEP-10).
type ActiveAppRecord struct {
	App        App
	Deployment Deployment
	Domains    []Domain
}

// CreateApp inserts a new application record.
func (s *Store) CreateApp(ctx context.Context, app *App) error {
	if app.CreatedAt == "" {
		app.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if app.UpdatedAt == "" {
		app.UpdatedAt = app.CreatedAt
	}
	if app.Branch == "" {
		app.Branch = "main"
	}
	if app.ContainerfilePath == "" {
		app.ContainerfilePath = "Containerfile"
	}
	if app.BuildContext == "" {
		app.BuildContext = "."
	}
	if app.HealthTimeoutSec <= 0 {
		app.HealthTimeoutSec = 30
	}
	if app.HealthConsecutive <= 0 {
		app.HealthConsecutive = 3
	}
	if app.MemoryLimit == "" {
		app.MemoryLimit = "512m"
	}
	if app.CPULimit == "" {
		app.CPULimit = "1.0"
	}
	if app.PidsLimit <= 0 {
		app.PidsLimit = 128
	}
	if app.EnvironmentID == "" {
		app.EnvironmentID = DefaultEnvironmentID
	}
	if app.SourceType == "" {
		app.SourceType = SourceTypeGitHub
	}
	app.DesiredState = StateRunning

	query := `
		INSERT INTO apps (
			id, name, source_type, image_ref, image_digest, repo_owner, repo_name, branch,
			containerfile_path, build_context, command, release_command, port,
			health_type, health_path, health_cmd, health_timeout_sec, health_consecutive,
			memory_limit, cpu_limit, pids_limit, read_only_root, add_capabilities,
			env_encrypted, build_env_encrypted, auto_deploy, watch_paths, active_release_id,
			environment_id, created_at, updated_at, internal_only, unit_name, description,
			health_interval_sec, health_try_timeout_sec, shown_name, web_name
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	autoDeployInt := 0
	if app.AutoDeploy {
		autoDeployInt = 1
	}
	readOnlyRootInt := 0
	if app.ReadOnlyRoot {
		readOnlyRootInt = 1
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if app.UnitName == "" {
		unit, err := freeUnit(ctx, tx, app.Name, name.MaxLen)
		if err != nil {
			return err
		}
		app.UnitName = name.Unit(unit)
	}
	if _, err := tx.ExecContext(ctx, query,
		app.ID, app.UnitName, app.SourceType, app.ImageRef, app.ImageDigest, app.RepoOwner, app.RepoName, app.Branch,
		app.ContainerfilePath, app.BuildContext, app.Command, app.ReleaseCommand, app.Port,
		app.HealthType, app.HealthPath, app.HealthCmd, app.HealthTimeoutSec, app.HealthConsecutive,
		app.MemoryLimit, app.CPULimit, app.PidsLimit, readOnlyRootInt, app.AddCapabilities,
		app.EnvEncrypted, app.BuildEnvEncrypted, autoDeployInt, app.WatchPaths, app.ActiveReleaseID,
		app.EnvironmentID, app.CreatedAt, app.UpdatedAt, app.InternalOnly, app.UnitName, app.Description,
		app.HealthIntervalSec, app.HealthTryTimeoutSec, app.Name, app.WebName,
	); err != nil {
		return nameTakenErr(err)
	}
	if err := refuseTakenName(ctx, tx, app.ID); err != nil {
		return err
	}
	if err := addEnvVersion(ctx, tx, app); err != nil {
		return err
	}
	return tx.Commit()
}

func nameTakenErr(err error) error {
	if isUniqueConstraintErr(err) && strings.Contains(err.Error(), "apps.") {
		return ErrNameTaken
	}
	return err
}

// refuseTakenName returns ErrNameTaken when another part of the project answers to a name of app id, or
// the other way round. An app also answers to its unit name: that is what references hold (APP-17, NET-3).
func refuseTakenName(ctx context.Context, tx *sql.Tx, appID string) error {
	var taken int
	var env, shown, unit string
	var webName bool
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM databases d WHERE d.environment_id = me.environment_id AND d.shown_name IN (me.shown_name, me.unit_name))
		+ (SELECT COUNT(*) FROM apps a WHERE a.id != me.id AND a.environment_id = me.environment_id
			AND (a.shown_name IN (me.shown_name, me.unit_name) OR a.unit_name = me.shown_name)),
		me.environment_id, me.shown_name, me.unit_name, me.web_name
		FROM apps me WHERE me.id = ?`, appID).Scan(&taken, &env, &shown, &unit, &webName); err != nil {
		return err
	}
	if taken > 0 {
		return ErrNameTaken
	}
	if !webName {
		unit = ""
	}
	return refuseNameInWeb(ctx, tx, env, shown, unit)
}

// RenameApp changes an app's shown name and description; its unit name stays (APP-17).
func (s *Store) RenameApp(ctx context.Context, id, newName, description string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE apps SET shown_name = ?, description = ?, updated_at = ? WHERE id = ?`,
		newName, description, time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return nameTakenErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := refuseTakenName(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// UndoRename gives an app its old name back; ErrNotFound when it is no longer called newName.
func (s *Store) UndoRename(ctx context.Context, id, newName, oldName string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE apps SET shown_name = ?, updated_at = ? WHERE id = ? AND shown_name = ?`,
		oldName, time.Now().UTC().Format(time.RFC3339), id, newName)
	if err != nil {
		return nameTakenErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := refuseTakenName(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// SetAppDesiredState records whether an app should run (RUN-4).
func (s *Store) SetAppDesiredState(ctx context.Context, id, state string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE apps SET desired_state = ?, updated_at = ? WHERE id = ?`,
		state, time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const appSelectCols = `
	apps.id, apps.shown_name, apps.source_type, apps.image_ref, apps.image_digest, apps.repo_owner, apps.repo_name, apps.branch,
	apps.containerfile_path, apps.build_context, apps.command, apps.release_command, apps.port,
	apps.health_type, apps.health_path, apps.health_cmd, apps.health_timeout_sec, apps.health_consecutive,
	apps.memory_limit, apps.cpu_limit, apps.pids_limit, apps.read_only_root, apps.add_capabilities,
	apps.env_encrypted, apps.build_env_encrypted, apps.auto_deploy, apps.watch_paths, apps.env_version_id, apps.active_release_id,
	apps.environment_id, e.project_id, p.name, p.color,
	apps.created_at, apps.updated_at, apps.routing, apps.internal_only,
	apps.unit_name, apps.description, apps.desired_state,
	apps.health_interval_sec, apps.health_try_timeout_sec, p.network, apps.moved, apps.web_name,
	` + displayNameSQL + `
`

// displayNameSQL names an app the way people think of it: a project's only website has the project's
// name, another website is "web in shop". Private apps and apps without a project keep their own name,
// with the project behind it when another project has a part with that name.
// One rule for Home, the notification bell and the alerts.
const displayNameSQL = `CASE
	WHEN (apps.internal_only = 1 OR p.id = '` + DefaultProjectID + `') AND 1 = (` + partsNamedSQL + `= apps.shown_name)
		THEN apps.shown_name
	WHEN apps.internal_only = 0 AND p.id != '` + DefaultProjectID + `' AND (SELECT COUNT(*) FROM apps w JOIN environments we ON we.id = w.environment_id
		WHERE we.project_id = p.id AND w.internal_only = 0) = 1 THEN p.name
	ELSE apps.shown_name || ' in ' || p.name END`

// partsNamedSQL counts the apps and databases of the whole server with a name; the caller adds "= <name>)".
const partsNamedSQL = `SELECT COUNT(*) FROM (SELECT shown_name AS n FROM apps UNION ALL SELECT shown_name FROM databases) WHERE n `

// nameSQL is the shown name of the app or database aliased t, with its project behind it when another part
// of the server has that name too (NET-3); project is the SQL for the project's name.
func nameSQL(t, project string) string {
	return `CASE WHEN 1 >= (` + partsNamedSQL + `= ` + t + `.shown_name) THEN ` + t + `.shown_name ELSE ` + t + `.shown_name || ' in ' || ` + project + ` END`
}

const appFromJoin = ` FROM apps JOIN environments e ON e.id = apps.environment_id JOIN projects p ON p.id = e.project_id `

// GetApp retrieves an app by ID.
func (s *Store) GetApp(ctx context.Context, id string) (*App, error) {
	return s.scanApp(s.db.QueryRowContext(ctx, `SELECT `+appSelectCols+appFromJoin+`WHERE apps.id = ?`, id))
}

// NameTaken returns an ErrNameTaken when a new part of the project cannot be called n (NET-3).
func (s *Store) NameTaken(ctx context.Context, environmentID, n string) error {
	var taken int
	err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM databases WHERE environment_id = ?1 AND shown_name = ?2)
		+ (SELECT COUNT(*) FROM apps WHERE environment_id = ?1 AND (shown_name = ?2 OR unit_name = ?2))`, environmentID, n).Scan(&taken)
	if err != nil {
		return err
	}
	if taken > 0 {
		return ErrNameTaken
	}
	return refuseNameInWeb(ctx, s.db, environmentID, n, "")
}

// FreeUnit returns the name for the host resources of a new app or database called base: base itself, or
// base-2, base-3, ... when another project has it (NET-3).
func (s *Store) FreeUnit(ctx context.Context, base string, maxLen int) (string, error) {
	return freeUnit(ctx, s.db, base, maxLen)
}

func freeUnit(ctx context.Context, q execQuerier, base string, maxLen int) (string, error) {
	for i := 1; ; i++ {
		unit := base
		if i > 1 {
			end := "-" + strconv.Itoa(i)
			unit = strings.TrimRight(base[:min(len(base), maxLen-len(end))], "-") + end
		}
		var taken int
		if err := q.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM apps WHERE ?1 IN (name, unit_name) OR (?2 AND shown_name = ?1))
			+ (SELECT COUNT(*) FROM databases WHERE name = ?1 OR (?2 AND shown_name = ?1))
			+ (SELECT COUNT(*) FROM volumes WHERE ?2 AND name = ?3)`, unit, i > 1, name.DatabaseVolumeName(name.DatabaseUnit(unit))).Scan(&taken); err != nil {
			return "", err
		}
		if taken == 0 {
			return unit, nil
		}
	}
}

// GetAppByUnitName finds the app whose host resources carry unit.
func (s *Store) GetAppByUnitName(ctx context.Context, unit name.Unit) (*App, error) {
	return s.scanApp(s.db.QueryRowContext(ctx, `SELECT `+appSelectCols+appFromJoin+`WHERE apps.unit_name = ?`, unit))
}

// ListApps returns all registered applications.
func (s *Store) ListApps(ctx context.Context) ([]App, error) {
	return s.listApps(ctx, ``)
}

// ListAppsByProject returns all applications belonging to a project.
func (s *Store) ListAppsByProject(ctx context.Context, projectID string) ([]App, error) {
	return s.listApps(ctx, `WHERE e.project_id = ?`, projectID)
}

// ListAppsByRepo returns the GitHub apps built from owner/name; GitHub names are case-insensitive (APP-8).
// Image apps never match a webhook push (IMG-4).
func (s *Store) ListAppsByRepo(ctx context.Context, owner, name string) ([]App, error) {
	if owner == "" || name == "" {
		return nil, nil
	}
	return s.listApps(ctx, `WHERE apps.source_type = 'github' AND apps.repo_owner = ? COLLATE NOCASE AND apps.repo_name = ? COLLATE NOCASE`, owner, name)
}

func (s *Store) listApps(ctx context.Context, where string, args ...any) ([]App, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+appSelectCols+appFromJoin+where+` ORDER BY apps.shown_name ASC, p.name ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("querying apps: %w", err)
	}
	defer rows.Close()

	var apps []App
	for rows.Next() {
		app, err := s.scanApp(rows)
		if err != nil {
			return nil, err
		}
		apps = append(apps, *app)
	}
	return apps, rows.Err()
}

// CreateDomain inserts a new domain routing record.
func (s *Store) CreateDomain(ctx context.Context, d *Domain) error {
	return insertDomain(ctx, s.db, d)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertDomain(ctx context.Context, db execer, d *Domain) error {
	if d.CreatedAt == "" {
		d.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO domains (id, app_id, domain, is_primary, redirect_to, path_prefix, strip_prefix, created_at,
			dns_verified_at, cert_requested_at, cert_failed_at, cert_error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, d.ID, d.AppID, d.Domain, d.IsPrimary, d.RedirectTo, d.PathPrefix, d.StripPrefix, d.CreatedAt,
		d.DNSVerifiedAt, d.CertRequestedAt, d.CertFailedAt, d.CertError)
	return err
}

// ReplaceDomains makes domains the app's complete domain set in one transaction (APP-2, APP-10).
func (s *Store) ReplaceDomains(ctx context.Context, appID string, domains []Domain) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM domains WHERE app_id = ?`, appID); err != nil {
		return fmt.Errorf("removing old domains: %w", err)
	}
	for i := range domains {
		domains[i].AppID = appID
		if err := insertDomain(ctx, tx, &domains[i]); err != nil {
			return fmt.Errorf("saving domain %s: %w", domains[i].Domain, err)
		}
	}
	return tx.Commit()
}

// SetNetwork switches an app between internal only and public in one transaction (NET-2): its domains
// become exactly domains (none for internal only).
func (s *Store) SetNetwork(ctx context.Context, appID string, internalOnly bool, domains []Domain) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE apps SET internal_only = ?, updated_at = ? WHERE id = ?`,
		internalOnly, time.Now().UTC().Format(time.RFC3339), appID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM domains WHERE app_id = ?`, appID); err != nil {
		return fmt.Errorf("removing old domains: %w", err)
	}
	for i := range domains {
		domains[i].AppID = appID
		if err := insertDomain(ctx, tx, &domains[i]); err != nil {
			return fmt.Errorf("saving domain %s: %w", domains[i].Domain, err)
		}
	}
	return tx.Commit()
}

// SetDomainState stores a domain's DNS gate and certificate state (DEC-38).
func (s *Store) SetDomainState(ctx context.Context, d Domain) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE domains SET dns_verified_at = ?, cert_requested_at = ?, cert_failed_at = ?, cert_error = ?
		WHERE id = ?`, d.DNSVerifiedAt, d.CertRequestedAt, d.CertFailedAt, d.CertError, d.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DomainOwner returns the ID of the app a host belongs to, or "" when no app uses it (APP-2).
func (s *Store) DomainOwner(ctx context.Context, domain string) (string, error) {
	var appID string
	err := s.db.QueryRowContext(ctx, `SELECT app_id FROM domains WHERE domain = ?`, domain).Scan(&appID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return appID, err
}

// ListDomainsByApp retrieves all domains associated with an app.
func (s *Store) ListDomainsByApp(ctx context.Context, appID string) ([]Domain, error) {
	query := `
		SELECT id, app_id, domain, is_primary, redirect_to, path_prefix, strip_prefix, created_at,
			dns_verified_at, cert_requested_at, cert_failed_at, cert_error
		FROM domains WHERE app_id = ? ORDER BY is_primary DESC, domain ASC
	`
	rows, err := s.db.QueryContext(ctx, query, appID)
	if err != nil {
		return nil, fmt.Errorf("querying domains: %w", err)
	}
	defer rows.Close()

	var domains []Domain
	for rows.Next() {
		var d Domain
		var isPrimaryInt, stripPrefixInt int
		var createdAt sql.NullString
		if err := rows.Scan(&d.ID, &d.AppID, &d.Domain, &isPrimaryInt, &d.RedirectTo, &d.PathPrefix, &stripPrefixInt, &createdAt,
			&d.DNSVerifiedAt, &d.CertRequestedAt, &d.CertFailedAt, &d.CertError); err != nil {
			return nil, fmt.Errorf("scanning domain: %w", err)
		}
		d.IsPrimary = (isPrimaryInt == 1)
		d.StripPrefix = (stripPrefixInt == 1)
		if createdAt.Valid {
			d.CreatedAt = createdAt.String
		}
		domains = append(domains, d)
	}
	return domains, rows.Err()
}

// CreateDeployment inserts a deployment release record.
func (s *Store) CreateDeployment(ctx context.Context, dep *Deployment) error {
	if dep.StartedAt == "" {
		dep.StartedAt = time.Now().UTC().Format(time.RFC3339)
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO deployments (
			id, app_id, release_number, status, trigger,
			commit_hash, commit_message, env_version_id, project_env_version_id, runtime_config, source_deployment_id,
			build_logs, startup_logs, error_message, image_ref, started_at, finished_at, steps, triggered_by
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		dep.ID, dep.AppID, dep.ReleaseNumber, dep.Status, dep.Trigger,
		dep.CommitHash, dep.CommitMessage, dep.EnvVersionID, dep.ProjectEnvVersionID, dep.RuntimeConfig, dep.SourceDeploymentID,
		dep.BuildLogs, dep.StartupLogs, dep.ErrorMessage, dep.ImageRef, dep.StartedAt, dep.FinishedAt, dep.Steps, dep.TriggeredBy,
	)
	return err
}

// CreateDeploymentWithNextRelease atomically allocates the next sequential release number for
// dep.AppID and inserts the deployment inside a single transaction (R3).
func (s *Store) CreateDeploymentWithNextRelease(ctx context.Context, dep *Deployment) error {
	if dep.StartedAt == "" {
		dep.StartedAt = time.Now().UTC().Format(time.RFC3339)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var next int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(release_number), 0) + 1 FROM deployments WHERE app_id = ?`,
		dep.AppID,
	).Scan(&next); err != nil {
		return fmt.Errorf("computing release number: %w", err)
	}
	dep.ReleaseNumber = next

	if dep.EnvEncrypted != "" {
		id, err := insertEnvVersion(ctx, tx, dep.AppID, dep.EnvEncrypted)
		if err != nil {
			return err
		}
		dep.EnvVersionID = &id
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO deployments (
			id, app_id, release_number, status, trigger,
			commit_hash, commit_message, env_version_id, project_env_version_id, runtime_config, source_deployment_id,
			build_logs, startup_logs, error_message, image_ref, started_at, finished_at, steps, triggered_by
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		dep.ID, dep.AppID, dep.ReleaseNumber, dep.Status, dep.Trigger,
		dep.CommitHash, dep.CommitMessage, dep.EnvVersionID, dep.ProjectEnvVersionID, dep.RuntimeConfig, dep.SourceDeploymentID,
		dep.BuildLogs, dep.StartupLogs, dep.ErrorMessage, dep.ImageRef, dep.StartedAt, dep.FinishedAt, dep.Steps, dep.TriggeredBy,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// GetDeployment retrieves a deployment by ID.
func (s *Store) GetDeployment(ctx context.Context, id string) (*Deployment, error) {
	dep, err := scanDeployment(s.db.QueryRowContext(ctx, `SELECT `+deploymentCols+` FROM deployments WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("querying deployment: %w", err)
	}
	return dep, nil
}

// UpdateAppSettings saves non-environment app settings without touching env_encrypted,
// build_env_encrypted, or env_version_id.
func (s *Store) UpdateAppSettings(ctx context.Context, app *App) error {
	app.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	autoDeployInt := 0
	if app.AutoDeploy {
		autoDeployInt = 1
	}
	readOnlyRootInt := 0
	if app.ReadOnlyRoot {
		readOnlyRootInt = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE apps SET
			image_ref = ?, image_digest = ?,
			branch = ?, containerfile_path = ?, build_context = ?, command = ?, release_command = ?, port = ?,
			health_type = ?, health_path = ?, health_cmd = ?, health_timeout_sec = ?, health_consecutive = ?,
			memory_limit = ?, cpu_limit = ?, pids_limit = ?, read_only_root = ?, add_capabilities = ?,
			auto_deploy = ?, watch_paths = ?, updated_at = ?,
			health_interval_sec = ?, health_try_timeout_sec = ?
		WHERE id = ?`,
		app.ImageRef, app.ImageDigest,
		app.Branch, app.ContainerfilePath, app.BuildContext, app.Command, app.ReleaseCommand, app.Port,
		app.HealthType, app.HealthPath, app.HealthCmd, app.HealthTimeoutSec, app.HealthConsecutive,
		app.MemoryLimit, app.CPULimit, app.PidsLimit, readOnlyRootInt, app.AddCapabilities,
		autoDeployInt, app.WatchPaths, app.UpdatedAt,
		app.HealthIntervalSec, app.HealthTryTimeoutSec, app.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetAppRouting saves an app's headers and middleware (APP-3, APP-4).
func (s *Store) SetAppRouting(ctx context.Context, appID string, r AppRouting) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE apps SET routing = ?, updated_at = ? WHERE id = ?`,
		string(data), time.Now().UTC().Format(time.RFC3339), appID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteApp removes an app and cascades to domains and deployments (APP-9).
func (s *Store) DeleteApp(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM apps WHERE id = ?`, id)
	if err != nil {
		return err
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

// DomainExists checks whether a domain hostname is already assigned to any app.
func (s *Store) DomainExists(ctx context.Context, domain string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM domains WHERE domain = ?`, domain).Scan(&count)
	return count > 0, err
}

// NextReleaseNumber returns the next sequential release number for an app.
func (s *Store) NextReleaseNumber(ctx context.Context, appID string) (int, error) {
	var maxRel sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT MAX(release_number) FROM deployments WHERE app_id = ?`, appID).Scan(&maxRel)
	if err != nil {
		return 0, err
	}
	if !maxRel.Valid {
		return 1, nil
	}
	return int(maxRel.Int64) + 1, nil
}

// ListDeploymentsByApp returns deployments for an app ordered newest first (DEP-9).
func (s *Store) ListDeploymentsByApp(ctx context.Context, appID string) ([]Deployment, error) {
	return s.queryDeployments(ctx, `WHERE app_id = ? ORDER BY release_number DESC`, appID)
}

// UpdateDeploymentStatus updates status, optional error message, and finished_at for a deployment.
func (s *Store) UpdateDeploymentStatus(ctx context.Context, id, status, errorMsg string, finishedAt *string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE deployments SET status = ?, error_message = ?, finished_at = ? WHERE id = ?`,
		status, errorMsg, finishedAt, id)
	if err != nil {
		return err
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

// SetDeploymentBuildLogs stores the masked build log text for a deployment (LOG-2).
func (s *Store) SetDeploymentBuildLogs(ctx context.Context, id, buildLogs string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE deployments SET build_logs = ? WHERE id = ?`, buildLogs, id)
	return err
}

// SetDeploymentStartupLogs stores the masked, capped startup or release-command log for a failed deployment.
func (s *Store) SetDeploymentStartupLogs(ctx context.Context, id, startupLogs string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE deployments SET startup_logs = ? WHERE id = ?`, startupLogs, id)
	return err
}

// SetDeploymentSteps stores when each step of a release started and ended (deploy.Step as JSON).
func (s *Store) SetDeploymentSteps(ctx context.Context, id, steps string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE deployments SET steps = ? WHERE id = ?`, steps, id)
	return err
}

// PruneOldBuildLogs clears build_logs on deployments older than the newest keep releases for an app (DISK-2).
func (s *Store) PruneOldBuildLogs(ctx context.Context, appID string, keep int) (int64, error) {
	if keep < 1 {
		keep = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE deployments SET build_logs = ''
		WHERE app_id = ? AND build_logs != ''
		  AND id NOT IN (SELECT id FROM deployments WHERE app_id = ? ORDER BY release_number DESC LIMIT ?)`,
		appID, appID, keep)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// BuildLogsBytes returns the total byte size of stored build_logs across all deployments (DISK-3).
func (s *Store) BuildLogsBytes(ctx context.Context) (int64, error) {
	var total int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(LENGTH(CAST(build_logs AS BLOB))), 0) FROM deployments`).Scan(&total)
	return total, err
}

// SetDeploymentImageRef records the built image reference for a deployment.
func (s *Store) SetDeploymentImageRef(ctx context.Context, id, imageRef string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE deployments SET image_ref = ? WHERE id = ?`, imageRef, id)
	return err
}

// FailInFlightDeployments marks any queued or in-progress deployments as failed after a daemon
// restart and returns them, so their leftovers (image) can be cleaned up.
func (s *Store) FailInFlightDeployments(ctx context.Context, reason string) ([]Deployment, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	rows, err := s.db.QueryContext(ctx, `
		UPDATE deployments
		SET status = 'failed', error_message = ?, finished_at = ?
		WHERE status IN ('queued', 'building', 'starting', 'probing', 'switching')
		RETURNING `+deploymentCols, reason, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var deps []Deployment
	for rows.Next() {
		dep, err := scanDeployment(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning deployment: %w", err)
		}
		deps = append(deps, *dep)
	}
	return deps, rows.Err()
}

// SetActiveRelease updates the active release ID for an app.
func (s *Store) SetActiveRelease(ctx context.Context, appID, releaseID string) error {
	query := `
		UPDATE apps SET active_release_id = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
		WHERE id = ?
	`
	res, err := s.db.ExecContext(ctx, query, releaseID, appID)
	if err != nil {
		return err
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

// GetActiveApps returns all apps that currently have an active release, along with their active deployment and domains.
func (s *Store) GetActiveApps(ctx context.Context) ([]ActiveAppRecord, error) {
	apps, err := s.ListApps(ctx)
	if err != nil {
		return nil, err
	}

	var activeRecords []ActiveAppRecord
	for _, a := range apps {
		if a.ActiveReleaseID == nil || *a.ActiveReleaseID == "" {
			continue
		}

		dep, err := s.GetDeployment(ctx, *a.ActiveReleaseID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, fmt.Errorf("fetching active release for app %s: %w", a.Name, err)
		}

		domains, err := s.ListDomainsByApp(ctx, a.ID)
		if err != nil {
			return nil, fmt.Errorf("fetching domains for app %s: %w", a.Name, err)
		}

		activeRecords = append(activeRecords, ActiveAppRecord{
			App:        a,
			Deployment: *dep,
			Domains:    domains,
		})
	}

	return activeRecords, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (s *Store) scanApp(row rowScanner) (*App, error) {
	var a App
	var autoDeployInt, readOnlyRootInt int
	var createdAt, updatedAt sql.NullString
	var routing, color string
	err := row.Scan(
		&a.ID, &a.Name, &a.SourceType, &a.ImageRef, &a.ImageDigest, &a.RepoOwner, &a.RepoName, &a.Branch,
		&a.ContainerfilePath, &a.BuildContext, &a.Command, &a.ReleaseCommand, &a.Port,
		&a.HealthType, &a.HealthPath, &a.HealthCmd, &a.HealthTimeoutSec, &a.HealthConsecutive,
		&a.MemoryLimit, &a.CPULimit, &a.PidsLimit, &readOnlyRootInt, &a.AddCapabilities,
		&a.EnvEncrypted, &a.BuildEnvEncrypted, &autoDeployInt, &a.WatchPaths, &a.EnvVersionID, &a.ActiveReleaseID,
		&a.EnvironmentID, &a.ProjectID, &a.ProjectName, &color,
		&createdAt, &updatedAt, &routing, &a.InternalOnly,
		&a.UnitName, &a.Description, &a.DesiredState,
		&a.HealthIntervalSec, &a.HealthTryTimeoutSec, &a.ProjectNetwork, &a.Moved, &a.WebName, &a.DisplayName,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning app: %w", err)
	}
	a.ProjectColor = Project{ID: a.ProjectID, Name: a.ProjectName, Color: color}.EffectiveColor()
	a.Routing = DefaultRouting() // fields missing from the JSON keep their default
	if err := json.Unmarshal([]byte(routing), &a.Routing); err != nil {
		return nil, fmt.Errorf("reading routing of app %s: %w", a.Name, err)
	}
	a.AutoDeploy = (autoDeployInt == 1)
	a.ReadOnlyRoot = (readOnlyRootInt == 1)
	if createdAt.Valid {
		a.CreatedAt = createdAt.String
	}
	if updatedAt.Valid {
		a.UpdatedAt = updatedAt.String
	}
	return &a, nil
}

// ListDomainHosts returns every app domain, for server-wide checks such as certificate expiry (TLS-4).
func (s *Store) ListDomainHosts(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT domain FROM domains ORDER BY domain`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
