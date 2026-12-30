import { test, expect, type Page } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { databaseDefaults, settleTransitions, waitForAPI } from './helpers'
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
		...databaseDefaults,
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
		copied: [] as string[],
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
				case 'POST /copy': {
					const { field } = req.postDataJSON()
					state.copied.push(field)
					return route.fulfill({
						json: {
							field,
							value:
								field === 'url'
									? 'postgresql://dermaga:e2e-generated-password@main:5432/app'
									: 'e2e-generated-password'
						}
					})
				}
				case 'POST /env/copy':
					state.copied.push(req.postDataJSON().key)
					return route.fulfill({ json: { key: 'TZ', value: 'Asia/Jakarta' } })
				case 'GET /restores':
					return route.fulfill({ json: { restores: [], tables: 3 } })
				case 'GET /logs/summary':
					return route.fulfill({ json: { slow: 2, slow_ms: 1000, errors: 1 } })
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
		await page.getByRole('link', { name: 'Add app or database' }).focus()
		await page.keyboard.press('Enter')
		await page.getByRole('button', { name: /^A database/ }).focus()
		await page.keyboard.press('Enter')
		const form = page.locator('form')
		await form.getByText('More options').focus()
		await page.keyboard.press('Enter')
		const versions = form.getByRole('group', { name: 'Version' })
		await expect(versions.getByRole('button')).toHaveText([
			'19',
			'18',
			'17',
			'16'
		])
		await expect(versions.getByRole('button', { name: '18' })).toHaveAttribute(
			'aria-pressed',
			'true'
		)
		await axeLightAndDark(page, 'new database')

		// Refused by the real daemon before it asks any registry.
		await form.locator('#svc-name').fill('Not Valid')
		await form.locator('#db-database').fill('1-bad')
		await page.keyboard.press('Enter')
		await expect(form.getByRole('alert')).toHaveCount(2)
		await expect(form.locator('#svc-name')).toHaveAttribute(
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
		await form.locator('#svc-name').fill('main')
		await form.locator('#db-database').fill('')
		await form.locator('#db-image').fill('registry.example.test/mysql:8')
		await form.getByRole('button', { name: 'Create database' }).click()
		await expect(form.getByText('the image declares no PG_MAJOR')).toBeVisible()
		// a long answer without spaces wraps inside the form
		await form.locator('#db-image').fill('registry.example.test/slow:8')
		await form.getByRole('button', { name: 'Create database' }).click()
		await expect(form.getByText('context deadline exceeded')).toBeVisible()
		expect(
			await form.evaluate((el) => el.scrollWidth - el.clientWidth)
		).toBeLessThanOrEqual(0)
		await form.locator('#db-image').fill('postgis/postgis:18-3.6')
		await form.getByRole('button', { name: 'Create database' }).click()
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
		await page.getByRole('link', { name: 'Add app or database' }).click()
		await page.getByRole('button', { name: /^A database/ }).click()
		await page.locator('#svc-name').fill('main')
		await page.getByRole('button', { name: 'Create database' }).click()
		await expect(page).toHaveURL(new RegExp(`/databases/${DB_ID}$`))
		await expect(page.getByRole('heading', { name: 'main' })).toBeVisible()
		const crumbs = page.getByRole('navigation', { name: 'breadcrumb' })
		await expect(
			crumbs.getByRole('link', { name: 'Default', exact: true })
		).toHaveAttribute('href', '/projects/prj_default')
		await expect(crumbs.getByText('main', { exact: true })).toHaveAttribute(
			'aria-current',
			'page'
		)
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
			network: { own: true, checking: false, links: [], reason: '' },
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
		await page.getByRole('button', { name: 'Delete project' }).click()
		const refusal = page.getByRole('dialog')
		await expect(refusal).toContainText('main')
		await expect(refusal).toContainText('failing')
		await expect(
			refusal.getByRole('button', { name: /delete project/i })
		).toHaveCount(0)
	})

	test('every tab: axe in both themes, keyboard, copy, variables, limits (DB-4, DB-5)', async ({
		page
	}) => {
		test.setTimeout(90_000)
		await page.addInitScript(() =>
			Object.defineProperty(navigator, 'clipboard', {
				value: {
					writeText: async (text: string) =>
						void Object.assign(window, { copied: text })
				}
			})
		)
		const copied = () =>
			page.evaluate(() => (window as unknown as { copied: string }).copied)
		await login(page)
		const d = newDetail()
		const state = await fakeDatabase(page, d)

		await page.goto(`/databases/${DB_ID}`)
		await expect(
			page.getByRole('heading', { name: 'main', exact: true })
		).toBeVisible()
		await page.getByText('Technical details').click()
		await expect(page.getByText('db-main', { exact: true })).toBeVisible()
		await expect(page.getByText('db-main-data at')).toBeVisible()
		await expect(page.getByText('superuser of this database')).toBeVisible()
		await axeLightAndDark(page, 'overview')

		// The password is never on the page; copying asks the server, which records it.
		await page.getByRole('button', { name: 'Copy password' }).click()
		await expect(page.getByText('Password copied')).toBeVisible()
		expect(await copied()).toBe('e2e-generated-password')
		await page.getByRole('button', { name: 'Copy all in one' }).click()
		await expect(page.getByText('All in one copied')).toBeVisible()
		expect(await copied()).toBe(
			'postgresql://dermaga:e2e-generated-password@main:5432/app'
		)
		expect(state.copied).toEqual(['password', 'url'])
		expect(await page.content()).not.toContain('e2e-generated-password')
		await expect(page.getByRole('button', { name: /reveal/i })).toHaveCount(0)

		// tabs are links, reachable and usable by keyboard
		await page.getByRole('link', { name: 'Overview' }).focus()
		await page.keyboard.press('Tab')
		await page.keyboard.press('Enter')
		await expect(page).toHaveURL(/\/backups$/)

		await page.getByRole('link', { name: 'Variables' }).click()
		await page
			.getByRole('button', { name: 'Copy value of TZ', exact: true })
			.click()
		await expect(page.getByText('Value copied')).toBeVisible()
		expect(await copied()).toBe('Asia/Jakarta')
		expect(await page.content()).not.toContain('Asia/Jakarta')

		// The page never has the stored values, so it says which ones the server keeps.
		const dialog = page.getByRole('dialog')
		await page.getByRole('button', { name: 'Add variable' }).click()
		await page.locator('#database-variable-key').fill('LANG')
		await page.locator('#database-variable-value').fill('C.UTF-8')
		await axeLightAndDark(page, 'add a variable')
		await dialog.getByRole('button', { name: 'Add', exact: true }).click()
		await expect(
			page.getByText('Saved. main uses it after a restart')
		).toBeVisible()
		expect(state.saved.at(-1)).toEqual({
			env: [
				{ key: 'TZ', value: '', keep_value: true },
				{ key: 'LANG', value: 'C.UTF-8' }
			]
		})
		await page.getByRole('button', { name: 'Add variable' }).click()
		await page.locator('#database-variable-key').fill('PGDATA')
		await dialog.getByRole('button', { name: 'Add', exact: true }).click()
		await expect(
			page.getByRole('alert').filter({ hasText: 'PGDATA is set by the image' })
		).toBeVisible()
		await page.keyboard.press('Escape')
		await axeLightAndDark(page, 'variables')

		await page.getByRole('link', { name: 'Bring data in' }).click()
		await expect(page.getByText('Drop your file here')).toBeVisible()
		await page.getByText('More options').click()
		await expect(
			page.getByText(/podman exec -i db-main .*pg_restore/)
		).toBeVisible()
		await expect(page.getByText('with an empty database')).toBeVisible()
		await axeLightAndDark(page, 'bring data in')

		await page.getByRole('link', { name: 'Logs' }).click()
		await expect(
			page.getByText('database system is ready to accept connections')
		).toBeVisible()
		await expect(
			page.getByText(/2 questions took longer than 1 second/)
		).toBeVisible()
		await axeLightAndDark(page, 'logs')

		await page.getByRole('link', { name: 'Advanced' }).click()
		await page.locator('#database-memory').fill('one')
		await page.getByRole('button', { name: 'Save changes' }).click()
		await expect(page.locator('#database-memory')).toHaveAttribute(
			'aria-invalid',
			'true'
		)
		// The page moves to the wrong field at once, not after somebody has gone to the next one.
		expect(
			await page.evaluate(async () => {
				const field = (id: string) => document.getElementById(id)!
				field('database-memory').closest('form')!.requestSubmit()
				for (let i = 0; i < 20; i++) await Promise.resolve()
				const first = document.activeElement?.id
				field('database-cache').focus()
				await new Promise((r) => setTimeout(r, 50))
				return [first, document.activeElement?.id]
			})
		).toEqual(['database-memory', 'database-cache'])
		await page.locator('#database-memory').fill('1 GB')
		await page.locator('#database-cache').fill('256 MB')
		await page.getByRole('switch', { name: 'Reach it from outside' }).click()
		await page.getByRole('button', { name: 'Save changes' }).click()
		await expect(dialog).toContainText('lose the connection for')
		await dialog.getByRole('button', { name: 'Save and restart' }).click()
		await expect(page.getByText('starts again with the new')).toBeVisible()
		expect(state.saved.at(-1)).toEqual({
			memory_limit: '1g',
			cache_memory: '256m',
			max_connections: 0,
			cpu_limit: '1',
			pids_limit: 256,
			local_access: true,
			image_ref: ''
		})
		// The command uses the port that the server chose.
		d.local_port = 15432
		await expect(
			page.getByText(/^ssh -N -L 5432:127\.0\.0\.1:15432 you@/)
		).toBeVisible()
		await page.getByText('More options').click()
		await axeLightAndDark(page, 'advanced')
	})

	test('download a copy: a file, refusal and busy reason are shown (DB-7)', async ({
		page
	}) => {
		await login(page)
		const d = newDetail()
		const state = await fakeDatabase(page, d)
		await page.goto(`/databases/${DB_ID}/volumes`)
		const button = page.getByRole('button', { name: 'Download a copy' })
		const dialog = page.getByRole('dialog')
		const downloading = page.waitForEvent('download')
		await button.click()
		await dialog.getByRole('button', { name: 'Download copy' }).click()
		expect((await downloading).suggestedFilename()).toBe(
			'main-20261217-000000.dump'
		)
		expect(state.dumpOrigin).toBe(new URL(page.url()).origin)
		expect(state.dumpReal).toBe(404)
		await expect(page).toHaveURL(/\/volumes$/)
		await expect(page.getByText('The copy could not be made')).toHaveCount(0)

		state.dumpFails = true
		await button.click()
		await dialog.getByRole('button', { name: 'Download copy' }).click()
		await expect(page.getByText('The copy could not be made')).toBeVisible()
		await expect(page).toHaveURL(/\/volumes$/)

		// Another tab starts a download: this page says so and offers nothing that would be refused.
		await page.goto(`/databases/${DB_ID}/advanced`)
		await page.getByText('More options').click()
		await page.getByRole('button', { name: 'Look for a newer one' }).click()
		await expect(dialog).toContainText('lose the connection for')
		state.busy =
			'This database is being dumped. Try again when that has finished.'
		await dialog.getByRole('button', { name: 'Use it' }).click()
		await expect(dialog.getByRole('alert')).toHaveText(state.busy)
		await dialog.getByRole('button', { name: 'Later' }).click()
		await page.getByRole('button', { name: 'Stop', exact: true }).click()
		await dialog.getByRole('button', { name: 'Stop', exact: true }).click()
		await expect(dialog.getByRole('alert')).toHaveText(state.busy)
		await page.keyboard.press('Escape')
		await page.getByRole('button', { name: 'Delete database' }).click()
		await page.fill('#confirm-dialog-input', 'main')
		await dialog.getByRole('button', { name: 'Delete database' }).click()
		await expect(dialog.getByRole('alert')).toHaveText(state.busy)
		await page.keyboard.press('Escape')
		d.database.operation = 'dumping'
		await expect(page.getByRole('status')).toContainText(
			'A copy is being downloaded'
		)
		await expect(button).toBeDisabled()
		await expect(
			page.getByRole('button', { name: 'Stop', exact: true })
		).toBeDisabled()
		await axeLightAndDark(page, 'busy with a download')
	})

	test('stop names linked apps; delete needs the name and can keep the files (DB-9)', async ({
		page
	}) => {
		await login(page)
		const d = newDetail()
		d.linked_apps = [{ id: 'app_web', name: 'web', connected: true }]
		const state = await fakeDatabase(page, d)
		await page.goto(`/databases/${DB_ID}/advanced`)
		await page.getByText('More options').click()
		const stop = page.getByRole('button', { name: 'Stop', exact: true })
		await stop.click()
		const dialog = page.getByRole('dialog')
		await expect(dialog).toContainText('web')
		await page.keyboard.press('Escape')
		await expect(dialog).toHaveCount(0)
		expect(d.database.desired_state).toBe('running')
		await stop.click()
		await dialog.getByRole('button', { name: 'Stop', exact: true }).click()
		await expect(page.getByText('Stopped', { exact: true })).toBeVisible()
		await expect(page.getByRole('button', { name: 'Start' })).toBeVisible()

		await expect(page.getByText('First disconnect web.')).toBeVisible()
		await expect(
			page.getByRole('button', { name: 'Delete database' })
		).toBeDisabled()
		d.linked_apps = []
		await page.getByRole('button', { name: 'Delete database' }).click()
		const confirm = dialog.getByRole('button', { name: 'Delete database' })
		await expect(confirm).toBeDisabled()
		await expect(dialog).toContainText('all its data')
		await dialog.getByText('Keep the files on this server').click()
		await expect(dialog).toContainText('stay on this server as db-main-data')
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
		await page.getByText('More options').click()
		await page.getByRole('button', { name: 'Connect', exact: true }).click()
		await expect(page.getByText(`Gives `)).toContainText(LINK_VARS.join(', '))
		await expect(
			page.getByText('Your own value is used for PGUSER.')
		).toHaveCount(1)
		await expect(
			page.getByRole('button', { name: 'Save and use now' })
		).toBeVisible()
		await axeLightAndDark(page, 'app variables with a link')
		await page.getByRole('button', { name: 'Disconnect main' }).click()
		await expect(
			page.getByRole('button', { name: 'Database: main in Default' })
		).toBeVisible()
	})
})
