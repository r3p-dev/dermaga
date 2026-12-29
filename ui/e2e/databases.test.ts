import { test, expect, type Page } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { settleTransitions, waitForAPI } from './helpers'
import type {
	AppDatabaseLink,
	DatabaseDetailResponse
} from '../src/lib/types/api'

const DB_ID = 'db_e2e'
const DIGEST = 'sha256:' + 'a'.repeat(64)
const NEW_DIGEST = 'sha256:' + 'b'.repeat(64)
const LINK_VARS = [
	'DATABASE_URL',
	'PGHOST',
	'PGPORT',
	'PGUSER',
	'PGPASSWORD',
	'PGDATABASE'
]
// The panel sends this policy on every answer of the public domain (PNL-2).
const CSP = { 'Content-Security-Policy': "frame-ancestors 'none'" }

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

function newDetail(): DatabaseDetailResponse {
	return {
		database: {
			id: DB_ID,
			name: 'main',
			project_id: 'prj_default',
			project_name: 'Default',
			engine: 'postgres',
			version: '18',
			image_ref: 'registry.example.test/library/postgres:18',
			image_digest: DIGEST,
			is_custom_image: false,
			desired_state: 'running',
			operation: '',
			last_error: '',
			runtime: {
				state: 'running',
				uptime_sec: 60,
				restart_count: 0,
				cpu_percent: '0.50%',
				memory_usage: '42MB / 512MB'
			},
			created_at: '2026-12-17T00:00:00Z'
		},
		host: 'db-main',
		port: 5432,
		volume_id: 'vol_e2e',
		volume_name: 'db-main-data',
		mount_path: '/var/lib/postgresql',
		size_bytes: 48 * 1024 * 1024,
		memory_limit: '512m',
		cpu_limit: '1.0',
		pids_limit: 256,
		env_keys: ['TZ'],
		linked_apps: []
	}
}

// A database needs a registry and podman, which these tests must not reach: its routes are answered
// here from one state. Validation, versions, projects and apps come from the real daemon.
async function fakeDatabase(page: Page, d: DatabaseDetailResponse) {
	const state = {
		gone: false,
		busy: '', // refusal text of the next action
		dumpFails: false,
		saved: [] as unknown[],
		deleted: null as unknown,
		dumpOrigin: '',
		dumpReal: 0
	}
	const refuse = (error: string) => ({ status: 409, json: { error } })

	await page.route('**/api/databases', (route) =>
		route.request().method() === 'GET'
			? route.fulfill({ json: { databases: state.gone ? [] : [d.database] } })
			: route.continue()
	)
	await page.route(
		(url) => url.pathname.startsWith(`/api/databases/${DB_ID}`),
		async (route) => {
			const req = route.request()
			const sub = new URL(req.url()).pathname.slice(
				`/api/databases/${DB_ID}`.length
			)
			const changes = ['/start', '/stop', '/restart', '/image/apply']
			if (
				state.busy &&
				(changes.includes(sub) || (sub === '' && req.method() === 'DELETE'))
			)
				return route.fulfill(refuse(state.busy))
			switch (`${req.method()} ${sub}`) {
				case 'GET ':
					return route.fulfill(
						state.gone
							? { status: 404, json: { error: 'database not found' } }
							: { json: d }
					)
				case 'PATCH ':
					state.saved.push(req.postDataJSON())
					return route.fulfill({ json: d })
				case 'DELETE ':
					state.deleted = req.postDataJSON()
					d.database.operation = 'deleting'
					setTimeout(() => (state.gone = true), 500)
					return route.fulfill({ status: 202, json: { success: true } })
				case 'POST /stop':
					d.database.desired_state = 'stopped'
					d.database.runtime = {
						state: 'stopped',
						uptime_sec: 0,
						restart_count: 0
					}
					return route.fulfill({ status: 202, json: { success: true } })
				case 'POST /start':
				case 'POST /restart':
					d.database.desired_state = 'running'
					d.database.runtime = newDetail().database.runtime
					return route.fulfill({ status: 202, json: { success: true } })
				case 'POST /reveal':
					return route.fulfill({
						json: {
							username: 'dermaga',
							password: 'e2e-generated-password',
							database_name: 'app',
							url: 'postgresql://dermaga:e2e-generated-password@db-main:5432/app'
						}
					})
				case 'POST /env/reveal':
					return route.fulfill({
						json: { key: 'TZ', scope: 'runtime', value: 'Asia/Jakarta' }
					})
				case 'PUT /env': {
					const body = req.postDataJSON()
					state.saved.push(body)
					if (body.env.some((v: { key: string }) => v.key.startsWith('PG')))
						return route.fulfill({
							status: 400,
							json: { error: 'PGDATA is set by the image' }
						})
					d.env_keys = body.env.map((v: { key: string }) => v.key).sort()
					return route.fulfill({ json: d })
				}
				case 'POST /image/check':
					return route.fulfill({
						json: {
							image_ref: d.database.image_ref,
							current_digest: DIGEST,
							latest_digest: NEW_DIGEST,
							has_update: true
						}
					})
				case 'POST /image/apply':
					d.database.image_digest = req.postDataJSON().digest
					return route.fulfill({ status: 202, json: { success: true } })
				case 'POST /dump': {
					state.dumpOrigin = req.headers()['origin'] ?? ''
					// The real daemon must take this form: 404 (no such database), not 403 or 415.
					state.dumpReal = (await route.fetch()).status()
					return route.fulfill(
						state.dumpFails
							? {
									status: 500,
									headers: CSP,
									json: { error: 'the dump failed: no answer' }
								}
							: {
									status: 200,
									headers: {
										...CSP,
										'Content-Type': 'application/octet-stream',
										'Content-Disposition':
											'attachment; filename="main-20261217-000000.dump"'
									},
									body: 'PGDMP-e2e'
								}
					)
				}
				case 'GET /logs/stream':
					return route.fulfill({
						contentType: 'text/event-stream',
						body: 'event: log\ndata: "database system is ready to accept connections"\n\n'
					})
			}
			return route.fulfill({ status: 404, json: { error: `no mock: ${sub}` } })
		}
	)
	return state
}

