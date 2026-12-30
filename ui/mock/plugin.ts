import type { Plugin } from 'vite'
import {
	buildAppEnvMetadata,
	createMockState,
	isoAgo,
	nameWebsites,
	OWN_NETWORK,
	PROJECT_COLORS,
	STEADY,
	stepsFor,
	type MockAppRecord,
	type StoredSecretVar,
	mockBackup,
	type MockDatabaseRecord,
	type MockDeploymentRecord,
	type MockState
} from './data.js'
import {
	canvasDatabaseLog,
	canvasExample,
	canvasNow,
	canvasSkipped,
	canvasSpace,
	canvasUpdate
} from './canvas.js'
import type {
	BackupDestinationView,
	BackupSchedule,
	DatabaseBackupsResponse
} from '../src/lib/backups.js'
import {
	MOCK_SCENARIOS,
	type AccessSettingsResponse,
	type ActiveSessionsResponse,
	type ActiveUploadResponse,
	type AppDatabasesResponse,
	type AppDetailResponse,
	type AppsListResponse,
	type AppVolumeInfo,
	type AttachVolumeRequest,
	type AuditLogsResponse,
	type AutomaticChecks,
	type CleanupEstimateResponse,
	type HookDomainDNSInfo,
	type PanelSettingsRequest,
	type SigninProtectionResponse,
	type CheckDigestResponse,
	type CreateAppRequest,
	type CreateAppResponse,
	type CreateDatabaseRequest,
	type CreateProjectRequest,
	type CreateVolumeRequest,
	type DatabaseCopyRequest,
	type DatabaseCopyResponse,
	type DatabaseDetailResponse,
	type DatabaseEnvCopyRequest,
	type DatabaseEnvCopyResponse,
	type DatabaseLogSummary,
	type DatabaseOptionsResponse,
	type DatabasesListResponse,
	type DefaultsResponse,
	type DeploymentInfo,
	type DomainCheckResponse,
	type DomainsResponse,
	type EnvCopyRequest,
	type EnvCopyResponse,
	type EnvExampleResponse,
	type GitHubCallbackResponse,
	type GitHubDisconnectResponse,
	type GitHubManifestStartResponse,
	type GitHubStatusResponse,
	type GlobalDeploymentItem,
	type GlobalDeploymentsResponse,
	type GlobalDomainItem,
	type GlobalDomainsResponse,
	type HealthChecksResponse,
	type InspectImageResponse,
	type JobInfo,
	type JobRunInfo,
	type JobsResponse,
	type LoginRequest,
	type LoginResponse,
	type MarkNotificationsReadRequest,
	type MemoryCheckResponse,
	type MockScenario,
	type MoveAppResponse,
	type NotificationSettingsResponse,
	type NotificationsFeedResponse,
	type PanelSettingsResponse,
	type ProjectDetailResponse,
	type ProjectEnvResponse,
	type ProjectEnvVarView,
	type ProjectsListResponse,
	type ProjectNetworkInfo,
	type ProjectSummary,
	type ReferenceOptionsResponse,
	type RenameAppResponse,
	type RenameAppRequest,
	type RepoBranchesResponse,
	type RepoInspectResponse,
	type RestoresResponse,
	type RollbackPreview,
	type RoutingResponse,
	type ServerStatus,
	type ServerWarning,
	type ServiceLinkInfo,
	type SessionInfo,
	type SetupStepResponse,
	type SetupTOTPInitResponse,
	type SystemDetailsResponse,
	type SystemInfoResponse,
	type TestNotificationRequest,
	type TestNotificationResponse,
	type UpdateAppEnvRequestV2,
	type UpdateDatabaseRequest,
	type UpdateAppSettingsRequest,
	type UpdateNetworkRequest,
	type UpdateDomainsRequest,
	type UpdateNotificationSettingsRequest,
	type UpdateProjectEnvRequest,
	type UpdateProjectEnvResponse,
	type UpdateProjectRequest,
	type UpdateStatusResponse,
	type UpdateVolumeRequest,
	type UploadInfo,
	type UploadPartResponse,
	type VolumeInfo
} from './types.js'

interface MiddlewareReq extends AsyncIterable<Uint8Array | string> {
	url?: string
	method?: string
	headers: Record<string, string | string[] | undefined>
}

interface MiddlewareRes {
	statusCode: number
	setHeader(name: string, value: string): unknown
	write(chunk: string): unknown
	end(chunk?: string): unknown
}

function isMockEnabled(): boolean {
	const proc = (
		globalThis as { process?: { env?: Record<string, string | undefined> } }
	).process
	return proc?.env?.DERMAGA_MOCK === '1'
}

const DEFAULT_LIMIT = 25
const MAX_LIMIT = 100

function sendJSON<T>(res: MiddlewareRes, status: number, body: T): void {
	res.statusCode = status
	res.setHeader('Content-Type', 'application/json; charset=utf-8')
	res.end(JSON.stringify(body))
}

function sendError(res: MiddlewareRes, status: number, error: string): void {
	sendJSON<{ error: string }>(res, status, { error })
}

async function readJSON<T>(req: MiddlewareReq): Promise<T> {
	const decoder = new TextDecoder()
	let raw = ''
	for await (const chunk of req) {
		raw +=
			typeof chunk === 'string'
				? chunk
				: decoder.decode(chunk, { stream: true })
	}
	raw += decoder.decode()
	raw = raw.trim()
	return (raw ? JSON.parse(raw) : {}) as T
}

interface PageResult<T> {
	items: T[]
	total: number
	limit: number
	offset: number
}

// A variable that is a part of another service, as the server names it (APP-13).
function referenceOf(
	state: MockState,
	input: UpdateAppEnvRequestV2['env'][number]
): Pick<StoredSecretVar, 'source'> &
	Partial<Pick<StoredSecretVar, 'reference'>> {
	const r = input.reference
	if (!r) return { source: 'app' }
	const all = r.target_kind === 'app' ? state.apps : state.databases
	const target = all.find((x) => x.summary.id === r.target_id)
	return {
		source: 'reference',
		reference: { ...r, target_name: target?.summary.name ?? '' }
	}
}

// App ID: the path prefix and whether the app sees it.

const LINK_VARS = [
	'DATABASE_URL',
	'PGHOST',
	'PGPORT',
	'PGUSER',
	'PGPASSWORD',
	'PGDATABASE'
]

function parsePagination(
	params: URLSearchParams,
	allowAll = false
):
	| { ok: true; limit: number; offset: number; all: boolean }
	| { ok: false; error: string } {
	if (allowAll && params.get('all') === 'true') {
		return { ok: true, limit: 1000, offset: 0, all: true }
	}
	let limit = DEFAULT_LIMIT
	let offset = 0
	const rawLimit = params.get('limit')
	if (rawLimit !== null && rawLimit !== '') {
		if (!/^-?\d+$/.test(rawLimit)) {
			return { ok: false, error: 'limit must be an integer' }
		}
		limit = Number(rawLimit)
		if (limit < 1) {
			return { ok: false, error: 'limit must be at least 1' }
		}
		if (limit > MAX_LIMIT) {
			limit = MAX_LIMIT
		}
	}
	const rawOffset = params.get('offset')
	if (rawOffset !== null && rawOffset !== '') {
		if (!/^-?\d+$/.test(rawOffset)) {
			return { ok: false, error: 'offset must be an integer' }
		}
		offset = Number(rawOffset)
		if (offset < 0) {
			return { ok: false, error: 'offset must be 0 or greater' }
		}
	}
	return { ok: true, limit, offset, all: false }
}

function paginate<T>(list: T[], limit: number, offset: number): PageResult<T> {
	return {
		items: list.slice(offset, offset + limit),
		total: list.length,
		limit,
		offset
	}
}

function isValidScenario(value: string | null): value is MockScenario {
	return value !== null && MOCK_SCENARIOS.includes(value as MockScenario)
}

function projectEnvViews(
	state: MockState,
	projectId: string
): ProjectEnvVarView[] {
	const rec = state.project_env[projectId]
	if (!rec) return []
	const projectApps = state.apps.filter(
		(a) => a.summary.project_id === projectId
	)
	const sharedWith = projectApps.map((a) => a.summary.name)
	return rec.vars.map((v) => ({
		key: v.key,
		runtime: v.runtime,
		build_time: v.build_time,
		shared_with: sharedWith,
		overridden_by: projectApps
			.filter((a) => a.env.some((e) => e.key === v.key))
			.map((a) => a.summary.name)
	}))
}

function projectEnvUpdatedAt(state: MockState, projectId: string): string {
	const rec = state.project_env[projectId]
	if (!rec || rec.vars.length === 0) return ''
	return rec.vars.reduce(
		(latest, v) => (v.updated_at > latest ? v.updated_at : latest),
		''
	)
}

function notificationSettingsPublic(
	state: MockState
): NotificationSettingsResponse {
	const s = state.notification_settings
	return {
		smtp: { ...s.smtp },
		has_webhook: s.has_webhook,
		webhook_host: s.webhook_host,
		webhook_format: 'auto',
		events: structuredClone(s.events),
		updated_at: s.updated_at
	}
}

function buildAppDetail(
	state: MockState,
	app: MockAppRecord
): AppDetailResponse {
	return {
		...app.summary,
		containerfile_path: app.containerfile_path,
		build_context: app.build_context,
		health_path: app.health_path,
		health_cmd: app.health_cmd,
		health_timeout_sec: app.health_timeout_sec,
		health_consecutive: app.health_consecutive,
		health_interval_sec: app.health_interval_sec ?? 1,
		health_try_timeout_sec: app.health_try_timeout_sec ?? 5,
		memory_limit: app.memory_limit,
		cpu_limit: app.cpu_limit,
		pids_limit: app.pids_limit,
		read_only_root: app.read_only_root,
		add_capabilities: app.add_capabilities,
		auto_deploy: app.auto_deploy,
		watch_paths: app.watch_paths,
		command: app.command,
		release_command: app.release_command,
		internal_address: app.internal_address,
		active_release_id: app.active_release_id,
		env_version: app.env_version,
		env: buildAppEnvMetadata(state, app),
		deployments: state.deployments.filter((d) => d.app_id === app.summary.id),
		updated_at: app.updated_at
	}
}

function buildDatabaseDetail(
	state: MockState,
	db: MockDatabaseRecord
): DatabaseDetailResponse {
	const linkedApps = state.apps
		.filter((a) => a.linked_database_ids.includes(db.summary.id))
		.map((a) => ({ id: a.summary.id, name: a.summary.name, connected: true }))
	const last = state.backup_runs[db.summary.id]?.find(
		(r) => r.status === 'succeeded'
	)
	return {
		database: db.summary,
		host: db.summary.name,
		port: 5432,
		internal_address: `${db.summary.name}:5432`,
		volume_id: `vol_db_${db.summary.name}`,
		volume_name: `db-${db.summary.name}-data`,
		mount_path: '/var/lib/postgresql/data',
		size_bytes: 2_100_000_000,
		memory_limit: db.memory_limit,
		cpu_limit: db.cpu_limit,
		pids_limit: db.pids_limit,
		cache_memory: db.cache_memory,
		max_connections: db.max_connections,
		local_port: db.local_port,
		free_bytes: 38_000_000_000,
		username: db.username,
		database_name: db.database_name,
		backup: {
			state: last ? 'safe' : 'none',
			last_good_at: last?.started_at,
			next_at: last
				? new Date(Date.parse(last.started_at) + 86_400_000).toISOString()
				: '',
			elsewhere: Boolean(last)
		},
		env_keys: db.env.map((e) => e.key),
		linked_apps: linkedApps
	}
}

function buildRouting(app: MockAppRecord, canvas = false): RoutingResponse {
	return {
		own_headers: false,
		headers: [],
		default_headers: [
			{ name: 'X-Content-Type-Options', value: 'nosniff' },
			{ name: 'X-Frame-Options', value: 'SAMEORIGIN' },
			{ name: 'Referrer-Policy', value: 'strict-origin-when-cross-origin' }
		],
		compress: true,
		rate_limit: 'default',
		rate_average: 100,
		rate_burst: 200,
		default_rate_limit_off: false,
		default_rate_average: 100,
		default_rate_burst: 200,
		basic_auth: [],
		ip_allowlist: [],
		max_body_mb: 0,
		max_body_limit_mb: 32,
		live: Boolean(app.active_release_id),
		...(canvas && {
			own_headers: true,
			headers: [
				{
					name: 'Strict-Transport-Security',
					value: 'max-age=31536000; includeSubDomains'
				},
				{ name: 'X-Content-Type-Options', value: 'nosniff' },
				{ name: 'Referrer-Policy', value: 'strict-origin-when-cross-origin' },
				{
					name: 'Content-Security-Policy',
					value: "default-src 'self'; img-src 'self' data: cdn.example.com"
				}
			],
			rate_limit: 'custom',
			rate_average: 20,
			rate_burst: 40,
			max_body_mb: 30
		})
	}
}

function buildServerStatus(state: MockState): ServerStatus {
	const warnings: ServerWarning[] = state.notifications
		.filter((n) => !n.read && n.severity !== 'info')
		.map((n) => ({
			category:
				n.event === 'app_crash'
					? 'app'
					: n.event === 'disk_high'
						? 'disk'
						: n.event === 'cert_renewal_failing' || n.event === 'dns_problem'
							? 'certificate'
							: 'doctor',
			severity: n.severity === 'error' ? 'fail' : 'warn',
			message: n.title,
			href: n.href
		}))
	return {
		version: '0.17.1',
		commit: '98db0bd',
		started_at: new Date(Date.now() - 60 * 60 * 24 * 12 * 1000).toISOString(),
		uptime_sec: 60 * 60 * 24 * 12,
		database_ok: true,
		schema_version: 20,
		total_memory: 2_147_483_648,
		used_memory: 820_000_000,
		daemon_rss: 21_400_000,
		certificate_warnings: state.domains
			.filter((d) => d.certificate.expiring_soon)
			.map((d) => `${d.domain} certificate expires soon`),
		warnings
	}
}

