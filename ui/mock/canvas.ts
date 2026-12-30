import { LINUX, mockBackup, PHONE } from './data.js'
import type {
	MockAppRecord,
	MockDeploymentRecord,
	MockState,
	StoredSecretVar
} from './data.js'
import type {
	AppRuntimeInfo,
	AuditLogEntry,
	DiskCategoryInfo,
	EnvExampleResponse,
	GitHubIgnoredPushInfo,
	UpdateStatusResponse
} from './types.js'

// Written apart: check-policy takes a full image name for an image that the project pulls.
const HUB = 'docker.io'

// The example data of the canvas boards, on the canvas's own day.
const at = (day: number, hour: number, minute: number) =>
	new Date(2026, 11, day, hour, minute)
const iso = (day: number, hour: number, minute: number) =>
	at(day, hour, minute).toISOString()
export const canvasNow = at(23, 16, 5).getTime()

const RUNNING: AppRuntimeInfo = {
	state: 'running',
	uptime_sec: 86_000,
	restart_count: 0,
	gave_up: false,
	crashes: 0,
	crash_window_sec: 0
}

export function canvasData(state: MockState): void {
	state.server_ip = '203.0.113.24'
	state.repositories = [
		['shop', 2],
		['shop-docs', 21 * 1440],
		['blog', 5 * 1440]
	]
	const [web, search] = state.apps
	const [shop, gallery, def] = state.projects
	const blog = { ...shop, id: 'prj_blog' }
	const day = (n: number) => iso(n, 16, 5)
	Object.assign(shop, {
		description: 'Online store',
		color: 'indigo',
		updated_at: day(1)
	})
	Object.assign(blog, {
		name: 'blog',
		description: 'Company blog',
		color: 'teal',
		app_count: 1,
		database_count: 0,
		running_count: 1,
		created_at: day(1),
		updated_at: day(1)
	})
	Object.assign(gallery, {
		description: 'Photo albums',
		color: 'orange',
		app_count: 2,
		running_count: 1,
		updated_at: day(1)
	})
	def.description = ''
	state.projects = [shop, blog, gallery, def]
	if (state.scenario === 'canvas-empty')
		state.projects.unshift({
			...blog,
			id: 'prj_new',
			name: 'new-site',
			description: '',
			app_count: 0,
			running_count: 0,
			created_at: new Date(canvasNow).toISOString()
		})

	const app = (
		id: string,
		name: string,
		project: typeof shop,
		over: Partial<MockAppRecord['summary']>
	): MockAppRecord => ({
		...web,
		env: [],
		linked_database_ids: [],
		linked_app_ids: [],
		volume_ids: [],
		active_release_id: `dep_${id}`,
		summary: {
			...web.summary,
			id: `app_${id}`,
			name,
			project_id: project.id,
			project_name: project.name,
			project_color: project.color,
			picture: '',
			repo_full_name: `acme/${project.name}`,
			volume_count: 0,
			runtime: RUNNING,
			created_at: day(1),
			...over
		}
	})
	const site = app('site', 'site', blog, { primary_domain: 'blog.example.com' })
	const galleryWeb = app('gallery', 'web', gallery, {
		primary_domain: 'gallery.example.com',
		runtime: {
			...RUNNING,
			state: 'crash_loop',
			uptime_sec: 0,
			gave_up: false,
			crashes: 3,
			crash_window_sec: 600
		}
	})
	const resizer = app('resizer', 'resizer', gallery, {
		primary_domain: '',
		internal_only: true
	})
	for (const a of [web, search]) a.summary.project_color = 'indigo'
	web.summary.created_at = search.summary.created_at = day(1)
	search.summary.image_ref =
		'docker.io/getmeili/meilisearch:v1.15@sha256:abababababababababababababababababababababababababababababababab'
	state.apps = [web, search, site, galleryWeb, resizer]

	const version = (
		a: MockAppRecord,
		n: number,
		message: string,
		started: string,
		over: Partial<MockDeploymentRecord> = {}
	): MockDeploymentRecord => ({
		id: `dep_${a.summary.id.slice(4)}_${n}`,
		app_id: a.summary.id,
		app_name: a.summary.name,
		display_name: '',
		project_id: a.summary.project_id,
		project_name: a.summary.project_name,
		source_type: a.summary.source_type,
		branch: 'main',
		release_number: n,
		status: 'active',
		status_label: 'Live',
		trigger: 'push',
		triggered_by: 'acme-dev',
		commit_hash: 'a3f9c21',
		commit_message: message,
		started_at: started,
		finished_at: started,
		rollback_eligible: true,
		...over
	})
	const live = { status: 'active', status_label: 'Live' }
	state.deployments = [
		...webVersions((...a) => version(web, ...a)),
		version(site, 12, 'Write about the mountains', day(21)),
		version(search, 3, '', day(20), { trigger: 'manual' }),
		version(galleryWeb, 9, 'New album page', day(18)),
		version(resizer, 4, 'Sharper thumbnails', day(17))
	]
	const uploads = state.volumes.find((v) => v.id === 'vol_uploads')!
	Object.assign(uploads, {
		name: 'uploads',
		mount_path: '/app/storage/uploads',
		size_bytes: 3_400_000_000
	})
	state.volumes.push({
		id: 'vol_assets',
		name: 'assets',
		app_id: 'app_web',
		app_name: 'web',
		mount_path: '/app/public/assets',
		description: 'Images and videos',
		size_bytes: 640_000_000,
		created_at: iso(12, 9, 0)
	})
	web.volume_ids.push('vol_assets')
	if (state.scenario === 'canvas-new') {
		uploads.size_bytes = 0
		state.deployments = state.deployments.filter((d) => d.app_id !== 'app_web')
		web.active_release_id = web.summary.live_release_number = undefined
		web.summary.runtime = undefined
	}
	for (const a of state.apps) {
		const own = state.deployments.filter((d) => d.app_id === a.summary.id)
		const online = own.find((d) => d.status === 'active')
		if (!online) continue
		a.summary.last_deployment = own[0]
		a.summary.live_release_number = online.release_number
		a.active_release_id = online.id
	}

	const ends = new Date(canvasNow + 9.2 * 86_400_000).toISOString()
	state.domains = state.domains
		.filter((d) => d.app_id === 'app_web')
		.concat(
			[site, galleryWeb].map((a) => ({
				app_id: a.summary.id,
				app_name: a.summary.name,
				project_id: a.summary.project_id,
				project_name: a.summary.project_name,
				domain: a.summary.primary_domain,
				role: 'primary',
				live: true,
				dns_verified: a !== galleryWeb,
				certificate: {
					status: 'active',
					expires_at:
						a === galleryWeb ? ends : new Date(2027, 0, 30).toISOString(),
					expiring_soon: a === galleryWeb
				}
			}))
		)

	const note = (
		id: string,
		event: string,
		severity: string,
		title: string,
		detail: string,
		href: string,
		created_at: string
	) => ({ id, event, severity, title, detail, href, read: false, created_at })
	state.notifications = [
		note(
			'n1',
			'app_crash',
			'error',
			'gallery stopped working',
			'It crashed 3 times.',
			'/apps/app_gallery/logs',
			iso(23, 11, 0)
		),
		note(
			'n2',
			'dns_problem',
			'warning',
			'gallery.example.com needs attention',
			'Its address does not point here.',
			'/apps/app_gallery/domains',
			iso(22, 15, 0)
		),
		note(
			'n3',
			'update_available',
			'info',
			'dermaga 0.17.0 is ready',
			'See what is new.',
			'/settings/updates',
			iso(21, 15, 0)
		)
	]
	appPages(state, web, search)
	serverPages(state)
	if (state.scenario === 'canvas-github') state.github_connected = false
	if (state.scenario === 'canvas-list') deploymentList(state, version)

	// The board adds apps whose names it already shows elsewhere, so here they are still free.
	if (state.scenario === 'canvas-add')
		state.apps = state.apps.filter(
			(a) => !['web', 'search'].includes(a.summary.name)
		)
	if (state.scenario === 'canvas-empty') state.databases = []
}

