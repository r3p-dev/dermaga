package server

import (
	"time"
)

// LoginRequest defines credentials submitted for admin login (ADM-1).
type LoginRequest struct {
	Password string `json:"password"`
	TOTPCode string `json:"totp_code,omitempty"`
}

// LoginResponse defines the outcome of a login attempt.
type LoginResponse struct {
	Success      bool   `json:"success"`
	TOTPRequired bool   `json:"totp_required,omitempty"`
	Error        string `json:"error,omitempty"`
}

// SessionInfo provides the client's current session state.
type SessionInfo struct {
	Authenticated bool      `json:"authenticated"`
	UserID        string    `json:"user_id,omitempty"`
	ExpiresAt     time.Time `json:"expires_at,omitempty"`
	TOTPEnabled   bool      `json:"totp_enabled"`
}

// SetupTOTPInitResponse returns the one-time TOTP enrolment secret, URI, and QR SVG (ADM-4).
type SetupTOTPInitResponse struct {
	Secret     string `json:"secret"`
	OTPAuthURI string `json:"otpauth_uri"`
	QRSVG      string `json:"qr_svg"`
}

// SetupTOTPVerifyRequest verifies a 6-digit TOTP code during enrolment (ADM-4).
type SetupTOTPVerifyRequest struct {
	Code string `json:"code"`
}

// SetupStepResponse reports the outcome of a settings mutation.
type SetupStepResponse struct {
	Success  bool   `json:"success"`
	NextStep string `json:"next_step,omitempty"`
	Error    string `json:"error,omitempty"`
}

// ServerStatus provides operational status of the server and daemon (DASH-1).
type ServerStatus struct {
	Version     string    `json:"version"`
	Commit      string    `json:"commit"`
	StartedAt   time.Time `json:"started_at"`
	UptimeSec   int64     `json:"uptime_sec"`
	DatabaseOK  bool      `json:"database_ok"`
	SchemaVer   int       `json:"schema_version"`
	TotalMemory uint64    `json:"total_memory,omitempty"`
	UsedMemory  uint64    `json:"used_memory,omitempty"`
	DaemonRSS   uint64    `json:"daemon_rss,omitempty"`
	// CertificateWarnings lists certificates close to expiry that did not renew (TLS-4).
	CertificateWarnings []string `json:"certificate_warnings"`
	// Warnings lists consolidated server health, disk, certificate, and crashing-app warnings (DASH-3).
	Warnings []ServerWarning `json:"warnings"`
}

// ServerWarning is one consolidated warning on the Dashboard (DASH-3).
type ServerWarning struct {
	Category string `json:"category"` // doctor, disk, certificate, app
	Severity string `json:"severity"` // warn, fail
	Message  string `json:"message"`
	Href     string `json:"href,omitempty"`
}

// DiskCategoryInfo describes one of the five DISK-3 storage categories.
type DiskCategoryInfo struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	SizeBytes int64  `json:"size_bytes"`
	Detail    string `json:"detail,omitempty"`
}

// DiskBreakdown summarizes filesystem usage and the five DISK-3 categories.
type DiskBreakdown struct {
	TotalBytes  int64              `json:"total_bytes"`
	UsedBytes   int64              `json:"used_bytes"`
	AvailBytes  int64              `json:"avail_bytes"`
	UsedPercent int                `json:"used_percent"`
	Categories  []DiskCategoryInfo `json:"categories"`
}

// DiskCleanupResponse returns before/after bytes from POST /api/system/cleanup.
type DiskCleanupResponse struct {
	BeforeUsedBytes int64 `json:"before_used_bytes"`
	AfterUsedBytes  int64 `json:"after_used_bytes"`
	FreedBytes      int64 `json:"freed_bytes"`
}

// SystemInfoResponse returns host metrics, versions, and disk breakdown for /server (DASH-1, DISK-3).
type SystemInfoResponse struct {
	System                 string        `json:"system"`
	TraefikVersion         string        `json:"traefik_version"`
	Address                string        `json:"address"`
	CPUPercent             int           `json:"cpu_percent"`
	Version                string        `json:"version"`
	Commit                 string        `json:"commit"`
	SchemaVer              int           `json:"schema_version"`
	PodmanVersion          string        `json:"podman_version"`
	TraefikStatus          string        `json:"traefik_status"`
	HostUptimeSec          int64         `json:"host_uptime_sec"`
	CPUCores               int           `json:"cpu_cores"`
	Load1m                 string        `json:"load_1m"`
	Load5m                 string        `json:"load_5m"`
	Load15m                string        `json:"load_15m"`
	MemTotalBytes          int64         `json:"mem_total_bytes"`
	MemAvailableBytes      int64         `json:"mem_available_bytes"`
	SwapTotalBytes         int64         `json:"swap_total_bytes"`
	SwapUsedBytes          int64         `json:"swap_used_bytes"`
	PendingSecurityUpdates int           `json:"pending_security_updates"`
	RebootRequired         bool          `json:"reboot_required"`
	Disk                   DiskBreakdown `json:"disk"`
}

// DoctorCheckResult is one check in Settings -> Health (DOC-1, DOC-2).
type DoctorCheckResult struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// HealthChecksResponse is returned by GET /api/settings/health (DOC-1, DOC-2).
type HealthChecksResponse struct {
	Checks    []DoctorCheckResult `json:"checks"`
	HasFailed bool                `json:"has_failed"`
	CheckedAt string              `json:"checked_at"`
}

// AuditLogEntry is the API representation of an audit event (AUD-2).
type AuditLogEntry struct {
	ID         int64   `json:"id"`
	Event      string  `json:"event"`
	Icon       string  `json:"icon"`
	Title      string  `json:"title"`
	Note       string  `json:"note"`
	Who        string  `json:"who"`   // you, github, dermaga, someone
	Where      string  `json:"where"` // "web in shop", "shop" or "Server"
	AppID      *string `json:"app_id,omitempty"`
	DatabaseID *string `json:"database_id,omitempty"`
	CreatedAt  string  `json:"created_at"`
}

// AuditLogsResponse contains a page of audit logs.
type AuditLogsResponse struct {
	Logs      []AuditLogEntry `json:"logs"`
	Total     int             `json:"total"`
	Limit     int             `json:"limit"`
	Offset    int             `json:"offset"`
	FileLimit int             `json:"file_limit"` // the most rows "Download as a table" holds
}

// RecoveryRequest is sent over the local daemon.sock for CLI commands (SRV-2).
type RecoveryRequest struct {
	Action     string `json:"action"` // "set-password", "totp-disable", "status", "wake-traefik-pull", "job-run", "backup-run"
	Password   string `json:"password,omitempty"`
	JobID      string `json:"job_id,omitempty"`      // job-run: a job's timer is due (JOB-6)
	DatabaseID string `json:"database_id,omitempty"` // backup-run: a database's backup timer is due
}

