import type {
	BackupDestinationView,
	BackupRun,
	BackupSchedule
} from '../src/lib/backups.js'
import type {
	ActiveSessionEntry,
	AppSummary,
	AuditLogEntry,
	AutomaticChecks,
	SigninProtectionResponse,
	DatabaseSummary,
	DefaultsResponse,
	DeploymentStep,
	DoctorCheckResult,
	EnvExampleEntry,
	EnvReferenceView,
	EnvVarMetadataExtended,
	GlobalDeploymentItem,
	GlobalDomainItem,
	JobInfo,
	JobRunInfo,
	MockScenario,
	NotificationChannelEventKey,
	NotificationChannelSwitches,
	NotificationItem,
	NotificationSettingsResponse,
	ProjectSummary,
	RestoreInfo,
	SessionInfo,
	VolumeInfo
} from './types.js'

import { canvasData } from './canvas.js'

/** A project that other projects cannot reach. */
export const OWN_NETWORK = { own: true, checking: false, links: [], reason: '' }

export const PROJECT_COLORS = [
	'indigo',
	'teal',
	'orange',
	'berry',
	'blue',
	'grey'
]

export interface StoredSecretVar {
	key: string
	value: string
	runtime: boolean
	build_time: boolean
	source?: 'app' | 'project' | 'reference' | 'linked_database'
	source_name?: string
	reference?: EnvReferenceView
	updated_at: string
}

export interface MockAppRecord {
	summary: AppSummary
	containerfile_path: string
	build_context: string
	health_path: string
	health_cmd: string
	health_timeout_sec: number
	health_consecutive: number
	health_interval_sec?: number
	health_try_timeout_sec?: number
	memory_limit: string
	cpu_limit: string
	pids_limit: number
	read_only_root: boolean
	add_capabilities: string[]
	auto_deploy: boolean
	watch_paths: string
	command: string
	release_command: string
	internal_address: string
	active_release_id?: string
	env_version: number
	env: StoredSecretVar[]
	linked_database_ids: string[]
	linked_app_ids?: string[] // through variable references
	volume_ids: string[]
	updated_at: string
}

export interface MockDatabaseRecord {
	summary: DatabaseSummary
	username: string
	password: string
	database_name: string
	memory_limit: string
	cpu_limit: string
	pids_limit: number
	cache_memory: string
	max_connections: number
	local_port: number
	env: Array<{ key: string; value: string }>
	updated_at: string
}

// One backup in both places; without a size it failed.
export const LINUX =
	'Mozilla/5.0 (X11; Linux x86_64; rv:142.0) Gecko/20100101 Firefox/142.0'
export const PHONE =
	'Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) Version/19.0 Mobile/15E148 Safari/604.1'

const activity = (
	id: number,
	event: string,
	icon: string,
	title: string,
	minutes: number
): AuditLogEntry => ({
	id,
	event,
	icon,
	title,
	note: 'You',
	who: 'you',
	where: 'web in shop',
	app_id: 'app_web',
	created_at: isoAgo(minutes)
})

export function mockBackup(n: number, at: Date, size: number): BackupRun {
	const status = size ? 'succeeded' : 'failed'
	const problem = size
		? {}
		: { error_message: 'The other place refused the key' }
	const name = `db-${at.toISOString().slice(0, 10)}.dump`
	const target = (kind: 'local' | 's3', id: string, place: string) => ({
		id: `bt_${kind}_${n}`,
		run_id: `brun_${n}`,
		destination_id: id,
		destination_name: place,
		destination_kind: kind,
		status: status as 'succeeded' | 'failed',
		object_key: `shop/${name}`,
		...problem,
		created_at: at.toISOString()
	})
	return {
		id: `brun_${n}`,
		database_id: 'db_shop',
		trigger: 'schedule',
		status,
		format: 'custom',
		encryption: '',
		file_name: name,
		size_bytes: size,
		sha256: size ? 'ab'.repeat(32) : '',
		...problem,
		started_at: at.toISOString(),
		finished_at: new Date(at.getTime() + 60_000).toISOString(),
		targets: [
			target('s3', 'bdest_s3', 'backups.example.com'),
			target('local', 'local', 'This server')
		]
	}
}

export interface MockDeploymentRecord extends GlobalDeploymentItem {
	build_logs?: string
	startup_logs?: string
	rollback_eligible: boolean
	steps?: DeploymentStep[]
}