function buildSystemInfo(state: MockState): SystemInfoResponse {
	const highDisk = state.scenario === 'failed-deploy'
	const usedPct = highDisk ? 87 : 41
	const canvas = state.scenario.startsWith('canvas')
	const total = canvas ? 75_000_000_000 : 42_949_672_960
	const used = canvas ? 18_000_000_000 : Math.round((total * usedPct) / 100)
	return {
		version: canvas ? '0.16.0' : '0.17.1',
		commit: '98db0bd',
		schema_version: canvas ? 13 : 22,
		podman_version: '5.4.2',
		traefik_status: 'running',
		host_uptime_sec: 60 * 60 * 24 * (canvas ? 21 : 12),
		cpu_cores: 2,
		cpu_percent: 12,
		system: 'Debian 13',
		address: state.server_ip,
		traefik_version: 'v3.7.20',
		load_1m: '0.24',
		load_5m: '0.18',
		load_15m: '0.15',
		mem_total_bytes: canvas ? 3_800_000_000 : 2_147_483_648,
		mem_available_bytes: canvas ? 2_400_000_000 : 1_327_483_648,
		swap_total_bytes: canvas ? 0 : 1_073_741_824,
		swap_used_bytes: 0,
		reboot_required: false,
		disk: {
			total_bytes: total,
			used_bytes: used,
			avail_bytes: canvas ? 38_000_000_000 : total - used,
			used_percent: usedPct
		}
	}
}

function buildSystemDetails(state: MockState): SystemDetailsResponse {
	return {
		pending_security_updates: 0,
		categories: state.scenario.startsWith('canvas')
			? canvasSpace
			: [
					{
						key: 'app_versions',
						label: 'App versions',
						size_bytes: 4_200_000_000
					},
					{
						key: 'system',
						label: 'System',
						size_bytes: Math.max(
							0,
							buildSystemInfo(state).disk.used_bytes - 5_252_000_000
						)
					},
					{ key: 'files', label: 'Your files', size_bytes: 820_000_000 },
					{
						key: 'leftovers',
						label: 'Build leftovers',
						size_bytes: 190_000_000
					},
					{ key: 'logs', label: 'Logs', size_bytes: 42_000_000 }
				]
	}
}

function buildGitHubStatus(state: MockState): GitHubStatusResponse {
	return {
		connected: state.github_connected,
		hook_domain: state.panel_domain,
		panel_domain: state.panel_domain,
		on_panel_domain: true,
		app: state.github_connected
			? {
					id: 1,
					name: 'dermaga-example',
					slug: 'dermaga-example',
					html_url: 'https://github.com/apps/dermaga-example',
					install_url:
						'https://github.com/apps/dermaga-example/installations/new'
				}
			: undefined,
		installations: state.github_connected
			? [
					{
						id: 1,
						account_login: 'acme',
						account_type: 'Organization',
						repository_selection: 'selected',
						html_url: 'https://github.com/acme'
					}
				]
			: [],
		repositories: state.github_connected
			? (state.scenario === 'canvas'
					? ([
							...state.repositories,
							['gallery', 60],
							['gallery-worker', 60]
						] as [string, number][])
					: state.repositories
				).map(([name, minutes], i) => ({
					id: 101 + i,
					installation_id: 1,
					full_name: `acme/${name}`,
					owner: 'acme',
					name,
					private: true,
					default_branch: 'main',
					html_url: `https://github.com/acme/${name}`,
					used_by: state.apps
						.filter((a) => a.summary.repo_full_name === `acme/${name}`)
						.map(({ summary: a }) => ({
							app_id: a.id,
							app: a.name,
							project: a.project_name,
							branch: a.branch || 'main'
						})),
					pushed_at: new Date(
						(state.scenario.startsWith('canvas') ? canvasNow : Date.now()) -
							minutes * 60_000
					).toISOString()
				}))
			: [],
		last_ignored_push:
			state.github_connected && state.scenario.startsWith('canvas')
				? canvasSkipped
				: undefined
	}
}

function streamNamedSSE(
	res: MiddlewareRes,
	events: Array<{ event: string; data: string }>,
	open = false // more lines may follow
): void {
	res.statusCode = 200
	res.setHeader('Content-Type', 'text/event-stream; charset=utf-8')
	res.setHeader('Cache-Control', 'no-cache')
	res.setHeader('Connection', 'keep-alive')
	for (const ev of events) {
		res.write(`event: ${ev.event}\ndata: ${JSON.stringify(ev.data)}\n\n`)
	}
	if (!open) res.end()
}

function startMockDeployLifecycle(
	state: MockState,
	app: MockAppRecord,
	dep: MockDeploymentRecord,
	shouldFail: boolean
): void {
	const steps: Array<{ status: string; label: string; delay: number }> = [
		{ status: 'building', label: 'Building', delay: 250 },
		{ status: 'starting', label: 'Starting', delay: 550 },
		{ status: 'probing', label: 'Checking health', delay: 850 },
		{ status: 'switching', label: 'Switching traffic', delay: 1150 }
	]
	for (const step of steps) {
		setTimeout(() => {
			if (dep.status === 'cancelled') return
			if (shouldFail && step.status === 'probing') {
				dep.status = 'failed'
				dep.status_label = 'Failed'
				dep.error_message = 'Health check failed during mock deploy.'
				dep.finished_at = new Date().toISOString()
				dep.steps = stepsFor(dep)
				app.summary.last_deployment = dep
				return
			}
			dep.status = step.status
			dep.status_label = step.label
			dep.steps = stepsFor(dep)
		}, step.delay)
	}
	if (!shouldFail) {
		setTimeout(() => {
			if (dep.status === 'cancelled') return
			for (const other of state.deployments) {
				if (
					other.app_id === app.summary.id &&
					other.id !== dep.id &&
					other.status === 'active'
				) {
					other.status = 'inactive'
					other.status_label = 'Previous'
				}
			}
			dep.status = 'active'
			dep.status_label = 'Live'
			dep.finished_at = new Date().toISOString()
			dep.steps = stepsFor(dep)
			dep.rollback_eligible = true
			app.active_release_id = dep.id
			app.summary.live_release_number = dep.release_number
			app.summary.last_deployment = dep
			app.summary.runtime = {
				state: 'running',
				uptime_sec: 5,
				restart_count: 0,
				...STEADY,
				cpu_percent: '0.6%',
				memory_usage: '128 MiB',
				memory_percent: '25.0%'
			}
		}, 1450)
	}
}

// The boards are drawn on 23 Dec 2026: pages of that scenario run on that clock.
function setClock(res: MiddlewareRes, now: number): void {
	const script = `<head><script>{const D=Date,o=${now}-D.now();globalThis.Date=class extends D{constructor(...a){a.length?super(...a):super(D.now()+o)}static now(){return D.now()+o}}}</script>`
	const patch = (chunk: unknown) => {
		if (!chunk) return chunk
		const text =
			typeof chunk === 'string'
				? chunk
				: new TextDecoder().decode(chunk as Uint8Array)
		return text.includes('<head>') ? text.replace('<head>', script) : chunk
	}
	const raw = res as unknown as {
		write: (c: unknown, ...r: unknown[]) => boolean
		end: (c?: unknown, ...r: unknown[]) => void
		setHeader: (k: string, v: unknown) => unknown
	}
	const { write, end, setHeader } = raw
	raw.write = (c, ...r) => write.call(raw, patch(c), ...r)
	raw.end = (c, ...r) => end.call(raw, patch(c), ...r)
	// The page grows by the script, so its old length is wrong.
	raw.setHeader = (k, v) =>
		k.toLowerCase() === 'content-length' ? raw : setHeader.call(raw, k, v)
}

// Which versions a result filter keeps (store.ValidResult).
const panelAddress = (state: MockState): GlobalDomainItem => ({
	app_id: '',
	app_name: '',
	project_id: '',
	project_name: '',
	domain: state.panel_domain,
	role: 'panel',
	live: true,
	dns_verified: true,
	certificate: {
		status: 'active',
		expires_at: new Date(2027, 1, 20, 12).toISOString(),
		expiring_soon: false
	}
})

const RESULTS: Record<string, (d: MockDeploymentRecord) => boolean> = {
	'': () => true,
	online: (d) => d.status === 'active',
	failed: (d) => d.status === 'failed',
	skipped: (d) => ['skipped', 'cancelled', 'superseded'].includes(d.status),
	versions: (d) => d.status !== 'skipped'
}

function startFreshCopy(
	state: MockState,
	app: MockAppRecord
): MockDeploymentRecord {
	const live = state.deployments.find((d) => d.id === app.active_release_id)
	const dep: MockDeploymentRecord = {
		id: state.nextId('dep'),
		app_id: app.summary.id,
		app_name: app.summary.name,
		display_name: app.summary.name,
		project_id: app.summary.project_id,
		project_name: app.summary.project_name,
		source_type: app.summary.source_type,
		branch: app.summary.branch,
		release_number:
			Math.max(
				0,
				...state.deployments
					.filter((d) => d.app_id === app.summary.id)
					.map((d) => d.release_number)
			) + 1,
		status: 'queued',
		status_label: 'Queued',
		trigger: 'copy',
		triggered_by: 'admin',
		commit_hash: live?.commit_hash ?? '',
		commit_message: live?.commit_message ?? '',
		started_at: new Date().toISOString(),
		rollback_eligible: false
	}
	state.deployments.unshift(dep)
	app.summary.last_deployment = dep
	startMockDeployLifecycle(state, app, dep, false)
	return dep
}

// Links between the apps and databases of one project (APP-13).
function projectLinks(state: MockState, projectId: string): ServiceLinkInfo[] {
	const apps = state.apps.filter((a) => a.summary.project_id === projectId)
	return apps.flatMap((a) => [
		...a.linked_database_ids.map((id) => ({
			from_app_id: a.summary.id,
			to_kind: 'database',
			to_id: id,
			variable: 'DATABASE_URL'
		})),
		...(a.linked_app_ids ?? []).map((id) => ({
			from_app_id: a.summary.id,
			to_kind: 'app',
			to_id: id,
			variable: a.env.find((e) => e.source === 'reference')?.key ?? 'SEARCH_URL'
		}))
	])
}

// Looks like a QR code, but no phone can read it.
const MOCK_QR = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-2 -2 25 25"><path fill="#fff" d="M-2-2h25v25h-25z"/><path d="${Array.from(
	{ length: 441 },
	(_, i) => {
		const [x, y] = [i % 21, Math.floor(i / 21)]
		const [cx, cy] = [x > 13 ? x - 14 : x, y > 13 ? y - 14 : y]
		const finder = cx < 7 && cy < 7 && !(x > 13 && y > 13)
		const ring = Math.max(Math.abs(cx - 3), Math.abs(cy - 3))
		const dark = finder ? ring !== 2 : (x * 7 + y * 13 + x * y) % 5 < 2
		return dark ? `M${x} ${y}h1v1h-1z` : ''
	}
).join('')}"/></svg>`

const MOCK_UPDATE = {
	tag: 'v0.18.0',
	prerelease: false,
	published_at: new Date().toISOString(),
	url: 'https://github.com/example/dermaga/releases/tag/v0.18.0',
	notes: 'UI rewrite to the canvas.',
	upgrade_notes: ''
}

