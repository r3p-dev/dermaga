// Approved v0.18.0 contract types for mock mode (mirrors docs/v018-contract.md).
// Existing API types are imported directly from the tygo-generated file.
export type {
	AccessSettingsResponse,
	ActiveSessionEntry,
	ActiveSessionsResponse,
	ActiveUploadResponse,
	AppDatabaseLink,
	AppDatabasesResponse,
	AppDetailResponse,
	AppRuntimeInfo,
	AppsListResponse,
	AppSummary,
	AppVolumeInfo,
	AuditLogEntry,
	AuditLogsResponse,
	BackupDestinationView,
	CertificateInfo,
	CheckDigestResponse,
	CreateAppRequest,
	CreateAppResponse,
	CreateDatabaseRequest,
	CreateProjectRequest,
	CreateUploadRequest,
	CreateVolumeRequest,
	DatabaseBackupsResponse,
	DatabaseDetailResponse,
	DatabaseOptionsResponse,
	DatabasesListResponse,
	DatabaseSummary,
	DefaultsResponse,
	DeploymentInfo,
	DoctorCheckResult,
	DomainCheckResponse,
	DomainsResponse,
	DomainView,
	EnvReferenceInput,
	EnvReferenceView,
	EnvVarMetadata,
	GitHubCallbackResponse,
	GitHubDisconnectResponse,
	GitHubManifestStartResponse,
	GitHubStatusResponse,
	HeaderRow,
	HealthChecksResponse,
	InspectImageResponse,
	JobInfo,
	JobRunInfo,
	JobsResponse,
	LoginRequest,
	LoginResponse,
	MemoryCheckResponse,
	PanelSettingsResponse,
	ProjectDetailResponse,
	ProjectsListResponse,
	ProjectSummary,
	ReferenceOptionsResponse,
	RepoBranchesResponse,
	RepoInspectResponse,
	RestoresResponse,
	RollbackPreview,
	RoutingResponse,
	ServerDefaults,
	ServerStatus,
	ServerWarning,
	SessionInfo,
	SetupStepResponse,
	SetupTOTPInitResponse,
	SystemInfoResponse,
	UpdateAppSettingsRequest,
	UpdateStatusResponse,
	UploadInfo,
	UploadPartResponse,
	VolumeInfo
} from '../src/lib/types/api.js'

import type {
	DeploymentInfo,
	DomainView,
	EnvReferenceInput,
	EnvVarMetadata
} from '../src/lib/types/api.js'

export interface PageMeta {
	total: number
	limit: number
	offset: number
}

export interface GlobalDeploymentItem extends DeploymentInfo {
	app_name: string
	project_id: string
	project_name: string
	source_type: string
	branch?: string
}

export interface GlobalDeploymentsResponse extends PageMeta {
	deployments: GlobalDeploymentItem[]
}

export interface GlobalDomainItem extends DomainView {
	app_id: string
	app_name: string
	project_id: string
	project_name: string
	path_prefix?: string
}

export interface GlobalDomainsResponse extends PageMeta {
	domains: GlobalDomainItem[]
	server_ip: string
	panel_domain: string
}

export interface AffectedAppInfo {
	id: string
	name: string
}

export interface ProjectEnvVarView {
	key: string
	runtime: boolean
	build_time: boolean
	shared_with: string[]
	overridden_by: string[]
	updated_at: string
}

export interface ProjectEnvResponse {
	version: number
	variables: ProjectEnvVarView[]
	affected_apps: AffectedAppInfo[]
}

export interface ProjectEnvVarInput {
	key: string
	value?: string
	keep_value?: boolean
	runtime: boolean
	build_time: boolean
}

export interface UpdateProjectEnvRequest {
	version: number
	mode: 'replace' | 'merge'
	variables: ProjectEnvVarInput[]
}

export interface UpdateProjectEnvResponse {
	version: number
	variables: ProjectEnvVarView[]
	affected_apps: AffectedAppInfo[]
}