export const canvasExample: EnvExampleResponse = {
	found: true,
	path: '.env.example',
	entries: [
		['NODE_ENV', 'production'],
		['PORT', '3000'],
		['APP_URL', 'https://shop.example.com'],
		['LOG_LEVEL', 'info'],
		['TZ', 'Asia/Jakarta'],
		['CURRENCY', 'EUR'],
		['CACHE_VIEWS', 'true'],
		['MAIL_FROM', ''],
		['SENTRY_DSN', '']
	].map(([key, value]) => ({ key, value, already_set: false })),
	skipped: [],
	invalid: []
}

const LOG = (day: number, text: string) =>
	text
		.trim()
		.split('\n')
		.map((l) => {
			const [h, m, s] = l.slice(0, 8).split(':').map(Number)
			const stamp = new Date(2026, 11, day, h, m, s).toISOString()
			return `${stamp.slice(0, 19)}Z ${l.slice(9)}`
		})
		.join('\n')

type MakeVersion = (
	n: number,
	message: string,
	started: string,
	over?: Partial<MockDeploymentRecord>
) => MockDeploymentRecord

function webVersions(make: MakeVersion): MockDeploymentRecord[] {
	const t = (day: number, h: number, m: number, s: number) =>
		new Date(2026, 11, day, h, m, s).toISOString()
	const old = (
		n: number,
		message: string,
		started: string,
		commit_hash: string,
		over: Partial<MockDeploymentRecord> = {}
	) =>
		make(n, message, started, {
			status: 'inactive',
			status_label: 'Previous',
			commit_hash,
			...over
		})
	const admin = { trigger: 'manual', triggered_by: 'admin' }
	return [
		make(48, 'Add checkout page', iso(23, 16, 2), {
			status: 'probing',
			status_label: 'Checking health',
			finished_at: undefined,
			rollback_eligible: false,
			steps: [
				{
					key: 'code',
					state: 'done',
					started_at: t(23, 16, 2, 11),
					ended_at: t(23, 16, 2, 12)
				},
				{
					key: 'build',
					state: 'done',
					started_at: t(23, 16, 2, 12),
					ended_at: t(23, 16, 3, 4)
				},
				{
					key: 'test',
					state: 'running',
					started_at: t(23, 16, 3, 4),
					try: 2,
					tries: 10
				},
				{ key: 'live', state: 'waiting' },
				{ key: 'tidy', state: 'waiting' }
			],
			build_logs: LOG(
				23,
				`
16:02:11 ==> Fetching acme/shop@a3f9c21
16:02:12 ==> ✓ Fetched in 1.2 s
16:02:12 ==> Building with Containerfile (at most 2g of memory and 2 processors)
16:02:13 STEP 1/12: FROM ${HUB}/library/node:24-alpine
16:02:13 STEP 2/12: WORKDIR /app
16:02:14 STEP 4/12: RUN corepack enable && pnpm install --frozen-lockfile
16:02:29 Packages: +412 · resolved 412, reused 398, downloaded 14
16:02:41 STEP 6/12: RUN pnpm build
16:02:58 vite v7.2 building for production… 1,284 modules transformed
16:03:03 ==> ✓ Image built in 52 s: localhost/dermaga/web:r48
16:03:03 ==> Starting release r48
16:03:05 ==> Health check GET /healthz · attempt 1 of 10 · answered 503
`
			)
		}),
		make(47, 'Faster product pages', iso(22, 16, 42), {
			commit_hash: 'e2d71f0'
		}),
		make(46, 'Move to Node 24', iso(22, 16, 31), {
			status: 'failed',
			status_label: 'Failed',
			commit_hash: 'c09a3be',
			rollback_eligible: false,
			finished_at: t(22, 16, 31, 56),
			error_message: 'release command exited with code 1',
			steps: [
				{
					key: 'code',
					state: 'done',
					started_at: t(22, 16, 31, 2),
					ended_at: t(22, 16, 31, 3)
				},
				{
					key: 'build',
					state: 'done',
					started_at: t(22, 16, 31, 3),
					ended_at: t(22, 16, 31, 51)
				},
				{ key: 'prepare', state: 'stopped', started_at: t(22, 16, 31, 51) },
				{ key: 'test', state: 'not_reached' },
				{ key: 'live', state: 'not_reached' },
				{ key: 'tidy', state: 'not_reached' }
			],
			build_logs: LOG(
				22,
				`
16:31:02 ==> Fetching acme/shop@c09a3be
16:31:03 ==> ✓ Fetched in 1.1 s
16:31:51 ==> ✓ Image built in 48 s: localhost/dermaga/web:r46
16:31:51 ==> Running release command in web-release-46 (timeout 10m0s + up to 10s to stop, no volumes mounted)
16:31:54 [release] Upgrading migrations version from "1" to "2"
16:31:55 [release] migrating database/migrations/1734512_add_order_status
16:31:55 [release] error: column "status" of relation "orders" already exists
16:31:55 [release] FAILED database/migrations/1734512_add_order_status
16:31:55 [release] Migration aborted. Transaction rolled back
16:31:56 ==> Deployment failed: release command exited with code 1
`
			)
		}),
		old(45, 'Fix upload size limit', iso(12, 9, 15), '9b14e07', admin),
		old(44, 'Add Indonesian translations', iso(11, 20, 3), '7ad21c4'),
		old(43, 'Product filters', iso(11, 13, 30), '31be0f9', {
			trigger: 'rollback',
			triggered_by: 'admin'
		}),
		...Array.from({ length: 42 }, (_, i) =>
			old(
				42 - i,
				`Change ${42 - i}`,
				iso(10 - Math.floor(i / 5), 12, 59 - i),
				'4c1d9e0',
				{
					rollback_eligible: i === 0
				}
			)
		)
	]
}