export function mockApiPlugin(): Plugin {
	const enabled = isMockEnabled()
	let state: MockState = createMockState('normal')
	const uploads = new Map<string, UploadInfo>()
	const routingByApp = new Map<string, RoutingResponse>()
	const envExamplesByRepo: Record<string, EnvExampleResponse> = {
		'acme/shop': {
			found: true,
			path: '.env.example',
			entries: [
				{ key: 'NODE_ENV', value: 'production', already_set: false },
				{ key: 'PORT', value: '3333', already_set: false },
				{ key: 'APP_KEY', value: '', already_set: false },
				{ key: 'DB_HOST', value: 'localhost', already_set: false },
				{ key: 'MAIL_FROM', value: 'hello@example.com', already_set: false },
				{ key: 'SENTRY_DSN', value: '', already_set: false },
				{ key: 'LOG_LEVEL', value: 'info', already_set: false },
				{ key: 'CACHE_VIEWS', value: 'true', already_set: false }
			],
			skipped: [],
			invalid: []
		}
	}

	function switchScenario(next: MockScenario): void {
		state = createMockState(next)
		uploads.clear()
		routingByApp.clear()
	}

	return {
		name: 'dermaga-mock-api',
		apply: 'serve',
		configureServer(server) {
			if (!enabled) return

			console.log(
				`[dermaga mock] active (scenario: ${state.scenario}). Switch via POST /__mock/scenario or ?__scenario=<name>.`
			)

			server.middlewares.use(async (rawReq, rawRes, next) => {
				const req = rawReq as unknown as MiddlewareReq
				const res = rawRes as unknown as MiddlewareRes
				const rawUrl = req.url ?? '/'
				const url = new URL(rawUrl, 'http://localhost')
				const path = url.pathname
				const method = (req.method ?? 'GET').toUpperCase()

				const qScenario = url.searchParams.get('__scenario')
				if (isValidScenario(qScenario) && qScenario !== state.scenario) {
					switchScenario(qScenario)
				}
				const hScenario = req.headers['x-mock-scenario']
				if (
					typeof hScenario === 'string' &&
					isValidScenario(hScenario) &&
					hScenario !== state.scenario
				) {
					switchScenario(hScenario)
				}

				if (path === '/__mock/review' && method === 'GET') {
					const rawHtml =
						'<!doctype html><html lang="en"><head><meta charset="utf-8" /><meta name="viewport" content="width=device-width,initial-scale=1" /><title>dermaga • Component review</title></head><body><div id="app"></div><script type="module" src="/mock/review.ts"></script></body></html>'
					const transformed = await server.transformIndexHtml(rawUrl, rawHtml)
					res.statusCode = 200
					res.setHeader('Content-Type', 'text/html; charset=utf-8')
					return res.end(transformed)
				}

				if (path === '/__mock/scenario') {
					if (method === 'GET') {
						return sendJSON(res, 200, {
							scenario: state.scenario,
							scenarios: MOCK_SCENARIOS
						})
					}
					if (method === 'POST') {
						const body = await readJSON<{ scenario?: string }>(req)
						if (!isValidScenario(body.scenario ?? null)) {
							return sendError(
								res,
								400,
								`unknown scenario; expected one of: ${MOCK_SCENARIOS.join(', ')}`
							)
						}
						switchScenario(body.scenario as MockScenario)
						return sendJSON(res, 200, {
							scenario: state.scenario,
							scenarios: MOCK_SCENARIOS
						})
					}
				}

				if (path === '/__mock/reset' && method === 'POST') {
					switchScenario(state.scenario)
					return sendJSON(res, 200, { scenario: state.scenario })
				}

				if (!path.startsWith('/api/')) {
					if (state.scenario.startsWith('canvas') && method === 'GET')
						setClock(res, canvasNow)
					return next()
				}

				nameWebsites(state)

				if (state.scenario === 'slow') {
					await new Promise((r) => setTimeout(r, 900))
				}

				if (
					state.scenario === 'api-error' &&
					path !== '/api/auth/session' &&
					path !== '/api/auth/login' &&
					path !== '/api/health'
				) {
					return sendError(
						res,
						500,
						'Mock API error scenario: simulated daemon failure.'
					)
				}

				// --- Health & Auth ---
				if (path === '/api/health' && method === 'GET') {
					return sendJSON(res, 200, { ok: true, version: '0.17.1-mock' })
				}
				if (path === '/api/auth/session' && method === 'GET') {
					return sendJSON<SessionInfo>(res, 200, {
						authenticated: state.authenticated,
						totp_enabled: state.totp_enabled,
						expires_at: state.session.expires_at
					})
				}
				if (path === '/api/auth/login' && method === 'POST') {
					const body = await readJSON<LoginRequest>(req)
					if (!body.password) {
						return sendJSON<LoginResponse>(res, 400, {
							success: false,
							error: 'Password is required.'
						})
					}
					if (state.totp_enabled && !body.totp_code) {
						return sendJSON<LoginResponse>(res, 401, {
							success: false,
							totp_required: true
						})
					}
					// The password "wrong" and the code 000000 show the failed state.
					if (body.password === 'wrong' || body.totp_code === '000000') {
						return sendJSON<LoginResponse>(res, 401, {
							success: false,
							error: 'Invalid credentials'
						})
					}
					state.authenticated = true
					state.session.authenticated = true
					state.addAudit('login', 'Signed in to panel (mock)')
					return sendJSON<LoginResponse>(res, 200, { success: true })
				}
				if (path === '/api/auth/logout' && method === 'POST') {
					state.authenticated = false
					state.session.authenticated = false
					return sendJSON(res, 200, { ok: true })
				}
				if (path === '/api/auth/sessions' && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.sessions, page.limit, page.offset)
					return sendJSON<
						ActiveSessionsResponse & {
							total: number
							limit: number
							offset: number
						}
					>(res, 200, {
						sessions: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				const sessDelete = path.match(/^\/api\/auth\/sessions\/([^/]+)$/)
				if (sessDelete && method === 'DELETE') {
					state.sessions = state.sessions.filter((s) => s.id !== sessDelete[1])
					return sendJSON<SetupStepResponse>(res, 200, { success: true })
				}
				if (path === '/api/auth/sessions/revoke-others' && method === 'POST') {
					state.sessions = state.sessions.filter((s) => s.current)
					return sendJSON<SetupStepResponse>(res, 200, { success: true })
				}

				// --- Settings: Access, Password, TOTP, Panel, GitHub, Defaults, Health, Notifications ---
				if (path === '/api/settings/access' && method === 'GET') {
					return sendJSON<AccessSettingsResponse>(res, 200, {
						address: state.server_ip,
						port: 22,
						laptop_command: "sh -c 'echo Already saved'",
						direct_ssh: `ssh -N -L 7070:127.0.0.1:7070 ${state.scenario.startsWith('canvas') ? 'admin' : 'server'}@${state.server_ip}`,
						panel_url: 'http://localhost:7070',
						windows_hint: 'Run the command in PowerShell.',
						mobile_hint: `Open https://${state.panel_domain} in your mobile browser.`
					})
				}
				if (path === '/api/settings/password' && method === 'POST') {
					state.addAudit('password_change', 'Changed admin password (mock)')
					return sendJSON<SetupStepResponse>(res, 200, { success: true })
				}
				if (path === '/api/settings/totp/init' && method === 'POST') {
					return sendJSON<SetupTOTPInitResponse>(res, 200, {
						secret: 'JBSWY3DPEHPK3PXP',
						otpauth_uri: `otpauth://totp/dermaga:admin?secret=JBSWY3DPEHPK3PXP&issuer=dermaga`,
						qr_svg: MOCK_QR
					})
				}
				if (path === '/api/settings/totp/enable' && method === 'POST') {
					state.totp_enabled = true
					state.session.totp_enabled = true
					state.addAudit(
						'totp_enable',
						'Enabled two-factor authentication (mock)'
					)
					return sendJSON<SetupStepResponse>(res, 200, { success: true })
				}
				if (path === '/api/settings/totp/disable' && method === 'POST') {
					state.totp_enabled = false
					state.session.totp_enabled = false
					state.addAudit(
						'totp_disable',
						'Disabled two-factor authentication (mock)'
					)
					return sendJSON<SetupStepResponse>(res, 200, { success: true })
				}
				if (path === '/api/settings/panel' && method === 'GET') {
					return sendJSON<PanelSettingsResponse>(res, 200, {
						panel_domain: state.panel_domain,
						server_ip: state.server_ip,
						on_panel_domain: true,
						certificate: {
							status: 'active',
							expires_at: state.scenario.startsWith('canvas')
								? new Date(2027, 2, 22, 12).toISOString()
								: new Date(Date.now() + 60 * 86_400_000).toISOString(),
							expiring_soon: false
						},
						webhook_url: state.github_connected
							? `https://${state.panel_domain}/hooks/github-app`
							: undefined
					})
				}
				if (path === '/api/settings/panel/check' && method === 'POST') {
					const body = await readJSON<{ domain?: string }>(req)
					return sendJSON<HookDomainDNSInfo>(res, 200, {
						domain: body.domain ?? state.panel_domain,
						server_ip: state.server_ip,
						a_records: [state.server_ip],
						aaaa_records: [],
						a_matches: true,
						aaaa_mismatch: false
					})
				}
				if (path === '/api/settings/panel' && method === 'PUT') {
					const body = await readJSON<PanelSettingsRequest>(req)
					state.panel_domain = (body.domain ?? '').trim()
					state.addAudit(
						'panel_domain_update',
						`Updated panel domain to ${state.panel_domain}`
					)
					return sendJSON<PanelSettingsResponse>(res, 200, {
						panel_domain: state.panel_domain,
						server_ip: state.server_ip,
						on_panel_domain: true
					})
				}
				if (
					path === '/api/settings/github/url-notice/dismiss' &&
					method === 'POST'
				) {
					return sendJSON(res, 200, { ok: true })
				}
				if (path === '/api/settings/github' && method === 'GET') {
					return sendJSON(res, 200, buildGitHubStatus(state))
				}
				if (path === '/api/settings/github/manifest' && method === 'POST') {
					return sendJSON<GitHubManifestStartResponse>(res, 200, {
						action_url: 'https://github.com/settings/apps/new',
						manifest_json: '{}'
					})
				}
				if (path === '/api/settings/github/callback' && method === 'POST') {
					state.github_connected = true
					return sendJSON<GitHubCallbackResponse>(res, 200, {
						success: true,
						app: {
							id: 1,
							name: 'dermaga-example',
							slug: 'dermaga-example',
							html_url: 'https://github.com/apps/dermaga-example',
							install_url:
								'https://github.com/apps/dermaga-example/installations/new'
						},
						install_url:
							'https://github.com/apps/dermaga-example/installations/new'
					})
				}
				if (path === '/api/settings/github/sync' && method === 'POST') {
					return sendJSON(res, 200, buildGitHubStatus(state))
				}
				if (path === '/api/settings/github' && method === 'DELETE') {
					state.github_connected = false
					return sendJSON<GitHubDisconnectResponse>(res, 200, {
						success: true
					})
				}
				if (path === '/api/settings/defaults' && method === 'GET') {
					return sendJSON<DefaultsResponse>(res, 200, {
						defaults: state.defaults,
						app_count: state.apps.length,
						apps_using_headers: state.apps.length,
						apps_using_rate_limit: state.apps.length
					})
				}
				if (path === '/api/settings/defaults' && method === 'PUT') {
					const body = await readJSON<DefaultsResponse['defaults']>(req)
					state.defaults = { ...state.defaults, ...body }
					state.addAudit('defaults_update', 'Updated global defaults')
					return sendJSON<DefaultsResponse>(res, 200, {
						defaults: state.defaults,
						app_count: state.apps.length,
						apps_using_headers: state.apps.length,
						apps_using_rate_limit: state.apps.length
					})
				}
				if (path === '/api/settings/health' && method === 'GET') {
					return sendJSON<HealthChecksResponse>(res, 200, {
						checks: state.doctor_checks,
						has_failed: state.doctor_checks.some((c) => c.status === 'fail'),
						checked_at: new Date().toISOString()
					})
				}

				// --- Notifications ---
				if (path === '/api/notifications' && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.notifications, page.limit, page.offset)
					const unread = state.notifications.filter((n) => !n.read).length
					return sendJSON<NotificationsFeedResponse>(res, 200, {
						unread_count: unread,
						items: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				if (path === '/api/notifications/read' && method === 'POST') {
					const body = await readJSON<MarkNotificationsReadRequest>(req)
					const idSet =
						body.ids && body.ids.length > 0 ? new Set(body.ids) : null
					let updated = 0
					for (const n of state.notifications) {
						if (n.read || (idSet && !idSet.has(n.id))) continue
						n.read = true
						updated++
					}
					return sendJSON(res, 200, { updated })
				}
				if (path === '/api/settings/notifications' && method === 'GET') {
					return sendJSON<NotificationSettingsResponse>(
						res,
						200,
						notificationSettingsPublic(state)
					)
				}
				if (path === '/api/settings/notifications' && method === 'PUT') {
					const body = await readJSON<UpdateNotificationSettingsRequest>(req)
					if (body.webhook_url) {
						let parsed: URL
						try {
							parsed = new URL(body.webhook_url)
						} catch {
							return sendError(res, 400, 'webhook URL is invalid')
						}
						if (parsed.protocol !== 'https:') {
							return sendError(res, 400, 'webhook URL must use https://')
						}
						state.notification_settings.webhook_url = body.webhook_url
						state.notification_settings.webhook_host = parsed.host
						state.notification_settings.has_webhook = true
					} else if (body.clear_webhook) {
						state.notification_settings.webhook_url = ''
						state.notification_settings.webhook_host = ''
						state.notification_settings.has_webhook = false
					}
					if (body.smtp) {
						state.notification_settings.smtp = {
							host: body.smtp.host,
							port: body.smtp.port,
							username: body.smtp.username,
							has_password: body.smtp.clear_password
								? false
								: Boolean(
										body.smtp.password ||
										state.notification_settings.smtp.has_password
									),
							from: body.smtp.from,
							to: body.smtp.to
						}
						if (body.smtp.password)
							state.notification_settings.smtp_password = body.smtp.password
					}
					if (body.webhook_format) {
						state.notification_settings.webhook_format = body.webhook_format
					}
					if (body.events) {
						state.notification_settings.events = structuredClone(body.events)
					}
					state.notification_settings.updated_at = new Date().toISOString()
					state.addAudit(
						'notifications_update',
						'Updated notification settings'
					)
					return sendJSON<NotificationSettingsResponse>(
						res,
						200,
						notificationSettingsPublic(state)
					)
				}
				if (path === '/api/settings/notifications/test' && method === 'POST') {
					const body = await readJSON<TestNotificationRequest>(req)
					const ch = body.channel ?? 'all'
					const results: TestNotificationResponse['results'] = []
					if (ch === 'email' || ch === 'all') {
						results.push({
							channel: 'email',
							ok: Boolean(state.notification_settings.smtp.host)
						})
					}
					if (ch === 'webhook' || ch === 'all') {
						results.push({
							channel: 'webhook',
							ok: state.notification_settings.has_webhook
						})
					}
					state.addAudit('notifications_test', `Sent test notification (${ch})`)
					return sendJSON<TestNotificationResponse>(res, 200, { results })
				}

				// --- GitHub repo helpers ---
				const ghBranches = path.match(
					/^\/api\/github\/repos\/([^/]+)\/([^/]+)\/branches$/
				)
				if (ghBranches && method === 'GET') {
					return sendJSON<RepoBranchesResponse>(res, 200, {
						branches: ['main', 'staging']
					})
				}
				const ghInspect = path.match(
					/^\/api\/github\/repos\/([^/]+)\/([^/]+)\/inspect$/
				)
				if (ghInspect && method === 'GET') {
					return sendJSON<RepoInspectResponse>(res, 200, {
						branch: url.searchParams.get('branch') || 'main',
						has_containerfile: true,
						containerfile: 'Containerfile',
						build_context: '.',
						suggested_port: state.scenario.startsWith('canvas') ? 3000 : 3333,
						candidates: [
							{
								path: 'Containerfile',
								build_context: '.',
								exposed_port: 3333
							}
						],
						has_submodules: false,
						has_lfs: false,
						tree_truncated: false
					})
				}
				const ghEnvEx = path.match(
					/^\/api\/github\/repos\/([^/]+)\/([^/]+)\/env-example$/
				)
				if (ghEnvEx && method === 'GET') {
					const full = `${ghEnvEx[1]}/${ghEnvEx[2]}`
					const found = state.scenario.startsWith('canvas')
						? canvasExample
						: envExamplesByRepo[full]
					return sendJSON<EnvExampleResponse>(
						res,
						200,
						found ?? {
							found: false,
							path: '',
							entries: [],
							skipped: [],
							invalid: []
						}
					)
				}
				if (path === '/api/images/inspect' && method === 'POST') {
					const body = await readJSON<{ image_ref?: string }>(req)
					const ref =
						body.image_ref ||
						'docker.io/library/nginx:alpine@sha256:000000000000000000000000000000000000000000000000000000000000abcd'
					if (ref.includes('not-there'))
						return sendError(res, 404, 'image not found in the registry')
					const digest =
						'sha256:000000000000000000000000000000000000000000000000000000000000abcd'
					return sendJSON<InspectImageResponse>(res, 200, {
						image_ref: ref,
						digest,
						pinned_ref: `${ref}@${digest}`,
						suggested_port: ref.includes('meilisearch') ? 7700 : 8080
					})
				}
				if (path === '/api/domains/check' && method === 'POST') {
					const body = await readJSON<{ domain?: string }>(req)
					const here =
						(body.domain ?? '').split('.').length === 3 &&
						body.domain !== 'gallery.example.com'
					return sendJSON<DomainCheckResponse>(res, 200, {
						domain: body.domain ?? '',
						matches: here,
						expected_ip: state.server_ip,
						resolved_ips: here ? [state.server_ip] : [],
						message: here
							? `DNS points to ${state.server_ip}.`
							: 'No DNS record yet.'
					})
				}

				// --- Projects & Project variables ---
				if (path === '/api/projects' && method === 'GET') {
					const page = parsePagination(url.searchParams, true)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.projects, page.limit, page.offset)
					return sendJSON<
						ProjectsListResponse & {
							total: number
							limit: number
							offset: number
						}
					>(res, 200, {
						projects: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				if (path === '/api/projects' && method === 'POST') {
					const body = await readJSON<CreateProjectRequest>(req)
					const name = (body.name ?? '').trim()
					if (!name) return sendError(res, 400, 'project name is required')
					if (body.color && !PROJECT_COLORS.includes(body.color)) {
						return sendError(res, 400, 'unknown project colour')
					}
					if (state.projects.some((p) => p.name === name)) {
						return sendError(res, 409, `project "${name}" already exists`)
					}
					const now = new Date().toISOString()
					const created: ProjectSummary = {
						id: state.nextId('prj'),
						name,
						description: body.description ?? '',
						is_default: false,
						color: body.color || PROJECT_COLORS[0],
						app_count: 0,
						database_count: 0,
						running_count: 0,
						network: OWN_NETWORK,
						created_at: now,
						updated_at: now
					}
					state.projects.unshift(created)
					state.project_env[created.id] = { version: 1, vars: [] }
					state.addAudit('project_create', `Created project ${name}`)
					return sendJSON<ProjectSummary>(res, 201, created)
				}
				const prjEnvCopy = path.match(/^\/api\/projects\/([^/]+)\/env\/copy$/)
				if (prjEnvCopy && method === 'POST') {
					const body = await readJSON<EnvCopyRequest>(req)
					const rec = state.project_env[prjEnvCopy[1]]
					const found = rec?.vars.find((v) => v.key === body.key)
					if (!found) return sendError(res, 404, 'variable not found')
					const scope = body.scope === 'build_time' ? 'build_time' : 'runtime'
					state.addAudit(
						'secret_copy',
						`Copied project variable ${found.key} (${scope})`
					)
					return sendJSON<EnvCopyResponse>(res, 200, {
						key: found.key,
						scope,
						value: found.value
					})
				}
				const prjEnvDel = path.match(/^\/api\/projects\/([^/]+)\/env\/([^/]+)$/)
				if (prjEnvDel && method === 'DELETE') {
					const [, prjId, key] = prjEnvDel
					const rec = state.project_env[prjId]
					if (!rec) return sendError(res, 404, 'project not found')
					const qVer = url.searchParams.get('version')
					if (qVer !== null && Number(qVer) !== rec.version) {
						return sendError(
							res,
							409,
							'project variables changed; reload and try again'
						)
					}
					rec.vars = rec.vars.filter((v) => v.key !== key)
					rec.version++
					const affected = state.apps
						.filter((a) => a.summary.project_id === prjId)
						.map((a) => ({ id: a.summary.id, name: a.summary.name }))
					state.addAudit('env_change', `Deleted project variable ${key}`)
					return sendJSON<UpdateProjectEnvResponse>(res, 200, {
						version: rec.version,
						updated_at: new Date().toISOString(),
						variables: projectEnvViews(state, prjId),
						affected_apps: affected
					})
				}
				const prjEnv = path.match(/^\/api\/projects\/([^/]+)\/env$/)
				if (prjEnv) {
					const prjId = prjEnv[1]
					const prj = state.projects.find((p) => p.id === prjId)
					if (!prj) return sendError(res, 404, 'project not found')
					if (!state.project_env[prjId])
						state.project_env[prjId] = { version: 1, vars: [] }
					const rec = state.project_env[prjId]
					const affected = state.apps
						.filter((a) => a.summary.project_id === prjId)
						.map((a) => ({ id: a.summary.id, name: a.summary.name }))
					if (method === 'GET') {
						return sendJSON<ProjectEnvResponse>(res, 200, {
							version: rec.version,
							updated_at: projectEnvUpdatedAt(state, prjId),
							variables: projectEnvViews(state, prjId),
							affected_apps: affected
						})
					}
					if (method === 'PUT') {
						const body = await readJSON<UpdateProjectEnvRequest>(req)
						if (body.version !== rec.version) {
							return sendError(
								res,
								409,
								'project variables changed; reload and try again'
							)
						}
						const now = new Date().toISOString()
						const existing = new Map(rec.vars.map((v) => [v.key, v]))
						if (body.mode === 'replace') {
							rec.vars = (body.variables ?? []).map((input) => {
								const prev = existing.get(input.key)
								return {
									key: input.key,
									value:
										input.keep_value && prev ? prev.value : (input.value ?? ''),
									runtime: input.runtime,
									build_time: input.build_time,
									source: 'project',
									source_name: prj.name,
									updated_at: now
								}
							})
						} else {
							for (const input of body.variables ?? []) {
								const prev = existing.get(input.key)
								existing.set(input.key, {
									key: input.key,
									value:
										input.keep_value && prev ? prev.value : (input.value ?? ''),
									runtime: input.runtime,
									build_time: input.build_time,
									source: 'project',
									source_name: prj.name,
									updated_at: now
								})
							}
							rec.vars = Array.from(existing.values())
						}
						rec.version++
						state.addAudit(
							'env_change',
							`Updated project variables on ${prj.name}`
						)
						return sendJSON<UpdateProjectEnvResponse>(res, 200, {
							version: rec.version,
							updated_at: new Date().toISOString(),
							variables: projectEnvViews(state, prjId),
							affected_apps: affected
						})
					}
				}
				const prjMatch = path.match(/^\/api\/projects\/([^/]+)$/)
				if (prjMatch) {
					const prjId = prjMatch[1]
					const prj = state.projects.find((p) => p.id === prjId)
					if (!prj) return sendError(res, 404, 'project not found')
					if (method === 'GET') {
						return sendJSON<ProjectDetailResponse>(res, 200, {
							project: prj,
							apps: state.apps
								.filter((a) => a.summary.project_id === prjId)
								.map((a) => a.summary),
							databases: state.databases
								.filter((d) => d.summary.project_id === prjId)
								.map((d) => d.summary),
							links: projectLinks(state, prjId)
						})
					}
					if (method === 'PATCH') {
						const body = await readJSON<Partial<UpdateProjectRequest>>(req)
						if (body.color && !PROJECT_COLORS.includes(body.color)) {
							return sendError(res, 400, 'unknown project colour')
						}
						if (body.color) {
							prj.color = body.color
							for (const a of state.apps)
								if (a.summary.project_id === prjId)
									a.summary.project_color = body.color
						}
						if (body.name) prj.name = body.name.trim()
						if (typeof body.description === 'string')
							prj.description = body.description
						prj.updated_at = new Date().toISOString()
						state.addAudit('project_update', `Updated project ${prj.name}`)
						return sendJSON<ProjectSummary>(res, 200, prj)
					}
					if (method === 'DELETE') {
						if (prj.is_default)
							return sendError(
								res,
								409,
								'The Default project cannot be deleted.'
							)
						const hasServices =
							state.apps.some((a) => a.summary.project_id === prjId) ||
							state.databases.some((d) => d.summary.project_id === prjId)
						if (hasServices)
							return sendError(
								res,
								409,
								'Remove or move all apps and delete all databases in this project before deleting it.'
							)
						const body = await readJSON<{ confirm_name?: string }>(req)
						if ((body.confirm_name ?? '').trim() !== prj.name) {
							return sendJSON<{
								error: string
								fields: Record<string, string>
							}>(res, 400, {
								error: `type "${prj.name}" to confirm deletion`,
								fields: {
									confirm_name: `type "${prj.name}" to confirm deletion`
								}
							})
						}
						state.projects = state.projects.filter((p) => p.id !== prjId)
						state.addAudit('project_delete', `Deleted project ${prj.name}`)
						return sendJSON(res, 200, { ok: true })
					}
				}

				// --- Apps & sub-routes ---
				if (path === '/api/apps' && method === 'GET') {
					return sendJSON<AppsListResponse>(res, 200, {
						apps: state.apps.map((a) => a.summary)
					})
				}
				if (path === '/api/apps' && method === 'POST') {
					const body = await readJSON<CreateAppRequest>(req)
					const name = (body.name ?? '').trim()
					if (!name) {
						return sendJSON<{ error: string; fields: Record<string, string> }>(
							res,
							400,
							{
								error: 'validation failed',
								fields: { name: 'app name is required' }
							}
						)
					}
					if (!/^[a-z][a-z0-9-]{0,30}[a-z0-9]$/.test(name)) {
						return sendJSON<{ error: string; fields: Record<string, string> }>(
							res,
							400,
							{
								error: 'validation failed',
								fields: {
									name: 'use 2-32 lowercase letters, digits, or hyphens, starting with a letter'
								}
							}
						)
					}
					if (state.apps.some((a) => a.summary.name === name)) {
						return sendJSON<{ error: string; fields: Record<string, string> }>(
							res,
							400,
							{
								error: 'validation failed',
								fields: { name: `app name "${name}" already exists` }
							}
						)
					}
					if (state.databases.some((d) => d.summary.name === name)) {
						return sendJSON<{ error: string; fields: Record<string, string> }>(
							res,
							400,
							{
								error: 'validation failed',
								fields: { name: `a database is already named "${name}"` }
							}
						)
					}
					const proj =
						state.projects.find((p) => p.id === body.project_id) ??
						state.projects.find((p) => p.is_default) ??
						state.projects[0]
					const now = new Date().toISOString()
					const appId = state.nextId('app')
					const rec: MockAppRecord = {
						summary: {
							id: appId,
							name,
							display_name: name,
							project_id: proj?.id ?? 'prj_default',
							project_name: proj?.name ?? 'Default',
							project_color: proj?.color ?? 'grey',
							picture: '',
							description: body.description ?? '',
							desired_state: 'running',
							source_type: body.source_type || 'github',
							image_ref: body.image_ref,
							repo_full_name: body.repo_full_name || '',
							branch: body.branch || 'main',
							primary_domain: body.domain || '',
							internal_only: Boolean(body.internal_only),
							port: body.port || 3000,
							health_type: body.health_type || 'http',
							volume_count: 0,
							created_at: now
						},
						containerfile_path: body.containerfile_path || 'Containerfile',
						build_context: body.build_context || '.',
						health_path: body.health_path || '/health',
						health_cmd: body.health_cmd || '',
						health_timeout_sec: body.health_timeout_sec || 30,
						health_consecutive: body.health_consecutive || 3,
						memory_limit: state.defaults.memory_limit,
						cpu_limit: state.defaults.cpu_limit,
						pids_limit: state.defaults.pids_limit,
						read_only_root: false,
						add_capabilities: [],
						auto_deploy: true,
						watch_paths: '',
						command: body.command || '',
						release_command: body.release_command || '',
						internal_address: `http://${name}:${body.port || 3000}`,
						env_version: 1,
						env: (body.env ?? []).map((e) => ({
							key: e.key,
							value: e.value,
							runtime: e.runtime,
							build_time: e.build_time,
							source: 'app',
							updated_at: now
						})),
						linked_database_ids: [],
						volume_ids: [],
						updated_at: now
					}
					state.apps.push(rec)
					if (proj) proj.app_count++
					let dep: MockDeploymentRecord | undefined
					if (!body.skip_deploy) {
						dep = {
							id: state.nextId('dep'),
							app_id: appId,
							app_name: name,
							display_name: name,
							project_id: rec.summary.project_id,
							project_name: rec.summary.project_name,
							source_type: rec.summary.source_type,
							branch: rec.summary.branch,
							release_number: 1,
							status: 'queued',
							status_label: 'Queued',
							trigger: 'manual',
							triggered_by: 'admin',
							commit_hash: '0000001',
							commit_message: 'Initial deploy',
							started_at: now,
							rollback_eligible: false
						}
						state.deployments.unshift(dep)
						rec.summary.last_deployment = dep
						startMockDeployLifecycle(
							state,
							rec,
							dep,
							state.scenario === 'failed-deploy'
						)
					}
					state.addAudit('app_create', `Created app ${name}`, appId)
					return sendJSON<CreateAppResponse>(res, 201, {
						app: rec.summary,
						deployment: dep
					})
				}
				if (/^\/api\/apps\/[^/]+\/picture$/.test(path) && method === 'GET')
					return sendError(res, 404, 'this app has no picture')
				if (/^\/api\/projects\/[^/]+\/network$/.test(path) && method === 'POST')
					return sendJSON<ProjectNetworkInfo>(res, 202, OWN_NETWORK)

				const appMove = path.match(/^\/api\/apps\/([^/]+)\/move$/)
				if (appMove && method === 'POST') {
					const app = state.apps.find((a) => a.summary.id === appMove[1])
					const body = await readJSON<{ project_id?: string }>(req)
					const target = state.projects.find((p) => p.id === body.project_id)
					if (!app || !target)
						return sendError(res, 404, 'app or project not found')
					const oldProjectId = app.summary.project_id
					const oldKeys = new Set<string>(
						(state.project_env[oldProjectId]?.vars ?? []).map((v) => v.key)
					)
					const newKeys = new Set<string>(
						(state.project_env[target.id]?.vars ?? []).map((v) => v.key)
					)
					const lost = [...oldKeys].filter((k) => !newKeys.has(k)).sort()
					const gained = [...newKeys].filter((k) => !oldKeys.has(k)).sort()
					app.summary.project_id = target.id
					app.summary.project_name = target.name
					app.summary.project_color = target.color
					return sendJSON<MoveAppResponse>(res, 200, {
						status: 'ok',
						project_id: target.id,
						project_name: target.name,
						project_vars_lost: lost,
						project_vars_gained: gained,
						connections_lost: ''
					})
				}
				const appImgCheck = path.match(/^\/api\/apps\/([^/]+)\/image\/check$/)
				if (appImgCheck && method === 'POST') {
					const app = state.apps.find((a) => a.summary.id === appImgCheck[1])
					if (!app) return sendError(res, 404, 'app not found')
					const digest =
						app.summary.image_digest ||
						'sha256:0000000000000000000000000000000000000000000000000000000000000001'
					return sendJSON<CheckDigestResponse>(res, 200, {
						image_ref: app.summary.image_ref || '',
						current_digest: digest,
						latest_digest: digest,
						has_update: false
					})
				}
				const appDeploy = path.match(/^\/api\/apps\/([^/]+)\/deploy$/)
				if (appDeploy && method === 'POST') {
					const app = state.apps.find((a) => a.summary.id === appDeploy[1])
					if (!app) return sendError(res, 404, 'app not found')
					const maxRel = state.deployments
						.filter((d) => d.app_id === app.summary.id)
						.reduce((m, d) => Math.max(m, d.release_number), 0)
					const dep: MockDeploymentRecord = {
						id: state.nextId('dep'),
						app_id: app.summary.id,
						app_name: app.summary.name,
						display_name: app.summary.name,
						project_id: app.summary.project_id,
						project_name: app.summary.project_name,
						source_type: app.summary.source_type,
						branch: app.summary.branch,
						release_number: maxRel + 1,
						status: 'queued',
						status_label: 'Queued',
						trigger: 'manual',
						triggered_by: 'admin',
						commit_hash: '9a8b7c6',
						commit_message: 'Manual redeploy',
						started_at: new Date().toISOString(),
						rollback_eligible: false
					}
					state.deployments.unshift(dep)
					app.summary.last_deployment = dep
					startMockDeployLifecycle(
						state,
						app,
						dep,
						state.scenario === 'failed-deploy'
					)
					state.addAudit(
						'deploy',
						`Triggered deploy #${dep.release_number} on ${app.summary.name}`,
						app.summary.id
					)
					return sendJSON<GlobalDeploymentItem>(res, 202, dep)
				}
				const appState = path.match(/^\/api\/apps\/([^/]+)\/(stop|start)$/)
				if (appState && method === 'POST') {
					const app = state.apps.find((a) => a.summary.id === appState[1])
					if (!app) return sendError(res, 404, 'app not found')
					const stop = appState[2] === 'stop'
					if (!app.active_release_id)
						return sendError(res, 409, 'This app has no version online yet.')
					app.summary.desired_state = stop ? 'stopped' : 'running'
					app.summary.runtime = {
						state: stop ? 'stopped' : 'running',
						uptime_sec: 0,
						restart_count: 0,
						...STEADY
					}
					state.addAudit(
						stop ? 'app_stop' : 'app_start',
						`${stop ? 'Stopped' : 'Started'} ${app.summary.name}`,
						app.summary.id
					)
					return sendJSON(res, 200, buildAppDetail(state, app))
				}
				const appCopy = path.match(/^\/api\/apps\/([^/]+)\/copy$/)
				if (appCopy && method === 'POST') {
					const app = state.apps.find((a) => a.summary.id === appCopy[1])
					if (!app) return sendError(res, 404, 'app not found')
					if (app.summary.desired_state === 'stopped')
						return sendError(res, 409, 'This app is stopped. Start it first.')
					if (!app.active_release_id)
						return sendError(res, 409, 'This app has no version online yet.')
					return sendJSON<DeploymentInfo>(res, 202, startFreshCopy(state, app))
				}
				const appRename = path.match(/^\/api\/apps\/([^/]+)\/rename$/)
				if (appRename && method === 'POST') {
					const app = state.apps.find((a) => a.summary.id === appRename[1])
					if (!app) return sendError(res, 404, 'app not found')
					const body = await readJSON<Partial<RenameAppRequest>>(req)
					const name = (body.name ?? '').trim()
					const description = (body.description ?? '').trim()
					const fields: Record<string, string> = {}
					if (!/^[a-z][a-z0-9-]{0,30}[a-z0-9]$/.test(name))
						fields.name =
							'use 2-32 lowercase letters, digits, or hyphens, starting with a letter'
					if ([...description].length > 60)
						fields.description = 'use 60 characters or fewer'
					if (Object.keys(fields).length > 0)
						return sendJSON(res, 400, { error: 'validation failed', fields })
					if (
						state.apps.some((a) => a !== app && a.summary.name === name) ||
						state.databases.some((d) => d.summary.name === name)
					)
						return sendJSON(res, 409, {
							error: 'validation failed',
							fields: { name: `the name "${name}" is already used` }
						})
					const renamed = name !== app.summary.name
					app.summary.name = name
					app.summary.description = description
					app.internal_address = `http://${name}:${app.summary.port}`
					return sendJSON<RenameAppResponse>(res, 200, {
						name,
						description,
						...(renamed &&
							app.active_release_id &&
							app.summary.desired_state !== 'stopped' && {
								deployment: startFreshCopy(state, app)
							})
					})
				}
				const appRestart = path.match(/^\/api\/apps\/([^/]+)\/restart$/)
				if (appRestart && method === 'POST') {
					const app = state.apps.find((a) => a.summary.id === appRestart[1])
					if (!app) return sendError(res, 404, 'app not found')
					app.summary.runtime = {
						state: 'running',
						uptime_sec: 1,
						restart_count: (app.summary.runtime?.restart_count ?? 0) + 1,
						...STEADY,
						cpu_percent: '0.5%',
						memory_usage: '128 MiB',
						memory_percent: '25.0%'
					}
					state.addAudit(
						'restart',
						`Restarted ${app.summary.name}`,
						app.summary.id
					)
					return sendJSON(res, 200, { ok: true })
				}
				const appRollbackPreview = path.match(
					/^\/api\/apps\/([^/]+)\/rollback-preview$/
				)
				if (appRollbackPreview && method === 'GET') {
					const app = state.apps.find(
						(a) => a.summary.id === appRollbackPreview[1]
					)
					if (!app) return sendError(res, 404, 'app not found')
					const target = url.searchParams.get('deployment_id') || ''
					const dep =
						state.deployments.find((d) => d.id === target) ??
						state.deployments.find((d) => d.app_id === app.summary.id) ??
						state.deployments[0]
					return sendJSON<RollbackPreview>(res, 200, {
						deployment: dep,
						env_changes: [],
						memory: {
							available_bytes: 1_327_483_648,
							needed_bytes: 536_870_912,
							ok: true,
							memory_limit: app.memory_limit
						}
					})
				}
				const appRollback = path.match(/^\/api\/apps\/([^/]+)\/rollback$/)
				if (appRollback && method === 'POST') {
					const app = state.apps.find((a) => a.summary.id === appRollback[1])
					if (!app) return sendError(res, 404, 'app not found')
					const maxRel = state.deployments
						.filter((d) => d.app_id === app.summary.id)
						.reduce((m, d) => Math.max(m, d.release_number), 0)
					const dep: MockDeploymentRecord = {
						id: state.nextId('dep'),
						app_id: app.summary.id,
						app_name: app.summary.name,
						display_name: app.summary.name,
						project_id: app.summary.project_id,
						project_name: app.summary.project_name,
						source_type: app.summary.source_type,
						branch: app.summary.branch,
						release_number: maxRel + 1,
						status: 'queued',
						status_label: 'Queued',
						trigger: 'rollback',
						triggered_by: 'admin',
						commit_hash: '3f4e5d6',
						commit_message: 'Rollback',
						started_at: new Date().toISOString(),
						rollback_eligible: false
					}
					state.deployments.unshift(dep)
					startMockDeployLifecycle(state, app, dep, false)
					state.addAudit(
						'rollback',
						`Rolled back ${app.summary.name}`,
						app.summary.id
					)
					return sendJSON<GlobalDeploymentItem>(res, 202, dep)
				}
				const appMemCheck = path.match(/^\/api\/apps\/([^/]+)\/memory-check$/)
				if (appMemCheck && method === 'GET') {
					return sendJSON<MemoryCheckResponse>(res, 200, {
						ok: true,
						available_bytes: 1_327_483_648,
						needed_bytes: 536_870_912,
						memory_limit: '512m'
					})
				}
				const appRefOpts = path.match(
					/^\/api\/apps\/([^/]+)\/reference-options$/
				)
				if (appRefOpts && method === 'GET') {
					const app = state.apps.find((a) => a.summary.id === appRefOpts[1])
					if (!app) return sendError(res, 404, 'app not found')
					const targets: ReferenceOptionsResponse['targets'] = [
						...state.databases
							.filter((d) => d.summary.project_id === app.summary.project_id)
							.map((d) => ({
								target_kind: 'database',
								target_id: d.summary.id,
								name: d.summary.name,
								port: 5432,
								fields: ['host', 'port', 'user', 'password', 'database', 'url']
							})),
						...state.apps
							.filter(
								(a) =>
									a.summary.project_id === app.summary.project_id &&
									a.summary.id !== app.summary.id
							)
							.map((a) => ({
								target_kind: 'app',
								target_id: a.summary.id,
								name: a.summary.name,
								port: a.summary.port,
								fields: ['address', 'host', 'port']
							}))
					]
					return sendJSON<ReferenceOptionsResponse>(res, 200, { targets })
				}
				const appEnvCopy = path.match(/^\/api\/apps\/([^/]+)\/env\/copy$/)
				if (appEnvCopy && method === 'POST') {
					const app = state.apps.find((a) => a.summary.id === appEnvCopy[1])
					if (!app) return sendError(res, 404, 'app not found')
					const body = await readJSON<EnvCopyRequest>(req)
					const scope = body.scope === 'build_time' ? 'build_time' : 'runtime'
					const own = app.env.find((v) => v.key === body.key)
					if (!own) return sendError(res, 404, 'environment variable not found')
					state.addAudit(
						'secret_copy',
						`Copied variable ${own.key} (${scope}) on ${app.summary.name}`,
						app.summary.id
					)
					return sendJSON<EnvCopyResponse>(res, 200, {
						key: own.key,
						scope,
						value: own.value
					})
				}
				const appEnvExample = path.match(/^\/api\/apps\/([^/]+)\/env-example$/)
				if (appEnvExample && method === 'GET') {
					const app = state.apps.find((a) => a.summary.id === appEnvExample[1])
					if (!app) return sendError(res, 404, 'app not found')
					const entries = state.env_examples[app.summary.id]
					return sendJSON<EnvExampleResponse>(res, 200, {
						found: Boolean(entries),
						path: entries ? '.env.example' : '',
						entries: entries ?? [],
						skipped: [],
						invalid: []
					})
				}
				const appEnvPut = path.match(/^\/api\/apps\/([^/]+)\/env$/)
				if (appEnvPut && method === 'PUT') {
					const app = state.apps.find((a) => a.summary.id === appEnvPut[1])
					if (!app) return sendError(res, 404, 'app not found')
					const body = await readJSON<UpdateAppEnvRequestV2>(req)
					if (
						typeof body.version === 'number' &&
						body.version !== app.env_version
					) {
						return sendError(
							res,
							409,
							'variables changed; reload and try again'
						)
					}
					const now = new Date().toISOString()
					const existing = new Map(app.env.map((v) => [v.key, v]))
					const mode = body.mode ?? 'replace'
					const items = body.env ?? []
					if (mode === 'replace') {
						app.env = items.map((input) => {
							const prev = existing.get(input.key)
							return {
								key: input.key,
								value:
									input.keep_value && prev ? prev.value : (input.value ?? ''),
								runtime: input.runtime,
								build_time: input.build_time,
								...referenceOf(state, input),
								updated_at: now
							}
						})
					} else {
						for (const input of items) {
							const prev = existing.get(input.key)
							existing.set(input.key, {
								key: input.key,
								value:
									input.keep_value && prev ? prev.value : (input.value ?? ''),
								runtime: input.runtime,
								build_time: input.build_time,
								...referenceOf(state, input),
								updated_at: now
							})
						}
						app.env = Array.from(existing.values())
					}
					app.env_version++
					state.addAudit(
						'env_change',
						`Updated variables on ${app.summary.name}`,
						app.summary.id
					)
					return sendJSON(res, 200, {
						env_version: app.env_version,
						env: buildAppEnvMetadata(state, app)
					})
				}
				const appDeps = path.match(/^\/api\/apps\/([^/]+)\/deployments$/)
				if (appDeps && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const result = url.searchParams.get('result') ?? ''
					if (!(result in RESULTS))
						return sendError(
							res,
							400,
							'result must be online, failed, skipped or versions'
						)
					const list = state.deployments
						.filter(
							(d) =>
								d.app_id === appDeps[1] &&
								d.status !== 'skipped' &&
								RESULTS[result](d)
						)
						.sort((a, b) => b.release_number - a.release_number)
					const p = paginate(list, page.limit, page.offset)
					return sendJSON(res, 200, {
						deployments: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				const appDomains = path.match(
					/^\/api\/apps\/([^/]+)\/domains(\/check)?$/
				)
				if (appDomains) {
					const app = state.apps.find((a) => a.summary.id === appDomains[1])
					if (!app) return sendError(res, 404, 'app not found')
					const id = app.summary.id
					if (method === 'PUT') {
						const body = await readJSON<UpdateDomainsRequest>(req)
						const before = state.domains
						state.domains = before
							.filter((d) => d.app_id !== id)
							.concat(
								(body.domains ?? []).map((d) => {
									const old = before.find((x) => x.domain === d.domain)
									return {
										app_id: id,
										app_name: app.summary.name,
										project_id: app.summary.project_id,
										project_name: app.summary.project_name,
										domain: d.domain,
										role: d.role,
										live: true,
										path_prefix: d.path_prefix,
										strip_prefix: d.strip_prefix,
										dns_verified: old?.dns_verified ?? true,
										certificate: old?.certificate ?? {
											status: 'active',
											expiring_soon: false
										}
									}
								})
							)
					}
					return sendJSON<DomainsResponse>(res, 200, {
						domains: state.domains.filter((d) => d.app_id === id),
						server_ip: state.server_ip,
						panel_domain: state.panel_domain,
						live: Boolean(app.active_release_id)
					})
				}
				const appNetwork = path.match(/^\/api\/apps\/([^/]+)\/network$/)
				if (appNetwork && method === 'PUT') {
					const app = state.apps.find((a) => a.summary.id === appNetwork[1])
					if (!app) return sendError(res, 404, 'app not found')
					const body = await readJSON<UpdateNetworkRequest>(req)
					if (body.internal_only && body.confirm_name !== app.summary.name)
						return sendJSON(res, 400, {
							error: 'validation failed',
							fields: { confirm_name: "Type the app's name to confirm." }
						})
					const address = body.domains?.[0]?.domain
					if (!body.internal_only && !address)
						return sendJSON(res, 400, {
							error: 'validation failed',
							fields: { domains: 'Add at least one domain.' }
						})
					app.summary.internal_only = body.internal_only
					app.summary.primary_domain = body.internal_only ? '' : address!
					return sendJSON<AppDetailResponse>(
						res,
						200,
						buildAppDetail(state, app)
					)
				}
				const appRouting = path.match(/^\/api\/apps\/([^/]+)\/routing$/)
				if (appRouting && method === 'GET') {
					const app = state.apps.find((a) => a.summary.id === appRouting[1])
					if (!app) return sendError(res, 404, 'app not found')
					return sendJSON<RoutingResponse>(
						res,
						200,
						routingByApp.get(app.summary.id) ??
							buildRouting(app, state.scenario.startsWith('canvas'))
					)
				}
				const appHeaders = path.match(/^\/api\/apps\/([^/]+)\/headers$/)
				if (appHeaders && method === 'PUT') {
					const app = state.apps.find((a) => a.summary.id === appHeaders[1])
					if (!app) return sendError(res, 404, 'app not found')
					const cur =
						routingByApp.get(app.summary.id) ??
						buildRouting(app, state.scenario.startsWith('canvas'))
					const body = await readJSON<{
						own_headers?: boolean
						headers?: RoutingResponse['headers']
					}>(req)
					const next: RoutingResponse = {
						...cur,
						own_headers: Boolean(body.own_headers),
						headers: body.headers ?? cur.headers
					}
					routingByApp.set(app.summary.id, next)
					return sendJSON<RoutingResponse>(res, 200, next)
				}
				const appMiddleware = path.match(/^\/api\/apps\/([^/]+)\/middleware$/)
				if (appMiddleware && method === 'PUT') {
					const app = state.apps.find((a) => a.summary.id === appMiddleware[1])
					if (!app) return sendError(res, 404, 'app not found')
					const cur =
						routingByApp.get(app.summary.id) ??
						buildRouting(app, state.scenario.startsWith('canvas'))
					const body = await readJSON<Partial<RoutingResponse>>(req)
					const next: RoutingResponse = { ...cur, ...body }
					routingByApp.set(app.summary.id, next)
					return sendJSON<RoutingResponse>(res, 200, next)
				}
				const appVolumesDl = path.match(
					/^\/api\/apps\/([^/]+)\/volumes\/([^/]+)\/download$/
				)
				if (appVolumesDl && method === 'POST') {
					res.statusCode = 200
					res.setHeader('Content-Type', 'application/gzip')
					return res.end('')
				}
				const appVolumesDel = path.match(
					/^\/api\/apps\/([^/]+)\/volumes\/([^/]+)$/
				)
				if (appVolumesDel && method === 'DELETE') {
					const app = state.apps.find((a) => a.summary.id === appVolumesDel[1])
					if (app) {
						const vol = state.volumes.find((v) => v.id === appVolumesDel[2])
						if (vol) vol.app_id = vol.app_name = vol.mount_path = undefined
						app.volume_ids = app.volume_ids.filter(
							(id) => id !== appVolumesDel[2]
						)
						app.summary.volume_count = app.volume_ids.length
					}
					return sendJSON(res, 200, { ok: true })
				}
				const appVolumes = path.match(/^\/api\/apps\/([^/]+)\/volumes$/)
				if (appVolumes) {
					const app = state.apps.find((a) => a.summary.id === appVolumes[1])
					if (!app) return sendError(res, 404, 'app not found')
					if (method === 'GET') {
						const list: AppVolumeInfo[] = app.volume_ids.map((vid) => {
							const v = state.volumes.find((x) => x.id === vid)
							return {
								id: `av_${vid}`,
								app_id: app.summary.id,
								volume_id: vid,
								volume_name: v?.name ?? vid,
								mount_path: v?.mount_path ?? '/data',
								read_only: vid === 'vol_assets',
								size_bytes: v?.size_bytes ?? 0,
								ready: true,
								description: v?.description ?? '',
								created_at: v?.created_at ?? new Date().toISOString()
							}
						})
						return sendJSON(res, 200, { volumes: list })
					}
					if (method === 'POST') {
						const body = await readJSON<AttachVolumeRequest>(req)
						let vol = state.volumes.find((v) => v.id === body.volume_id)
						if (!vol) {
							vol = {
								id: state.nextId('vol'),
								name: body.name ?? '',
								description: body.description ?? '',
								size_bytes: 0,
								created_at: new Date().toISOString()
							}
							state.volumes.push(vol)
						}
						vol.app_id = app.summary.id
						vol.app_name = app.summary.name
						vol.mount_path = body.mount_path
						app.volume_ids.push(vol.id)
						app.summary.volume_count = app.volume_ids.length
						return sendJSON(res, 201, { ok: true })
					}
				}
				const appDbs = path.match(
					/^\/api\/apps\/([^/]+)\/databases(?:\/([^/]+))?$/
				)
				if (appDbs) {
					const app = state.apps.find((a) => a.summary.id === appDbs[1])
					if (!app) return sendError(res, 404, 'app not found')
					const linked = app.linked_database_ids
					if (method === 'POST') {
						const body = await readJSON<{ database_id?: string }>(req)
						if (body.database_id && !linked.includes(body.database_id))
							linked.push(body.database_id)
					} else if (method === 'DELETE')
						app.linked_database_ids = linked.filter((id) => id !== appDbs[2])
					return sendJSON<AppDatabasesResponse>(res, 200, {
						databases: state.databases
							.filter((d) => app.linked_database_ids.includes(d.summary.id))
							.map((d) => ({
								database_id: d.summary.id,
								database_name: d.summary.name,
								engine: d.summary.engine,
								version: d.summary.version,
								vars: LINK_VARS.map((name) => ({
									name,
									shadowed: app.env.some((v) => v.key === name)
								}))
							}))
					})
				}
				const appJobs = path.match(/^\/api\/apps\/([^/]+)\/jobs$/)
				if (appJobs) {
					const appId = appJobs[1]
					if (method === 'GET') {
						return sendJSON<JobsResponse>(res, 200, {
							server_time_zone: 'Asia/Jakarta',
							jobs: state.jobs
								.filter((j) => j.app_id === appId)
								.map((j) => ({ ...j, last_run: state.job_runs[j.id]?.[0] }))
						})
					}
					if (method === 'POST') {
						const body = await readJSON<{
							name: string
							command: string
							schedule: string
							time_limit_sec?: number
						}>(req)
						const now = new Date().toISOString()
						const job: JobInfo = {
							id: state.nextId('job'),
							app_id: appId,
							name: body.name,
							command: body.command,
							schedule: body.schedule,
							time_limit_sec: body.time_limit_sec ?? 300,
							created_at: now,
							updated_at: now
						}
						state.jobs.push(job)
						state.job_runs[job.id] = []
						return sendJSON<JobInfo>(res, 201, job)
					}
				}
				const appLogs = path.match(/^\/api\/apps\/([^/]+)\/logs\/stream$/)
				if (appLogs && method === 'GET') {
					const since = url.searchParams.get('since')
					if (since && !['15m', '1h', 'today'].includes(since))
						return sendError(res, 400, 'since must be 15m, 1h or today')
					if (state.app_log.length)
						return streamNamedSSE(
							res,
							state.app_log.map((data) => ({ event: 'log', data })),
							true
						)
					return streamNamedSSE(res, [
						{ event: 'log', data: '[mock] starting container\n' },
						{ event: 'log', data: '[mock] listening on port 3333\n' },
						{ event: 'log', data: '[mock] GET /health 200 1.2ms\n' },
						{ event: 'done', data: '' }
					])
				}
				const appMatch = path.match(/^\/api\/apps\/([^/]+)$/)
				if (appMatch) {
					const app = state.apps.find((a) => a.summary.id === appMatch[1])
					if (!app) return sendError(res, 404, 'app not found')
					if (method === 'GET') {
						return sendJSON<AppDetailResponse>(
							res,
							200,
							buildAppDetail(state, app)
						)
					}
					if (method === 'PATCH') {
						const body = await readJSON<Partial<UpdateAppSettingsRequest>>(req)
						if (body.branch) app.summary.branch = body.branch
						if (typeof body.port === 'number') app.summary.port = body.port
						if (body.command !== undefined) app.command = body.command
						if (body.release_command !== undefined)
							app.release_command = body.release_command
						if (body.memory_limit) app.memory_limit = body.memory_limit
						if (body.cpu_limit) app.cpu_limit = body.cpu_limit
						if (body.pids_limit) app.pids_limit = body.pids_limit
						if (body.image_ref) app.summary.image_ref = body.image_ref
						if (body.containerfile_path)
							app.containerfile_path = body.containerfile_path
						if (body.build_context) app.build_context = body.build_context
						if (body.health_type) {
							app.summary.health_type = body.health_type
							app.health_path = body.health_path ?? ''
							app.health_cmd = body.health_cmd ?? ''
						}
						if (body.health_timeout_sec)
							app.health_timeout_sec = body.health_timeout_sec
						if (body.health_consecutive)
							app.health_consecutive = body.health_consecutive
						if (body.health_interval_sec)
							app.health_interval_sec = body.health_interval_sec
						if (body.health_try_timeout_sec)
							app.health_try_timeout_sec = body.health_try_timeout_sec
						app.read_only_root = Boolean(body.read_only_root)
						app.add_capabilities = body.add_capabilities ?? []
						if (body.auto_deploy !== undefined)
							app.auto_deploy = body.auto_deploy
						if (body.watch_paths !== undefined)
							app.watch_paths = body.watch_paths
						app.updated_at = new Date().toISOString()
						return sendJSON<AppDetailResponse>(
							res,
							200,
							buildAppDetail(state, app)
						)
					}
					if (method === 'DELETE') {
						const body = await readJSON<{ confirm_name?: string }>(req)
						if (body.confirm_name !== app.summary.name) {
							return sendError(
								res,
								400,
								`type "${app.summary.name}" to confirm deletion`
							)
						}
						state.apps = state.apps.filter(
							(a) => a.summary.id !== app.summary.id
						)
						state.addAudit('app_delete', `Deleted app ${app.summary.name}`)
						return sendJSON(res, 200, { ok: true })
					}
				}

				// --- Jobs ---
				const jobRuns = path.match(/^\/api\/jobs\/([^/]+)\/runs$/)
				if (jobRuns && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const runs = state.job_runs[jobRuns[1]] ?? []
					const p = paginate(runs, page.limit, page.offset)
					return sendJSON(res, 200, {
						runs: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				const jobRunNow = path.match(/^\/api\/jobs\/([^/]+)\/run$/)
				if (jobRunNow && method === 'POST') {
					const job = state.jobs.find((j) => j.id === jobRunNow[1])
					if (!job) return sendError(res, 404, 'job not found')
					const run: JobRunInfo = {
						id: state.nextId('jrun'),
						job_id: job.id,
						trigger: 'manual',
						status: 'succeeded',
						started_at: new Date().toISOString(),
						finished_at: new Date().toISOString(),
						exit_code: 0,
						output: 'Completed (mock).'
					}
					state.job_runs[job.id] = [run, ...(state.job_runs[job.id] ?? [])]
					return sendJSON<JobRunInfo>(res, 202, run)
				}
				const jobMatch = path.match(/^\/api\/jobs\/([^/]+)$/)
				if (jobMatch) {
					const idx = state.jobs.findIndex((j) => j.id === jobMatch[1])
					if (idx < 0) return sendError(res, 404, 'job not found')
					if (method === 'PUT') {
						const body = await readJSON<Partial<JobInfo>>(req)
						state.jobs[idx] = {
							...state.jobs[idx],
							...body,
							updated_at: new Date().toISOString()
						}
						return sendJSON<JobInfo>(res, 200, state.jobs[idx])
					}
					if (method === 'DELETE') {
						state.jobs.splice(idx, 1)
						return sendJSON(res, 200, { ok: true })
					}
				}

				// --- Global Deployments & Domains ---
				if (path === '/api/deployments' && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const result = url.searchParams.get('result') ?? ''
					if (!(result in RESULTS))
						return sendError(
							res,
							400,
							'result must be online, failed, skipped or versions'
						)
					const period = url.searchParams.get('period') || 'all'
					if (!['7d', '30d', 'all'].includes(period))
						return sendError(res, 400, 'period must be 7d, 30d or all')
					const project = url.searchParams.get('project')
					if (project && !state.projects.some((x) => x.id === project))
						return sendError(res, 400, 'project not found')
					const search = (url.searchParams.get('q') ?? '').trim().toLowerCase()
					const since =
						period === 'all'
							? ''
							: new Date(
									Date.parse(isoAgo(0)) - parseInt(period) * 86_400_000
								).toISOString()
					const list = state.deployments.filter(
						(d) =>
							RESULTS[result](d) &&
							(!project || d.project_id === project) &&
							d.started_at >= since &&
							`${d.app_name} ${d.project_name} ${d.commit_message}`
								.toLowerCase()
								.includes(search)
					)
					const p = paginate(list, page.limit, page.offset)
					const items: GlobalDeploymentItem[] = p.items.map(
						({
							build_logs: _b,
							startup_logs: _s,
							rollback_eligible: _r,
							steps: _st,
							...rest
						}) => rest
					)
					return sendJSON<GlobalDeploymentsResponse>(res, 200, {
						working: state.deployments.filter((d) =>
							['building', 'starting', 'probing', 'switching'].includes(
								d.status
							)
						).length,
						waiting: state.deployments.filter((d) => d.status === 'queued')
							.length,
						deployments: items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				const depCancel = path.match(/^\/api\/deployments\/([^/]+)\/cancel$/)
				if (depCancel && method === 'POST') {
					const dep = state.deployments.find((d) => d.id === depCancel[1])
					if (!dep) return sendError(res, 404, 'deployment not found')
					dep.status = 'cancelled'
					dep.status_label = 'Cancelled'
					dep.finished_at = new Date().toISOString()
					return sendJSON(res, 200, { ok: true })
				}
				const depLogs = path.match(
					/^\/api\/deployments\/([^/]+)\/logs\/stream$/
				)
				if (depLogs && method === 'GET') {
					const dep = state.deployments.find((d) => d.id === depLogs[1])
					const lines = (
						dep?.build_logs ?? '[mock] build started\n[mock] build finished'
					).split('\n')
					const open = Boolean(dep && !dep.finished_at)
					return streamNamedSSE(
						res,
						[
							{ event: 'status', data: dep?.status_label ?? 'Live' },
							...lines.map((l) => ({ event: 'log', data: `${l}\n` })),
							...(open
								? []
								: [{ event: 'done', data: dep?.error_message ?? '' }])
						],
						open
					)
				}
				const depMatch = path.match(/^\/api\/deployments\/([^/]+)$/)
				if (depMatch && method === 'GET') {
					const dep = state.deployments.find((d) => d.id === depMatch[1])
					if (!dep) return sendError(res, 404, 'deployment not found')
					return sendJSON<GlobalDeploymentItem>(res, 200, dep)
				}
				if (path === '/api/domains' && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const param = (k: string) => url.searchParams.get(k) ?? ''
					const good = (d: GlobalDomainItem) =>
						d.dns_verified &&
						d.certificate.status === 'active' &&
						!d.certificate.expiring_soon
					const p = paginate(
						[
							...state.domains.filter((d) => d.domain !== 'docs.example.com'),
							panelAddress(state),
							// One more than a page of the canvas shows.
							...state.domains.filter((d) => d.domain === 'docs.example.com')
						].filter(
							(d) =>
								(!param('project') || d.project_id === param('project')) &&
								d.domain.includes(param('q').toLowerCase()) &&
								(!param('status') || good(d) === (param('status') === 'works'))
						),
						page.limit,
						page.offset
					)
					return sendJSON<GlobalDomainsResponse>(res, 200, {
						domains: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset,
						server_ip: state.server_ip,
						panel_domain: state.panel_domain
					})
				}

				// --- Databases, Restores & Backups ---
				if (path === '/api/databases/options' && method === 'GET') {
					return sendJSON<DatabaseOptionsResponse>(res, 200, {
						versions: ['19', '18', '17', '16'],
						default_version: '18',
						max_name_length: 24
					})
				}
				if (path === '/api/databases' && method === 'GET') {
					return sendJSON<DatabasesListResponse>(res, 200, {
						databases: state.databases.map((d) => d.summary)
					})
				}
				if (path === '/api/databases' && method === 'POST') {
					const body = await readJSON<CreateDatabaseRequest>(req)
					const proj =
						state.projects.find((p) => p.id === body.project_id) ??
						state.projects.find((p) => p.is_default) ??
						state.projects[0]
					const now = new Date().toISOString()
					const rec: MockDatabaseRecord = {
						summary: {
							id: state.nextId('db'),
							name: body.name || 'postgres',
							project_id: proj?.id ?? 'prj_default',
							project_name: proj?.name ?? 'Default',
							engine: 'postgres',
							version: body.version || '18',
							image_ref:
								body.image_ref ||
								'docker.io/library/postgres:18@sha256:0000000000000000000000000000000000000000000000000000000000000002',
							image_digest:
								'sha256:0000000000000000000000000000000000000000000000000000000000000002',
							is_custom_image: Boolean(body.image_ref),
							desired_state: 'running',
							operation: '',
							last_error: '',
							runtime: {
								state: 'running',
								uptime_sec: 1,
								restart_count: 0,
								...STEADY
							},
							created_at: now
						},
						username: body.username || 'app',
						password: 'mock-generated-password',
						database_name: body.database_name || 'app',
						memory_limit: '512m',
						cpu_limit: '1.0',
						pids_limit: 128,
						cache_memory: '',
						max_connections: 0,
						local_port: 0,
						env: [],
						updated_at: now
					}
					state.databases.push(rec)
					if (proj) proj.database_count++
					return sendJSON<DatabaseDetailResponse>(
						res,
						201,
						buildDatabaseDetail(state, rec)
					)
				}
				const dbCopy = path.match(/^\/api\/databases\/([^/]+)\/copy$/)
				if (dbCopy && method === 'POST') {
					const db = state.databases.find((d) => d.summary.id === dbCopy[1])
					if (!db) return sendError(res, 404, 'database not found')
					const body = await readJSON<DatabaseCopyRequest>(req)
					const field = body.field === 'url' ? 'url' : 'password'
					const value =
						field === 'url'
							? `postgres://${db.username}:${db.password}@${db.summary.name}:5432/${db.database_name}`
							: db.password
					state.addAudit(
						'secret_copy',
						`Copied database ${field} on ${db.summary.name}`
					)
					return sendJSON<DatabaseCopyResponse>(res, 200, { field, value })
				}
				const dbEnvCopy = path.match(/^\/api\/databases\/([^/]+)\/env\/copy$/)
				if (dbEnvCopy && method === 'POST') {
					const db = state.databases.find((d) => d.summary.id === dbEnvCopy[1])
					if (!db) return sendError(res, 404, 'database not found')
					const body = await readJSON<DatabaseEnvCopyRequest>(req)
					const found = db.env.find((v) => v.key === body.key)
					if (!found) return sendError(res, 404, 'variable not found')
					state.addAudit(
						'secret_copy',
						`Copied database variable ${found.key} on ${db.summary.name}`
					)
					return sendJSON<DatabaseEnvCopyResponse>(res, 200, {
						key: found.key,
						value: found.value
					})
				}
				const dbEnvPut = path.match(/^\/api\/databases\/([^/]+)\/env$/)
				if (dbEnvPut && method === 'PUT') {
					const db = state.databases.find((d) => d.summary.id === dbEnvPut[1])
					if (!db) return sendError(res, 404, 'database not found')
					const body = await readJSON<{
						env?: Array<{ key: string; value?: string; keep_value?: boolean }>
					}>(req)
					const prev = new Map(db.env.map((e) => [e.key, e.value]))
					db.env = (body.env ?? []).map((e) => ({
						key: e.key,
						value: e.keep_value ? (prev.get(e.key) ?? '') : (e.value ?? '')
					}))
					return sendJSON<DatabaseDetailResponse>(
						res,
						200,
						buildDatabaseDetail(state, db)
					)
				}
				const dbAction = path.match(
					/^\/api\/databases\/([^/]+)\/(start|stop|restart)$/
				)
				if (dbAction && method === 'POST') {
					const db = state.databases.find((d) => d.summary.id === dbAction[1])
					if (!db) return sendError(res, 404, 'database not found')
					db.summary.desired_state =
						dbAction[2] === 'stop' ? 'stopped' : 'running'
					db.summary.runtime = {
						state: dbAction[2] === 'stop' ? 'stopped' : 'running',
						uptime_sec: dbAction[2] === 'stop' ? 0 : 1,
						restart_count: 0,
						...STEADY
					}
					return sendJSON<DatabaseDetailResponse>(
						res,
						200,
						buildDatabaseDetail(state, db)
					)
				}
				const dbImgCheck = path.match(
					/^\/api\/databases\/([^/]+)\/image\/check$/
				)
				if (dbImgCheck && method === 'POST') {
					const db = state.databases.find((d) => d.summary.id === dbImgCheck[1])
					if (!db) return sendError(res, 404, 'database not found')
					return sendJSON<CheckDigestResponse>(res, 200, {
						image_ref: db.summary.image_ref,
						current_digest: db.summary.image_digest,
						latest_digest: db.summary.image_digest,
						has_update: false
					})
				}
				const dbImgApply = path.match(
					/^\/api\/databases\/([^/]+)\/image\/apply$/
				)
				if (dbImgApply && method === 'POST') {
					const db = state.databases.find((d) => d.summary.id === dbImgApply[1])
					if (!db) return sendError(res, 404, 'database not found')
					return sendJSON<DatabaseDetailResponse>(
						res,
						200,
						buildDatabaseDetail(state, db)
					)
				}
				const dbDump = path.match(/^\/api\/databases\/([^/]+)\/dump$/)
				if (dbDump && method === 'POST') {
					res.statusCode = 200
					res.setHeader('Content-Type', 'application/octet-stream')
					return res.end('')
				}
				const dbPreRestore = path.match(
					/^\/api\/databases\/([^/]+)\/pre-restore-dump$/
				)
				if (dbPreRestore && method === 'GET') {
					res.statusCode = 200
					res.setHeader('Content-Type', 'application/octet-stream')
					return res.end('')
				}
				const dbRestores = path.match(/^\/api\/databases\/([^/]+)\/restores$/)
				if (dbRestores && method === 'GET') {
					return sendJSON<RestoresResponse>(res, 200, {
						restores: state.restores,
						tables: 38,
						...(state.restores.length && {
							pre_restore_dump: {
								bytes: state.restores[0].pre_dump_bytes,
								created_at: state.restores[0].started_at
							}
						})
					})
				}
				const dbBackupSchedule = path.match(
					/^\/api\/databases\/([^/]+)\/backups\/schedule$/
				)
				if (dbBackupSchedule && method === 'PUT') {
					state.backup_schedule = {
						...state.backup_schedule,
						...(await readJSON<Partial<BackupSchedule>>(req))
					}
					return sendJSON(res, 200, state.backup_schedule)
				}
				const dbBackupRun = path.match(
					/^\/api\/databases\/([^/]+)\/backups\/run$/
				)
				if (dbBackupRun && method === 'POST') {
					const dbId = dbBackupRun[1]
					const run = mockBackup(++state.seq, new Date(), 18_420_000)
					state.backup_runs[dbId] = [run, ...(state.backup_runs[dbId] ?? [])]
					return sendJSON(res, 202, run)
				}
				const dbBackupDl = path.match(
					/^\/api\/databases\/([^/]+)\/backups\/([^/]+)\/targets\/([^/]+)\/download$/
				)
				if (dbBackupDl && method === 'GET') {
					res.statusCode = 200
					res.setHeader('Content-Type', 'application/octet-stream')
					return res.end('')
				}
				const dbBackupRestore = path.match(
					/^\/api\/databases\/([^/]+)\/backups\/([^/]+)\/targets\/([^/]+)\/restore$/
				)
				if (dbBackupRestore && method === 'POST') {
					return sendJSON(res, 202, { ok: true })
				}
				const dbBackups = path.match(/^\/api\/databases\/([^/]+)\/backups$/)
				if (dbBackups && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const runs = state.backup_runs[dbBackups[1]] ?? []
					const p = paginate(runs, page.limit, page.offset)
					return sendJSON<DatabaseBackupsResponse>(res, 200, {
						schedule: state.backup_schedule,
						destinations: state.backup_destinations,
						runs: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset,
						local_backups_bytes: 18_420_000
					})
				}
				const dbLogs = path.match(/^\/api\/databases\/([^/]+)\/logs\/stream$/)
				if (dbLogs && method === 'GET') {
					return streamNamedSSE(
						res,
						canvasDatabaseLog.map((data) => ({ event: 'log', data })),
						true
					)
				}
				const dbLogCount = path.match(
					/^\/api\/databases\/([^/]+)\/logs\/summary$/
				)
				if (dbLogCount && method === 'GET') {
					return sendJSON<DatabaseLogSummary>(res, 200, {
						slow: 1,
						slow_ms: 1000,
						errors: 1
					})
				}
				const dbPassword = path.match(
					/^\/api\/databases\/([^/]+)\/(password|put-back)$/
				)
				if (dbPassword && method === 'POST') {
					const db = state.databases.find((d) => d.summary.id === dbPassword[1])
					if (!db) return sendError(res, 404, 'database not found')
					return sendJSON(res, 200, buildDatabaseDetail(state, db))
				}
				const dbRaw = path.match(/^\/api\/databases\/([^/]+)\/raw-files$/)
				if (dbRaw && method === 'POST') {
					res.statusCode = 200
					res.setHeader('Content-Type', 'application/x-tar')
					res.setHeader(
						'Content-Disposition',
						'attachment; filename="db-files.tar"'
					)
					return res.end('')
				}
				const dbMatch = path.match(/^\/api\/databases\/([^/]+)$/)
				if (dbMatch) {
					const db = state.databases.find((d) => d.summary.id === dbMatch[1])
					if (!db) return sendError(res, 404, 'database not found')
					if (method === 'GET') {
						return sendJSON<DatabaseDetailResponse>(
							res,
							200,
							buildDatabaseDetail(state, db)
						)
					}
					if (method === 'PATCH') {
						const body = await readJSON<UpdateDatabaseRequest>(req)
						if (body.memory_limit) db.memory_limit = body.memory_limit
						if (body.cpu_limit) db.cpu_limit = body.cpu_limit
						if (body.pids_limit) db.pids_limit = body.pids_limit
						db.cache_memory = body.cache_memory ?? db.cache_memory
						db.max_connections = body.max_connections ?? db.max_connections
						if (body.local_access !== undefined)
							db.local_port = body.local_access ? 15432 : 0
						return sendJSON<DatabaseDetailResponse>(
							res,
							200,
							buildDatabaseDetail(state, db)
						)
					}
					if (method === 'DELETE') {
						const body = await readJSON<{ confirm_name?: string }>(req)
						if (body.confirm_name !== db.summary.name) {
							return sendJSON<{
								error: string
								fields: Record<string, string>
							}>(res, 400, {
								error: 'validation failed',
								fields: {
									confirm_name: `type "${db.summary.name}" to confirm deletion`
								}
							})
						}
						state.databases = state.databases.filter(
							(d) => d.summary.id !== db.summary.id
						)
						return sendJSON(res, 200, { ok: true })
					}
				}

				// --- Backup destinations ---
				if (path === '/api/backup-destinations' && method === 'GET') {
					return sendJSON<{ destinations: BackupDestinationView[] }>(res, 200, {
						destinations: state.backup_destinations
					})
				}
				if (path === '/api/backup-destinations' && method === 'POST') {
					const body = await readJSON<{
						name: string
						endpoint: string
						region: string
						bucket: string
						prefix?: string
						request_sse?: boolean
					}>(req)
					const now = new Date().toISOString()
					const created: BackupDestinationView = {
						id: state.nextId('bdest'),
						name: body.name,
						kind: 's3',
						endpoint: body.endpoint,
						region: body.region,
						bucket: body.bucket,
						prefix: body.prefix ?? '',
						has_credentials: true,
						request_sse: Boolean(body.request_sse),
						local_keep_days: 7,
						created_at: now,
						updated_at: now
					}
					state.backup_destinations.push(created)
					return sendJSON<BackupDestinationView>(res, 201, created)
				}
				const bdestTest = path.match(
					/^\/api\/backup-destinations\/([^/]+)\/test$/
				)
				if (bdestTest && method === 'POST') {
					return sendJSON(res, 200, { ok: true })
				}
				const bdestMatch = path.match(/^\/api\/backup-destinations\/([^/]+)$/)
				if (bdestMatch) {
					const idx = state.backup_destinations.findIndex(
						(d) => d.id === bdestMatch[1]
					)
					if (idx < 0) return sendError(res, 404, 'destination not found')
					if (method === 'PATCH') {
						const body = await readJSON<Partial<BackupDestinationView>>(req)
						state.backup_destinations[idx] = {
							...state.backup_destinations[idx],
							...body,
							updated_at: new Date().toISOString()
						}
						return sendJSON<BackupDestinationView>(
							res,
							200,
							state.backup_destinations[idx]
						)
					}
					if (method === 'DELETE') {
						state.backup_destinations.splice(idx, 1)
						return sendJSON(res, 200, { ok: true })
					}
				}

				// --- Volumes ---
				if (path === '/api/volumes' && method === 'GET') {
					const page = parsePagination(url.searchParams, true)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.volumes, page.limit, page.offset)
					return sendJSON(res, 200, {
						volumes: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				if (path === '/api/volumes' && method === 'POST') {
					const body = await readJSON<CreateVolumeRequest>(req)
					const vol: VolumeInfo = {
						id: state.nextId('vol'),
						name: body.name,
						size_bytes: 0,
						description: '',
						created_at: new Date().toISOString()
					}
					state.volumes.push(vol)
					return sendJSON<VolumeInfo>(res, 201, vol)
				}
				const volDel = path.match(/^\/api\/volumes\/([^/]+)$/)
				if (volDel && method === 'PATCH') {
					const vol = state.volumes.find((v) => v.id === volDel[1])
					if (!vol) return sendError(res, 404, 'volume not found')
					const body = await readJSON<Partial<UpdateVolumeRequest>>(req)
					const description = (body.description ?? '').trim()
					if ([...description].length > 60)
						return sendJSON(res, 400, {
							error: 'validation failed',
							fields: { description: 'use 60 characters or fewer' }
						})
					vol.description = description
					return sendJSON(res, 200, { success: true })
				}
				if (volDel && method === 'DELETE') {
					const vol = state.volumes.find((v) => v.id === volDel[1])
					if (!vol) return sendError(res, 404, 'volume not found')
					if (vol.app_name) {
						return sendError(
							res,
							409,
							`volume "${vol.name}" is attached to ${vol.app_name}; detach it first`
						)
					}
					if (vol.database_name) {
						return sendError(
							res,
							409,
							`volume "${vol.name}" holds the data of database ${vol.database_name}; delete the database first`
						)
					}
					const body = await readJSON<{ confirm_name?: string }>(req)
					if (body.confirm_name !== vol.name) {
						return sendError(res, 400, `type "${vol.name}" to confirm deletion`)
					}
					state.volumes = state.volumes.filter((v) => v.id !== volDel[1])
					return sendJSON(res, 200, { ok: true })
				}

				// --- Uploads ---
				if (path === '/api/uploads' && method === 'GET') {
					const tk = url.searchParams.get('target_kind')
					const ti = url.searchParams.get('target_id')
					const found = Array.from(uploads.values()).find(
						(u) => (!tk || u.target_kind === tk) && (!ti || u.target_id === ti)
					)
					return sendJSON<ActiveUploadResponse>(res, 200, {
						upload: found ?? (null as unknown as undefined)
					})
				}
				if (path === '/api/uploads' && method === 'POST') {
					const body = await readJSON<{
						target_kind: string
						target_id: string
						file_name: string
						file_size: number
						kind?: string
					}>(req)
					const now = new Date().toISOString()
					const up: UploadInfo = {
						id: state.nextId('up'),
						target_kind: body.target_kind,
						target_id: body.target_id,
						file_name: body.file_name,
						file_size: body.file_size,
						file_mtime: now,
						received: 0,
						status: 'receiving',
						format: 'file',
						keep: false,
						restart: true,
						clean: false,
						resumed: false,
						part_max_bytes: 10 * 1024 * 1024,
						updated_at: now
					}
					uploads.set(up.id, up)
					return sendJSON<UploadInfo>(res, 201, up)
				}
				const upParts = path.match(/^\/api\/uploads\/([^/]+)\/parts$/)
				if (upParts && method === 'PUT') {
					const up = uploads.get(upParts[1])
					if (!up) return sendError(res, 404, 'upload not found')
					up.received = up.file_size
					up.updated_at = new Date().toISOString()
					return sendJSON<UploadPartResponse>(res, 200, {
						received: up.received
					})
				}
				const upComplete = path.match(/^\/api\/uploads\/([^/]+)\/complete$/)
				if (upComplete && method === 'POST') {
					const up = uploads.get(upComplete[1])
					if (!up) return sendError(res, 404, 'upload not found')
					up.status = 'done'
					uploads.delete(up.id)
					return sendJSON<UploadInfo>(res, 200, up)
				}
				const upMatch = path.match(/^\/api\/uploads\/([^/]+)$/)
				if (upMatch) {
					const up = uploads.get(upMatch[1])
					if (!up) return sendError(res, 404, 'upload not found')
					if (method === 'GET') return sendJSON<UploadInfo>(res, 200, up)
					if (method === 'DELETE') {
						uploads.delete(up.id)
						return sendJSON(res, 200, { ok: true })
					}
				}

				// --- Audit Logs, Server Status, System, Updates ---
				if (path === '/api/audit-logs' && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const [who, q] = ['who', 'q'].map((k) => url.searchParams.get(k))
					const logs = state.audit_logs.filter(
						(l) =>
							(!who || l.who === who) &&
							(!q || l.title.toLowerCase().includes(q.toLowerCase()))
					)
					const p = paginate(logs, page.limit, page.offset)
					return sendJSON<AuditLogsResponse>(res, 200, {
						logs: p.items,
						// The board has 1,204 lines and shows the first eight.
						total: state.scenario === 'canvas' ? 1204 : p.total,
						limit: p.limit,
						offset: p.offset,
						file_limit: 10_000
					})
				}
				if (path === '/api/audit-logs/file' && method === 'GET') {
					res.setHeader('Content-Type', 'text/csv; charset=utf-8')
					return res.end(
						['When,What', ...state.audit_logs.map((l) => `,${l.title}`)].join(
							'\r\n'
						)
					)
				}
				if (path === '/api/settings/checks') {
					if (method === 'PUT')
						Object.assign(
							state.automatic_checks,
							await readJSON<Partial<AutomaticChecks>>(req)
						)
					return sendJSON<AutomaticChecks>(res, 200, state.automatic_checks)
				}
				if (path === '/api/settings/signin-blocks') {
					if (method === 'DELETE')
						state.signin_blocks.blocked = state.signin_blocks.blocked.filter(
							(b) => b.by_firewall
						)
					return sendJSON<SigninProtectionResponse>(
						res,
						200,
						state.signin_blocks
					)
				}
				if (path === '/api/server/status' && method === 'GET') {
					return sendJSON<ServerStatus>(res, 200, buildServerStatus(state))
				}
				if (path === '/api/system' && method === 'GET') {
					return sendJSON<SystemInfoResponse>(res, 200, buildSystemInfo(state))
				}
				if (path === '/api/system/details' && method === 'GET') {
					return sendJSON<SystemDetailsResponse>(
						res,
						200,
						buildSystemDetails(state)
					)
				}
				if (path === '/api/system/cleanup' && method === 'GET') {
					return sendJSON<CleanupEstimateResponse>(res, 200, {
						free_bytes: 3_200_000_000
					})
				}
				if (path === '/api/system/cleanup' && method === 'POST') {
					return sendJSON(res, 200, { freed_bytes: 3_200_000_000 })
				}
				if (path === '/api/system/traefik/restart' && method === 'POST') {
					return sendJSON(res, 200, { success: true })
				}
				if (path === '/api/updates' && method === 'GET') {
					return sendJSON<UpdateStatusResponse>(res, 200, {
						state: 'idle',
						current: '0.17.1',
						arch: 'amd64',
						message: 'Up to date.',
						...(state.scenario === 'normal' && { available: MOCK_UPDATE }),
						...(state.scenario.startsWith('canvas') && canvasUpdate)
					})
				}
				if (path === '/api/updates/check' && method === 'POST') {
					return sendJSON<UpdateStatusResponse>(res, 200, {
						state: 'idle',
						current: '0.17.1',
						arch: 'amd64',
						checked_at: new Date().toISOString(),
						available: MOCK_UPDATE,
						message: 'Version 0.18.0 is available.'
					})
				}
				if (path === '/api/updates/apply' && method === 'POST') {
					return sendJSON<UpdateStatusResponse>(res, 202, {
						state: 'restarting',
						current: '0.17.1',
						arch: 'amd64',
						message: 'Update started (mock).'
					})
				}

				return sendError(
					res,
					404,
					`mock route not implemented: ${method} ${path}`
				)
			})
		}
	}
}