export interface MockState {
	scenario: MockScenario
	seq: number
	authenticated: boolean
	totp_enabled: boolean
	session: SessionInfo
	github_connected: boolean
	panel_domain: string
	server_ip: string
	// name of the repository, minutes since its last change
	repositories: [string, number][]
	projects: ProjectSummary[]
	project_env: Record<string, { version: number; vars: StoredSecretVar[] }>
	apps: MockAppRecord[]
	databases: MockDatabaseRecord[]
	deployments: MockDeploymentRecord[]
	domains: GlobalDomainItem[]
	volumes: VolumeInfo[]
	jobs: JobInfo[]
	job_runs: Record<string, JobRunInfo[]>
	audit_logs: AuditLogEntry[]
	automatic_checks: AutomaticChecks
	signin_blocks: SigninProtectionResponse
	sessions: ActiveSessionEntry[]
	notifications: NotificationItem[]
	notification_settings: NotificationSettingsResponse & {
		smtp_password: string
		webhook_url: string
	}
	defaults: DefaultsResponse['defaults']
	doctor_checks: DoctorCheckResult[]
	backup_destinations: BackupDestinationView[]
	backup_schedule: BackupSchedule
	backup_runs: Record<string, BackupRun[]>
	restores: RestoreInfo[]
	env_examples: Record<string, EnvExampleEntry[]>
	app_log: string[] // journal lines; empty = the short default
	nextId(prefix: string): string
	addAudit(
		event: string,
		description: string,
		appId?: string,
		origin?: string
	): void
}

// An app that runs has no crash history.
export const STEADY = { gave_up: false, crashes: 0, crash_window_sec: 0 }

export function isoAgo(minutes: number): string {
	return new Date(
		Date.UTC(2026, 11, 23, 9, 2, 0) - minutes * 60_000
	).toISOString()
}

function defaultEvents(): Record<
	NotificationChannelEventKey,
	NotificationChannelSwitches
> {
	return {
		deploy_failed: { email: true, webhook: true },
		app_crash: { email: true, webhook: true },
		backup_failed: { email: true, webhook: true },
		cert_renewal_failing: { email: true, webhook: false },
		disk_high: { email: true, webhook: true },
		deploy_succeeded: { email: false, webhook: false },
		new_device_login: { email: true, webhook: false }
	}
}