// What the boards of one app show, on top of the lists above.
function appPages(
	state: MockState,
	web: MockAppRecord,
	search: MockAppRecord
): void {
	const own = (
		key: string,
		over: Partial<StoredSecretVar> = {}
	): StoredSecretVar => ({
		key,
		value: `example-${key.toLowerCase()}`,
		runtime: true,
		build_time: false,
		source: 'app',
		updated_at: iso(12, 9, 0),
		...over
	})
	const from = (key: string, part: 'db' | 'search', field: string) =>
		own(key, {
			source: 'reference',
			reference: {
				target_kind: part === 'db' ? 'database' : 'app',
				target_id: part === 'db' ? 'db_shop' : 'app_search',
				target_name: part,
				field
			}
		})
	web.env = [
		own('NODE_ENV'),
		own('APP_KEY'),
		own('SESSION_SECRET'),
		from('SEARCH_URL', 'search', 'address'),
		from('DB_PASSWORD', 'db', 'password'),
		from('DB_HOST', 'db', 'host'),
		from('DB_PORT', 'db', 'port'),
		from('DB_USER', 'db', 'user'),
		from('DB_NAME', 'db', 'database'),
		from('SEARCH_HOST', 'search', 'host'),
		from('SEARCH_PORT', 'search', 'port')
	]
	// The dialog of the board has two names more than the page behind it.
	const more = state.scenario === 'canvas-example'
	state.env_examples['app_web'] = [
		...['NODE_ENV', 'APP_KEY', 'SESSION_SECRET', 'SEARCH_URL', 'DB_HOST'].map(
			(key) => ({ key, value: '', already_set: true })
		),
		{ key: 'MAIL_FROM', value: 'hello@example.com', already_set: false },
		{ key: 'SENTRY_DSN', value: '', already_set: false },
		...(more
			? [
					{ key: 'LOG_LEVEL', value: 'info', already_set: false },
					{ key: 'CACHE_VIEWS', value: 'true', already_set: false }
				]
			: [])
	]
	Object.assign(web, {
		health_path: '/healthz',
		health_interval_sec: 10,
		health_timeout_sec: 100,
		health_consecutive: 1,
		health_try_timeout_sec: 3,
		build_context: '.',
		memory_limit: '512m',
		cpu_limit: '1.0',
		pids_limit: 256,
		read_only_root: true
	})
	web.summary.port = 3000
	web.internal_address = 'http://web:3000'
	if (web.summary.runtime)
		web.summary.runtime = {
			...RUNNING,
			cpu_percent: '3.00%',
			memory_usage: '212MB / 512MB'
		}
	Object.assign(search, {
		memory_limit: '2g',
		image_digest: `sha256:3f9c${'0'.repeat(56)}a41e`,
		command: 'meilisearch --db-path /meili_data/data.ms'
	})
	search.summary.image_digest = `sha256:3f9c${'0'.repeat(56)}a41e`
	search.summary.runtime = {
		...RUNNING,
		cpu_percent: '0.40%',
		memory_usage: '1.1GB / 2GB'
	}
	for (const d of state.domains.filter((x) => x.app_id === 'app_web'))
		d.certificate = {
			status: 'active',
			expires_at: new Date(2027, 1, 12, 12).toISOString(),
			expiring_soon: false
		}
	if (state.scenario === 'canvas-domains')
		state.domains.splice(
			2,
			0,
			{
				...state.domains[0],
				domain: 'api.shop.example.com',
				role: 'alias',
				dns_verified: false,
				certificate: { status: 'waiting_dns', expiring_soon: false }
			},
			{ ...state.domains[2], domain: 'docs.example.com', role: 'alias' }
		)
	state.backup_runs['db_shop'] = [412, 410, 0, 405]
		.concat(Array.from({ length: 10 }, () => 400))
		.map((mb, i) => mockBackup(i + 1, at(23 - i, 2, 0), mb * 1_000_000))
	state.backup_destinations[0].name = 'backups.example.com'
	state.restores = [
		{
			id: 'restore_1',
			file_name: 'shop-2026-12-02.sql.gz',
			file_size: 98_000_000,
			status: 'succeeded',
			output: '',
			pre_dump_bytes: 380_000_000,
			started_at: iso(2, 21, 14),
			finished_at: iso(2, 21, 15)
		}
	]
	state.deployments.unshift({
		...skippedPush(web, 'feature/cart', iso(23, 16, 4)),
		commit_message: 'Cart page'
	})
	const task = (
		id: string,
		name: string,
		command: string,
		schedule: string,
		next: string
	) => ({
		id,
		app_id: 'app_web',
		name,
		command,
		schedule,
		time_limit_sec: 600,
		next_run_at: next,
		created_at: iso(12, 9, 0),
		updated_at: iso(12, 9, 0)
	})
	const run = (job_id: string, start: string, sec = 2, manual = false) => ({
		id: `${job_id}_${start}`,
		job_id,
		trigger: manual ? 'manual' : 'schedule',
		status: 'succeeded',
		started_at: start,
		finished_at: new Date(new Date(start).getTime() + sec * 1000).toISOString(),
		exit_code: 0,
		output: 'Sent 3 reminders.'
	})
	state.jobs = [
		task(
			'job_reminders',
			'Send order reminders',
			'node ace orders:remind',
			'*:0/15',
			iso(23, 16, 15)
		),
		task(
			'job_images',
			'Tidy up old images',
			'node ace images:prune',
			'*-*-* 02:00:00',
			iso(24, 2, 0)
		)
	]
	const quarter = 15 * 60_000
	const newest = new Date(iso(23, 16, 0)).getTime()
	state.job_runs = {
		job_reminders: Array.from({ length: 96 }, (_, i) =>
			run(
				'job_reminders',
				new Date(newest - i * quarter).toISOString(),
				i === 2 ? 3 : 2,
				i === 2
			)
		),
		job_images: [run('job_images', iso(23, 2, 0))]
	}
	state.app_log = `
16:40:02 GET /api/products?page=3 200 41ms
16:40:05 POST /api/orders 201 88ms
16:40:09 WARN upload rejected: file larger than 25 MB (31.2 MB)
16:40:12 GET /api/checkout 200 612ms
16:40:20 GET /healthz 200 1ms
16:40:31 ERROR db: canceling statement due to statement timeout (5000 ms)
16:40:31     at query (src/db/orders.ts:88)
16:40:34 GET /api/orders?status=open 200 57ms
16:40:48 POST /api/auth/login 200 133ms
16:41:07 GET /api/stats/daily 200 22ms
16:41:15 gc: heap 142 MB → 96 MB
16:41:21 GET /healthz 200 1ms
16:41:30 GET /api/orders/918 200 12ms
`
		.trim()
		.split('\n')
		.map((l) => {
			const minutes = -new Date(canvasNow).getTimezoneOffset()
			const two = (n: number) => String(Math.floor(n)).padStart(2, '0')
			const zone = `${minutes < 0 ? '-' : '+'}${two(Math.abs(minutes) / 60)}${two(Math.abs(minutes) % 60)}`
			return `2026-12-23T${l.slice(0, 8)}${zone} vps app-web-r47[812]: ${l.slice(9)}`
		})
}