// RecoveryResponse is returned over daemon.sock.
type RecoveryResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// ActiveSessionEntry describes an active admin session (ADM-5).
type ActiveSessionEntry struct {
	ID         string    `json:"id"`
	UserAgent  string    `json:"user_agent"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Current    bool      `json:"current"`
}

// ActiveSessionsResponse lists active sessions (ADM-5, UI-9).
type ActiveSessionsResponse struct {
	Sessions []ActiveSessionEntry `json:"sessions"`
	Total    int                  `json:"total"`
	Limit    int                  `json:"limit"`
	Offset   int                  `json:"offset"`
}

// AccessSettingsResponse provides SSH tunnel and laptop setup instructions (LAP-3).
type AccessSettingsResponse struct {
	Address       string `json:"address"`
	Port          int    `json:"port"`
	LaptopCommand string `json:"laptop_command"`
	DirectSSH     string `json:"direct_ssh"`
	PanelURL      string `json:"panel_url"`
	WindowsHint   string `json:"windows_hint"`
	MobileHint    string `json:"mobile_hint"`
}

// ChangePasswordRequest updates the admin password after re-authentication (ADM-4, SEC-10).
type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
	TOTPCode        string `json:"totp_code,omitempty"`
}

// SettingsTOTPInitRequest requires current password before generating a new TOTP secret (SEC-10).
type SettingsTOTPInitRequest struct {
	CurrentPassword string `json:"current_password"` // not needed within 10 minutes of signing in (ADM-4)
}

// SettingsTOTPDisableRequest requires both current password and current TOTP code (ADM-4, SEC-10).
type SettingsTOTPDisableRequest struct {
	CurrentPassword string `json:"current_password"`
	TOTPCode        string `json:"totp_code"`
}

// HookDomainDNSInfo mirrors access.DNSCheckResult for tygo generation (SETUP-2).
type HookDomainDNSInfo struct {
	Domain       string   `json:"domain"`
	ServerIP     string   `json:"server_ip"`
	ARecords     []string `json:"a_records"`
	AAAARecords  []string `json:"aaaa_records"`
	AMatches     bool     `json:"a_matches"`
	AAAAMismatch bool     `json:"aaaa_mismatch"`
	Warning      string   `json:"warning,omitempty"`
}

// PanelSettingsResponse is Settings → Panel (INST-13, GHA-9).
type PanelSettingsResponse struct {
	PanelDomain string `json:"panel_domain"`
	// Suggested: the hook domain of a server set up before the panel had a domain (GHA-9).
	Suggested string             `json:"suggested,omitempty"`
	ServerIP  string             `json:"server_ip"`
	DNSCheck  *HookDomainDNSInfo `json:"dns_check,omitempty"`
	// Certificate of the panel domain: active, or requesting until Traefik has one.
	Certificate *CertificateInfo `json:"certificate,omitempty"`
	// WebhookURL is where GitHub sends pushes now; empty without a GitHub App.
	WebhookURL string `json:"webhook_url,omitempty"`
	// OnPanelDomain: this page was opened on the panel domain, not through the tunnel.
	OnPanelDomain bool `json:"on_panel_domain"`
}

// PanelSettingsRequest sets the panel domain (INST-13).
type PanelSettingsRequest struct {
	Domain string `json:"domain"`
}

// GitHubAppInfo summarizes the connected GitHub App metadata (GHA-6).
type GitHubAppInfo struct {
	ID         int64  `json:"id"`
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	HTMLURL    string `json:"html_url"`
	InstallURL string `json:"install_url"`
}

// GitHubInstallationInfo represents a GitHub App installation for UI display (GHA-6, GHA-7).
type GitHubInstallationInfo struct {
	ID                  int64   `json:"id"`
	AccountLogin        string  `json:"account_login"`
	AccountType         string  `json:"account_type"`
	RepositorySelection string  `json:"repository_selection"`
	SuspendedAt         *string `json:"suspended_at,omitempty"`
	HTMLURL             string  `json:"html_url"`
}

// GitHubRepositoryInfo represents a repository visible to the GitHub App (GHA-6).
type GitHubRepositoryInfo struct {
	ID             int64  `json:"id"`
	InstallationID int64  `json:"installation_id"`
	FullName       string `json:"full_name"`
	Owner          string `json:"owner"`
	Name           string `json:"name"`
	Private        bool   `json:"private"`
	DefaultBranch  string `json:"default_branch"`
	HTMLURL        string `json:"html_url"`
	PushedAt       string `json:"pushed_at,omitempty"`
	// UsedBy are the apps that are built from it.
	UsedBy []GitHubRepositoryUse `json:"used_by"`
}

// GitHubRepositoryUse is an app built from a repository, and the branch it follows.
type GitHubRepositoryUse struct {
	AppID   string `json:"app_id"`
	App     string `json:"app"`
	Project string `json:"project"`
	Branch  string `json:"branch"`
}

// GitHubDeliveryInfo summarizes the most recent webhook delivery (GHA-8).
type GitHubDeliveryInfo struct {
	DeliveryID         string `json:"delivery_id"`
	Event              string `json:"event"`
	Action             string `json:"action"`
	RepositoryFullName string `json:"repository_full_name"`
	Status             string `json:"status"`
	ReceivedAt         string `json:"received_at"`
}

// GitHubStatusResponse returns the current GitHub App connection state, installations, and repos (GHA-6, GHA-8).
type GitHubStatusResponse struct {
	Connected     bool                     `json:"connected"`
	HookDomain    string                   `json:"hook_domain"`
	App           *GitHubAppInfo           `json:"app,omitempty"`
	Installations []GitHubInstallationInfo `json:"installations"`
	Repositories  []GitHubRepositoryInfo   `json:"repositories"`
	LastDelivery  *GitHubDeliveryInfo      `json:"last_delivery,omitempty"`
	// LastIgnoredPush is the newest push that deployed nothing for an app, with the reason (APP-8).
	LastIgnoredPush *GitHubIgnoredPushInfo `json:"last_ignored_push,omitempty"`
	PanelDomain     string                 `json:"panel_domain"`
	// OnPanelDomain: Connect GitHub works only there, GitHub sends the browser back to it (GHA-9).
	OnPanelDomain bool   `json:"on_panel_domain"`
	WebhookURL    string `json:"webhook_url,omitempty"`
	// URLNotice: the App still has another origin's URLs, which GitHub's API cannot change (GHA-9).
	URLNotice *GitHubURLNotice `json:"url_notice,omitempty"`
}

// GitHubURLNotice gives the exact URLs to paste on the App's settings page on GitHub (GHA-9).
type GitHubURLNotice struct {
	SettingsURL string `json:"settings_url"`
	HomepageURL string `json:"homepage_url"`
	CallbackURL string `json:"callback_url"`
	SetupURL    string `json:"setup_url"`
}

// GitHubIgnoredPushInfo is an Activity entry for a push that deployed nothing (APP-8).
type GitHubIgnoredPushInfo struct {
	Description string `json:"description"`
	CreatedAt   string `json:"created_at"`
	Count       int    `json:"count,omitempty"`
	Repo        string `json:"repo,omitempty"`
	Branch      string `json:"branch,omitempty"`
	Follows     string `json:"follows,omitempty"` // the app's branch, when that is the reason
	Reason      string `json:"reason,omitempty"`
}

// GitHubManifestStartResponse returns the GitHub form action URL and manifest JSON (GHA-1).
type GitHubManifestStartResponse struct {
	ActionURL    string `json:"action_url"`
	ManifestJSON string `json:"manifest_json"`
}

// GitHubCallbackRequest exchanges the temporary manifest code with CSRF state verification (GHA-1).
type GitHubCallbackRequest struct {
	Code  string `json:"code"`
	State string `json:"state"`
}

// GitHubCallbackResponse returns the connected App metadata and installation URL (GHA-1, GHA-3).
type GitHubCallbackResponse struct {
	Success    bool           `json:"success"`
	App        *GitHubAppInfo `json:"app,omitempty"`
	InstallURL string         `json:"install_url,omitempty"`
	Error      string         `json:"error,omitempty"`
}

// GitHubDisconnectRequest requires typed confirmation to disconnect GitHub (GHA-6).
type GitHubDisconnectRequest struct {
	Confirm string `json:"confirm"`
}

// GitHubDisconnectResponse confirms disconnection and provides GitHub App deletion guidance (GHA-6).
type GitHubDisconnectResponse struct {
	Success      bool   `json:"success"`
	DeleteAppURL string `json:"delete_app_url,omitempty"`
	Error        string `json:"error,omitempty"`
}

// RepoBranchesResponse lists branches for a GitHub repository (WIZ-2).
type RepoBranchesResponse struct {
	Branches []string `json:"branches"`
}

// RepoContainerfileCandidate describes a detected Containerfile/Dockerfile (WIZ-3).
type RepoContainerfileCandidate struct {
	Path         string `json:"path"`
	BuildContext string `json:"build_context"`
	ExposedPort  int    `json:"exposed_port"`
}

// RepoInspectResponse returns Containerfile detection and submodule/LFS warnings (WIZ-3).
type RepoInspectResponse struct {
	Branch           string                       `json:"branch"`
	HasContainerfile bool                         `json:"has_containerfile"`
	Containerfile    string                       `json:"containerfile"`
	BuildContext     string                       `json:"build_context"`
	SuggestedPort    int                          `json:"suggested_port"`
	Candidates       []RepoContainerfileCandidate `json:"candidates"`
	HasSubmodules    bool                         `json:"has_submodules"`
	HasLFS           bool                         `json:"has_lfs"`
	TreeTruncated    bool                         `json:"tree_truncated"`
}

// DomainCheckRequest checks DNS resolution for a domain in the wizard (WIZ-4).
type DomainCheckRequest struct {
	Domain string `json:"domain"`
}

// DomainCheckResponse reports DNS check status and expected record (WIZ-4).
type DomainCheckResponse struct {
	Domain     string   `json:"domain"`
	Matches    bool     `json:"matches"`
	ExpectedIP string   `json:"expected_ip"`
	ResolvedIP []string `json:"resolved_ips,omitempty"`
	Message    string   `json:"message"`
}

// EnvVarInput represents an environment variable submitted by the panel (APP-1).
type EnvVarInput struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	KeepValue bool   `json:"keep_value,omitempty"`
	Runtime   bool   `json:"runtime"`
	BuildTime bool   `json:"build_time"`
	// Reference makes the value a field of another service in the same project, resolved at each deploy
	// (APP-13); Value is then empty and the variable applies at runtime only.
	Reference *EnvReferenceInput `json:"reference,omitempty"`
}

// EnvReferenceInput names a field of another service (APP-13): a database's host, port, user, password,
// database or url, or an app's address, host or port.
type EnvReferenceInput struct {
	TargetKind string `json:"target_kind"` // database, app
	TargetID   string `json:"target_id"`
	Field      string `json:"field"`
}

// EnvReferenceView is a stored reference; TargetName is "" when the target no longer exists.
type EnvReferenceView struct {
	TargetKind string `json:"target_kind"`
	TargetID   string `json:"target_id"`
	TargetName string `json:"target_name"`
	Field      string `json:"field"`
}

// ReferenceTarget is a service another app's variables can refer to (Insert reference, APP-13).
type ReferenceTarget struct {
	TargetKind string   `json:"target_kind"`
	TargetID   string   `json:"target_id"`
	Name       string   `json:"name"`
	Port       int      `json:"port"`
	Fields     []string `json:"fields"`
	// Problem says why an app cannot be referred to (no internal address, NET-3); Fields is then empty.
	Problem string `json:"problem,omitempty"`
}

// ReferenceOptionsResponse lists the services in the app's project, other than itself (APP-13).
type ReferenceOptionsResponse struct {
	Targets []ReferenceTarget `json:"targets"`
}

// EnvVarMetadata describes a stored environment variable without exposing its secret value (UI-5).
type EnvVarMetadata struct {
	Key        string            `json:"key"`
	Runtime    bool              `json:"runtime"`
	BuildTime  bool              `json:"build_time"`
	Reference  *EnvReferenceView `json:"reference,omitempty"` // APP-13
	Source     string            `json:"source,omitempty"`    // "app", "project", or "reference"
	SourceName string            `json:"source_name,omitempty"`
	Overridden bool              `json:"overridden,omitempty"`
}

// AffectedAppInfo identifies an app impacted by a project variable change (PRJ-7..PRJ-9).
type AffectedAppInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ProjectEnvVarView describes a project shared variable without exposing its secret value.
type ProjectEnvVarView struct {
	Key          string   `json:"key"`
	Runtime      bool     `json:"runtime"`
	BuildTime    bool     `json:"build_time"`
	SharedWith   []string `json:"shared_with"`
	OverriddenBy []string `json:"overridden_by"`
}

// ProjectEnvResponse is returned by GET /api/projects/{id}/env.
type ProjectEnvResponse struct {
	Version      int                 `json:"version"`
	UpdatedAt    string              `json:"updated_at"`
	Variables    []ProjectEnvVarView `json:"variables"`
	AffectedApps []AffectedAppInfo   `json:"affected_apps"`
}

// ProjectEnvVarInput represents a project variable submitted by the panel.
type ProjectEnvVarInput struct {
	Key       string `json:"key"`
	Value     string `json:"value,omitempty"`
	KeepValue bool   `json:"keep_value,omitempty"`
	Runtime   bool   `json:"runtime"`
	BuildTime bool   `json:"build_time"`
}

// UpdateProjectEnvRequest saves project variables (PUT /api/projects/{id}/env).
type UpdateProjectEnvRequest struct {
	Version   int                  `json:"version"`
	Mode      string               `json:"mode"` // "replace" or "merge"
	Variables []ProjectEnvVarInput `json:"variables"`
}

// UpdateProjectEnvResponse is returned by PUT /api/projects/{id}/env and DELETE /api/projects/{id}/env/{key}.
type UpdateProjectEnvResponse struct {
	Version      int                 `json:"version"`
	UpdatedAt    string              `json:"updated_at"`
	Variables    []ProjectEnvVarView `json:"variables"`
	AffectedApps []AffectedAppInfo   `json:"affected_apps"`
}

// EnvCopyRequest requests a single secret value for clipboard copy (AUD-1: event secret_copy).
type EnvCopyRequest struct {
	Key   string `json:"key"`
	Scope string `json:"scope"` // "runtime" or "build_time"
}

// EnvCopyResponse returns the copied secret value without ever logging it.
type EnvCopyResponse struct {
	Key   string `json:"key"`
	Scope string `json:"scope"`
	Value string `json:"value"`
}

// DatabaseCopyRequest requests a database credential field for clipboard copy.
type DatabaseCopyRequest struct {
	Field string `json:"field"` // "password" or "url"
}

// DatabaseCopyResponse returns the copied database credential value.
type DatabaseCopyResponse struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// DatabaseEnvCopyRequest requests a database extra runtime variable for clipboard copy.
type DatabaseEnvCopyRequest struct {
	Key string `json:"key"`
}

// DatabaseEnvCopyResponse returns the copied database extra runtime variable value.
type DatabaseEnvCopyResponse struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// EnvExampleEntry is one key/value parsed from a repository's .env.example file (APP-15).
type EnvExampleEntry struct {
	Key        string `json:"key"`
	Value      string `json:"value"`
	AlreadySet bool   `json:"already_set"`
}

// EnvExampleLineIssue reports a skipped or invalid line in .env.example without echoing secrets.
type EnvExampleLineIssue struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// EnvExampleResponse is returned by GET /api/github/repos/{owner}/{repo}/env-example and GET /api/apps/{id}/env-example.
type EnvExampleResponse struct {
	Found   bool                  `json:"found"`
	Path    string                `json:"path"`
	Entries []EnvExampleEntry     `json:"entries"`
	Skipped []EnvExampleLineIssue `json:"skipped"`
	Invalid []EnvExampleLineIssue `json:"invalid"`
}

// MoveAppResponse reports the new project and the project variable names lost/gained on next deploy.
type MoveAppResponse struct {
	Status            string   `json:"status"`
	ProjectID         string   `json:"project_id"`
	ProjectName       string   `json:"project_name"`
	ProjectVarsLost   []string `json:"project_vars_lost"`
	ProjectVarsGained []string `json:"project_vars_gained"`
	ConnectionsLost   string   `json:"connections_lost"` // "db and search"; "" for none (NET-1)
	// Deployment is the fresh copy in the new project; absent for an app that is stopped or was never online.
	Deployment *DeploymentInfo `json:"deployment,omitempty"`
}

// CreateAppRequest creates a new app and triggers its first deployment (WIZ-1–WIZ-6, IMG-1).
type CreateAppRequest struct {
	Name                string        `json:"name"`
	ProjectID           string        `json:"project_id,omitempty"`
	SourceType          string        `json:"source_type,omitempty"` // "github" (default) or "image"
	ImageRef            string        `json:"image_ref,omitempty"`
	ImageDigest         string        `json:"image_digest,omitempty"`
	RepoFullName        string        `json:"repo_full_name"`
	Branch              string        `json:"branch"`
	ContainerfilePath   string        `json:"containerfile_path"`
	BuildContext        string        `json:"build_context"`
	Port                int           `json:"port"`
	HealthType          string        `json:"health_type"`
	HealthPath          string        `json:"health_path"`
	HealthCmd           string        `json:"health_cmd"`
	HealthTimeoutSec    int           `json:"health_timeout_sec"`
	HealthConsecutive   int           `json:"health_consecutive"`
	HealthIntervalSec   int           `json:"health_interval_sec,omitempty"` // 0 in a request = unchanged
	HealthTryTimeoutSec int           `json:"health_try_timeout_sec,omitempty"`
	Domain              string        `json:"domain"`
	Env                 []EnvVarInput `json:"env"`
	InternalOnly        bool          `json:"internal_only,omitempty"`   // NET-2: no domain
	Command             string        `json:"command,omitempty"`         // APP-12: "" = the image's default
	ReleaseCommand      string        `json:"release_command,omitempty"` // optional one-off command run before switch/stop
	SkipDeploy          bool          `json:"skip_deploy,omitempty"`     // create without starting the first deploy
	Description         string        `json:"description,omitempty"`     // what it does (APP-17)
}

// UpdateAppSettingsRequest updates mutable app settings (APP-5, APP-6, APP-7, IMG-3).
type UpdateAppSettingsRequest struct {
	ImageRef            string   `json:"image_ref,omitempty"`
	ImageDigest         string   `json:"image_digest,omitempty"`
	Branch              string   `json:"branch"`
	ContainerfilePath   string   `json:"containerfile_path"`
	BuildContext        string   `json:"build_context"`
	Port                int      `json:"port"`
	HealthType          string   `json:"health_type"`
	HealthPath          string   `json:"health_path"`
	HealthCmd           string   `json:"health_cmd"`
	HealthTimeoutSec    int      `json:"health_timeout_sec"`
	HealthConsecutive   int      `json:"health_consecutive"`
	HealthIntervalSec   int      `json:"health_interval_sec,omitempty"` // 0 in a request = unchanged
	HealthTryTimeoutSec int      `json:"health_try_timeout_sec,omitempty"`
	MemoryLimit         string   `json:"memory_limit"`
	CPULimit            string   `json:"cpu_limit"`
	PidsLimit           int      `json:"pids_limit"`
	ReadOnlyRoot        bool     `json:"read_only_root"`
	AddCapabilities     []string `json:"add_capabilities"`
	AutoDeploy          *bool    `json:"auto_deploy,omitempty"`     // APP-8; omitted = unchanged
	WatchPaths          *string  `json:"watch_paths,omitempty"`     // APP-8; omitted = unchanged
	Command             *string  `json:"command,omitempty"`         // APP-12; omitted = unchanged, "" = the image's default
	ReleaseCommand      *string  `json:"release_command,omitempty"` // omitted = unchanged, "" = none
}

// UpdateNetworkRequest switches an app between public and internal only (NET-2). Going internal needs the
// app's name typed; going public needs its domains (APP-2).
type UpdateNetworkRequest struct {
	InternalOnly bool          `json:"internal_only"`
	ConfirmName  string        `json:"confirm_name,omitempty"`
	Domains      []DomainInput `json:"domains,omitempty"`
}

// UpdateAppEnvRequest replaces an app's environment variables (APP-1).
type UpdateAppEnvRequest struct {
	Version *int          `json:"version,omitempty"`
	Mode    string        `json:"mode,omitempty"` // "replace" (default) or "merge"
	Env     []EnvVarInput `json:"env"`
}

// DeleteAppRequest requires typed confirmation of the app name (APP-9, UI-6, VOL-6).
type DeleteAppRequest struct {
	ConfirmName   string `json:"confirm_name"`
	DeleteVolumes bool   `json:"delete_volumes,omitempty"`
}

// DeploymentInfo is the API representation of a deployment (DEP-9).
type DeploymentInfo struct {
	ID            string  `json:"id"`
	AppID         string  `json:"app_id"`
	ReleaseNumber int     `json:"release_number"`
	Status        string  `json:"status"`
	StatusLabel   string  `json:"status_label"`
	Trigger       string  `json:"trigger"`
	CommitHash    string  `json:"commit_hash"`
	CommitMessage string  `json:"commit_message"`
	BuildLogs     string  `json:"build_logs,omitempty"`
	StartupLogs   string  `json:"startup_logs,omitempty"` // masked, capped log from failed start or failed release command
	ErrorMessage  string  `json:"error_message,omitempty"`
	StartedAt     string  `json:"started_at"`
	FinishedAt    *string `json:"finished_at,omitempty"`
	// RollbackEligible: one of the last 5 releases that were live, with its image and env kept (DEP-4).
	RollbackEligible bool   `json:"rollback_eligible"`
	TriggeredBy      string `json:"triggered_by,omitempty"` // GitHub login or panel user; "" for older versions
	// Steps is set on one deployment's own page and in an app's detail.
	Steps []DeploymentStep `json:"steps,omitempty"`
}

// DeploymentStep is one step of a version: code, build, prepare, test, live or tidy.
type DeploymentStep struct {
	Key       string `json:"key"`
	State     string `json:"state"`                // waiting, running, done, stopped, not_reached
	StartedAt string `json:"started_at,omitempty"` // "" for versions from before steps were stored
	EndedAt   string `json:"ended_at,omitempty"`
	Try       int    `json:"try,omitempty"`   // test: which health check runs
	Tries     int    `json:"tries,omitempty"` // test: how many fit in the timeout
}

// RenameAppRequest changes an app's name and what it does (APP-17).
type RenameAppRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// RenameAppResponse has a deployment when the running app gets a fresh copy under the new name.
type RenameAppResponse struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Deployment  *DeploymentInfo `json:"deployment,omitempty"`
}

// UpdateVolumeRequest changes what a kept folder is said to hold.
type UpdateVolumeRequest struct {
	Description string `json:"description"`
}

// AppRuntimeInfo describes the live runtime state of an app's active release (RUN-1, RUN-2, DASH-2).
type AppRuntimeInfo struct {
	State         string   `json:"state"`
	UptimeSec     int64    `json:"uptime_sec"`
	RestartCount  int      `json:"restart_count"`
	CPUPercent    string   `json:"cpu_percent,omitempty"`
	MemoryUsage   string   `json:"memory_usage,omitempty"`
	MemoryPercent string   `json:"memory_percent,omitempty"`
	DownReason    string   `json:"down_reason,omitempty"`
	LogTail       []string `json:"log_tail,omitempty"`
	GaveUp        bool     `json:"gave_up"`          // systemd stopped restarting it
	Crashes       int      `json:"crashes"`          // during a crash loop, from the server's journal
	CrashWindow   int64    `json:"crash_window_sec"` // seconds between the first and last of them
}

// AppSummary is returned by GET /api/apps.
type AppSummary struct {
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	DisplayName       string          `json:"display_name"` // the project of its only website, else "web in shop"
	ProjectID         string          `json:"project_id"`
	ProjectName       string          `json:"project_name"`
	SourceType        string          `json:"source_type"`
	ImageRef          string          `json:"image_ref,omitempty"`
	ImageDigest       string          `json:"image_digest,omitempty"`
	VolumeCount       int             `json:"volume_count"`
	RepoFullName      string          `json:"repo_full_name"`
	Branch            string          `json:"branch"`
	PrimaryDomain     string          `json:"primary_domain"`
	InternalOnly      bool            `json:"internal_only"`
	Port              int             `json:"port"`
	HealthType        string          `json:"health_type"`
	LiveReleaseNumber *int            `json:"live_release_number,omitempty"`
	Runtime           *AppRuntimeInfo `json:"runtime,omitempty"`
	LastDeployment    *DeploymentInfo `json:"last_deployment,omitempty"`
	Description       string          `json:"description"`   // what it does (APP-17)
	DesiredState      string          `json:"desired_state"` // running, stopped (RUN-4)
	ProjectColor      string          `json:"project_color"`
	Picture           string          `json:"picture"` // address in the panel of the website's own picture; "" = the coloured tile
	CreatedAt         string          `json:"created_at"`
}

// AppsListResponse lists all apps.
type AppsListResponse struct {
	Apps []AppSummary `json:"apps"`
}

// AppDetailResponse returns full app configuration, env metadata, and deployments.
type AppDetailResponse struct {
	ID                  string           `json:"id"`
	Name                string           `json:"name"`
	DisplayName         string           `json:"display_name"`
	ProjectID           string           `json:"project_id"`
	ProjectName         string           `json:"project_name"`
	SourceType          string           `json:"source_type"`
	ImageRef            string           `json:"image_ref,omitempty"`
	ImageDigest         string           `json:"image_digest,omitempty"`
	VolumeCount         int              `json:"volume_count"`
	RepoFullName        string           `json:"repo_full_name"`
	Branch              string           `json:"branch"`
	ContainerfilePath   string           `json:"containerfile_path"`
	BuildContext        string           `json:"build_context"`
	Port                int              `json:"port"`
	HealthType          string           `json:"health_type"`
	HealthPath          string           `json:"health_path"`
	HealthCmd           string           `json:"health_cmd"`
	HealthTimeoutSec    int              `json:"health_timeout_sec"`
	HealthConsecutive   int              `json:"health_consecutive"`
	HealthIntervalSec   int              `json:"health_interval_sec"`
	HealthTryTimeoutSec int              `json:"health_try_timeout_sec"`
	MemoryLimit         string           `json:"memory_limit"`
	CPULimit            string           `json:"cpu_limit"`
	PidsLimit           int              `json:"pids_limit"`
	ReadOnlyRoot        bool             `json:"read_only_root"`
	AddCapabilities     []string         `json:"add_capabilities"`
	AutoDeploy          bool             `json:"auto_deploy"`
	WatchPaths          string           `json:"watch_paths"`
	PrimaryDomain       string           `json:"primary_domain"`
	InternalOnly        bool             `json:"internal_only"`
	Command             string           `json:"command"`          // APP-12: "" = the image's default
	ReleaseCommand      string           `json:"release_command"`  // "" = none
	InternalAddress     string           `json:"internal_address"` // NET-1: http://<name>:<port>; "" when the name collides
	AliasProblem        string           `json:"alias_problem,omitempty"`
	ActiveReleaseID     *string          `json:"active_release_id,omitempty"`
	Runtime             *AppRuntimeInfo  `json:"runtime,omitempty"`
	EnvVersion          int              `json:"env_version"`
	Env                 []EnvVarMetadata `json:"env"`
	Deployments         []DeploymentInfo `json:"deployments"`
	Description         string           `json:"description"`   // what it does (APP-17)
	DesiredState        string           `json:"desired_state"` // running, stopped (RUN-4)
	ProjectColor        string           `json:"project_color"`
	Picture             string           `json:"picture"`
	CreatedAt           string           `json:"created_at"`
	UpdatedAt           string           `json:"updated_at"`
}

// CreateAppResponse returns the created app and its initial deployment (omitted when skip_deploy is set).
type CreateAppResponse struct {
	App        AppSummary      `json:"app"`
	Deployment *DeploymentInfo `json:"deployment,omitempty"`
}

// CertificateInfo is a host's certificate status (TLS-3, TLS-5).
type CertificateInfo struct {
	Status       string `json:"status"` // active, waiting_dns, requesting, failed
	ExpiresAt    string `json:"expires_at,omitempty"`
	ExpiringSoon bool   `json:"expiring_soon"`
	Reason       string `json:"reason,omitempty"`        // failed: what happened, in plain words
	Fix          string `json:"fix,omitempty"`           // failed: what to do
	Detail       string `json:"detail,omitempty"`        // failed: the certificate authority's own words
	NextRetryAt  string `json:"next_retry_at,omitempty"` // failed: when it is requested again by itself
}

// DomainView is one domain of an app with its DNS and certificate status (APP-2, TLS-2, TLS-3).
type DomainView struct {
	Domain      string             `json:"domain"`
	Role        string             `json:"role"`                  // primary, alias, redirect
	PathPrefix  string             `json:"path_prefix,omitempty"` // only pages under it go to the app; "" is the whole website
	StripPrefix bool               `json:"strip_prefix,omitempty"`
	DNSVerified bool               `json:"dns_verified"`
	DNS         *HookDomainDNSInfo `json:"dns,omitempty"` // live check while DNS is not verified
	Certificate CertificateInfo    `json:"certificate"`
}

// DomainsResponse lists an app's domains (APP-2).
type DomainsResponse struct {
	Domains     []DomainView `json:"domains"`
	ServerIP    string       `json:"server_ip"`
	PanelDomain string       `json:"panel_domain"` // reserved: no app may use it (APP-2)
	Live        bool         `json:"live"`         // false: nothing is served yet, changes apply at the first deploy
}

// DomainInput is one domain in an UpdateDomainsRequest.
type DomainInput struct {
	Domain      string `json:"domain"`
	Role        string `json:"role"`                  // primary, alias, redirect
	PathPrefix  string `json:"path_prefix,omitempty"` // not for a redirect
	StripPrefix bool   `json:"strip_prefix,omitempty"`
}

// UpdateDomainsRequest replaces an app's whole domain set (APP-2, APP-10).
type UpdateDomainsRequest struct {
	Domains []DomainInput `json:"domains"`
}

// HeaderRow is one response header; an empty value removes the header from responses (APP-3).
type HeaderRow struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// BasicAuthUserView is a basic-auth user; the password hash never leaves the server (APP-4).
type BasicAuthUserView struct {
	Username string `json:"username"`
}

// RoutingResponse is an app's response headers and middleware, with the server defaults an app
// without its own values uses (APP-3, APP-4, APP-11).
type RoutingResponse struct {
	OwnHeaders          bool                `json:"own_headers"`
	Headers             []HeaderRow         `json:"headers"`
	DefaultHeaders      []HeaderRow         `json:"default_headers"`
	Compress            bool                `json:"compress"`
	RateLimit           string              `json:"rate_limit"` // default, custom, off
	RateAverage         int                 `json:"rate_average"`
	RateBurst           int                 `json:"rate_burst"`
	DefaultRateLimitOff bool                `json:"default_rate_limit_off"`
	DefaultRateAverage  int                 `json:"default_rate_average"`
	DefaultRateBurst    int                 `json:"default_rate_burst"`
	BasicAuth           []BasicAuthUserView `json:"basic_auth"`
	IPAllowList         []string            `json:"ip_allowlist"`
	MaxBodyMB           int                 `json:"max_body_mb"` // 0 = no limit
	MaxBodyLimitMB      int                 `json:"max_body_limit_mb"`
	Live                bool                `json:"live"` // false: changes apply at the first deploy
}

// UpdateHeadersRequest sets an app's response headers: the server defaults, or its own list (APP-3).
type UpdateHeadersRequest struct {
	OwnHeaders bool        `json:"own_headers"`
	Headers    []HeaderRow `json:"headers"`
}

// BasicAuthUserInput is one basic-auth user to keep; an empty password keeps an existing user's
// password (APP-4).
type BasicAuthUserInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// UpdateMiddlewareRequest sets an app's middleware (APP-4).
type UpdateMiddlewareRequest struct {
	Compress    bool                 `json:"compress"`
	RateLimit   string               `json:"rate_limit"` // default, custom, off
	RateAverage int                  `json:"rate_average"`
	RateBurst   int                  `json:"rate_burst"`
	BasicAuth   []BasicAuthUserInput `json:"basic_auth"`
	IPAllowList []string             `json:"ip_allowlist"`
	MaxBodyMB   int                  `json:"max_body_mb"`
}

// ServerDefaults are the server defaults in Settings -> Defaults (APP-11).
type ServerDefaults struct {
	Headers          []HeaderRow `json:"headers"`
	RateLimitOff     bool        `json:"rate_limit_off"`
	RateLimitAverage int         `json:"rate_limit_average"`
	RateLimitBurst   int         `json:"rate_limit_burst"`
	MemoryLimit      string      `json:"memory_limit"`
	CPULimit         string      `json:"cpu_limit"`
	PidsLimit        int         `json:"pids_limit"`
}

// DefaultsResponse is the server defaults and how many apps use them (APP-11).
type DefaultsResponse struct {
	Defaults           ServerDefaults `json:"defaults"`
	AppCount           int            `json:"app_count"`
	AppsUsingHeaders   int            `json:"apps_using_headers"`
	AppsUsingRateLimit int            `json:"apps_using_rate_limit"`
}

// ProjectSummary is returned by GET /api/projects (PRJ-1..PRJ-6).
type ProjectSummary struct {
	ID            string             `json:"id"`
	Name          string             `json:"name"`
	Description   string             `json:"description"`
	AppCount      int                `json:"app_count"`
	DatabaseCount int                `json:"database_count"`
	RunningCount  int                `json:"running_count"` // apps and databases (PRJ-6)
	IsDefault     bool               `json:"is_default"`
	Network       ProjectNetworkInfo `json:"network"`
	Color         string             `json:"color"` // indigo, teal, orange, berry, blue or grey (PRJ-3)
	CreatedAt     string             `json:"created_at"`
	UpdatedAt     string             `json:"updated_at"`
}

// ProjectNetworkInfo says whether a project has its own network, and if not, why (NET-1).
type ProjectNetworkInfo struct {
	Own      bool              `json:"own"`
	Checking bool              `json:"checking"` // dermaga is looking whether it can get one
	Links    []NetworkLinkInfo `json:"links"`
	Reason   string            `json:"reason"` // what went wrong; "" when it is only the links
}

// NetworkLinkInfo is a part of one project that uses a part of another one; a container that dermaga did
// not make has no project.
type NetworkLinkInfo struct {
	From          string `json:"from"`
	FromProjectID string `json:"from_project_id"`
	FromProject   string `json:"from_project"`
	To            string `json:"to"`
	ToProjectID   string `json:"to_project_id"`
	ToProject     string `json:"to_project"`
	How           string `json:"how"`
}

// ProjectsListResponse lists projects (UI-9).
type ProjectsListResponse struct {
	Projects []ProjectSummary `json:"projects"`
	Total    int              `json:"total"`
	Limit    int              `json:"limit"`
	Offset   int              `json:"offset"`
}

// VolumesListResponse lists volumes (UI-9).
type VolumesListResponse struct {
	Volumes []VolumeInfo `json:"volumes"`
	Total   int          `json:"total"`
	Limit   int          `json:"limit"`
	Offset  int          `json:"offset"`
}

// JobRunsResponse lists job runs (UI-9).
type JobRunsResponse struct {
	Runs   []JobRunInfo `json:"runs"`
	Total  int          `json:"total"`
	Limit  int          `json:"limit"`
	Offset int          `json:"offset"`
}

// AppDeploymentsResponse lists deployments for one app (UI-9).
type AppDeploymentsResponse struct {
	Deployments []DeploymentInfo `json:"deployments"`
	Total       int              `json:"total"`
	Limit       int              `json:"limit"`
	Offset      int              `json:"offset"`
}

// GlobalDeploymentItem is one row of GET /api/deployments (no build_logs or startup_logs).
type GlobalDeploymentItem struct {
	ID            string  `json:"id"`
	AppID         string  `json:"app_id"`
	AppName       string  `json:"app_name"`
	DisplayName   string  `json:"display_name"`
	ProjectID     string  `json:"project_id"`
	ProjectName   string  `json:"project_name"`
	SourceType    string  `json:"source_type"`
	Branch        string  `json:"branch,omitempty"`
	ReleaseNumber int     `json:"release_number"`
	Status        string  `json:"status"`
	StatusLabel   string  `json:"status_label"`
	Trigger       string  `json:"trigger"`
	CommitHash    string  `json:"commit_hash"`
	CommitMessage string  `json:"commit_message"`
	ErrorMessage  string  `json:"error_message,omitempty"`
	StartedAt     string  `json:"started_at"`
	FinishedAt    *string `json:"finished_at,omitempty"`
	TriggeredBy   string  `json:"triggered_by,omitempty"`
}

// GlobalDeploymentsResponse returns a page of deployments across all apps (UI-9).
type GlobalDeploymentsResponse struct {
	Working     int                    `json:"working"` // being built or started now, over all apps
	Waiting     int                    `json:"waiting"` // in the queue
	Deployments []GlobalDeploymentItem `json:"deployments"`
	Total       int                    `json:"total"`
	Limit       int                    `json:"limit"`
	Offset      int                    `json:"offset"`
}

// GlobalDomainItem is one row of GET /api/domains (stored state only, no live DNS lookup).
type GlobalDomainItem struct {
	AppID       string          `json:"app_id"`
	AppName     string          `json:"app_name"`
	ProjectID   string          `json:"project_id"`
	ProjectName string          `json:"project_name"`
	Domain      string          `json:"domain"`
	Role        string          `json:"role"` // primary, alias, redirect; panel is this panel, which has no app
	Live        bool            `json:"live"` // false: the app has no version yet
	DNSVerified bool            `json:"dns_verified"`
	Certificate CertificateInfo `json:"certificate"`
	PathPrefix  string          `json:"path_prefix,omitempty"`
}

// GlobalDomainsResponse returns a page of domains across all apps (UI-9).
type GlobalDomainsResponse struct {
	Domains     []GlobalDomainItem `json:"domains"`
	Total       int                `json:"total"`
	Limit       int                `json:"limit"`
	Offset      int                `json:"offset"`
	ServerIP    string             `json:"server_ip"`
	PanelDomain string             `json:"panel_domain"`
}

// ProjectDetailResponse returns one project with its apps and databases.
type ProjectDetailResponse struct {
	Project   ProjectSummary    `json:"project"`
	Apps      []AppSummary      `json:"apps"`
	Databases []DatabaseSummary `json:"databases"`
	Links     []ServiceLinkInfo `json:"links"`
}

// ServiceLinkInfo says that an app uses another service: a variable refers to it (APP-13), or a
// database is linked (DB-6).
type ServiceLinkInfo struct {
	FromAppID string `json:"from_app_id"`
	ToKind    string `json:"to_kind"` // app, database
	ToID      string `json:"to_id"`
	Variable  string `json:"variable"` // the first by name; DATABASE_URL for a linked database
}

// CreateProjectRequest creates a new project (PRJ-3).
type CreateProjectRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Color       string `json:"color,omitempty"`
}

// UpdateProjectRequest renames or updates a project's description (PRJ-3).
type UpdateProjectRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Color       string `json:"color,omitempty"` // "" keeps the colour
}

// DeleteProjectRequest requires typed confirmation of the project name (PRJ-4, UI-6).
type DeleteProjectRequest struct {
	ConfirmName string `json:"confirm_name"`
}

// MoveAppRequest moves an app to another project (PRJ-5).
type MoveAppRequest struct {
	ProjectID string `json:"project_id"`
}

// InspectImageRequest validates and inspects a public OCI image reference (IMG-2).
type InspectImageRequest struct {
	ImageRef string `json:"image_ref"`
}

// InspectImageResponse returns the normalized image reference, pinned digest, and optional EXPOSE port.
type InspectImageResponse struct {
	ImageRef      string `json:"image_ref"`
	Digest        string `json:"digest"`
	PinnedRef     string `json:"pinned_ref"`
	SuggestedPort int    `json:"suggested_port,omitempty"`
}

// CheckDigestResponse reports whether a newer digest is available for an image app's tag (IMG-3).
type CheckDigestResponse struct {
	ImageRef      string `json:"image_ref"`
	CurrentDigest string `json:"current_digest"`
	LatestDigest  string `json:"latest_digest"`
	HasUpdate     bool   `json:"has_update"`
}

// VolumeInfo describes a named Podman volume and its current attachment and disk size (VOL-1, VOL-5).
type VolumeInfo struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	CreatedAt string  `json:"created_at"`
	AppID     *string `json:"app_id,omitempty"`
	AppName   *string `json:"app_name,omitempty"`
	MountPath *string `json:"mount_path,omitempty"`
	SizeBytes int64   `json:"size_bytes"`
	// DatabaseName is set when the volume holds a database's data (DB-3).
	DatabaseName *string `json:"database_name,omitempty"`
	Description  string  `json:"description"`
}

// CreateVolumeRequest creates a new named volume (VOL-1).
type CreateVolumeRequest struct {
	Name string `json:"name"`
}

// AttachVolumeRequest attaches an existing or new volume to an app at mount_path (VOL-2).
type AttachVolumeRequest struct {
	VolumeID    string `json:"volume_id,omitempty"`
	Name        string `json:"name,omitempty"`
	MountPath   string `json:"mount_path"`
	ReadOnly    bool   `json:"read_only,omitempty"`   // VOL-8
	Description string `json:"description,omitempty"` // for a new volume
}

// DeleteVolumeRequest requires typed confirmation of the volume name (VOL-4, UI-6).
type DeleteVolumeRequest struct {
	ConfirmName string `json:"confirm_name"`
}

// AppVolumeInfo describes a volume attached to an app (VOL-2, VOL-5).
type AppVolumeInfo struct {
	ID          string `json:"id"`
	AppID       string `json:"app_id"`
	VolumeID    string `json:"volume_id"`
	VolumeName  string `json:"volume_name"`
	MountPath   string `json:"mount_path"`
	ReadOnly    bool   `json:"read_only"`
	SizeBytes   int64  `json:"size_bytes"`
	Ready       bool   `json:"ready"`
	ReadyError  string `json:"ready_error,omitempty"`
	Description string `json:"description"`
	CreatedAt   string `json:"created_at"`
}

// DatabaseOptionsResponse lists what the create form offers (DB-1, DB-3).
type DatabaseOptionsResponse struct {
	Versions       []string `json:"versions"`
	DefaultVersion string   `json:"default_version"`
	MaxNameLength  int      `json:"max_name_length"`
}

// DatabaseSummary describes a database in lists; it never carries credentials (DB-4).
type DatabaseSummary struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	ProjectID     string          `json:"project_id"`
	ProjectName   string          `json:"project_name"`
	Engine        string          `json:"engine"`
	Version       string          `json:"version"`
	ImageRef      string          `json:"image_ref"`
	ImageDigest   string          `json:"image_digest"`
	IsCustomImage bool            `json:"is_custom_image"`
	DesiredState  string          `json:"desired_state"` // running, stopped
	Operation     string          `json:"operation"`     // work in progress, e.g. creating, updating, dumping; "" when idle
	LastError     string          `json:"last_error"`
	Runtime       *AppRuntimeInfo `json:"runtime,omitempty"`
	CreatedAt     string          `json:"created_at"`
}

// DatabasesListResponse lists all databases.
type DatabasesListResponse struct {
	Databases []DatabaseSummary `json:"databases"`
}

// LinkedAppInfo names an app linked to a database (DB-6).
type LinkedAppInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Connected: the version that is online has the address and password. A new link waits for the next version.
	Connected bool `json:"connected"`
}

// DatabaseDetailResponse is a database's page without any secret value (DB-5).
type DatabaseDetailResponse struct {
	Database DatabaseSummary `json:"database"`
	Host     string          `json:"host"`
	Port     int             `json:"port"`
	// InternalAddress is <name>:5432 (NET-1); "" when the name collides, AliasProblem says why (NET-3).
	InternalAddress string          `json:"internal_address"`
	AliasProblem    string          `json:"alias_problem,omitempty"`
	VolumeID        string          `json:"volume_id"`
	VolumeName      string          `json:"volume_name"`
	MountPath       string          `json:"mount_path"`
	SizeBytes       int64           `json:"size_bytes"`
	MemoryLimit     string          `json:"memory_limit"`
	CPULimit        string          `json:"cpu_limit"`
	PidsLimit       int             `json:"pids_limit"`
	CacheMemory     string          `json:"cache_memory"`    // "" = PostgreSQL's own default
	MaxConnections  int             `json:"max_connections"` // 0 = PostgreSQL's own default
	LocalPort       int             `json:"local_port"`      // on 127.0.0.1 of the server; 0 = closed
	FreeBytes       int64           `json:"free_bytes"`      // what may still be written before builds stop
	Username        string          `json:"username"`
	DatabaseName    string          `json:"database_name"`
	Backup          BackupSafety    `json:"backup"`
	EnvKeys         []string        `json:"env_keys"`
	LinkedApps      []LinkedAppInfo `json:"linked_apps"`
}

// CreateDatabaseRequest creates a database from a built-in version or a custom image (DB-2, DB-3).
type CreateDatabaseRequest struct {
	ProjectID    string `json:"project_id"`
	Name         string `json:"name"`
	Version      string `json:"version,omitempty"`       // a built-in version; default when image_ref is empty too
	ImageRef     string `json:"image_ref,omitempty"`     // a custom image instead of a version
	DatabaseName string `json:"database_name,omitempty"` // default app
	Username     string `json:"username,omitempty"`      // default dermaga
}

// UpdateDatabaseRequest changes how a database runs, with one restart (DB-5, DB-12).
type UpdateDatabaseRequest struct {
	MemoryLimit    string `json:"memory_limit"`
	CPULimit       string `json:"cpu_limit"`
	PidsLimit      int    `json:"pids_limit"`
	CacheMemory    string `json:"cache_memory"`
	MaxConnections int    `json:"max_connections"`
	LocalAccess    bool   `json:"local_access"`
	ImageRef       string `json:"image_ref"` // "" = dermaga's own image
}

// DeleteDatabaseRequest requires the typed name; the data volume stays unless asked (DB-9, UI-6).
type DeleteDatabaseRequest struct {
	ConfirmName  string `json:"confirm_name"`
	DeleteVolume bool   `json:"delete_volume,omitempty"`
}

// DatabasePasswordRequest gives a database a new password (DB-13).
type DatabasePasswordRequest struct {
	Password string `json:"password"`
}

// DatabaseLogSummary counts what a database's log says over a period.
type DatabaseLogSummary struct {
	Slow   int `json:"slow"`
	SlowMS int `json:"slow_ms"` // from how long a query counts as slow
	Errors int `json:"errors"`
}

// BackupSafety says whether a database's data is safe (BAK).
type BackupSafety struct {
	State      string  `json:"state"` // safe, local (only on this server), none, off, late, failed
	LastGoodAt *string `json:"last_good_at"`
	NextAt     string  `json:"next_at"`
	Elsewhere  bool    `json:"elsewhere"`
	Problem    string  `json:"problem,omitempty"` // why the last one failed
}

// DatabaseEnvInput is one extra runtime variable of a database (DB-5).
type DatabaseEnvInput struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	KeepValue bool   `json:"keep_value,omitempty"` // keeps the stored value, which the panel never sees
}

// UpdateDatabaseEnvRequest replaces a database's extra runtime variables, used from the next start (DB-5).
type UpdateDatabaseEnvRequest struct {
	Env []DatabaseEnvInput `json:"env"`
}

// ApplyDatabaseImageRequest recreates a database on the digest the panel showed (DB-8).
type ApplyDatabaseImageRequest struct {
	Digest string `json:"digest"`
}

// AppDatabaseVar is one variable a linked database adds; the app's own variable of that name wins (DB-6).
type AppDatabaseVar struct {
	Name     string `json:"name"`
	Shadowed bool   `json:"shadowed"`
}

// AppDatabaseLink is a database linked to an app (DB-6).
type AppDatabaseLink struct {
	DatabaseID   string           `json:"database_id"`
	DatabaseName string           `json:"database_name"`
	Engine       string           `json:"engine"`
	Version      string           `json:"version"`
	Vars         []AppDatabaseVar `json:"vars"`
}

// AppDatabasesResponse lists an app's linked databases (DB-6).
type AppDatabasesResponse struct {
	Databases []AppDatabaseLink `json:"databases"`
}

// LinkDatabaseRequest links an app to a database (DB-6).
type LinkDatabaseRequest struct {
	DatabaseID string `json:"database_id"`
}

// CreateUploadRequest starts or resumes an upload into an app volume or for a restore (VOL-9, DB-10).
// The same file (name, size and modification time) resumes the target's active upload.
type CreateUploadRequest struct {
	TargetKind string `json:"target_kind"` // "volume" or "restore"
	TargetID   string `json:"target_id"`   // the volume's or the database's ID
	AppID      string `json:"app_id,omitempty"`
	FileName   string `json:"file_name"`
	FileSize   int64  `json:"file_size"`
	FileMtime  string `json:"file_mtime"`
	Format     string `json:"format,omitempty"` // volume: tar, tar.gz or file; a restore goes by the file's suffix
	Folder     string `json:"folder,omitempty"`
	Keep       bool   `json:"keep,omitempty"`
	Restart    bool   `json:"restart,omitempty"`
	Schema     string `json:"schema,omitempty"`
	Clean      bool   `json:"clean,omitempty"`
}

// UploadInfo is one upload's state; parts are sent with PUT .../parts?offset=received.
type UploadInfo struct {
	ID           string `json:"id"`
	TargetKind   string `json:"target_kind"`
	TargetID     string `json:"target_id"`
	FileName     string `json:"file_name"`
	FileSize     int64  `json:"file_size"`
	FileMtime    string `json:"file_mtime"`
	Received     int64  `json:"received"`
	Status       string `json:"status"` // receiving, processing, done, failed, cancelled
	LastError    string `json:"last_error,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	Format       string `json:"format"`
	Folder       string `json:"folder,omitempty"`
	Keep         bool   `json:"keep"`
	Restart      bool   `json:"restart"`
	Schema       string `json:"schema,omitempty"`
	Clean        bool   `json:"clean"`
	Resumed      bool   `json:"resumed"`
	PartMaxBytes int64  `json:"part_max_bytes"`
	UpdatedAt    string `json:"updated_at"`
}

