import { test, expect, type Page } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { databaseDefaults, settleTransitions, waitForAPI } from './helpers'

const APP_ID = 'app_umimaclean'
const DB_ID = 'db_pgmain'
const VOL_ID = 'vol_tiles'
const SERVER_SHA = 'a'.repeat(64)

async function login(page: Page) {
	await page.goto('/login')
	await page.fill('#admin-password', 'correct-password-123')
	const projects = waitForAPI(page, '/api/projects')
	await page.click('button[type="submit"]')
	await expect(page).toHaveURL(/\/$/)
	await projects
}

async function axeLightAndDark(page: Page, label: string) {
	for (const dark of [false, true]) {
		await page.evaluate(
			(d) => document.documentElement.classList.toggle('dark', d),
			dark
		)
		await settleTransitions(page)
		const { violations } = await new AxeBuilder({ page })
			.withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
			.analyze()
		expect(violations, `${label} (${dark ? 'dark' : 'light'})`).toEqual([])
	}
	await page.evaluate(() => document.documentElement.classList.remove('dark'))
}

function mockSystemInfo(page: Page) {
	return page.route('**/api/system', (route) =>
		route.fulfill({
			status: 200,
			contentType: 'application/json',
			body: JSON.stringify({
				version: 'v0.16.0-test',
				commit: 'abc1234',
				schema_version: 13,
				podman_version: '5.4.2',
				traefik_status: 'active',
				host_uptime_sec: 3600,
				cpu_cores: 2,
				load_1m: '0.1',
				load_5m: '0.1',
				load_15m: '0.1',
				mem_total_bytes: 2 * 1024 * 1024 * 1024,
				mem_available_bytes: 1024 * 1024 * 1024,
				swap_total_bytes: 0,
				swap_used_bytes: 0,
				pending_security_updates: 0,
				reboot_required: false,
				disk: {
					total_bytes: 20 * 1024 * 1024 * 1024,
					used_bytes: 4 * 1024 * 1024 * 1024,
					avail_bytes: 16 * 1024 * 1024 * 1024,
					used_percent: 20,
					categories: []
				}
			})
		})
	)
}

function mockApp(page: Page, activeReleaseId: string | null) {
	return page.route(`**/api/apps/${APP_ID}`, (route) =>
		route.fulfill({
			status: 200,
			contentType: 'application/json',
			body: JSON.stringify({
				id: APP_ID,
				name: 'umimaclean',
				display_name: 'umimaclean',
				project_id: 'prj_default',
				project_name: 'Default',
				project_color: 'indigo',
				picture: '',
				description: '',
				desired_state: 'running',
				source_type: 'github',
				repo_full_name: 'r3p-dev/umimaclean',
				branch: 'main',
				containerfile_path: 'Containerfile',
				build_context: '.',
				port: 3333,
				health_type: 'http',
				health_path: '/health/live',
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
				internal_only: false,
				command: '',
				active_release_id: activeReleaseId,
				volume_count: 1,
				primary_domain: 'umimaclean.dermaga.test',
				env: [
					{
						key: 'DB_HOST',
						runtime: true,
						build_time: false,
						reference: {
							target_kind: 'database',
							target_id: DB_ID,
							target_name: 'pgmain',
							field: 'host'
						}
					}
				],
				deployments: [],
				runtime: activeReleaseId
					? { state: 'running', uptime_sec: 120, restart_count: 0 }
					: undefined
			})
		})
	)
}