function skippedPush(
	a: MockAppRecord,
	branch: string,
	started: string
): MockDeploymentRecord {
	return {
		id: '',
		app_id: a.summary.id,
		app_name: a.summary.name,
		display_name: '',
		project_id: a.summary.project_id,
		project_name: a.summary.project_name,
		source_type: 'github',
		branch,
		release_number: 0,
		status: 'skipped',
		status_label: 'Skipped',
		trigger: 'push',
		triggered_by: 'acme-dev',
		commit_hash: '5b0c7d1',
		commit_message: '',
		error_message: `the app deploys from ${a.summary.branch}`,
		started_at: started,
		finished_at: started,
		rollback_eligible: false,
		steps: []
	}
}

// The list of every app shows other changes on the same days than the boards of Home and Projects.
function deploymentList(
	state: MockState,
	version: (
		a: MockAppRecord,
		n: number,
		message: string,
		started: string,
		over?: Partial<MockDeploymentRecord>
	) => MockDeploymentRecord
): void {
	const [web, search, site, galleryWeb, resizer] = state.apps
	Object.assign(resizer.summary, {
		id: 'app_worker',
		name: 'worker',
		runtime: galleryWeb.summary.runtime
	})
	const mine = state.deployments.filter((d) => d.app_id === web.summary.id)
	state.deployments = [
		...mine.filter((d) => d.release_number > 45),
		version(
			search,
			3,
			'Manual deploy (docker.io/getmeili/meilisearch:v1.15@sha256:abababababababababababababababababababababababababababababababab)',
			iso(23, 13, 20),
			{ trigger: 'manual', triggered_by: 'admin', commit_hash: '' }
		),
		version(resizer, 5, 'Retry the queue', iso(23, 11, 5), {
			commit_hash: '71c2aa9'
		}),
		version(site, 12, 'New project list', iso(21, 16, 5), {
			commit_hash: 'e81b0d4'
		}),
		{
			...skippedPush(site, 'dark', iso(21, 12, 31)),
			commit_message: 'Dark mode'
		},
		...Array.from({ length: 241 }, (_, i) =>
			version(site, 11, `Change ${241 - i}`, iso(20, 12, 0), {
				id: `dep_old_${i}`,
				status: 'inactive',
				status_label: 'Previous'
			})
		)
	]
}

