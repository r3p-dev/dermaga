import type {
	LoginRequest,
	LoginResponse,
	SessionInfo,
	ServerStatus,
	AuditLogsResponse,
	AutomaticChecks,
	CleanupEstimateResponse,
	SigninProtectionResponse,
	SetupTOTPInitResponse,
	SetupTOTPVerifyRequest,
	SetupStepResponse,
	ActiveSessionsResponse,
	AccessSettingsResponse,
	ChangePasswordRequest,
	SettingsTOTPInitRequest,
	SettingsTOTPDisableRequest,
	HookDomainDNSInfo,
	PanelSettingsRequest,
	PanelSettingsResponse,
	GitHubStatusResponse,
	GitHubManifestStartResponse,
	GitHubCallbackRequest,
	GitHubCallbackResponse,
	GitHubDisconnectRequest,
	GitHubDisconnectResponse,
	RepoBranchesResponse,
	RepoInspectResponse,
	DomainCheckRequest,
	DomainCheckResponse,
	AppsListResponse,
	AppDetailResponse,
	CreateAppRequest,
	CreateAppResponse,
	UpdateAppSettingsRequest,
	UpdateAppEnvRequest,
	EnvExampleResponse,
	EnvVarMetadata,
	DeleteAppRequest,
	DeploymentInfo,
	MemoryCheckResponse,
	DefaultsResponse,
	DomainsResponse,
	RoutingResponse,
	SystemDetailsResponse,
	SystemInfoResponse,
	DiskCleanupResponse,
	HealthChecksResponse,
	InspectImageResponse,
	CheckDigestResponse,
	VolumeInfo,
	CreateVolumeRequest,
	AttachVolumeRequest,
	DeleteVolumeRequest,
	AppVolumeInfo,
	UpdateApplyRequest,
	UpdateStatusResponse,
	ServerDefaults,
	UpdateHeadersRequest,
	UpdateMiddlewareRequest,
	UpdateDomainsRequest,
	RollbackPreview,
	ProjectSummary,
	ProjectsListResponse,
	ProjectDetailResponse,
	CreateProjectRequest,
	UpdateProjectRequest,
	DeleteProjectRequest,
	MoveAppRequest,
	AppDatabasesResponse,
	CreateDatabaseRequest,
	DatabaseDetailResponse,
	DatabaseEnvInput,
	DatabaseLogSummary,
	DatabaseOptionsResponse,
	DatabasesListResponse,
	DatabaseSummary,
	DeleteDatabaseRequest,
	UpdateDatabaseRequest,
	ReferenceOptionsResponse,
	UpdateNetworkRequest,
	CreateUploadRequest,
	UploadInfo,
	ActiveUploadResponse,
	UploadPartResponse,
	RestoresResponse,
	JobRequest,
	JobInfo,
	JobsResponse,
	JobRunInfo,
	JobRunsResponse,
	NotificationSettingsResponse,
	NotificationsFeedResponse,
	TestNotificationResponse,
	TestNotificationResult,
	UpdateNotificationSettingsRequest,
	MarkNotificationsReadRequest,
	GlobalDeploymentsResponse,
	GlobalDomainsResponse,
	ProjectEnvResponse,
	ProjectNetworkInfo,
	UpdateProjectEnvRequest,
	UpdateProjectEnvResponse,
	EnvCopyRequest,
	AppDeploymentsResponse,
	RenameAppRequest,
	RenameAppResponse,
	MoveAppResponse,
	EnvCopyResponse
} from './types/api.js'

async function readJSON<T extends object = Record<string, unknown>>(
	res: Response
): Promise<{ data: T | null; text: string }> {
	const text = await res.text()
	if (!text) return { data: null, text: '' }
	try {
		return { data: JSON.parse(text) as T, text }
	} catch {
		return { data: null, text: text.trim() }
	}
}

function formatAPIError(
	data: { error?: string; fields?: Record<string, string> } | null,
	text: string,
	res: Response,
	fallback: string
): string {
	const fields = data?.fields
	const fieldReasons =
		fields && typeof fields === 'object'
			? Object.entries(fields)
					.filter(([, msg]) => Boolean(msg))
					.map(([field, msg]) => `${field}: ${msg}`)
			: []
	if (data?.error === 'validation failed' && fieldReasons.length > 0) {
		return fieldReasons.join('; ')
	}
	if (data?.error) {
		return fieldReasons.length > 0
			? `${data.error} (${fieldReasons.join('; ')})`
			: data.error
	}
	if (text && !text.startsWith('<')) {
		return text.length > 200 ? `${text.slice(0, 200)}…` : text
	}
	return res.statusText
		? `${fallback}: ${res.statusText}`
		: `${fallback} (${res.status})`
}

export async function getSession(): Promise<SessionInfo> {
	const res = await fetch('/api/auth/session')
	const { data, text } = await readJSON<SessionInfo & { error?: string }>(res)
	if (!res.ok || !data) {
		throw new Error(formatAPIError(data, text, res, 'Failed to fetch session'))
	}
	return data
}