export function createMockState(scenario: MockScenario = 'normal'): MockState {
	let seq = 100
	const nextId = (prefix: string) => `${prefix}_${++seq}`
	const fresh = scenario === 'empty' || scenario === 'no-apps'
	const signedIn = scenario !== 'empty' && scenario !== 'signed-out'
	const totp =
		!fresh && scenario !== 'private-only' && !scenario.startsWith('canvas')
	const state: MockState = {
		scenario,
		seq,
		authenticated: signedIn,
		totp_enabled: totp,
		session: {
			authenticated: signedIn,
			totp_enabled: totp,
			expires_at: isoAgo(-60 * 24)
		},
		github_connected: !fresh,
		panel_domain: 'panel.example.com',
		server_ip: '203.0.113.10',
		repositories: [
			['shop', 2],
			['gallery', 1560]
		],
		projects: [],
		project_env: {},
		apps: [],
		databases: [],
		deployments: [],
		domains: [],
		volumes: [],
		jobs: [],
		job_runs: {},
		audit_logs: [],
		automatic_checks: { disk: true, certificates: true, restart: true },
		signin_blocks: {
			tries: 10,
			window_minutes: 10,
			block_minutes: 60,
			blocked_today: 0,
			blocked: [],
			unblock_command: 'sudo fail2ban-client set dermaga-panel unbanip --all'
		},
		sessions: [],
		notifications: [],
		notification_settings: {
			smtp: {
				host: 'smtp.example.com',
				port: 587,
				username: 'dermaga@example.com',
				has_password: true,
				from: 'dermaga@example.com',
				to: 'owner@example.com'
			},
			smtp_password: 'mock-smtp-password',
			has_webhook: true,
			webhook_host: 'hooks.slack.com',
			webhook_format: 'auto',
			webhook_url: 'https://hooks.slack.com/services/T000/B000/example',
			events: defaultEvents(),
			updated_at: isoAgo(120)
		},
		defaults: {
			headers: [],
			rate_limit_off: false,
			rate_limit_average: 100,
			rate_limit_burst: 200,
			memory_limit: '512m',
			cpu_limit: '1.0',
			pids_limit: 128
		},
		doctor_checks: [
			{
				name: 'lingering',
				status: 'ok',
				detail: 'User lingering is enabled for server.'
			},
			{
				name: 'podman',
				status: 'ok',
				detail: 'Podman 5.4.2 is ready.'
			},
			{
				name: 'traefik',
				status: 'ok',
				detail: 'Traefik file provider loaded with no errors.'
			},
			{
				name: 'disk',
				status: scenario === 'failed-deploy' ? 'warn' : 'ok',
				detail:
					scenario === 'failed-deploy'
						? 'Disk usage is 87% on /.'
						: 'Disk usage is 41% on /.'
			},
			{
				name: 'dns',
				status: scenario === 'empty' ? 'ok' : 'warn',
				detail:
					scenario === 'empty'
						? 'No app domains configured yet.'
						: 'gallery.example.com has no A record pointing to this server.',
				fix: 'Point an A record for gallery.example.com to 203.0.113.10.'
			}
		],
		backup_destinations: [],
		backup_schedule: {
			database_id: 'db_shop',
			enabled: true,
			schedule_kind: 'daily',
			daily_time: '02:00',
			interval_hours: 6,
			keep_count: 14,
			destination_ids: ['bdest_s3', 'local'],
			updated_at: isoAgo(60)
		},
		backup_runs: {},
		restores: [],
		env_examples: {},
		app_log: [],
		nextId,
		addAudit(event, description, appId) {
			state.audit_logs.unshift({
				id: state.audit_logs.length + 1,
				event,
				icon: 'pencil',
				title: description,
				note: 'You',
				who: 'you',
				where: 'Server',
				app_id: appId,
				created_at: new Date().toISOString()
			})
		}
	}

	if (fresh) {
		state.projects = [
			{
				id: 'prj_default',
				name: 'Default',
				description: 'Default project',
				is_default: true,
				color: 'grey',
				app_count: 0,
				database_count: 0,
				running_count: 0,
				network: OWN_NETWORK,
				created_at: isoAgo(10),
				updated_at: isoAgo(10)
			}
		]
		state.sessions = [
			{
				id: 'sess_current',
				user_agent: LINUX,
				ip: '203.0.113.88',
				last_seen_at: isoAgo(1),
				created_at: isoAgo(10),
				expires_at: isoAgo(-60 * 24),
				current: true
			}
		]
		return state
	}

	// Base canvas example data: projects "shop" and "gallery"
	const shop: ProjectSummary = {
		id: 'prj_shop',
		name: 'shop',
		description: 'Online store · Postgres, uploads, search',
		is_default: false,
		color: 'orange',
		app_count: 2,
		database_count: 1,
		running_count: 3,
		network: OWN_NETWORK,
		created_at: isoAgo(60 * 24 * 14),
		updated_at: isoAgo(25)
	}
	const gallery: ProjectSummary = {
		id: 'prj_gallery',
		name: 'gallery',
		description: 'Media showcase and background worker',
		is_default: false,
		color: 'teal',
		app_count: 1,
		database_count: 0,
		running_count: 0,
		network: OWN_NETWORK,
		created_at: isoAgo(60 * 24 * 10),
		updated_at: isoAgo(300)
	}
	const defProj: ProjectSummary = {
		id: 'prj_default',
		name: 'Default',
		description: 'Default project',
		is_default: true,
		color: 'grey',
		app_count: 0,
		database_count: 0,
		running_count: 0,
		network: OWN_NETWORK,
		created_at: isoAgo(60 * 24 * 30),
		updated_at: isoAgo(60 * 24 * 30)
	}
	state.projects = [shop, gallery, defProj]

	state.project_env['prj_shop'] = {
		version: 2,
		vars: [
			{
				key: 'TZ',
				value: 'Asia/Jakarta',
				runtime: true,
				build_time: false,
				source: 'project',
				source_name: 'shop',
				updated_at: isoAgo(180)
			},
			{
				key: 'UPLOAD_MAX_MB',
				value: '25',
				runtime: true,
				build_time: false,
				source: 'project',
				source_name: 'shop',
				updated_at: isoAgo(180)
			},
			{
				key: 'MAPS_KEY',
				value: 'example-maps-key-do-not-ship',
				runtime: true,
				build_time: true,
				source: 'project',
				source_name: 'shop',
				updated_at: isoAgo(120)
			}
		]
	}

	const dbRec: MockDatabaseRecord = {
		summary: {
			id: 'db_shop',
			name: 'db',
			project_id: 'prj_shop',
			project_name: 'shop',
			engine: 'postgres',
			version: '18',
			image_ref: 'postgis/postgis:18-3.7',
			image_digest:
				'sha256:0000000000000000000000000000000000000000000000000000000000000001',
			is_custom_image: true,
			desired_state: 'running',
			operation: '',
			last_error: '',
			runtime: {
				state: 'running',
				uptime_sec: 60 * 60 * 24 * 6,
				restart_count: 0,
				...STEADY,
				cpu_percent: '0.8%',
				memory_usage: '214MB / 1.024GB',
				memory_percent: '20.9%'
			},
			created_at: isoAgo(60 * 24 * 14)
		},
		username: 'shop',
		password: 'mock-db-password-example',
		database_name: 'shop',
		memory_limit: '1g',
		cpu_limit: '1.0',
		pids_limit: 256,
		cache_memory: '256m',
		max_connections: 50,
		local_port: 0,
		env: [{ key: 'POSTGRES_INITDB_ARGS', value: '--data-checksums' }],
		updated_at: isoAgo(60)
	}
	state.databases = [dbRec]

	const webNotDeployed = scenario === 'not-deployed'
	const webDepStatus =
		scenario === 'failed-deploy'
			? 'failed'
			: webNotDeployed
				? undefined
				: 'active'

	const lastWebDep: MockDeploymentRecord | undefined = webNotDeployed
		? undefined
		: {
				id: scenario === 'failed-deploy' ? 'dep_47' : 'dep_48',
				app_id: 'app_web',
				app_name: 'web',
				display_name: '',
				project_id: 'prj_shop',
				project_name: 'shop',
				source_type: 'github',
				branch: 'main',
				release_number: scenario === 'failed-deploy' ? 47 : 48,
				status: webDepStatus ?? 'active',
				status_label: scenario === 'failed-deploy' ? 'Failed' : 'Live',
				trigger: 'push',
				triggered_by: 'acme-dev',
				commit_hash: scenario === 'failed-deploy' ? 'd1e2f3a' : '9a8b7c6',
				commit_message:
					scenario === 'failed-deploy'
						? 'feat: migrate cart indexes'
						: 'feat: speed up checkout summary',
				build_logs:
					scenario === 'failed-deploy'
						? '[09:00:01] Cloning acme/shop@main\n[09:00:19] Building Containerfile\n[09:01:02] Running release command\n[09:01:05] Error: migration failed (exit 1)'
						: '[09:00:01] Cloning acme/shop@main\n[09:00:18] Building Containerfile\n[09:00:44] Health check passed\n[09:00:45] Switched traffic to release #48',
				startup_logs:
					scenario === 'failed-deploy'
						? 'ERROR: relation "carts" already exists\nSQLSTATE 42P07\nSecret value [REDACTED]'
						: undefined,
				error_message:
					scenario === 'failed-deploy'
						? 'Release command exited with status 1.'
						: undefined,
				started_at: isoAgo(18),
				finished_at: isoAgo(16),
				rollback_eligible: scenario !== 'failed-deploy'
			}

	const webApp: MockAppRecord = {
		summary: {
			id: 'app_web',
			name: 'web',
			display_name: '',
			description: '',
			desired_state: 'running',
			project_color: 'orange',
			picture: '',
			project_id: 'prj_shop',
			project_name: 'shop',
			source_type: 'github',
			repo_full_name: 'acme/shop',
			branch: 'main',
			primary_domain: 'shop.example.com',
			internal_only: false,
			port: 3333,
			health_type: 'http',
			live_release_number: webNotDeployed ? undefined : 48,
			volume_count: 1,
			runtime: webNotDeployed
				? undefined
				: {
						state: 'running',
						uptime_sec: 60 * 60 * 14,
						restart_count: 0,
						...STEADY,
						cpu_percent: '1.2%',
						memory_usage: '142MB / 512MB',
						memory_percent: '27.7%'
					},
			last_deployment: lastWebDep,
			created_at: isoAgo(60 * 24 * 14)
		},
		containerfile_path: 'Containerfile',
		build_context: '.',
		health_path: '/health',
		health_cmd: '',
		health_timeout_sec: 30,
		health_consecutive: 3,
		memory_limit: '512m',
		cpu_limit: '1.0',
		pids_limit: 128,
		read_only_root: false,
		add_capabilities: [],
		auto_deploy: true,
		watch_paths: '',
		command: '',
		release_command: 'node ace migration:run --force',
		internal_address: 'http://web:3333',
		active_release_id: webNotDeployed ? undefined : 'dep_48',
		env_version: 5,
		env: [
			{
				key: 'NODE_ENV',
				value: 'production',
				runtime: true,
				build_time: false,
				source: 'app',
				updated_at: isoAgo(240)
			},
			{
				key: 'PORT',
				value: '3333',
				runtime: true,
				build_time: false,
				source: 'app',
				updated_at: isoAgo(240)
			},
			{
				key: 'TZ',
				value: 'UTC',
				runtime: true,
				build_time: false,
				source: 'app',
				updated_at: isoAgo(60)
			},
			{
				key: 'APP_KEY',
				value: 'example-app-key-secret',
				runtime: true,
				build_time: false,
				source: 'app',
				updated_at: isoAgo(240)
			}
		],
		linked_database_ids: ['db_shop'],
		linked_app_ids: ['app_search'],
		volume_ids: ['vol_uploads'],
		updated_at: isoAgo(16)
	}

	const searchApp: MockAppRecord = {
		summary: {
			id: 'app_search',
			name: 'search',
			display_name: '',
			description: 'Search engine',
			desired_state: 'running',
			project_color: 'orange',
			picture: '',
			project_id: 'prj_shop',
			project_name: 'shop',
			source_type: 'image',
			image_ref: 'getmeili/meilisearch:v1.12',
			repo_full_name: '',
			branch: '',
			primary_domain: '',
			internal_only: true,
			port: 7700,
			health_type: 'http',
			live_release_number: 6,
			volume_count: 1,
			runtime: {
				state: 'running',
				uptime_sec: 60 * 60 * 48,
				restart_count: 0,
				...STEADY,
				cpu_percent: '0.4%',
				memory_usage: '96MB / 512MB',
				memory_percent: '18.8%'
			},
			created_at: isoAgo(60 * 24 * 12)
		},
		containerfile_path: '',
		build_context: '',
		health_path: '/health',
		health_cmd: '',
		health_timeout_sec: 30,
		health_consecutive: 2,
		memory_limit: '512m',
		cpu_limit: '1.0',
		pids_limit: 128,
		read_only_root: false,
		add_capabilities: [],
		auto_deploy: false,
		watch_paths: '',
		command: '',
		release_command: '',
		internal_address: 'http://search:7700',
		active_release_id: 'dep_search_6',
		env_version: 2,
		env: [
			{
				key: 'MEILI_MASTER_KEY',
				value: 'example-search-key',
				runtime: true,
				build_time: false,
				source: 'app',
				updated_at: isoAgo(600)
			}
		],
		linked_database_ids: [],
		volume_ids: ['vol_search'],
		updated_at: isoAgo(600)
	}

	const workerApp: MockAppRecord = {
		summary: {
			id: 'app_worker',
			name: 'worker',
			display_name: '',
			description: '',
			desired_state: 'running',
			project_color: 'teal',
			picture: '',
			project_id: 'prj_gallery',
			project_name: 'gallery',
			source_type: 'github',
			repo_full_name: 'acme/gallery',
			branch: 'main',
			primary_domain: 'gallery.example.com',
			internal_only: false,
			port: 8080,
			health_type: 'http',
			live_release_number: 11,
			volume_count: 0,
			runtime: {
				state: 'crash_loop',
				uptime_sec: 0,
				restart_count: 3,
				gave_up: true,
				crashes: 3,
				crash_window_sec: 600,
				down_reason: 'Restart paused after 3 crashes in 10 minutes',
				log_tail: [
					'fatal: missing S3_BUCKET',
					'exiting with code 1',
					'systemd: restart limit reached'
				]
			},
			created_at: isoAgo(60 * 24 * 10)
		},
		containerfile_path: 'Containerfile',
		build_context: '.',
		health_path: '/healthz',
		health_cmd: '',
		health_timeout_sec: 30,
		health_consecutive: 3,
		memory_limit: '256m',
		cpu_limit: '0.5',
		pids_limit: 128,
		read_only_root: true,
		add_capabilities: [],
		auto_deploy: true,
		watch_paths: '',
		command: '',
		release_command: '',
		internal_address: 'http://worker:8080',
		active_release_id: 'dep_worker_11',
		env_version: 1,
		env: [],
		linked_database_ids: [],
		volume_ids: [],
		updated_at: isoAgo(300)
	}

	state.apps = [webApp, searchApp, workerApp]

	state.deployments = lastWebDep
		? [
				lastWebDep,
				{
					id: 'dep_46',
					app_id: 'app_web',
					app_name: 'web',
					display_name: '',
					project_id: 'prj_shop',
					project_name: 'shop',
					source_type: 'github',
					branch: 'main',
					release_number: 46,
					status: 'inactive',
					status_label: 'Previous',
					trigger: 'manual',
					triggered_by: 'admin',
					commit_hash: '3f4e5d6',
					commit_message: 'chore: update dependencies',
					started_at: isoAgo(60 * 12),
					finished_at: isoAgo(60 * 12 - 2),
					rollback_eligible: true
				},
				{
					id: 'dep_search_6',
					app_id: 'app_search',
					app_name: 'search',
					display_name: '',
					project_id: 'prj_shop',
					project_name: 'shop',
					source_type: 'image',
					release_number: 6,
					status: 'active',
					status_label: 'Live',
					trigger: 'manual',
					triggered_by: 'admin',
					commit_hash: 'v1.12',
					commit_message: 'Pinned image digest update',
					started_at: isoAgo(60 * 48),
					finished_at: isoAgo(60 * 48 - 1),
					rollback_eligible: true
				},
				{
					id: 'dep_worker_11',
					app_id: 'app_worker',
					app_name: 'worker',
					display_name: '',
					project_id: 'prj_gallery',
					project_name: 'gallery',
					source_type: 'github',
					branch: 'main',
					release_number: 11,
					status: 'active',
					status_label: 'Live',
					trigger: 'push',
					triggered_by: 'acme-dev',
					commit_hash: 'a1b2c3d',
					commit_message: 'fix: thumbnail queue backoff',
					started_at: isoAgo(60 * 6),
					finished_at: isoAgo(60 * 6 - 1),
					rollback_eligible: false
				}
			]
		: []

	state.domains = [
		{
			app_id: 'app_web',
			app_name: 'web',
			project_id: 'prj_shop',
			project_name: 'shop',
			domain: 'shop.example.com',
			role: 'primary',
			live: true,
			dns_verified: true,
			certificate: {
				status: 'active',
				expires_at: isoAgo(-60 * 24 * 62),
				expiring_soon: false
			}
		},
		{
			app_id: 'app_web',
			app_name: 'web',
			project_id: 'prj_shop',
			project_name: 'shop',
			domain: 'www.shop.example.com',
			role: 'redirect',
			live: true,
			dns_verified: true,
			certificate: {
				status: 'active',
				expires_at: isoAgo(-60 * 24 * 62),
				expiring_soon: false
			}
		},
		{
			app_id: 'app_worker',
			app_name: 'worker',
			project_id: 'prj_gallery',
			project_name: 'gallery',
			domain: 'gallery.example.com',
			role: 'primary',
			live: true,
			dns_verified: false,
			certificate: {
				status: 'failed',
				expires_at: isoAgo(-60 * 24 * 9),
				expiring_soon: true,
				reason: 'DNS has no A record pointing to this server.',
				fix: 'Add an A record for gallery.example.com → 203.0.113.10.',
				next_retry_at: isoAgo(-45)
			}
		}
	]

	state.volumes = [
		{
			id: 'vol_uploads',
			name: 'shop-uploads',
			app_id: 'app_web',
			app_name: 'web',
			mount_path: '/app/uploads',
			description: 'Files your visitors send',
			size_bytes: 420_000_000,
			created_at: isoAgo(60 * 24 * 14)
		},
		{
			id: 'vol_search',
			name: 'search-data',
			app_id: 'app_search',
			app_name: 'search',
			mount_path: '/meili_data',
			description: '',
			size_bytes: 185_000_000,
			created_at: isoAgo(60 * 24 * 12)
		}
	]

	state.jobs = [
		{
			id: 'job_cleanup',
			app_id: 'app_web',
			name: 'expire-carts',
			command: 'node ace carts:expire',
			schedule: '0 3 * * *',
			time_limit_sec: 300,
			next_run_at: '2026-12-24T03:00:00+07:00',
			created_at: isoAgo(60 * 24 * 10),
			updated_at: isoAgo(60 * 24 * 10)
		}
	]
	state.job_runs['job_cleanup'] = [
		{
			id: 'jrun_1',
			job_id: 'job_cleanup',
			status: 'succeeded',
			trigger: 'schedule',
			output: 'Expired 14 stale carts.',
			started_at: isoAgo(60 * 9),
			finished_at: isoAgo(60 * 9 - 1)
		}
	]

	state.audit_logs = [
		activity(1, 'deploy', 'upload', 'A new version of web started', 16),
		activity(2, 'env_change', 'pencil', 'Changed the variables of web', 60),
		activity(3, 'app_restart', 'back', 'Restarted worker', 300)
	]

	state.sessions = [
		{
			id: 'sess_current',
			user_agent: LINUX,
			ip: '203.0.113.88',
			last_seen_at: isoAgo(2),
			created_at: isoAgo(60 * 3),
			expires_at: isoAgo(-60 * 24),
			current: true
		},
		{
			id: 'sess_phone',
			user_agent: PHONE,
			ip: '198.51.100.7',
			last_seen_at: isoAgo(95),
			created_at: isoAgo(60 * 24 * 2),
			expires_at: isoAgo(-60 * 24 * 5),
			current: false
		}
	]

	state.notifications = [
		{
			id: 'notif_1',
			event: 'app_crash',
			severity: 'error',
			title: 'worker crashed 3 times',
			detail: 'Restart paused · gallery',
			href: '/apps/app_worker/logs',
			app_id: 'app_worker',
			project_id: 'prj_gallery',
			read: false,
			created_at: isoAgo(300)
		},
		{
			id: 'notif_2',
			event: 'dns_problem',
			severity: 'warning',
			title: 'Certificate for gallery.example.com renews in 9 days',
			detail: 'DNS has no A record to this server',
			href: '/domains',
			app_id: 'app_worker',
			project_id: 'prj_gallery',
			read: false,
			created_at: isoAgo(60 * 24)
		},
		{
			id: 'notif_3',
			event: 'update_available',
			severity: 'info',
			title: 'dermaga 0.18.0 is available',
			detail: 'Release notes in Settings › Updates',
			href: '/settings/updates',
			read: true,
			created_at: isoAgo(60 * 48)
		},
		{
			id: 'notif_4',
			event: 'app_crash',
			severity: 'error',
			title: 'search stopped working',
			detail: 'shop',
			href: '/apps/app_search/logs',
			app_id: 'app_search',
			project_id: 'prj_shop',
			read: true,
			resolved_at: isoAgo(60 * 70),
			created_at: isoAgo(60 * 72)
		},
		{
			id: 'notif_5',
			event: 'backup_failed',
			severity: 'warning',
			title: 'The backup of old-db failed',
			detail: 'This database was deleted',
			read: true,
			created_at: isoAgo(60 * 96)
		}
	]

	if (scenario === 'failed-deploy') {
		state.notifications.unshift({
			id: 'notif_0',
			event: 'deploy_failed',
			severity: 'error',
			title: 'Deploy #47 failed for web',
			detail: 'Release command exited with status 1',
			href: '/deployments/dep_47',
			app_id: 'app_web',
			project_id: 'prj_shop',
			read: false,
			created_at: isoAgo(16)
		})
	}

	state.backup_destinations = [
		{
			id: 'bdest_s3',
			name: 'Offsite S3',
			kind: 's3',
			endpoint: 'https://s3.example.com',
			region: 'ap-southeast-1',
			bucket: 'dermaga-backups-example',
			prefix: 'shop/',
			has_credentials: true,
			request_sse: true,
			local_keep_days: 7,
			last_test_at: isoAgo(180),
			last_test_ok: true,
			created_at: isoAgo(60 * 24 * 10),
			updated_at: isoAgo(180)
		},
		{
			id: 'local',
			name: 'This server',
			kind: 'local',
			endpoint: '',
			region: '',
			bucket: '',
			prefix: '',
			has_credentials: false,
			request_sse: false,
			local_keep_days: 3,
			created_at: isoAgo(60 * 24 * 10),
			updated_at: isoAgo(180)
		}
	]
	state.backup_runs['db_shop'] = [
		mockBackup(1, new Date(Date.now() - 5 * 3_600_000), 18_420_000)
	]

	state.env_examples['app_web'] = [
		{ key: 'NODE_ENV', value: 'production', already_set: true },
		{ key: 'PORT', value: '3333', already_set: true },
		{ key: 'APP_KEY', value: '', already_set: true },
		{ key: 'DB_HOST', value: 'localhost', already_set: false },
		{ key: 'MAIL_FROM', value: 'hello@example.com', already_set: false },
		{ key: 'SENTRY_DSN', value: '', already_set: false },
		{ key: 'LOG_LEVEL', value: 'info', already_set: false },
		{ key: 'CACHE_VIEWS', value: 'true', already_set: false }
	]

	if (scenario === 'all-online' || scenario === 'updating') {
		workerApp.summary.runtime = {
			state: 'running',
			uptime_sec: 60 * 60 * 5,
			restart_count: 0,
			...STEADY
		}
		gallery.running_count = 1
		state.domains = state.domains.map((d) => ({ ...d, dns_verified: true }))
		for (const n of state.notifications) n.read = true
	}
	if (scenario === 'updating') {
		const running: MockDeploymentRecord = {
			...state.deployments[0],
			id: 'dep_49',
			release_number: 49,
			status: 'building',
			status_label: 'Building',
			commit_hash: 'c4d5e6f',
			commit_message: 'New checkout page',
			started_at: isoAgo(1),
			finished_at: undefined,
			rollback_eligible: false
		}
		state.deployments.unshift(running)
		webApp.summary.last_deployment = running
	}
	if (scenario === 'private-only') {
		state.apps = [searchApp]
		state.deployments = state.deployments.filter(
			(d) => d.app_id === 'app_search'
		)
		state.domains = []
		state.notifications = []
		state.projects = [shop, defProj]
		shop.app_count = 1
		shop.running_count = 2
	}

	// Expand lists when testing pagination.
	if (scenario === 'long-list') {
		for (let i = 1; i <= 62; i++) {
			state.projects.push({
				id: `prj_demo_${i}`,
				name: `service-group-${i}`,
				description: `Paginated example project #${i}`,
				color: PROJECT_COLORS[i % PROJECT_COLORS.length],
				is_default: false,
				app_count: i % 3,
				database_count: i % 2,
				running_count: i % 3,
				network: OWN_NETWORK,
				created_at: isoAgo(60 * i),
				updated_at: isoAgo(30 * i)
			})
		}
		for (let i = 1; i <= 116; i++) {
			state.deployments.push({
				id: `dep_hist_${i}`,
				app_id: 'app_web',
				app_name: 'web',
				display_name: '',
				project_id: 'prj_shop',
				project_name: 'shop',
				source_type: 'github',
				branch: 'main',
				release_number: 45 - i,
				status: i % 9 === 0 ? 'failed' : 'inactive',
				status_label: i % 9 === 0 ? 'Failed' : 'Previous',
				trigger: i % 3 === 0 ? 'manual' : 'push',
				commit_hash: `${(1000000 + i).toString(16)}`,
				commit_message: `chore: paginated deploy #${i}`,
				started_at: isoAgo(120 + i * 25),
				finished_at: isoAgo(118 + i * 25),
				rollback_eligible: i <= 3
			})
		}
		for (let i = 1; i <= 57; i++) {
			state.domains.push({
				app_id: 'app_web',
				app_name: 'web',
				project_id: 'prj_shop',
				project_name: 'shop',
				domain: `sub-${i}.shop.example.com`,
				role: 'alias',
				live: true,
				dns_verified: i % 5 !== 0,
				certificate: {
					status: i % 5 === 0 ? 'waiting_dns' : 'active',
					expires_at: isoAgo(-60 * 24 * 60),
					expiring_soon: false
				}
			})
		}
		for (let i = 4; i <= 130; i++) {
			state.audit_logs.push(
				activity(i, 'deploy', 'upload', `Paginated entry ${i}`, 10 * i)
			)
		}
		for (let i = 1; i <= 43; i++) {
			state.sessions.push({
				id: `sess_p_${i}`,
				user_agent: LINUX,
				ip: `198.51.100.${i}`,
				last_seen_at: isoAgo(5 * i),
				created_at: isoAgo(60 * i),
				expires_at: isoAgo(-60 * 24),
				current: false
			})
		}
		for (let i = 1; i <= 53; i++) {
			state.volumes.push({
				id: `vol_p_${i}`,
				name: `data-vol-${i}`,
				description: '',
				size_bytes: 10_000_000 * i,
				created_at: isoAgo(120 * i)
			})
		}
		for (let i = 2; i <= 40; i++) {
			state.backup_runs['db_shop'].push(
				mockBackup(
					i,
					new Date(Date.now() - i * 86_400_000),
					i % 10 === 0 ? 0 : 18_000_000 + i * 100_000
				)
			)
		}
		for (let i = 2; i <= 40; i++) {
			state.job_runs['job_cleanup'].push({
				id: `jrun_${i}`,
				job_id: 'job_cleanup',
				status: i % 7 === 0 ? 'failed' : 'succeeded',
				trigger: 'schedule',
				output: `Run #${i} completed.`,
				started_at: isoAgo(60 * 24 * i),
				finished_at: isoAgo(60 * 24 * i - 1)
			})
		}
	}

	if (scenario.startsWith('canvas')) canvasData(state)
	nameWebsites(state)
	for (const d of state.deployments) d.steps ??= stepsFor(d)
	// The server lists the newest version first.
	state.deployments.sort((a, b) => b.started_at.localeCompare(a.started_at))
	return state
}