test.describe('M17 umimaclean screens', () => {
	test('jobs tab: Manual option, SIGTERM/10s hint, no Notify me, skipped reason, Run now', async ({
		page
	}) => {
		await mockApp(page, 'dep_r1')
		await page.route(`**/api/apps/${APP_ID}/jobs`, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					server_time_zone: 'Etc/UTC',
					jobs: [
						{
							id: 'job_pay',
							app_id: APP_ID,
							name: 'payments-remind',
							command: 'node ace payments:remind',
							schedule: '*:0/15',
							time_limit_sec: 300,
							last_run: {
								id: 'run_1',
								job_id: 'job_pay',
								trigger: 'schedule',
								status: 'skipped',
								started_at: '2026-12-22T08:45:00Z',
								finished_at: '2026-12-22T08:45:00Z',
								output: "the app's live container is not running"
							},
							created_at: '2026-12-22T08:00:00Z',
							updated_at: '2026-12-22T08:00:00Z'
						}
					]
				})
			})
		)
		await page.route('**/api/jobs/job_pay/run', (route) =>
			route.fulfill({
				status: 202,
				contentType: 'application/json',
				body: JSON.stringify({
					id: 'run_2',
					job_id: 'job_pay',
					trigger: 'manual',
					status: 'running',
					started_at: '2026-12-22T09:00:00Z',
					output: ''
				})
			})
		)
		await page.route('**/api/jobs/job_pay/runs*', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					runs: [
						{
							id: 'run_2',
							job_id: 'job_pay',
							trigger: 'manual',
							status: 'succeeded',
							started_at: '2026-12-22T09:00:00Z',
							finished_at: '2026-12-22T09:00:01Z',
							exit_code: 0,
							output: 'ok masked'
						},
						{
							id: 'run_1',
							job_id: 'job_pay',
							trigger: 'schedule',
							status: 'skipped',
							started_at: '2026-12-22T08:45:00Z',
							finished_at: '2026-12-22T08:45:00Z',
							output: "the app's live container is not running"
						}
					],
					total: 2,
					limit: 25,
					offset: 0
				})
			})
		)

		await login(page)
		await page.goto(`/apps/${APP_ID}/jobs`)
		await expect(
			page
				.getByRole('navigation', { name: 'App', exact: true })
				.getByRole('link', { name: 'Schedule', exact: true })
		).toHaveAttribute('aria-current', 'page')
		const history = page.getByRole('table').nth(1)
		await expect(history.getByText('Skipped')).toBeVisible()
		await history.getByRole('button', { name: /^See why/ }).click()
		await expect(
			page.getByText("the app's live container is not running")
		).toBeVisible()
		await page.keyboard.press('Escape')

		await page.getByRole('button', { name: 'Add task' }).click()
		await expect(
			page.getByRole('button', { name: 'Only by hand' })
		).toBeVisible()
		// The time zone of the server (UTC here) stands at the field.
		await expect(page.getByText(/The server's time, UTC\./)).toBeVisible()
		await page.getByRole('dialog').getByText('More options').click()
		await expect(page.getByText(/gets 10 seconds to finish/)).toBeVisible()
		await expect(page.getByText(/setsid/)).toBeVisible()
		await expect(page.getByText(/notify me/i)).toHaveCount(0)
		await axeLightAndDark(page, 'jobs tab')
	})

	test('volumes tab: read-only badge, no-live-release hint, cannot cancel while unpacking, server SHA-256', async ({
		page
	}) => {
		await mockSystemInfo(page)
		await mockApp(page, null)
		await page.route(`**/api/apps/${APP_ID}/volumes`, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					volumes: [
						{
							id: 'av_1',
							app_id: APP_ID,
							volume_id: VOL_ID,
							volume_name: 'umimaclean-tiles',
							mount_path: '/app/public/tiles',
							read_only: true,
							size_bytes: 76 * 1024 * 1024,
							created_at: '2026-12-22T08:00:00Z'
						}
					]
				})
			})
		)
		await page.route(/\/api\/volumes(\?.*)?$/, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ volumes: [] })
			})
		)

		// Active upload in processing state -> must say "Unpacking, can't be cancelled"
		let uploadStatus = 'processing'
		await page.route('**/api/uploads?*', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					upload: {
						id: 'upl_1',
						target_kind: 'volume',
						target_id: VOL_ID,
						file_name: 'tiles.tar.gz',
						file_size: 70943485,
						file_mtime: '2026-12-22T08:00:00Z',
						received: 70943485,
						status: uploadStatus,
						sha256: uploadStatus === 'done' ? SERVER_SHA : '',
						format: 'tar.gz',
						keep: false,
						restart: false,
						resumed: false,
						part_max_bytes: 10485760,
						updated_at: '2026-12-22T08:00:00Z'
					}
				})
			})
		)
		await page.route('**/api/uploads/upl_1', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					id: 'upl_1',
					target_kind: 'volume',
					target_id: VOL_ID,
					file_name: 'tiles.tar.gz',
					file_size: 70943485,
					file_mtime: '2026-12-22T08:00:00Z',
					received: 70943485,
					status: uploadStatus,
					sha256: uploadStatus === 'done' ? SERVER_SHA : '',
					format: 'tar.gz',
					keep: false,
					restart: false,
					resumed: false,
					part_max_bytes: 10485760,
					updated_at: '2026-12-22T08:00:00Z'
				})
			})
		)

		await login(page)
		await page.goto(`/apps/${APP_ID}/volumes`)
		await expect(page.getByText('The app only reads here:')).toBeVisible()
		await page
			.getByRole('button', { name: 'Add files to umimaclean-tiles' })
			.click()
		await expect(page.getByText(/ free$/).first()).toBeAttached()
		await expect(
			page.getByText('Put umimaclean online to use the files.')
		).toBeVisible()
		await expect(page.getByText('This part cannot be stopped.')).toBeVisible()
		await expect(
			page.getByRole('dialog').getByRole('button', { name: /cancel|pause/i })
		).toHaveCount(0)
		await axeLightAndDark(page, 'volumes tab unpacking')

		// Next poll returns done with server SHA-256
		uploadStatus = 'done'
		await expect(page.getByText('Upload finished.')).toBeVisible({
			timeout: 5000
		})
		await page.getByText('Technical details').click()
		await expect(page.getByText(SERVER_SHA)).toBeVisible()
		await expect(
			page.getByText('Put umimaclean online to use it.')
		).toBeVisible()
	})

	test('database overview & volumes: internal address and restore history', async ({
		page
	}) => {
		await mockSystemInfo(page)
		await page.route(`**/api/databases/${DB_ID}`, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					...databaseDefaults,
					database: {
						id: DB_ID,
						name: 'pgmain',
						project_id: 'prj_default',
						project_name: 'Default',
						engine: 'postgres',
						version: '18',
						image_ref: 'registry.example.test/postgis/postgis:18-3.7',
						image_digest: 'sha256:' + 'd'.repeat(64),
						is_custom_image: true,
						desired_state: 'running',
						operation: '',
						last_error: '',
						runtime: { state: 'running', uptime_sec: 300, restart_count: 0 },
						created_at: '2026-12-22T08:00:00Z'
					},
					host: 'db-pgmain',
					port: 5432,
					internal_address: 'pgmain:5432',
					volume_id: 'vol_db',
					volume_name: 'db-pgmain-data',
					mount_path: '/var/lib/postgresql',
					size_bytes: 120 * 1024 * 1024,
					memory_limit: '512m',
					cpu_limit: '1.0',
					pids_limit: 256,
					env_keys: [],
					linked_apps: []
				})
			})
		)
		await page.route(`**/api/databases/${DB_ID}/restores`, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					restores: [
						{
							id: 'rst_1',
							file_name: 'osm-import.dump',
							file_size: 5041066,
							status: 'succeeded',
							output: '',
							pre_dump_bytes: 3453,
							started_at: '2026-12-22T08:12:55Z',
							finished_at: '2026-12-22T08:12:56Z'
						}
					],
					pre_restore_dump: {
						bytes: 3453,
						created_at: '2026-12-22T08:12:56Z'
					}
				})
			})
		)
		await page.route('**/api/uploads?*', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ upload: null })
			})
		)

		await login(page)
		await page.goto(`/databases/${DB_ID}`)
		await expect(
			page.getByText('postgres://dermaga:••••@pgmain:5432/app')
		).toBeVisible()
		await axeLightAndDark(page, 'database overview')

		await page.goto(`/databases/${DB_ID}/volumes`)
		await expect(
			page.getByRole('heading', { name: 'Bring data in from a file' })
		).toBeVisible()
		await expect(
			page.getByRole('button', { name: 'Put the old data back' })
		).toBeVisible()
		await page.getByText('More options').click()
		await expect(
			page.getByRole('link', { name: 'Download the old data' })
		).toBeVisible()
		await expect(
			page.getByText('osm-import.dump').filter({ visible: true })
		).toHaveCount(1)
		await axeLightAndDark(page, 'database volumes restore')
	})

	test('variables insert reference and advanced command/network', async ({
		page
	}) => {
		await mockApp(page, 'dep_r1')
		await page.route(`**/api/apps/${APP_ID}/reference-options`, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					targets: [
						{
							target_kind: 'database',
							target_id: DB_ID,
							name: 'pgmain',
							port: 5432,
							fields: ['host', 'port', 'user', 'password', 'database', 'url']
						},
						{
							target_kind: 'app',
							target_id: 'app_osrm',
							name: 'osrm',
							port: 5000,
							fields: ['address', 'host', 'port']
						}
					]
				})
			})
		)

		await login(page)
		await page.goto(`/apps/${APP_ID}/variables`)
		await expect(
			page.getByRole('row').filter({ hasText: 'DB_HOST' })
		).toContainText('pgmain')
		await page.getByRole('button', { name: 'Add variable' }).click()
		await page
			.getByRole('button', { name: 'Use one from another part' })
			.click()
		await expect(page.getByRole('radio', { name: /of pgmain/ })).toHaveCount(6)
		await expect(page.getByRole('radio', { name: /of osrm/ })).toHaveCount(3)
		await axeLightAndDark(page, 'variables insert reference')

		await page.goto(`/apps/${APP_ID}/advanced`)
		await page.getByText('More options').click()
		await expect(page.locator('#set-start')).toBeVisible()
		await expect(
			page.getByRole('heading', { name: 'Who can open it?' })
		).toBeVisible()
		await page.getByRole('button', { name: /^Only this project/ }).click()
		await page.getByRole('button', { name: 'Save changes' }).click()
		const close = page.getByRole('dialog', {
			name: 'Close umimaclean for visitors?'
		})
		await expect(
			close.getByRole('button', { name: 'Save and restart' })
		).toBeDisabled()
	})

	test('upload retries and steps part size down from 10 MiB toward 1 MiB on failure', async ({
		page
	}) => {
		await mockSystemInfo(page)
		await mockApp(page, 'dep_r1')
		await page.route(`**/api/apps/${APP_ID}/volumes`, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					volumes: [
						{
							id: 'av_1',
							app_id: APP_ID,
							volume_id: VOL_ID,
							volume_name: 'umimaclean-tiles',
							mount_path: '/app/public/tiles',
							read_only: true,
							size_bytes: 0,
							created_at: '2026-12-22T08:00:00Z'
						}
					]
				})
			})
		)
		await page.route(/\/api\/volumes(\?.*)?$/, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ volumes: [] })
			})
		)
		await page.route('**/api/uploads?*', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ upload: null })
			})
		)
		const totalSize = 12 * 1024 * 1024
		await page.route('**/api/uploads', (route) =>
			route.fulfill({
				status: 201,
				contentType: 'application/json',
				body: JSON.stringify({
					id: 'upl_retry',
					target_kind: 'volume',
					target_id: VOL_ID,
					file_name: 'big.tar',
					file_size: totalSize,
					file_mtime: '2026-12-22T08:00:00Z',
					received: 0,
					status: 'receiving',
					format: 'tar',
					keep: false,
					restart: true,
					resumed: false,
					part_max_bytes: 10 * 1024 * 1024,
					updated_at: '2026-12-22T08:00:00Z'
				})
			})
		)
		const partSizes: number[] = []
		let received = 0
		await page.route('**/api/uploads/upl_retry/parts?*', (route) => {
			const body = route.request().postDataBuffer()
			const sz = body ? body.byteLength : 0
			partSizes.push(sz)
			if (partSizes.length === 1) {
				// Simulate proxy read timeout / 502 on the first 10 MiB part.
				return route.fulfill({
					status: 502,
					contentType: 'application/json',
					body: JSON.stringify({ error: 'bad gateway' })
				})
			}
			received += sz
			return route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ received })
			})
		})
		await page.route('**/api/uploads/upl_retry/complete', (route) =>
			route.fulfill({
				status: 202,
				contentType: 'application/json',
				body: JSON.stringify({
					id: 'upl_retry',
					target_kind: 'volume',
					target_id: VOL_ID,
					file_name: 'big.tar',
					file_size: totalSize,
					file_mtime: '2026-12-22T08:00:00Z',
					received: totalSize,
					status: 'done',
					sha256: SERVER_SHA,
					format: 'tar',
					keep: false,
					restart: true,
					resumed: false,
					part_max_bytes: 10 * 1024 * 1024,
					updated_at: '2026-12-22T08:00:00Z'
				})
			})
		)
		await page.route('**/api/uploads/upl_retry', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					id: 'upl_retry',
					target_kind: 'volume',
					target_id: VOL_ID,
					file_name: 'big.tar',
					file_size: totalSize,
					file_mtime: '2026-12-22T08:00:00Z',
					received: totalSize,
					status: 'done',
					sha256: SERVER_SHA,
					format: 'tar',
					keep: false,
					restart: true,
					resumed: false,
					part_max_bytes: 10 * 1024 * 1024,
					updated_at: '2026-12-22T08:00:00Z'
				})
			})
		)

		await login(page)
		await page.goto(`/apps/${APP_ID}/volumes`)
		await page
			.getByRole('button', { name: 'Add files to umimaclean-tiles' })
			.click()
		await page.getByLabel('File to add').setInputFiles({
			name: 'big.tar',
			mimeType: 'application/x-tar',
			buffer: Buffer.alloc(totalSize, 1)
		})
		await page.getByRole('button', { name: 'Start upload' }).click()
		await expect(page.getByText('Upload finished.')).toBeVisible({
			timeout: 10000
		})
		await page.getByText('Technical details').click()
		await expect(page.getByText(SERVER_SHA)).toBeVisible()
		expect(partSizes[0]).toBe(10 * 1024 * 1024)
		expect(partSizes[1]).toBe(5 * 1024 * 1024)
	})

	test('upload resumes from server received offset, not 0', async ({
		page
	}) => {
		await mockSystemInfo(page)
		await mockApp(page, 'dep_r1')
		await page.route(`**/api/apps/${APP_ID}/volumes`, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					volumes: [
						{
							id: 'av_1',
							app_id: APP_ID,
							volume_id: VOL_ID,
							volume_name: 'umimaclean-tiles',
							mount_path: '/app/public/tiles',
							read_only: true,
							size_bytes: 0,
							created_at: '2026-12-22T08:00:00Z'
						}
					]
				})
			})
		)
		await page.route(/\/api\/volumes(\?.*)?$/, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ volumes: [] })
			})
		)
		await page.route('**/api/uploads?*', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ upload: null })
			})
		)
		const totalSize = 6 * 1024 * 1024
		const startOffset = 4 * 1024 * 1024
		await page.route('**/api/uploads', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					id: 'upl_resume',
					target_kind: 'volume',
					target_id: VOL_ID,
					file_name: 'resume.tar',
					file_size: totalSize,
					file_mtime: '2026-12-22T08:00:00Z',
					received: startOffset,
					status: 'receiving',
					format: 'tar',
					keep: false,
					restart: true,
					resumed: true,
					part_max_bytes: 10 * 1024 * 1024,
					updated_at: '2026-12-22T08:00:00Z'
				})
			})
		)
		const offsets: number[] = []
		await page.route('**/api/uploads/upl_resume/parts?*', (route) => {
			const url = new URL(route.request().url())
			const off = Number(url.searchParams.get('offset'))
			offsets.push(off)
			const body = route.request().postDataBuffer()
			return route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					received: off + (body ? body.byteLength : 0)
				})
			})
		})
		await page.route('**/api/uploads/upl_resume/complete', (route) =>
			route.fulfill({
				status: 202,
				contentType: 'application/json',
				body: JSON.stringify({
					id: 'upl_resume',
					target_kind: 'volume',
					target_id: VOL_ID,
					file_name: 'resume.tar',
					file_size: totalSize,
					file_mtime: '2026-12-22T08:00:00Z',
					received: totalSize,
					status: 'done',
					sha256: SERVER_SHA,
					format: 'tar',
					keep: false,
					restart: true,
					resumed: true,
					part_max_bytes: 10 * 1024 * 1024,
					updated_at: '2026-12-22T08:00:00Z'
				})
			})
		)
		await page.route('**/api/uploads/upl_resume', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					id: 'upl_resume',
					target_kind: 'volume',
					target_id: VOL_ID,
					file_name: 'resume.tar',
					file_size: totalSize,
					file_mtime: '2026-12-22T08:00:00Z',
					received: totalSize,
					status: 'done',
					sha256: SERVER_SHA,
					format: 'tar',
					keep: false,
					restart: true,
					resumed: true,
					part_max_bytes: 10 * 1024 * 1024,
					updated_at: '2026-12-22T08:00:00Z'
				})
			})
		)

		await login(page)
		await page.goto(`/apps/${APP_ID}/volumes`)
		await page
			.getByRole('button', { name: 'Add files to umimaclean-tiles' })
			.click()
		await page.getByLabel('File to add').setInputFiles({
			name: 'resume.tar',
			mimeType: 'application/x-tar',
			buffer: Buffer.alloc(totalSize, 2)
		})
		await page.getByRole('button', { name: 'Start upload' }).click()
		await expect(page.getByText('Upload finished.')).toBeVisible({
			timeout: 10000
		})
		await page.getByText('Technical details').click()
		await expect(page.getByText(SERVER_SHA)).toBeVisible()
		expect(offsets).toEqual([startOffset])
	})

	test('upload shows SHA-256 mismatch reply immediately as an error', async ({
		page
	}) => {
		await mockSystemInfo(page)
		await mockApp(page, 'dep_r1')
		await page.route(`**/api/apps/${APP_ID}/volumes`, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					volumes: [
						{
							id: 'av_1',
							app_id: APP_ID,
							volume_id: VOL_ID,
							volume_name: 'umimaclean-tiles',
							mount_path: '/app/public/tiles',
							read_only: true,
							size_bytes: 0,
							created_at: '2026-12-22T08:00:00Z'
						}
					]
				})
			})
		)
		await page.route(/\/api\/volumes(\?.*)?$/, (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ volumes: [] })
			})
		)
		await page.route('**/api/uploads?*', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ upload: null })
			})
		)
		await page.route('**/api/uploads', (route) =>
			route.fulfill({
				status: 201,
				contentType: 'application/json',
				body: JSON.stringify({
					id: 'upl_sha',
					target_kind: 'volume',
					target_id: VOL_ID,
					file_name: 'bad.tar',
					file_size: 1024,
					file_mtime: '2026-12-22T08:00:00Z',
					received: 0,
					status: 'receiving',
					format: 'tar',
					keep: false,
					restart: true,
					resumed: false,
					part_max_bytes: 10 * 1024 * 1024,
					updated_at: '2026-12-22T08:00:00Z'
				})
			})
		)
		let attempts = 0
		await page.route('**/api/uploads/upl_sha/parts?*', (route) => {
			attempts++
			return route.fulfill({
				status: 400,
				contentType: 'application/json',
				body: JSON.stringify({
					error: "the part's SHA-256 does not match; send it again"
				})
			})
		})

		await login(page)
		await page.goto(`/apps/${APP_ID}/volumes`)
		await page
			.getByRole('button', { name: 'Add files to umimaclean-tiles' })
			.click()
		await page.getByLabel('File to add').setInputFiles({
			name: 'bad.tar',
			mimeType: 'application/x-tar',
			buffer: Buffer.alloc(1024, 3)
		})
		await page.getByRole('button', { name: 'Start upload' }).click()
		await expect(
			page.getByRole('alert').getByText(/SHA-256 does not match/)
		).toBeVisible({ timeout: 5000 })
		expect(attempts).toBe(1)
	})
})