async function createImageApp(page: Page, name: string): Promise<string> {
	const res = await page.evaluate(
		async ({ name, digest }) => {
			const r = await fetch('/api/apps', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({
					name,
					source_type: 'image',
					image_ref: 'registry.example.test/org/web:1',
					image_digest: digest,
					port: 80,
					health_type: 'none',
					domain: `${name}.example.test`
				})
			})
			return { status: r.status, body: await r.json() }
		},
		{ name, digest: DIGEST }
	)
	expect(res.status).toBe(201)
	return res.body.app.id
}

test.describe('M16: databases (DB-*)', () => {
	test('create dialog: versions, refusals by field, custom image, keyboard (DB-1, DB-2, DB-3)', async ({
		page
	}) => {
		await login(page)
		const d = newDetail()
		await fakeDatabase(page, d)
		await page.goto('/projects/prj_default')
		const open = page.getByRole('button', { name: 'Add app or database' })
		await open.focus()
		await page.keyboard.press('Enter')
		await page.getByRole('menuitem', { name: 'Database' }).focus()
		await page.keyboard.press('Enter')
		const dialog = page.getByRole('dialog')
		const version = dialog.getByLabel('Version')
		await expect(version).toHaveText('PostgreSQL 18')
		await version.click()
		await expect(page.getByRole('option')).toHaveText([
			'PostgreSQL 19',
			'PostgreSQL 18',
			'PostgreSQL 17',
			'PostgreSQL 16',
			'Custom image (PostGIS, pgvector…)'
		])
		await page.keyboard.press('Escape')
		await expect(page.getByRole('option')).toHaveCount(0)
		await axeLightAndDark(page, 'create dialog')

		// Refused by the real daemon before it asks any registry.
		await dialog.getByLabel('Name', { exact: false }).first().fill('Not Valid')
		await dialog.getByLabel('Database name (optional)').fill('1-bad')
		await page.keyboard.press('Enter')
		await expect(dialog.getByRole('alert')).toHaveCount(2)
		await expect(dialog.locator('#db-name')).toHaveAttribute(
			'aria-invalid',
			'true'
		)

		await page.route('**/api/databases', async (route) => {
			if (route.request().method() !== 'POST') return route.fallback()
			const body = route.request().postDataJSON()
			if (body.image_ref === 'registry.example.test/mysql:8')
				return route.fulfill({
					status: 400,
					json: {
						error: 'validation failed',
						fields: { image_ref: 'the image declares no PG_MAJOR' }
					}
				})
			if (body.image_ref === 'registry.example.test/slow:8')
				return route.fulfill({
					status: 400,
					json: {
						error: 'validation failed',
						fields: {
							image_ref: `registry request failed: Get "https://registry.example.test/v2/slow/manifests/${DIGEST}": context deadline exceeded`
						}
					}
				})
			expect(body).toMatchObject({
				project_id: 'prj_default',
				name: 'main',
				image_ref: 'postgis/postgis:18-3.6'
			})
			expect(body.version).toBeUndefined()
			return route.fulfill({ status: 202, json: d.database })
		})
		await dialog.locator('#db-name').fill('main')
		await dialog.getByLabel('Database name (optional)').fill('')
		await version.click()
		await page.getByRole('option', { name: 'Custom image' }).click()
		await dialog.locator('#db-image').fill('registry.example.test/mysql:8')
		await dialog.getByRole('button', { name: 'Create database' }).click()
		await expect(
			dialog.getByText('the image declares no PG_MAJOR')
		).toBeVisible()
		// a long answer without spaces wraps inside the dialog
		await dialog.locator('#db-image').fill('registry.example.test/slow:8')
		await dialog.getByRole('button', { name: 'Create database' }).click()
		await expect(dialog.getByText('context deadline exceeded')).toBeVisible()
		expect(
			await dialog.evaluate((el) => el.scrollWidth - el.clientWidth)
		).toBeLessThanOrEqual(0)
		await dialog.locator('#db-image').fill('postgis/postgis:18-3.6')
		await dialog.getByRole('button', { name: 'Create database' }).click()
		await expect(page).toHaveURL(new RegExp(`/databases/${DB_ID}$`))
	})

	test('a new database shows its project in the breadcrumb at once (DB-3)', async ({
		page
	}) => {
		await login(page)
		const d = newDetail()
		await fakeDatabase(page, d)
		let created = false // the panel loaded its list before the database existed
		await page.route('**/api/databases', (route) => {
			const method = route.request().method()
			if (method === 'GET' && !created)
				return route.fulfill({ json: { databases: [] } })
			if (method === 'POST') {
				created = true
				return route.fulfill({ status: 202, json: d.database })
			}
			return route.fallback()
		})
		await page.goto('/projects/prj_default')
		await page.getByRole('button', { name: 'Add app or database' }).click()
		await page.getByRole('menuitem', { name: 'Database' }).click()
		const dialog = page.getByRole('dialog')
		await dialog.locator('#db-name').fill('main')
		await dialog.getByRole('button', { name: 'Create database' }).click()
		await expect(page).toHaveURL(new RegExp(`/databases/${DB_ID}$`))
		await expect(page.getByRole('heading', { name: 'main' })).toBeVisible()
		const crumbs = page.getByRole('navigation', { name: 'breadcrumb' })
		await expect(
			crumbs.getByRole('link', { name: 'Default', exact: true })
		).toHaveAttribute('href', '/projects/prj_default')
		await expect(
			crumbs.getByRole('link', { name: 'main', exact: true })
		).toBeVisible()
	})

	test('project list and page count databases (PRJ-2, PRJ-4, PRJ-6)', async ({
		page
	}) => {
		await login(page)
		const d = newDetail()
		await fakeDatabase(page, d)
		const project = {
			id: 'prj_shop',
			name: 'Shop',
			description: '',
			app_count: 0,
			database_count: 2,
			running_count: 1,
			is_default: false,
			created_at: '2026-12-17T00:00:00Z',
			updated_at: '2026-12-17T00:00:00Z'
		}
		await page.route(/\/api\/projects(\?.*)?$/, (route) =>
			route.fulfill({ json: { projects: [project] } })
		)
		await page.route('**/api/projects/prj_shop', (route) =>
			route.fulfill({
				json: {
					project,
					apps: [],
					databases: [
						d.database,
						{
							...d.database,
							id: 'db_two',
							name: 'failing',
							last_error: 'x',
							runtime: { state: 'stopped', uptime_sec: 0, restart_count: 0 }
						}
					]
				}
			})
		)
		await page.goto('/projects')
		await expect(page.getByText('1 of 2 running')).toBeVisible()
		await expect(page.getByRole('cell', { name: '2 databases' })).toBeVisible()
		await page.goto('/projects/prj_shop')
		await expect(
			page.getByRole('main').locator('a[href^="/databases/"]')
		).toHaveCount(2)
		const card = page.locator(`a[href="/databases/${DB_ID}"]`)
		await expect(card.getByText('Running', { exact: true })).toBeVisible()
		await expect(
			page.locator('a[href="/databases/db_two"]').getByText('Failed')
		).toBeVisible()
		await axeLightAndDark(page, 'project page')
		await page.goto('/projects/prj_shop/settings')
		await expect(page.getByText('It still has 2 parts.')).toBeVisible()
		await expect(
			page.getByRole('button', { name: 'Delete project' })
		).toBeDisabled()
	})

	test('every tab: axe in both themes, keyboard, reveal, variables, limits (DB-4, DB-5)', async ({
		page
	}) => {
		test.setTimeout(90_000)
		await login(page)
		const d = newDetail()
		const state = await fakeDatabase(page, d)

		await page.goto(`/databases/${DB_ID}`)
		await expect(page.getByRole('heading', { name: 'main' })).toBeVisible()
		await expect(page.getByText('db-main', { exact: true })).toBeVisible()
		await axeLightAndDark(page, 'overview')

		// tabs are links, reachable and usable by keyboard
		await page.getByRole('link', { name: 'Overview' }).focus()
		await page.keyboard.press('Tab')
		await page.keyboard.press('Enter')
		await expect(page).toHaveURL(/\/variables$/)

		await expect(page.getByText('e2e-generated-password')).toHaveCount(0)
		await page.getByRole('button', { name: 'Reveal Password' }).click()
		await expect(
			page.getByText('e2e-generated-password', { exact: true })
		).toBeVisible()
		await expect(
			page.getByRole('button', { name: 'Copy Connection URL' })
		).toBeVisible()
		await expect(page.getByText('superuser of this database')).toBeVisible()

		// a stored value that cannot be read: nothing is saved (a cut-off answer, then an error)
		for (const broken of [
			{ status: 200, body: '{"key":"TZ"' },
			{ status: 500, body: '{"error":"failed to decrypt"}' }
		]) {
			const pattern = '**/api/databases/*/env/reveal'
			await page.route(pattern, (route) =>
				route.fulfill({ ...broken, contentType: 'application/json' })
			)
			await page.locator('#db-env-key').fill('LANG')
			await page.locator('#db-env-value').fill('C.UTF-8')
			await page.getByRole('button', { name: 'Add' }).click()
			const alert = page.getByRole('alert').filter({ hasText: 'TZ' })
			await expect(
				alert.or(page.getByText('Restart the database to use it'))
			).toBeVisible()
			expect(state.saved).toEqual([])
			await expect(alert).toContainText('Nothing was saved')
			await page.unroute(pattern)
		}

		// the stored value is read before the whole list is replaced
		await page.locator('#db-env-key').fill('LANG')
		await page.locator('#db-env-value').fill('C.UTF-8')
		await page.getByRole('button', { name: 'Add' }).click()
		await expect(page.getByText('Restart the database to use it')).toBeVisible()
		expect(state.saved.at(-1)).toEqual({
			env: [
				{ key: 'TZ', value: 'Asia/Jakarta' },
				{ key: 'LANG', value: 'C.UTF-8' }
			]
		})
		await page.locator('#db-env-key').fill('PGDATA')
		await page.getByRole('button', { name: 'Add' }).click()
		await expect(
			page.getByRole('alert').filter({ hasText: 'PGDATA is set by the image' })
		).toBeVisible()
		await axeLightAndDark(page, 'variables')

		await page.getByRole('link', { name: 'Volumes' }).click()
		await expect(page.getByText('db-main-data')).toBeVisible()
		await expect(
			page.getByText(/podman exec -i db-main .*pg_restore/)
		).toBeVisible()
		await expect(
			page.getByText('Restore into a new, empty database')
		).toBeVisible()
		await axeLightAndDark(page, 'volumes')

		await page.getByRole('link', { name: 'Logs' }).click()
		await expect(
			page.getByText('database system is ready to accept connections')
		).toBeVisible()
		await axeLightAndDark(page, 'logs')

		await page.getByRole('link', { name: 'Advanced' }).click()
		await page.locator('#db-mem').fill('1g')
		await page.getByRole('button', { name: 'Save limits' }).click()
		await expect(page.getByText('to use the new limits')).toBeVisible()
		expect(state.saved.at(-1)).toEqual({
			memory_limit: '1g',
			cpu_limit: '1.0',
			pids_limit: 256
		})
		await axeLightAndDark(page, 'advanced')
	})

	test('dump: downloads as a file, refusal and busy reason are shown (DB-7)', async ({
		page
	}) => {
		await login(page)
		const d = newDetail()
		const state = await fakeDatabase(page, d)
		await page.goto(`/databases/${DB_ID}/volumes`)
		const button = page.getByRole('button', { name: 'Download dump' })
		const downloading = page.waitForEvent('download')
		await button.click()
		expect((await downloading).suggestedFilename()).toBe(
			'main-20261217-000000.dump'
		)
		expect(state.dumpOrigin).toBe(new URL(page.url()).origin)
		expect(state.dumpReal).toBe(404)
		await expect(page).toHaveURL(/\/volumes$/)
		await expect(page.getByText('The dump could not start')).toHaveCount(0)

		state.dumpFails = true
		await button.click()
		await expect(page.getByText('The dump could not start')).toBeVisible()
		await expect(page).toHaveURL(/\/volumes$/)

		// another tab dumps: the page says so, and a refused stop, update and delete show the reason
		d.database.operation = 'dumping'
		state.busy =
			'This database is being dumped. Try again when that has finished.'
		await expect(page.getByRole('status')).toContainText(
			'A dump is being downloaded'
		)
		await page.getByRole('button', { name: 'Stop' }).click()
		const refusal = page.getByRole('alert').filter({ hasText: state.busy })
		await expect(refusal).toBeVisible()
		await axeLightAndDark(page, 'busy with a dump')

		await page.goto(`/databases/${DB_ID}/advanced`)
		await page.getByRole('button', { name: 'Check for new digest' }).click()
		await page.getByRole('button', { name: 'Use new digest' }).click()
		const dialog = page.getByRole('dialog')
		await expect(dialog).toContainText('Connections drop for')
		await dialog.getByRole('button', { name: 'Use new digest' }).click()
		await expect(refusal).toBeVisible()
		await page.getByRole('button', { name: 'Delete database' }).click()
		await page.fill('#confirm-dialog-input', 'main')
		await dialog.getByRole('button', { name: 'Delete database' }).click()
		await expect(dialog.getByRole('alert')).toHaveText(state.busy)
	})

	test('stop names linked apps; delete needs the name and keeps the volume by default (DB-9)', async ({
		page
	}) => {
		await login(page)
		const d = newDetail()
		d.linked_apps = [{ id: 'app_web', name: 'web' }]
		const state = await fakeDatabase(page, d)
		await page.goto(`/databases/${DB_ID}`)
		await page.getByRole('button', { name: 'Stop' }).click()
		const dialog = page.getByRole('dialog')
		await expect(dialog).toContainText('web')
		await page.keyboard.press('Escape')
		await expect(dialog).toHaveCount(0)
		expect(d.database.desired_state).toBe('running')
		await page.getByRole('button', { name: 'Stop' }).click()
		await dialog.getByRole('button', { name: 'Stop database' }).click()
		await expect(page.getByText('Stopped', { exact: true })).toBeVisible()
		await expect(page.getByRole('button', { name: 'Start' })).toBeVisible()

		await page.getByRole('link', { name: 'Advanced' }).click()
		await expect(page.getByText('Linked to web.')).toBeVisible()
		await expect(
			page.getByRole('button', { name: 'Delete database' })
		).toBeDisabled()
		d.linked_apps = []
		await page.getByRole('button', { name: 'Delete database' }).click()
		const confirm = dialog.getByRole('button', { name: 'Delete database' })
		await expect(confirm).toBeDisabled()
		await expect(dialog.getByLabel(/Also delete data volume/)).not.toBeChecked()
		await axeLightAndDark(page, 'delete dialog')
		await page.fill('#confirm-dialog-input', 'main')
		await confirm.click()
		await expect(page).toHaveURL(/\/projects\/prj_default$/)
		expect(state.deleted).toEqual({
			confirm_name: 'main',
			delete_volume: false
		})
	})

	test('app links: variables, shadowed ones, unlink, redeploy (DB-6)', async ({
		page
	}, info) => {
		await login(page)
		const appId = await createImageApp(
			page,
			`web-${info.workerIndex}-${Date.now()}`.slice(0, 28)
		)
		await fakeDatabase(page, newDetail())
		let links: AppDatabaseLink[] = []
		await page.route(
			(url) => url.pathname.startsWith(`/api/apps/${appId}/databases`),
			(route) => {
				const method = route.request().method()
				if (method === 'POST') {
					expect(route.request().postDataJSON()).toEqual({ database_id: DB_ID })
					links = [
						{
							database_id: DB_ID,
							database_name: 'main',
							engine: 'postgres',
							version: '18',
							vars: LINK_VARS.map((name) => ({
								name,
								shadowed: name === 'PGUSER'
							}))
						}
					]
				} else if (method === 'DELETE') links = []
				return route.fulfill({ json: { databases: links } })
			}
		)
		await page.goto(`/apps/${appId}/variables`)
		await page.getByRole('button', { name: 'Link database' }).click()
		for (const name of LINK_VARS)
			await expect(page.getByText(name, { exact: true })).toBeVisible()
		await expect(page.getByText('Shadowed by your own variable')).toHaveCount(1)
		await expect(
			page.getByRole('button', { name: 'Redeploy now' })
		).toBeVisible()
		await axeLightAndDark(page, 'app variables with a link')
		await page.getByRole('button', { name: 'Unlink main' }).click()
		await expect(page.getByLabel('Database', { exact: true })).toBeVisible()
	})
})