// ActiveUploadResponse answers GET /api/uploads?target_kind=&target_id=.
type ActiveUploadResponse struct {
	Upload *UploadInfo `json:"upload"`
}

// UploadPartResponse answers a part, and a part at the wrong offset (409) with where to continue.
type UploadPartResponse struct {
	Received int64  `json:"received"`
	Error    string `json:"error,omitempty"`
}

// RestoreInfo is one entry of a database's restore history (DB-10).
type RestoreInfo struct {
	ID           string  `json:"id"`
	FileName     string  `json:"file_name"`
	FileSize     int64   `json:"file_size"`
	Status       string  `json:"status"` // running, succeeded, failed, cancelled
	Output       string  `json:"output"`
	PreDumpBytes int64   `json:"pre_dump_bytes"`
	StartedAt    string  `json:"started_at"`
	FinishedAt   *string `json:"finished_at"`
}

// RestoresResponse lists a database's restores and its kept pre-restore dump, if any.
type RestoresResponse struct {
	Restores []RestoreInfo `json:"restores"`
	// PreRestoreDump is the last pre-restore dump kept on the server; null when there is none.
	PreRestoreDump *PreRestoreDumpInfo `json:"pre_restore_dump"`
	// Tables counts the tables in the database now; null when it does not answer.
	Tables *int `json:"tables"`
}