export const canvasDatabaseLog = `06:00:01 LOG:  checkpoint starting: time
06:00:04 LOG:  checkpoint complete: wrote 412 buffers (2.5%); 0 WAL file(s) added
09:12:44 LOG:  connection received: host=10.89.1.12 port=40512
09:12:44 LOG:  connection authorized: user=shop database=shop
16:40:26 LOG:  duration: 5002.114 ms  statement: SELECT * FROM orders WHERE status = 'open' ORDER BY created_at
16:40:31 ERROR:  canceling statement due to statement timeout
16:40:31 STATEMENT:  SELECT * FROM orders WHERE status = $1 ORDER BY created_at
16:41:00 LOG:  autovacuum: VACUUM public.orders (index scans: 1)
16:45:00 LOG:  checkpoint starting: time`
	.split('\n')
	.map((l) => {
		const [h, m, s] = l.slice(0, 8).split(':').map(Number)
		const stamp = new Date(2026, 11, 23, h, m, s).toISOString()
		return `${stamp} ${stamp.slice(0, 10)} ${stamp.slice(11, 19)}.000 UTC [1] ${l.slice(9)}\n`
	})

export const canvasSpace: DiskCategoryInfo[] = [
	{ key: 'app_versions', label: 'App versions', size_bytes: 6_800_000_000 },
	{ key: 'system', label: 'System', size_bytes: 6_800_000_000 },
	{ key: 'files', label: 'Your files', size_bytes: 2_500_000_000 },
	{ key: 'leftovers', label: 'Build leftovers', size_bytes: 1_600_000_000 },
	{ key: 'logs', label: 'Logs', size_bytes: 300_000_000 }
]

