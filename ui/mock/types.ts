// Approved v0.18.0 contract types for mock mode (mirrors docs/v018-contract.md).
// Existing API types are imported directly from the tygo-generated file.
export type {
	AccessSettingsResponse,
	ActiveSessionEntry,
	ActiveSessionsResponse,
	ActiveUploadResponse,
	AffectedAppInfo,
	AppDatabaseLink,
	AppDatabasesResponse,
	AppDeploymentsResponse,
	AppDetailResponse,
	AppRuntimeInfo,
	AppsListResponse,
	AppSummary,
	AppVolumeInfo,
	AttachVolumeRequest,
	AuditLogEntry,
	AuditLogsResponse,
	AutomaticChecks,
	CleanupEstimateResponse,
	DiskCategoryInfo,
	GitHubIgnoredPushInfo,
	HookDomainDNSInfo,
	PanelSettingsRequest,
	SigninProtectionResponse,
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
	DatabaseCopyRequest,
	DatabaseCopyResponse,
	DatabaseDetailResponse,
	DatabaseLogSummary,
	DatabaseEnvCopyRequest,
	DatabaseEnvCopyResponse,
	DatabaseOptionsResponse,
	DatabasesListResponse,
	DatabaseSummary,
	UpdateDatabaseRequest,
	DefaultsResponse,
	DeploymentInfo,
	DeploymentStep,
	DoctorCheckResult,
	DomainCheckResponse,
	DomainsResponse,
	DomainView,
	EnvCopyRequest,
	EnvCopyResponse,
	EnvExampleEntry,
	EnvExampleLineIssue,
	EnvExampleResponse,
	EnvReferenceInput,
	EnvReferenceView,
	EnvVarMetadata,
	GitHubCallbackResponse,
	GitHubDisconnectResponse,
	GitHubManifestStartResponse,
	GitHubStatusResponse,
	GlobalDeploymentItem,
	GlobalDeploymentsResponse,
	GlobalDomainItem,
	GlobalDomainsResponse,
	HeaderRow,
	HealthChecksResponse,
	InspectImageResponse,
	JobInfo,
	JobRunInfo,
	JobRunsResponse,
	JobsResponse,
	LoginRequest,
	LoginResponse,
	MarkNotificationsReadRequest,
	MemoryCheckResponse,
	MoveAppResponse,
	NotificationChannelSwitches,
	NotificationItem,
	NotificationsFeedResponse,
	NotificationSettingsResponse,
	PanelSettingsResponse,
	ProjectDetailResponse,
	ProjectEnvResponse,
	ProjectEnvVarInput,
	ProjectEnvVarView,
	ProjectsListResponse,
	ProjectNetworkInfo,
	ProjectSummary,
	ReferenceOptionsResponse,
	RenameAppRequest,
	RenameAppResponse,
	RepoBranchesResponse,
	RepoInspectResponse,
	RestoreInfo,
	RestoresResponse,
	RollbackPreview,
	RoutingResponse,
	ServerDefaults,
	ServerStatus,
	ServerWarning,
	ServiceLinkInfo,
	SessionInfo,
	SetupStepResponse,
	SetupTOTPInitResponse,
	SMTPSettingsInput,
	SMTPSettingsView,
	SystemDetailsResponse,
	SystemInfoResponse,
	TestNotificationRequest,
	TestNotificationResponse,
	TestNotificationResult,
	UpdateAppSettingsRequest,
	UpdateNetworkRequest,
	UpdateDomainsRequest,
	UpdateNotificationSettingsRequest,
	UpdateProjectEnvRequest,
	UpdateProjectEnvResponse,
	UpdateProjectRequest,
	UpdateStatusResponse,
	UpdateVolumeRequest,
	UploadInfo,
	UploadPartResponse,
	VolumeInfo,
	VolumesListResponse
} from '../src/lib/types/api.js'

import type { EnvReferenceInput, EnvVarMetadata } from '../src/lib/types/api.js'

export interface PageMeta {
	total: number
	limit: number
	offset: number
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

export type MockScenario =
	| 'normal'
	| 'empty'
	| 'failed-deploy'
	| 'not-deployed'
	| 'api-error'
	| 'slow'
	| 'long-list'
	| 'no-apps'
	| 'all-online'
	| 'updating'
	| 'private-only'
	| 'signed-out'
	| 'canvas'
	| 'canvas-empty'
	| 'canvas-add'
	| 'canvas-new'
	| 'canvas-list'
	| 'canvas-example'
	| 'canvas-domains'
	| 'canvas-github'

export const MOCK_SCENARIOS: MockScenario[] = [
	'normal',
	'empty',
	'failed-deploy',
	'not-deployed',
	'api-error',
	'slow',
	'long-list',
	'no-apps',
	'all-online',
	'updating',
	'private-only',
	'signed-out',
	'canvas',
	'canvas-empty',
	'canvas-add',
	'canvas-new',
	'canvas-list',
	'canvas-example',
	'canvas-domains',
	'canvas-github'
]