// Keeps the existing `env` field name (UpdateAppEnvRequest), NOT `variables`.
export interface UpdateAppEnvRequestV2 {
	version?: number
	mode?: 'replace' | 'merge'
	env: Array<{
		key: string
		value?: string
		keep_value?: boolean
		runtime: boolean
		build_time: boolean
		reference?: EnvReferenceInput
	}>
}

export type EnvVarSource = 'app' | 'project' | 'reference' | 'linked_database'

export interface EnvVarMetadataExtended extends EnvVarMetadata {
	source?: EnvVarSource
	source_name?: string
	overridden?: boolean
}

export interface EnvCopyRequest {
	key: string
	scope: 'runtime' | 'build_time'
}

export interface EnvCopyResponse {
	key: string
	scope: 'runtime' | 'build_time'
	value: string
}

export interface DatabaseCopyRequest {
	field: 'password' | 'url'
}

export interface DatabaseCopyResponse {
	field: 'password' | 'url'
	value: string
}

export interface DatabaseEnvCopyRequest {
	key: string
}

export interface DatabaseEnvCopyResponse {
	key: string
	value: string
}

export type NotificationChannelEventKey =
	| 'deploy_failed'
	| 'app_crash'
	| 'backup_failed'
	| 'cert_renewal_failing'
	| 'disk_high'
	| 'deploy_succeeded'
	| 'new_device_login'

export type NotificationBellOnlyEventKey = 'dns_problem' | 'update_available'

export type NotificationEventKey =
	NotificationChannelEventKey | NotificationBellOnlyEventKey

export type NotificationSeverity = 'error' | 'warning' | 'info'

export interface NotificationItem {
	id: string
	event: NotificationEventKey
	severity: NotificationSeverity
	title: string
	detail: string
	href?: string
	app_id?: string
	project_id?: string
	read: boolean
	created_at: string
}

export interface NotificationsFeedResponse extends PageMeta {
	unread_count: number
	items: NotificationItem[]
}

export interface MarkNotificationsReadRequest {
	ids?: string[]
}

export interface NotificationChannelSwitches {
	email: boolean
	webhook: boolean
}

export interface SMTPSettingsView {
	host: string
	port: number
	username: string
	has_password: boolean
	from: string
	to: string
}

export interface SMTPSettingsInput {
	host: string
	port: number
	username: string
	password?: string
	clear_password?: boolean
	from: string
	to: string
}

export interface NotificationSettingsResponse {
	smtp: SMTPSettingsView
	has_webhook: boolean
	webhook_host: string
	events: Record<NotificationChannelEventKey, NotificationChannelSwitches>
	updated_at?: string
}

export interface UpdateNotificationSettingsRequest {
	smtp: SMTPSettingsInput
	webhook_url?: string
	clear_webhook?: boolean
	events: Record<NotificationChannelEventKey, NotificationChannelSwitches>
}

export interface TestNotificationRequest {
	channel: 'email' | 'webhook' | 'all'
}

export interface TestNotificationResult {
	channel: 'email' | 'webhook'
	ok: boolean
	error?: string
}

export interface TestNotificationResponse {
	results: TestNotificationResult[]
}

export interface EnvExampleEntry {
	key: string
	value: string
	needs_value: boolean
	already_set: boolean
	is_reference_hint?: boolean
}

export interface EnvExampleResponse {
	found: boolean
	path: string
	branch: string
	entries: EnvExampleEntry[]
}

export type MockScenario =
	| 'normal'
	| 'empty'
	| 'failed-deploy'
	| 'not-deployed'
	| 'api-error'
	| 'slow'
	| 'long-list'

export const MOCK_SCENARIOS: MockScenario[] = [
	'normal',
	'empty',
	'failed-deploy',
	'not-deployed',
	'api-error',
	'slow',
	'long-list'
]