// The server's rule (store.displayNameSQL): a project's only website has the project's name.
export function nameWebsites(state: MockState): void {
	const websites = (id: string) =>
		state.apps.filter(
			(a) => a.summary.project_id === id && !a.summary.internal_only
		).length
	const nameOf = (a: MockAppRecord) => {
		const s = a.summary
		if (s.internal_only || s.project_id === 'prj_default') return s.name
		return websites(s.project_id) === 1
			? s.project_name
			: `${s.name} in ${s.project_name}`
	}
	for (const a of state.apps) a.summary.display_name = nameOf(a)
	for (const d of state.deployments) {
		const app = state.apps.find((a) => a.summary.id === d.app_id)
		d.display_name = app ? nameOf(app) : d.app_name
	}
}

// Spreads a version's time over its steps, the way the server stores them.
export function stepsFor(d: MockDeploymentRecord): DeploymentStep[] {
	const keys =
		d.trigger === 'rollback' || d.trigger === 'copy'
			? ['test', 'live', 'tidy']
			: d.source_type === 'image'
				? ['code', 'test', 'live', 'tidy']
				: ['code', 'build', 'prepare', 'test', 'live', 'tidy']
	const at = ['queued', 'building', 'starting', 'probing', 'switching']
	const reached: Record<string, string> = {
		building: 'build',
		starting: keys.includes('prepare') ? 'prepare' : 'test',
		probing: 'test',
		switching: 'live',
		failed: keys.includes('prepare') ? 'prepare' : 'test',
		cancelled: 'build'
	}
	const ended = !at.includes(d.status)
	const online = ended && d.status !== 'failed' && d.status !== 'cancelled'
	const stop =
		d.status === 'queued'
			? -1
			: online
				? keys.length
				: Math.max(0, keys.indexOf(reached[d.status] ?? ''))
	const start = Date.parse(d.started_at)
	const total = Math.max(
		6000,
		(d.finished_at ? Date.parse(d.finished_at) : start + 60_000) - start
	)
	const moment = (i: number) =>
		new Date(start + (total * i) / keys.length).toISOString()
	return keys.map((key, i) => {
		if (i < stop)
			return {
				key,
				state: 'done',
				started_at: moment(i),
				ended_at: moment(i + 1)
			}
		if (i === stop)
			return {
				key,
				state: ended ? 'stopped' : 'running',
				started_at: moment(i),
				...(key === 'test' && { try: 1, tries: 10 })
			}
		return { key, state: ended ? 'not_reached' : 'waiting' }
	})
}

export function buildAppEnvMetadata(
	state: MockState,
	app: MockAppRecord
): EnvVarMetadataExtended[] {
	const ownKeys = new Set(app.env.map((e) => e.key))
	const rows: EnvVarMetadataExtended[] = app.env.map((e) => ({
		key: e.key,
		runtime: e.runtime,
		build_time: e.build_time,
		source: e.source ?? 'app',
		source_name: e.source_name,
		reference: e.reference
	}))
	const projEnv = state.project_env[app.summary.project_id]
	if (projEnv) {
		for (const pv of projEnv.vars) {
			rows.push({
				key: pv.key,
				runtime: pv.runtime,
				build_time: pv.build_time,
				source: 'project',
				source_name: app.summary.project_name,
				overridden: ownKeys.has(pv.key)
			})
		}
	}
	return rows
}