// PreRestoreDumpInfo describes the kept pre-restore dump (0600, deleted with the database).
type PreRestoreDumpInfo struct {
	Bytes     int64  `json:"bytes"`
	CreatedAt string `json:"created_at"`
}

// JobRequest creates or changes a scheduled job (JOB-1). Schedule is a systemd calendar expression
// (the panel's presets are such expressions) or "manual".
type JobRequest struct {
	Name         string `json:"name"`
	Command      string `json:"command"`
	Schedule     string `json:"schedule"`
	TimeLimitSec int    `json:"time_limit_sec"`
}

// JobInfo is one job with its last run.
type JobInfo struct {
	ID           string      `json:"id"`
	AppID        string      `json:"app_id"`
	Name         string      `json:"name"`
	Command      string      `json:"command"`
	Schedule     string      `json:"schedule"`
	TimeLimitSec int         `json:"time_limit_sec"`
	LastRun      *JobRunInfo `json:"last_run"`
	NextRunAt    string      `json:"next_run_at,omitempty"` // in the server's time zone; "" when it runs by hand only
	CreatedAt    string      `json:"created_at"`
	UpdatedAt    string      `json:"updated_at"`
}

// JobsResponse lists an app's jobs and the server's time zone the schedules run in (JOB-1).
type JobsResponse struct {
	ServerTimeZone string    `json:"server_time_zone"`
	Jobs           []JobInfo `json:"jobs"`
}

// JobRunInfo is one run of a job (JOB-4); a skipped run's output is the reason.
type JobRunInfo struct {
	ID         string  `json:"id"`
	JobID      string  `json:"job_id"`
	Trigger    string  `json:"trigger"` // schedule or manual (Run now)
	Status     string  `json:"status"`  // running, succeeded, failed, timed_out, skipped
	StartedAt  string  `json:"started_at"`
	FinishedAt *string `json:"finished_at"`
	ExitCode   *int    `json:"exit_code"`
	Output     string  `json:"output"`
}