export async function login(req: LoginRequest): Promise<LoginResponse> {
	const res = await fetch('/api/auth/login', {
		method: 'POST',
		headers: {
			'Content-Type': 'application/json'
		},
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<LoginResponse>(res)
	if (!data) {
		return {
			success: false,
			error: formatAPIError(null, text, res, 'Authentication failed')
		}
	}
	if (!res.ok && !data.error) {
		return {
			...data,
			success: false,
			error: formatAPIError(data, text, res, 'Authentication failed')
		}
	}
	return data
}

export async function logout(): Promise<{ success: boolean; error?: string }> {
	const res = await fetch('/api/auth/logout', {
		method: 'POST'
	})
	const { data, text } = await readJSON<{ success: boolean; error?: string }>(
		res
	)
	if (!data) {
		return {
			success: res.ok,
			error: res.ok
				? undefined
				: formatAPIError(null, text, res, 'Failed to sign out')
		}
	}
	return data
}

export async function getServerStatus(): Promise<ServerStatus> {
	const res = await fetch('/api/server/status')
	if (!res.ok) {
		throw new Error(`Failed to fetch status: ${res.statusText}`)
	}
	return res.json()
}

export type ActivityFilter = {
	who: string
	project_id: string
	q: string
	since: string
}

const activityQuery = (filter: ActivityFilter) =>
	new URLSearchParams(Object.entries(filter).filter(([, v]) => v))

export function getActivity(
	limit: number,
	offset: number,
	filter: ActivityFilter
): Promise<AuditLogsResponse> {
	const params = activityQuery(filter)
	params.set('limit', String(limit))
	params.set('offset', String(offset))
	return getJSON(`/api/audit-logs?${params}`, 'the activity')
}

export const activityFile = (filter: ActivityFilter) =>
	`/api/audit-logs/file?${activityQuery(filter)}`

export async function getSessions(): Promise<ActiveSessionsResponse> {
	// Load all pages (limit=100) so sessions beyond the first 25 are never hidden.
	const all: ActiveSessionsResponse['sessions'] = []
	let offset = 0
	let total = 0
	const limit = 100
	do {
		const res = await fetch(
			`/api/auth/sessions?limit=${limit}&offset=${offset}`
		)
		if (!res.ok) {
			throw new Error(`Failed to fetch sessions: ${res.statusText}`)
		}
		const page = (await res.json()) as ActiveSessionsResponse
		const items = page.sessions ?? []
		if (items.length === 0) break
		all.push(...items)
		total = page.total ?? all.length
		offset += page.limit || limit
	} while (all.length < total)
	return { sessions: all, total, limit, offset: 0 }
}

export async function revokeSession(id: string): Promise<SetupStepResponse> {
	const res = await fetch(`/api/auth/sessions/${encodeURIComponent(id)}`, {
		method: 'DELETE'
	})
	const { data, text } = await readJSON<SetupStepResponse>(res)
	return (
		data ?? {
			success: res.ok,
			error: res.ok
				? undefined
				: formatAPIError(null, text, res, 'Failed to revoke session')
		}
	)
}

export async function revokeOtherSessions(): Promise<SetupStepResponse> {
	const res = await fetch('/api/auth/sessions/revoke-others', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({})
	})
	const { data, text } = await readJSON<SetupStepResponse>(res)
	return (
		data ?? {
			success: res.ok,
			error: res.ok
				? undefined
				: formatAPIError(null, text, res, 'Failed to revoke sessions')
		}
	)
}

export async function getAccessSettings(): Promise<AccessSettingsResponse> {
	const res = await fetch('/api/settings/access')
	const { data, text } = await readJSON<
		AccessSettingsResponse & { error?: string }
	>(res)
	if (!res.ok || !data) {
		throw new Error(
			formatAPIError(data, text, res, 'Failed to fetch access settings')
		)
	}
	return data
}

export async function changePassword(
	req: ChangePasswordRequest
): Promise<SetupStepResponse> {
	const res = await fetch('/api/settings/password', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<SetupStepResponse>(res)
	return (
		data ?? {
			success: res.ok,
			error: res.ok
				? undefined
				: formatAPIError(null, text, res, 'Failed to change password')
		}
	)
}

export async function initSettingsTOTP(
	req: SettingsTOTPInitRequest
): Promise<SetupTOTPInitResponse> {
	const res = await fetch('/api/settings/totp/init', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<
		SetupTOTPInitResponse & { error?: string }
	>(res)
	if (!res.ok || !data) {
		throw new ApiError(
			formatAPIError(data, text, res, 'Failed to start TOTP setup'),
			res.status
		)
	}
	return data
}

export async function enableSettingsTOTP(
	req: SetupTOTPVerifyRequest
): Promise<SetupStepResponse> {
	const res = await fetch('/api/settings/totp/enable', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<SetupStepResponse>(res)
	return (
		data ?? {
			success: res.ok,
			error: res.ok
				? undefined
				: formatAPIError(null, text, res, 'Failed to enable TOTP')
		}
	)
}

export async function disableSettingsTOTP(
	req: SettingsTOTPDisableRequest
): Promise<SetupStepResponse> {
	const res = await fetch('/api/settings/totp/disable', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<SetupStepResponse>(res)
	return (
		data ?? {
			success: res.ok,
			error: res.ok
				? undefined
				: formatAPIError(null, text, res, 'Failed to disable TOTP')
		}
	)
}

export async function getPanelSettings(): Promise<PanelSettingsResponse> {
	const res = await fetch('/api/settings/panel')
	const { data, text } = await readJSON<
		PanelSettingsResponse & { error?: string }
	>(res)
	if (!res.ok || !data) {
		throw new Error(
			formatAPIError(data, text, res, 'Failed to load the panel settings')
		)
	}
	return data
}

export async function checkPanelDomainDNS(
	req: PanelSettingsRequest
): Promise<HookDomainDNSInfo & { error?: string }> {
	const res = await fetch('/api/settings/panel/check', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<HookDomainDNSInfo & { error?: string }>(
		res
	)
	if (!data) {
		return {
			domain: req.domain,
			matches: false,
			a_matches: false,
			aaaa_mismatch: false,
			expected_ipv4: '',
			expected_ipv6: '',
			resolved_ipv4: [],
			resolved_ipv6: [],
			error: formatAPIError(null, text, res, 'Failed to check DNS')
		} as unknown as HookDomainDNSInfo & { error?: string }
	}
	return data
}

export async function savePanelDomain(
	req: PanelSettingsRequest
): Promise<PanelSettingsResponse & { error?: string }> {
	const res = await fetch('/api/settings/panel', {
		method: 'PUT',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<
		PanelSettingsResponse & { error?: string }
	>(res)
	if (!data) {
		return {
			error: formatAPIError(null, text, res, 'Failed to save panel domain')
		} as unknown as PanelSettingsResponse & { error?: string }
	}
	return data
}

export async function dismissGitHubURLNotice(): Promise<void> {
	await fetch('/api/settings/github/url-notice/dismiss', { method: 'POST' })
}

export async function getGitHubStatus(): Promise<GitHubStatusResponse> {
	const res = await fetch('/api/settings/github')
	if (!res.ok) {
		throw new Error(`Failed to fetch GitHub status: ${res.statusText}`)
	}
	return res.json()
}

export async function startGitHubManifest(): Promise<GitHubManifestStartResponse> {
	const res = await fetch('/api/settings/github/manifest', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' }
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(
			data.error || `Failed to start GitHub connection: ${res.statusText}`
		)
	}
	return data
}

export async function completeGitHubCallback(
	req: GitHubCallbackRequest
): Promise<GitHubCallbackResponse> {
	const res = await fetch('/api/settings/github/callback', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<GitHubCallbackResponse>(res)
	if (!data) {
		return {
			success: false,
			error: formatAPIError(
				null,
				text,
				res,
				'Failed to complete GitHub callback'
			)
		} as unknown as GitHubCallbackResponse
	}
	return data
}

export async function syncGitHub(): Promise<
	GitHubStatusResponse & { error?: string }
> {
	const res = await fetch('/api/settings/github/sync', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' }
	})
	const { data, text } = await readJSON<
		GitHubStatusResponse & { error?: string }
	>(res)
	if (!data) {
		return {
			connected: false,
			installations: [],
			repositories: [],
			error: formatAPIError(null, text, res, 'Failed to sync GitHub')
		} as unknown as GitHubStatusResponse & { error?: string }
	}
	return data
}

export async function disconnectGitHub(
	req: GitHubDisconnectRequest
): Promise<GitHubDisconnectResponse> {
	const res = await fetch('/api/settings/github', {
		method: 'DELETE',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<GitHubDisconnectResponse>(res)
	if (!data) {
		return {
			success: false,
			error: formatAPIError(null, text, res, 'Failed to disconnect GitHub')
		} as unknown as GitHubDisconnectResponse
	}
	return data
}

export async function listRepoBranches(
	owner: string,
	repo: string
): Promise<RepoBranchesResponse> {
	const res = await fetch(
		`/api/github/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/branches`
	)
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(data.error || `Failed to load branches: ${res.statusText}`)
	}
	return data
}

export async function inspectRepo(
	owner: string,
	repo: string,
	branch: string
): Promise<RepoInspectResponse> {
	const params = new URLSearchParams()
	if (branch) params.set('branch', branch)
	const res = await fetch(
		`/api/github/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/inspect?${params.toString()}`
	)
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(
			data.error || `Failed to inspect repository: ${res.statusText}`
		)
	}
	return data
}

export function getRepoEnvExample(
	owner: string,
	repo: string,
	branch: string,
	context: string
): Promise<EnvExampleResponse> {
	const params = new URLSearchParams({ branch, context })
	return getJSON(
		`/api/github/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/env-example?${params}`,
		'example file'
	)
}

export async function checkDomainDNS(
	req: DomainCheckRequest
): Promise<DomainCheckResponse & { error?: string }> {
	const res = await fetch('/api/domains/check', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<
		DomainCheckResponse & { error?: string }
	>(res)
	if (!data) {
		return {
			domain: req.domain,
			matches: false,
			error: formatAPIError(null, text, res, 'Failed to check DNS')
		} as unknown as DomainCheckResponse & { error?: string }
	}
	return data
}

export async function listApps(): Promise<AppsListResponse> {
	const res = await fetch('/api/apps')
	const { data, text } = await readJSON<AppsListResponse & { error?: string }>(
		res
	)
	if (!res.ok || !data) {
		throw new Error(formatAPIError(data, text, res, 'Failed to load apps'))
	}
	return data
}

export async function createApp(req: CreateAppRequest): Promise<{
	ok: boolean
	data?: CreateAppResponse
	error?: string
	fields?: Record<string, string>
}> {
	const res = await fetch('/api/apps', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const { data, text } = await readJSON<
		CreateAppResponse & { error?: string; fields?: Record<string, string> }
	>(res)
	if (!res.ok || !data) {
		return {
			ok: false,
			error: formatAPIError(data, text, res, 'Failed to create app'),
			fields: data?.fields || {}
		}
	}
	return { ok: true, data }
}

export async function getApp(id: string): Promise<AppDetailResponse> {
	const res = await fetch(`/api/apps/${encodeURIComponent(id)}`)
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(data.error || `Failed to load app: ${res.statusText}`)
	}
	return data
}

export async function updateAppSettings(
	id: string,
	req: UpdateAppSettingsRequest
): Promise<AppDetailResponse> {
	const res = await fetch(`/api/apps/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(
			data.error || `Failed to update settings: ${res.statusText}`
		)
	}
	return data
}

export class ApiError extends Error {
	status: number
	fields: Record<string, string>
	constructor(
		message: string,
		status: number,
		fields: Record<string, string> = {}
	) {
		super(message)
		this.name = 'ApiError'
		this.status = status
		this.fields = fields
	}
}

export async function updateAppEnv(
	id: string,
	req: UpdateAppEnvRequest
): Promise<{ env: EnvVarMetadata[]; env_version?: number }> {
	const res = await fetch(`/api/apps/${encodeURIComponent(id)}/env`, {
		method: 'PUT',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new ApiError(
			data.error || `Failed to update environment: ${res.statusText}`,
			res.status
		)
	}
	return data
}

// Redeploy the branch's latest commit, or a chosen commit (7–40 hex characters).
export async function redeploy(
	id: string,
	commit?: string
): Promise<{
	ok: boolean
	data?: DeploymentInfo
	error?: string
	fields?: Record<string, string>
}> {
	const res = await fetch(`/api/apps/${encodeURIComponent(id)}/deploy`, {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(commit ? { commit } : {})
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		return {
			ok: false,
			error: data.error || `Failed to start the deploy: ${res.statusText}`,
			fields: data.fields || {}
		}
	}
	return { ok: true, data }
}

export async function getMemoryCheck(id: string): Promise<MemoryCheckResponse> {
	const res = await fetch(`/api/apps/${encodeURIComponent(id)}/memory-check`)
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(
			data.error || `Failed to check free memory: ${res.statusText}`
		)
	}
	return data
}

export async function getRollbackPreview(
	id: string,
	deploymentId: string
): Promise<RollbackPreview> {
	const res = await fetch(
		`/api/apps/${encodeURIComponent(id)}/rollback-preview?deployment_id=${encodeURIComponent(deploymentId)}`
	)
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(
			data.error || `Failed to load the release: ${res.statusText}`
		)
	}
	return data
}

export async function rollback(
	id: string,
	deploymentId: string
): Promise<{ ok: boolean; data?: DeploymentInfo; error?: string }> {
	const res = await fetch(`/api/apps/${encodeURIComponent(id)}/rollback`, {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({ deployment_id: deploymentId })
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		return {
			ok: false,
			error: data.error || `Failed to start the rollback: ${res.statusText}`
		}
	}
	return { ok: true, data }
}

export async function restartApp(
	id: string
): Promise<{ ok: boolean; error?: string }> {
	const res = await fetch(`/api/apps/${encodeURIComponent(id)}/restart`, {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' }
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		return {
			ok: false,
			error: data.error || `Failed to restart app: ${res.statusText}`
		}
	}
	return { ok: true }
}

export function getDeployment(depId: string): Promise<DeploymentInfo> {
	return getJSON(`/api/deployments/${encodeURIComponent(depId)}`, 'deployment')
}

export async function cancelDeployment(depId: string): Promise<void> {
	const res = await fetch(
		`/api/deployments/${encodeURIComponent(depId)}/cancel`,
		{
			method: 'POST',
			headers: { 'Content-Type': 'application/json' }
		}
	)
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(
			data.error || `Failed to cancel deployment: ${res.statusText}`
		)
	}
}

export async function deleteApp(
	id: string,
	req: DeleteAppRequest
): Promise<void> {
	const res = await fetch(`/api/apps/${encodeURIComponent(id)}`, {
		method: 'DELETE',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(data.error || `Failed to delete app: ${res.statusText}`)
	}
}

export function streamBuildLogs(
	depId: string,
	handlers: {
		onLog: (chunk: string) => void
		onStatus?: (statusLabel: string) => void
		onDone?: (errorMessage: string) => void
		onError?: () => void
	}
): () => void {
	const es = new EventSource(
		`/api/deployments/${encodeURIComponent(depId)}/logs/stream`
	)
	es.addEventListener('log', (ev) => {
		try {
			handlers.onLog(JSON.parse((ev as MessageEvent).data))
		} catch {
			handlers.onLog((ev as MessageEvent).data)
		}
	})
	es.addEventListener('status', (ev) => {
		try {
			handlers.onStatus?.(JSON.parse((ev as MessageEvent).data))
		} catch {
			handlers.onStatus?.((ev as MessageEvent).data)
		}
	})
	es.addEventListener('done', (ev) => {
		let errMsg = ''
		try {
			errMsg = JSON.parse((ev as MessageEvent).data)
		} catch {
			errMsg = ''
		}
		es.close()
		handlers.onDone?.(errMsg)
	})
	es.onerror = () => {
		es.close()
		handlers.onError?.()
	}
	return () => es.close()
}

interface LogHandlers {
	onLog: (line: string) => void
	onError?: (msg: string) => void
	onDone?: () => void
}

export function streamRuntimeLogs(
	appId: string,
	since: string,
	follow: boolean,
	handlers: LogHandlers
): () => void {
	return streamLogs(
		`/api/apps/${encodeURIComponent(appId)}`,
		{ since },
		follow,
		handlers
	)
}

export function streamDatabaseLogs(
	databaseId: string,
	since: string,
	follow: boolean,
	handlers: LogHandlers
): () => void {
	return streamLogs(databaseURL(databaseId), { since }, follow, handlers)
}

function streamLogs(
	resource: string,
	range: Record<string, string>,
	follow: boolean,
	handlers: LogHandlers
): () => void {
	const params = new URLSearchParams({
		...range,
		follow: follow ? 'true' : 'false'
	})
	const es = new EventSource(`${resource}/logs/stream?${params.toString()}`)
	es.addEventListener('log', (ev) => {
		try {
			handlers.onLog(JSON.parse((ev as MessageEvent).data))
		} catch {
			handlers.onLog((ev as MessageEvent).data)
		}
	})
	es.addEventListener('error', (ev) => {
		const me = ev as MessageEvent
		if (me.data) {
			try {
				handlers.onError?.(JSON.parse(me.data))
			} catch {
				handlers.onError?.(me.data)
			}
		}
		es.close()
	})
	es.addEventListener('done', () => {
		es.close()
		handlers.onDone?.()
	})
	return () => es.close()
}

export async function getDomains(appId: string): Promise<DomainsResponse> {
	const res = await fetch(`/api/apps/${encodeURIComponent(appId)}/domains`)
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(data.error || `Failed to load domains: ${res.statusText}`)
	}
	return data
}

export type DomainsResult =
	| { ok: true; data: DomainsResponse }
	| { ok: false; error: string; fields?: Record<string, string> }

// Saving domains applies the route through Traefik before it is stored (APP-10); a refusal keeps
// the previous domains and returns Traefik's reason or the fields that need a change.
export async function updateDomains(
	appId: string,
	req: UpdateDomainsRequest
): Promise<DomainsResult> {
	const res = await fetch(`/api/apps/${encodeURIComponent(appId)}/domains`, {
		method: 'PUT',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		return {
			ok: false,
			error: data.error || `Failed to save domains: ${res.statusText}`,
			fields: data.fields
		}
	}
	return { ok: true, data }
}

// waiting: only look whether the addresses that wait for DNS point here now.
export async function checkDomainsAgain(
	appId: string,
	waiting = false
): Promise<DomainsResult> {
	const res = await fetch(
		`/api/apps/${encodeURIComponent(appId)}/domains/check${waiting ? '?waiting=1' : ''}`,
		{ method: 'POST' }
	)
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		return {
			ok: false,
			error: data.error || `Failed to check again: ${res.statusText}`
		}
	}
	return { ok: true, data }
}

export type SaveResult<T> =
	| { ok: true; data: T }
	| { ok: false; error: string; fields?: Record<string, string> }

// PUT that, like a domain change, is applied through Traefik before it is stored (APP-10): a
// refusal keeps the previous settings and returns Traefik's reason or the fields to fix.
async function putChecked<T>(
	url: string,
	body: unknown,
	what: string,
	method: 'PUT' | 'POST' | 'PATCH' | 'DELETE' = 'PUT'
): Promise<SaveResult<T>> {
	const res = await fetch(url, {
		method,
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(body)
	})
	const { data, text } = await readJSON<
		T & { error?: string; fields?: Record<string, string> }
	>(res)
	if (!res.ok || !data) {
		return {
			ok: false,
			error: formatAPIError(data, text, res, `Failed to save ${what}`),
			fields: data?.fields
		}
	}
	return { ok: true, data }
}

async function getJSON<T>(url: string, what: string): Promise<T> {
	const res = await fetch(url)
	const { data, text } = await readJSON<T & { error?: string }>(res)
	if (!res.ok || !data) {
		throw new Error(formatAPIError(data, text, res, `Failed to load ${what}`))
	}
	return data
}

export function getRouting(appId: string): Promise<RoutingResponse> {
	return getJSON(
		`/api/apps/${encodeURIComponent(appId)}/routing`,
		'headers and middleware'
	)
}

export function updateHeaders(
	appId: string,
	req: UpdateHeadersRequest
): Promise<SaveResult<RoutingResponse>> {
	return putChecked(
		`/api/apps/${encodeURIComponent(appId)}/headers`,
		req,
		'headers'
	)
}

export function updateMiddleware(
	appId: string,
	req: UpdateMiddlewareRequest
): Promise<SaveResult<RoutingResponse>> {
	return putChecked(
		`/api/apps/${encodeURIComponent(appId)}/middleware`,
		req,
		'middleware'
	)
}

export function getDefaults(): Promise<DefaultsResponse> {
	return getJSON('/api/settings/defaults', 'server defaults')
}

export function updateDefaults(
	req: ServerDefaults
): Promise<SaveResult<DefaultsResponse>> {
	return putChecked('/api/settings/defaults', req, 'server defaults')
}

export function getSystemInfo(): Promise<SystemInfoResponse> {
	return getJSON('/api/system', 'system information')
}

export function getSystemDetails(): Promise<SystemDetailsResponse> {
	return getJSON('/api/system/details', 'what takes up space')
}

export async function runSystemCleanup(): Promise<DiskCleanupResponse> {
	const res = await fetch('/api/system/cleanup', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' }
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(data.error || `Failed to run cleanup: ${res.statusText}`)
	}
	return data
}

export function getCleanupEstimate(): Promise<CleanupEstimateResponse> {
	return getJSON('/api/system/cleanup', 'what a clean-up frees')
}

export function restartTraefik(): Promise<SaveResult<{ success: boolean }>> {
	return putChecked('/api/system/traefik/restart', {}, 'the restart', 'POST')
}

export function getAutomaticChecks(): Promise<AutomaticChecks> {
	return getJSON('/api/settings/checks', 'the automatic checks')
}

export function saveAutomaticChecks(
	checks: Partial<AutomaticChecks>
): Promise<SaveResult<AutomaticChecks>> {
	return putChecked('/api/settings/checks', checks, 'the automatic checks')
}

export function getSigninBlocks(): Promise<SigninProtectionResponse> {
	return getJSON('/api/settings/signin-blocks', 'the blocked addresses')
}

export function unblockSignins(): Promise<
	SaveResult<SigninProtectionResponse>
> {
	return putChecked('/api/settings/signin-blocks', {}, 'this', 'DELETE')
}

export function getHealthChecks(): Promise<HealthChecksResponse> {
	return getJSON('/api/settings/health', 'health checks')
}

export function getUpdates(): Promise<UpdateStatusResponse> {
	return getJSON('/api/updates', 'update status')
}

async function postUpdates(
	url: string,
	body: object | null,
	what: string
): Promise<{ ok: boolean; data?: UpdateStatusResponse; error?: string }> {
	const res = await fetch(url, {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: body ? JSON.stringify(body) : undefined
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		return {
			ok: false,
			error: data.error || `Failed to ${what}: ${res.statusText}`
		}
	}
	return { ok: true, data }
}

export function checkForUpdates() {
	return postUpdates('/api/updates/check', null, 'check for updates')
}

export function applyUpdate(tag: string) {
	const req: UpdateApplyRequest = { tag }
	return postUpdates('/api/updates/apply', req, 'start the update')
}

export async function listProjects(): Promise<ProjectsListResponse> {
	return getJSON('/api/projects?all=true', 'projects')
}

export async function getProject(id: string): Promise<ProjectDetailResponse> {
	return getJSON(`/api/projects/${encodeURIComponent(id)}`, 'project')
}

async function mutateProjectJSON<T>(
	url: string,
	method: 'POST' | 'PUT' | 'PATCH' | 'DELETE',
	body: object,
	what: string
): Promise<T> {
	const res = await fetch(url, {
		method,
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(body)
	})
	const { data, text } = await readJSON<
		T & { error?: string; fields?: Record<string, string> }
	>(res)
	if (!res.ok || !data) {
		throw new ApiError(
			formatAPIError(data, text, res, `Failed to ${what}`),
			res.status,
			data?.fields
		)
	}
	return data as T
}

export function createProject(
	req: CreateProjectRequest
): Promise<ProjectSummary> {
	return mutateProjectJSON('/api/projects', 'POST', req, 'create project')
}

export function updateProject(
	id: string,
	req: UpdateProjectRequest
): Promise<ProjectSummary> {
	return mutateProjectJSON(
		`/api/projects/${encodeURIComponent(id)}`,
		'PATCH',
		req,
		'update project'
	)
}

export function deleteProject(
	id: string,
	req: DeleteProjectRequest
): Promise<{ status: string }> {
	return mutateProjectJSON(
		`/api/projects/${encodeURIComponent(id)}`,
		'DELETE',
		req,
		'delete project'
	)
}

/** Look again whether a project that still shares its network can get one of its own. */
export function retryProjectNetwork(id: string): Promise<ProjectNetworkInfo> {
	return mutateProjectJSON(
		`/api/projects/${encodeURIComponent(id)}/network`,
		'POST',
		{},
		'check the network'
	)
}

export function moveApp(
	appId: string,
	req: MoveAppRequest
): Promise<MoveAppResponse> {
	return mutateProjectJSON(
		`/api/apps/${encodeURIComponent(appId)}/move`,
		'POST',
		req,
		'move app'
	)
}

// nginx on dermaga-vm: new requests failed for 5.7 s and 6.7 s (health check and route switch included)
export const RECREATE_DOWNTIME_ESTIMATE = '~5–10 s'

export async function inspectImage(
	imageRef: string
): Promise<InspectImageResponse> {
	const res = await fetch('/api/images/inspect', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({ image_ref: imageRef })
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(data.error || `Failed to inspect image: ${res.statusText}`)
	}
	return data as InspectImageResponse
}

export async function checkAppImageDigest(
	appId: string
): Promise<CheckDigestResponse> {
	const res = await fetch(
		`/api/apps/${encodeURIComponent(appId)}/image/check`,
		{ method: 'POST' }
	)
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(
			data.error || `Failed to check for new digest: ${res.statusText}`
		)
	}
	return data as CheckDigestResponse
}

export async function listVolumes(): Promise<{ volumes: VolumeInfo[] }> {
	return getJSON('/api/volumes?all=true', 'volumes')
}

export async function createVolume(
	req: CreateVolumeRequest
): Promise<VolumeInfo> {
	return mutateProjectJSON('/api/volumes', 'POST', req, 'create volume')
}

export async function deleteVolume(
	id: string,
	req: DeleteVolumeRequest
): Promise<void> {
	const res = await fetch(`/api/volumes/${encodeURIComponent(id)}`, {
		method: 'DELETE',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(req)
	})
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(data.error || `Failed to delete volume: ${res.statusText}`)
	}
}

export async function listAppVolumes(
	appId: string
): Promise<{ volumes: AppVolumeInfo[] }> {
	return getJSON(
		`/api/apps/${encodeURIComponent(appId)}/volumes`,
		'app volumes'
	)
}

export async function attachAppVolume(
	appId: string,
	req: AttachVolumeRequest
): Promise<AppVolumeInfo> {
	return mutateProjectJSON(
		`/api/apps/${encodeURIComponent(appId)}/volumes`,
		'POST',
		req,
		'attach volume'
	)
}

export async function detachAppVolume(
	appId: string,
	volumeId: string
): Promise<void> {
	const res = await fetch(
		`/api/apps/${encodeURIComponent(appId)}/volumes/${encodeURIComponent(volumeId)}`,
		{ method: 'DELETE' }
	)
	const data = await res.json().catch(() => ({}))
	if (!res.ok) {
		throw new Error(data.error || `Failed to detach volume: ${res.statusText}`)
	}
}

// ---- databases (DB) ----

const databaseURL = (id: string) => `/api/databases/${encodeURIComponent(id)}`
const appDatabasesURL = (appId: string) =>
	`/api/apps/${encodeURIComponent(appId)}/databases`

export function getDatabaseOptions(): Promise<DatabaseOptionsResponse> {
	return getJSON('/api/databases/options', 'database versions')
}

export function listDatabases(): Promise<DatabasesListResponse> {
	return getJSON('/api/databases', 'databases')
}

export function getDatabase(id: string): Promise<DatabaseDetailResponse> {
	return getJSON(databaseURL(id), 'database')
}

export function createDatabase(
	req: CreateDatabaseRequest
): Promise<SaveResult<DatabaseSummary>> {
	return putChecked('/api/databases', req, 'database', 'POST')
}

export function updateDatabase(
	id: string,
	req: UpdateDatabaseRequest
): Promise<SaveResult<DatabaseDetailResponse>> {
	return putChecked(databaseURL(id), req, 'settings', 'PATCH')
}

export function deleteDatabase(
	id: string,
	req: DeleteDatabaseRequest
): Promise<{ success: boolean }> {
	return mutateProjectJSON(databaseURL(id), 'DELETE', req, 'delete database')
}

export function databaseAction(
	id: string,
	action: 'start' | 'stop' | 'restart'
): Promise<{ success: boolean }> {
	return mutateProjectJSON(
		`${databaseURL(id)}/${action}`,
		'POST',
		{},
		`${action} database`
	)
}

export function updateDatabaseEnv(
	id: string,
	env: DatabaseEnvInput[]
): Promise<SaveResult<DatabaseDetailResponse>> {
	return putChecked(`${databaseURL(id)}/env`, { env }, 'variables')
}

export async function copyDatabaseSecret(
	id: string,
	field: 'password' | 'url'
): Promise<string> {
	const res = await mutateProjectJSON<{ value: string }>(
		`${databaseURL(id)}/copy`,
		'POST',
		{ field },
		'copy'
	)
	return res.value
}

export async function copyDatabaseEnv(
	id: string,
	key: string
): Promise<string> {
	const res = await mutateProjectJSON<{ value: string }>(
		`${databaseURL(id)}/env/copy`,
		'POST',
		{ key },
		'copy'
	)
	return res.value
}

export function changeDatabasePassword(
	id: string,
	password: string
): Promise<SaveResult<{ success: boolean }>> {
	return putChecked(
		`${databaseURL(id)}/password`,
		{ password },
		'password',
		'POST'
	)
}

export function getDatabaseLogSummary(
	id: string,
	since: string
): Promise<DatabaseLogSummary> {
	return getJSON(
		`${databaseURL(id)}/logs/summary?since=${encodeURIComponent(since)}`,
		'log'
	)
}

export function putOldDataBack(
	id: string,
	confirm_name: string
): Promise<unknown> {
	return mutateProjectJSON(
		`${databaseURL(id)}/put-back`,
		'POST',
		{ confirm_name },
		'put the old data back'
	)
}

export function checkDatabaseImage(id: string): Promise<CheckDigestResponse> {
	return mutateProjectJSON(
		`${databaseURL(id)}/image/check`,
		'POST',
		{},
		'check for a new digest'
	)
}

export function applyDatabaseImage(
	id: string,
	digest: string
): Promise<{ success: boolean }> {
	return mutateProjectJSON(
		`${databaseURL(id)}/image/apply`,
		'POST',
		{ digest },
		'apply the new digest'
	)
}

// PostgreSQL 18 on dermaga-vm: no answer for at most 2.3 s (DB-8)
export const DATABASE_RECREATE_ESTIMATE = 'about 5 seconds'

export const databaseDumpURL = (id: string) => `${databaseURL(id)}/dump`
export const databaseRawFilesURL = (id: string) =>
	`${databaseURL(id)}/raw-files`

export function listAppDatabases(appId: string): Promise<AppDatabasesResponse> {
	return getJSON(appDatabasesURL(appId), 'linked databases')
}

export function linkDatabase(
	appId: string,
	databaseId: string
): Promise<AppDatabasesResponse> {
	return mutateProjectJSON(
		appDatabasesURL(appId),
		'POST',
		{ database_id: databaseId },
		'link database'
	)
}

export function unlinkDatabase(
	appId: string,
	databaseId: string
): Promise<AppDatabasesResponse> {
	return mutateProjectJSON(
		`${appDatabasesURL(appId)}/${encodeURIComponent(databaseId)}`,
		'DELETE',
		{},
		'unlink database'
	)
}

// ---- M17: references, network, uploads, restores, jobs ----

export function getReferenceOptions(
	appId: string
): Promise<ReferenceOptionsResponse> {
	return getJSON(
		`/api/apps/${encodeURIComponent(appId)}/reference-options`,
		'reference options'
	)
}

export function updateAppNetwork(
	appId: string,
	req: UpdateNetworkRequest
): Promise<AppDetailResponse> {
	return mutateProjectJSON(
		`/api/apps/${encodeURIComponent(appId)}/network`,
		'PUT',
		req,
		'update network mode'
	)
}

export const volumeDownloadURL = (appId: string, volumeId: string) =>
	`/api/apps/${encodeURIComponent(appId)}/volumes/${encodeURIComponent(volumeId)}/download`

export const preRestoreDumpURL = (dbId: string) =>
	`${databaseURL(dbId)}/pre-restore-dump`

export function createUpload(req: CreateUploadRequest): Promise<UploadInfo> {
	return mutateProjectJSON('/api/uploads', 'POST', req, 'start upload')
}

export function getActiveUpload(
	targetKind: 'volume' | 'restore',
	targetId: string
): Promise<ActiveUploadResponse> {
	const q = new URLSearchParams({
		target_kind: targetKind,
		target_id: targetId
	})
	return getJSON(`/api/uploads?${q.toString()}`, 'active upload')
}

export function getUpload(id: string): Promise<UploadInfo> {
	return getJSON(`/api/uploads/${encodeURIComponent(id)}`, 'upload status')
}

export async function putUploadPart(
	id: string,
	offset: number,
	chunk: Uint8Array,
	sha256: string,
	signal?: AbortSignal
): Promise<UploadPartResponse> {
	const res = await fetch(
		`/api/uploads/${encodeURIComponent(id)}/parts?offset=${offset}`,
		{
			method: 'PUT',
			headers: {
				'Content-Type': 'application/octet-stream',
				'X-Part-SHA256': sha256
			},
			body: chunk as BodyInit,
			signal
		}
	)
	const data = (await res.json().catch(() => ({}))) as UploadPartResponse & {
		error?: string
	}
	if (!res.ok) {
		const err = new Error(
			data.error || `Part upload failed (${res.status})`
		) as Error & { status?: number; received?: number }
		err.status = res.status
		if (typeof data.received === 'number') err.received = data.received
		throw err
	}
	return data
}

export function completeUpload(id: string): Promise<UploadInfo> {
	return mutateProjectJSON(
		`/api/uploads/${encodeURIComponent(id)}/complete`,
		'POST',
		{},
		'complete upload'
	)
}

export function cancelUpload(id: string): Promise<{ success: boolean }> {
	return mutateProjectJSON(
		`/api/uploads/${encodeURIComponent(id)}`,
		'DELETE',
		{},
		'cancel upload'
	)
}

export function listRestores(dbId: string): Promise<RestoresResponse> {
	return getJSON(`${databaseURL(dbId)}/restores`, 'restore history')
}

export function listJobs(appId: string): Promise<JobsResponse> {
	return getJSON(`/api/apps/${encodeURIComponent(appId)}/jobs`, 'jobs')
}

export function createJob(appId: string, req: JobRequest): Promise<JobInfo> {
	return mutateProjectJSON(
		`/api/apps/${encodeURIComponent(appId)}/jobs`,
		'POST',
		req,
		'create job'
	)
}

export function updateJob(jobId: string, req: JobRequest): Promise<JobInfo> {
	return mutateProjectJSON(
		`/api/jobs/${encodeURIComponent(jobId)}`,
		'PUT',
		req,
		'update job'
	)
}

export function deleteJob(jobId: string): Promise<{ success: boolean }> {
	return mutateProjectJSON(
		`/api/jobs/${encodeURIComponent(jobId)}`,
		'DELETE',
		{},
		'delete job'
	)
}

export function runJobNow(jobId: string): Promise<JobRunInfo> {
	return mutateProjectJSON(
		`/api/jobs/${encodeURIComponent(jobId)}/run`,
		'POST',
		{},
		'run job'
	)
}

export const listJobRuns = (
	jobId: string,
	limit: number,
	offset: number
): Promise<JobRunsResponse> =>
	getJSON(
		`/api/jobs/${encodeURIComponent(jobId)}/runs?${query({ limit, offset })}`,
		'runs'
	)

export const describeVolume = (
	id: string,
	description: string
): Promise<VolumeInfo> =>
	mutateProjectJSON(
		`/api/volumes/${encodeURIComponent(id)}`,
		'PATCH',
		{ description },
		'save the folder'
	)

export function getNotifications(
	limit = 8,
	offset = 0
): Promise<NotificationsFeedResponse> {
	return getJSON(
		`/api/notifications?limit=${limit}&offset=${offset}`,
		'notifications'
	)
}

export function markNotificationsRead(
	req: MarkNotificationsReadRequest
): Promise<{ updated: number }> {
	return mutateProjectJSON(
		'/api/notifications/read',
		'POST',
		req,
		'mark notifications read'
	)
}

// ---- v0.18: Home and shared variables ----

// Filters that are not set are left out, so the server uses its default.
const query = (values: Record<string, string | number>) =>
	new URLSearchParams(
		Object.entries(values)
			.filter(([, v]) => v !== '')
			.map(([k, v]) => [k, String(v)])
	)

export function listDeployments(
	limit = 25,
	offset = 0,
	filter: {
		project?: string
		result?: string
		period?: string
		q?: string
	} = {}
): Promise<GlobalDeploymentsResponse> {
	return getJSON(
		`/api/deployments?${query({ limit, offset, ...filter })}`,
		'deployments'
	)
}

export const getAppEnvExample = (id: string): Promise<EnvExampleResponse> =>
	getJSON(`${appURL(id)}/env-example`, 'example file')

const appURL = (id: string) => `/api/apps/${encodeURIComponent(id)}`

export function listVersions(
	appId: string,
	limit: number,
	offset: number,
	result = ''
): Promise<AppDeploymentsResponse> {
	return getJSON(
		`${appURL(appId)}/deployments?${query({ limit, offset, result })}`,
		'versions'
	)
}

export const stopApp = (id: string): Promise<AppDetailResponse> =>
	mutateProjectJSON(`${appURL(id)}/stop`, 'POST', {}, 'stop the app')
export const startApp = (id: string): Promise<AppDetailResponse> =>
	mutateProjectJSON(`${appURL(id)}/start`, 'POST', {}, 'start the app')
export const startFreshCopy = (id: string): Promise<DeploymentInfo> =>
	mutateProjectJSON(`${appURL(id)}/copy`, 'POST', {}, 'start a fresh copy')
export const renameApp = (
	id: string,
	req: RenameAppRequest
): Promise<RenameAppResponse> =>
	mutateProjectJSON(`${appURL(id)}/rename`, 'POST', req, 'rename the app')
export const copyAppEnv = (
	id: string,
	req: EnvCopyRequest
): Promise<EnvCopyResponse> =>
	mutateProjectJSON(`${appURL(id)}/env/copy`, 'POST', req, 'copy the value')

export function listDomains(
	limit: number,
	offset = 0,
	filter: {
		project?: string
		status?: '' | 'works' | 'attention'
		q?: string
	} = {}
): Promise<GlobalDomainsResponse> {
	return getJSON(
		`/api/domains?${new URLSearchParams({ limit: String(limit), offset: String(offset), ...filter })}`,
		'domains'
	)
}

export function listProjectsPage(
	limit: number,
	offset: number
): Promise<ProjectsListResponse> {
	return getJSON(`/api/projects?limit=${limit}&offset=${offset}`, 'projects')
}

const projectEnvURL = (id: string) =>
	`/api/projects/${encodeURIComponent(id)}/env`

export function getProjectEnv(id: string): Promise<ProjectEnvResponse> {
	return getJSON(projectEnvURL(id), 'shared variables')
}

export function saveProjectEnv(
	id: string,
	req: UpdateProjectEnvRequest
): Promise<UpdateProjectEnvResponse> {
	return mutateProjectJSON(
		projectEnvURL(id),
		'PUT',
		req,
		'save the shared variable'
	)
}

export function deleteProjectEnv(
	id: string,
	key: string,
	version: number
): Promise<UpdateProjectEnvResponse> {
	return mutateProjectJSON(
		`${projectEnvURL(id)}/${encodeURIComponent(key)}?version=${version}`,
		'DELETE',
		{},
		'delete the shared variable'
	)
}

export function copyProjectEnv(
	id: string,
	req: EnvCopyRequest
): Promise<EnvCopyResponse> {
	return mutateProjectJSON(
		`${projectEnvURL(id)}/copy`,
		'POST',
		req,
		'copy the value'
	)
}

export function getNotificationSettings(): Promise<NotificationSettingsResponse> {
	return getJSON('/api/settings/notifications', 'the alerts')
}

export function saveNotificationSettings(
	req: UpdateNotificationSettingsRequest
): Promise<SaveResult<NotificationSettingsResponse>> {
	return putChecked('/api/settings/notifications', req, 'the alerts')
}

export async function testNotification(
	channel: 'email' | 'webhook'
): Promise<TestNotificationResult> {
	const res = await putChecked<TestNotificationResponse>(
		'/api/settings/notifications/test',
		{ channel },
		'the test',
		'POST'
	)
	if (!res.ok) return { channel, ok: false, error: res.error }
	return (
		res.data.results[0] ?? { channel, ok: false, error: 'No answer came back.' }
	)
}