export const canvasSkipped: GitHubIgnoredPushInfo = {
	description: 'Push to feature/dark-mode ignored.',
	created_at: iso(23, 13, 10),
	repo: 'acme/blog',
	branch: 'feature/dark-mode',
	follows: 'main'
}

export const canvasUpdate: Partial<UpdateStatusResponse> = {
	current: '0.16.0',
	checked_at: iso(21, 15, 0),
	available: {
		tag: 'v0.17.0',
		prerelease: false,
		published_at: iso(21, 12, 0),
		url: 'https://github.com/r3p-dev/dermaga/releases/tag/v0.17.0',
		notes: `### Added

- See why a new version did not go online
- Save an app first and put it online later
- Keep an app private when you add it
- Add files before an app starts for the first time
- Run a command before a new version goes live

### Changed

- Clearer messages when something is wrong`,
		upgrade_notes: ''
	},
	last_result: {
		outcome: 'updated',
		from: '0.15.0',
		to: '0.16.0',
		reason: '',
		database_restored: false,
		finished_at: iso(14, 21, 2)
	}
}

function serverPages(state: MockState): void {
	const log = (
		id: number,
		icon: string,
		title: string,
		note: string,
		where: string,
		created_at: string,
		who = 'you'
	): AuditLogEntry => ({
		id,
		event: 'example',
		icon,
		title,
		note,
		who,
		where,
		created_at
	})
	state.audit_logs = [
		log(
			8,
			'upload',
			'A new version of web started',
			'acme-dev pushed “Add checkout page”',
			'web in shop',
			iso(23, 16, 2),
			'github'
		),
		log(
			7,
			'pencil',
			'Changed the variable UPLOAD_MAX_MB',
			'You',
			'shop',
			iso(23, 15, 58)
		),
		log(
			6,
			'github',
			'A push was skipped',
			'acme-dev pushed to feature/cart, which web does not follow',
			'web in shop',
			iso(23, 13, 10),
			'github'
		),
		log(
			5,
			'lock',
			'The secure connection was renewed',
			'dermaga itself, for shop.example.com',
			'web in shop',
			iso(23, 12, 44),
			'dermaga'
		),
		log(
			4,
			'box',
			'search got a new version',
			'You chose Meilisearch 1.15',
			'search in shop',
			iso(23, 9, 30)
		),
		log(
			3,
			'download',
			'Downloaded a copy of the data',
			'You, 412 MB',
			'db in shop',
			iso(22, 16, 42)
		),
		log(
			2,
			'alert',
			'A new version of web failed',
			'acme-dev pushed “Move to Node 24”. The old version stayed online',
			'web in shop',
			iso(22, 16, 31),
			'github'
		),
		log(
			1,
			'server',
			'Removed old app versions',
			'dermaga itself. The server was 85% full',
			'Server',
			iso(11, 10, 17),
			'dermaga'
		)
	]
	const ends = new Date(canvasNow + 5 * 86_400_000).toISOString()
	state.sessions = [
		{
			id: 'sess_current',
			user_agent: LINUX,
			ip: '203.0.113.88',
			created_at: iso(23, 9, 0),
			last_seen_at: iso(23, 16, 5),
			expires_at: ends,
			current: true
		},
		{
			id: 'sess_phone',
			user_agent: PHONE,
			ip: '198.51.100.7',
			created_at: iso(13, 9, 0),
			last_seen_at: iso(23, 8, 12),
			expires_at: ends,
			current: false
		},
		{
			id: 'sess_windows',
			user_agent:
				'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/142.0 Safari/537.36',
			ip: '192.0.2.41',
			created_at: iso(9, 9, 0),
			last_seen_at: iso(20, 19, 40),
			expires_at: ends,
			current: false
		}
	]
	state.signin_blocks.blocked_today = 2
	state.signin_blocks.blocked = [
		{
			address: '45.155.205.12',
			tries: 12,
			until: iso(23, 17, 10),
			by_firewall: true
		},
		{
			address: '193.32.162.80',
			tries: 8,
			until: iso(23, 16, 42),
			by_firewall: false
		}
	]
	state.notification_settings.smtp.to = 'ops@example.com'
	const inChat = [
		'app_crash',
		'deploy_failed',
		'backup_failed',
		'deploy_succeeded'
	]
	for (const [event, to] of Object.entries(state.notification_settings.events))
		Object.assign(to, {
			email: event !== 'deploy_succeeded',
			webhook: inChat.includes(event)
		})
	Object.assign(state.defaults, {
		headers: [
			['Strict-Transport-Security', 'max-age=31536000; includeSubDomains'],
			['X-Content-Type-Options', 'nosniff'],
			['X-Frame-Options', 'SAMEORIGIN'],
			['Referrer-Policy', 'strict-origin-when-cross-origin'],
			['Server', '']
		].map(([name, value]) => ({ name, value })),
		rate_limit_average: 20,
		rate_limit_burst: 40,
		pids_limit: 256
	})
	state.doctor_checks = [
		'sockets',
		'firewall',
		'fail2ban',
		'security updates',
		'clock',
		'lingering',
		'database backups',
		'github',
		'disk',
		'memory'
	].map((name) => ({ name, status: 'ok', detail: '' }))
	state.doctor_checks.unshift(
		{
			name: 'domains dns',
			status: 'warn',
			detail: `DNS does not point to ${state.server_ip}: gallery.example.com`
		},
		{ name: 'totp', status: 'warn', detail: 'Two-step sign-in is off' }
	)
}
