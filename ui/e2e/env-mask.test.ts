import { test, expect, type Page, type Route } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { settleTransitions, waitForAPI } from './helpers'

async function evidenceShot(page: Page, name: string): Promise<void> {
	const milestone = process.env.EVIDENCE_MILESTONE
	if (!milestone) return
	await page.screenshot({
		path: `../tmp/evidence/${milestone}/screenshots/${name}`,
		fullPage: true
	})
}

async function assertAxeAA(page: Page, context: string) {
	await settleTransitions(page)
	const results = await new AxeBuilder({ page })
		.withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
		.analyze()
	expect(results.violations, `${context}: axe WCAG AA violations`).toEqual([])
}

const json = (route: Route, status: number, body: unknown) =>
	route.fulfill({
		status,
		contentType: 'application/json',
		body: JSON.stringify(body)
	})

const app = {
	id: 'app_env',
	name: 'shop',
	display_name: 'shop',
	project_id: 'prj_default',
	project_name: 'Default',
	project_color: 'indigo',
	picture: '',
	source_type: 'github',
	volume_count: 0,
	internal_only: false,
	description: '',
	desired_state: 'running',
	repo_full_name: 'r3p-dev/dermaga-test-app',
	branch: 'main',
	containerfile_path: 'Containerfile',
	build_context: '.',
	port: 8080,
	health_type: 'http',
	health_path: '/health',
	health_cmd: '',
	health_timeout_sec: 30,
	health_consecutive: 3,
	memory_limit: '512m',
	cpu_limit: '1.0',
	pids_limit: 128,
	read_only_root: false,
	add_capabilities: [],
	primary_domain: 'shop.example.com',
	env: [{ key: 'BUILD_VAR', runtime: false, build_time: true }],
	deployments: [],
	created_at: '2026-11-27T00:00:00Z',
	updated_at: '2026-11-27T00:00:00Z'
}

test.describe('M7a: short env values are not masked (SEC-9, APP-1, UI-8)', () => {
	test('env editor warns for values under 4 characters, desktop+narrow light+dark', async ({
		page
	}) => {
		await page.route('**/api/apps/app_env', (route) => json(route, 200, app))
		await page.route('**/api/apps/app_env/env/reveal', (route) =>
			json(route, 200, { key: 'BUILD_VAR', scope: 'build_time', value: 'b2' })
		)

		await page.setViewportSize({ width: 1280, height: 900 })
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)
		const appEnv = waitForAPI(page, '/api/apps/app_env')
		await page.goto('/apps/app_env')
		await appEnv
		await page
			.getByRole('navigation', { name: 'App', exact: true })
			.getByRole('link', { name: 'Variables' })
			.click()

		await page.getByRole('button', { name: 'Add variable' }).click()
		const value = page.locator('#variable-value')
		await value.fill('b2')
		const hint = page.locator('#variable-value-note')
		await expect(hint).toHaveText(
			'Shorter than 4 characters, so it is not hidden in the logs.'
		)
		await expect(value).toHaveAttribute(
			'aria-describedby',
			'variable-value-note'
		)

		for (const theme of ['light', 'dark'] as const) {
			for (const width of [1280, 375]) {
				await page.setViewportSize({ width, height: 900 })
				await page.evaluate((t) => {
					document.documentElement.classList.toggle('dark', t === 'dark')
					localStorage.setItem('theme', t)
				}, theme)
				await assertAxeAA(page, `Env editor short value ${width} ${theme}`)
				await evidenceShot(page, `m7a-env-short-value-${width}-${theme}.png`)
			}
		}

		// Four characters (counted as characters, not bytes) are masked: no hint.
		await value.fill('b2c4')
		await expect(hint).toHaveCount(0)
		await expect(value).not.toHaveAttribute('aria-describedby', /.+/)
		await value.fill('tö')
		await expect(hint).toBeVisible()
		await value.fill('')
		await expect(hint).toHaveCount(0)
	})
})

test.describe('Variables: an unreadable value is never saved empty (APP-1, DB-5)', () => {
	const failures = [
		{
			name: 'error',
			status: 500,
			body: '{"error":"failed to update environment variables"}'
		},
		{ name: 'cut-off answer', status: 500, body: '{"env"' }
	]
	for (const failure of failures) {
		test(`app: add, bulk paste and delete never call reveal and surface ${failure.name}`, async ({
			page
		}) => {
			const saved: Array<{
				mode?: string
				env: Array<{
					key: string
					value?: string
					keep_value?: boolean
					runtime: boolean
					build_time: boolean
				}>
			}> = []
			let revealCalls = 0
			let broken = true
			const env = [
				{ key: 'BUILD_VAR', runtime: false, build_time: true },
				{ key: 'OTHER_VAR', runtime: true, build_time: false }
			]
			await page.route('**/api/apps/app_env', (route) =>
				json(route, 200, { ...app, env_version: 1, env })
			)
			await page.route('**/api/apps/app_env/env/reveal', (route) => {
				revealCalls++
				return json(route, 500, { error: 'reveal must not be called on save' })
			})
			await page.route('**/api/apps/app_env/env', (route) => {
				if (broken) {
					return route.fulfill({
						status: failure.status,
						contentType: 'application/json',
						body: failure.body
					})
				}
				const body = route.request().postDataJSON()
				saved.push(body)
				return json(route, 200, { env_version: 2, env })
			})

			await page.goto('/login')
			await page.fill('#admin-password', 'correct-password-123')
			await page.click('button[type="submit"]')
			await expect(page).toHaveURL(/\/$/)
			await page.goto('/apps/app_env/variables')
			const alert = page.getByRole('alert').last()

			await page.getByRole('button', { name: 'Add variable' }).click()
			await page.locator('#variable-key').fill('NEW_VAR')
			await page.locator('#variable-value').fill('new-value')
			await page.getByRole('button', { name: 'Add', exact: true }).click()
			await expect(alert).toBeVisible()
			await expect(page.locator('#variable-key')).toHaveValue('NEW_VAR')
			await expect(page.locator('#variable-value')).toHaveValue('new-value')

			await page.reload()
			await page.getByRole('button', { name: 'Delete BUILD_VAR' }).click()
			await page
				.getByRole('dialog')
				.getByRole('button', { name: 'Delete', exact: true })
				.click()
			await expect(alert).toBeVisible()

			await page.reload()
			await page.getByRole('button', { name: 'Paste many' }).click()
			await page.getByLabel('Variables').fill('NEW_VAR=new-value')
			await page.getByRole('button', { name: 'Add 1 variable' }).click()
			await expect(alert).toBeVisible()

			// Working again: only the pasted key is sent with mode "merge" (no reveal calls).
			broken = false
			await page.getByRole('button', { name: 'Add 1 variable' }).click()
			await expect(
				page.getByText('Saved. It is used from the next version')
			).toBeVisible()
			expect(revealCalls).toBe(0)
			expect(saved).toEqual([
				{
					version: 1,
					mode: 'merge',
					env: [
						{
							key: 'NEW_VAR',
							value: 'new-value',
							runtime: true,
							build_time: false
						}
					]
				}
			])
		})
	}
})

test.describe('Variables: a reference stays a reference (APP-13)', () => {
	test('editing another variable never reveals or sends the database password reference', async ({
		page
	}) => {
		const password = 'f3a9c1d27be84e6a90c5d1e2b3a4f5c6'
		const reference = {
			target_kind: 'database',
			target_id: 'db_main',
			target_name: 'main',
			field: 'password'
		}
		let env: unknown[] = [
			{ key: 'DB_PASSWORD', runtime: true, build_time: false, reference },
			{ key: 'OTHER_VAR', runtime: true, build_time: false }
		]
		const saved: { mode?: string; env: Record<string, unknown>[] }[] = []
		const revealed: string[] = []
		await page.route('**/api/apps/app_env', (route) =>
			json(route, 200, { ...app, env_version: 1, env })
		)
		await page.route('**/api/apps/app_env/env/reveal', (route) => {
			const { key, scope } = route.request().postDataJSON()
			revealed.push(key)
			const value = key === 'DB_PASSWORD' ? password : `stored-${key}`
			return json(route, 200, { key, scope, value })
		})
		await page.route('**/api/apps/app_env/env', (route) => {
			const body = route.request().postDataJSON()
			saved.push(body)
			return json(route, 200, { env_version: 2, env })
		})

		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)
		const appEnv = waitForAPI(page, '/api/apps/app_env')
		await page.goto('/apps/app_env/variables')
		await appEnv

		await page
			.getByRole('button', { name: 'Change value of OTHER_VAR' })
			.click()
		await page.getByLabel('New value').fill('changed-value')
		await page.getByRole('button', { name: 'Save', exact: true }).click()
		await expect(
			page.getByText('Saved. It is used from the next version')
		).toBeVisible()

		expect(saved).toHaveLength(1)
		expect(saved[0].mode).toBe('merge')
		expect(JSON.stringify(saved[0])).not.toContain(password)
		expect(saved[0].env).toEqual([
			{
				key: 'OTHER_VAR',
				value: 'changed-value',
				runtime: true,
				build_time: false
			}
		])
		expect(revealed).toEqual([])
	})

	test('the list keeps project rows out of the PUT payload across add, delete, reference, and bulk paste', async ({
		page
	}) => {
		const pageErrors: string[] = []
		page.on('pageerror', (err) => pageErrors.push(err.message))

		const projectRows = [
			{
				key: 'TZ',
				runtime: true,
				build_time: false,
				source: 'project',
				source_name: 'shop',
				overridden: true
			},
			{
				key: 'PROJECT_ONLY',
				runtime: true,
				build_time: false,
				source: 'project',
				source_name: 'shop',
				overridden: false
			}
		]
		let envVersion = 3
		const appValues: Record<string, string> = { TZ: 'Asia/Jakarta' }
		let appMeta: Array<Record<string, unknown>> = [
			{ key: 'TZ', runtime: true, build_time: false, source: 'app' }
		]
		const putPayloads: Array<{
			version?: number
			mode?: string
			env: Array<{ key: string; value?: string; keep_value?: boolean }>
		}> = []
		let revealCalls = 0

		await page.route('**/api/apps/app_prj_filter', (route) =>
			json(route, 200, {
				...app,
				id: 'app_prj_filter',
				env_version: envVersion,
				env: [...appMeta, ...projectRows]
			})
		)
		await page.route('**/api/apps/app_prj_filter/databases', (route) =>
			json(route, 200, { databases: [] })
		)
		await page.route('**/api/apps/app_prj_filter/reference-options', (route) =>
			json(route, 200, {
				targets: [
					{
						target_kind: 'database',
						target_id: 'db_main',
						name: 'main',
						port: 5432,
						fields: ['url', 'password']
					}
				]
			})
		)
		await page.route('**/api/apps/app_prj_filter/env/reveal', (route) => {
			revealCalls++
			const body = route.request().postDataJSON() as { key: string }
			return json(route, 200, {
				key: body.key,
				scope: 'runtime',
				value: appValues[body.key] ?? ''
			})
		})
		await page.route('**/api/apps/app_prj_filter/env', (route) => {
			if (route.request().method() !== 'PUT') return route.fallback()
			const body = route.request().postDataJSON() as {
				version?: number
				mode?: string
				env: Array<{
					key: string
					value?: string
					keep_value?: boolean
					runtime: boolean
					build_time: boolean
					reference?: unknown
				}>
			}
			putPayloads.push(body)
			envVersion++
			const nextMeta = body.mode === 'merge' ? [...appMeta] : []
			for (const v of body.env) {
				if (!v.keep_value && v.value !== undefined) appValues[v.key] = v.value
				const entry = {
					key: v.key,
					runtime: v.runtime,
					build_time: v.build_time,
					source: v.reference ? 'reference' : 'app',
					...(v.reference
						? {
								reference: {
									...(v.reference as Record<string, unknown>),
									target_name: 'main'
								}
							}
						: {})
				}
				const idx = nextMeta.findIndex((m) => m.key === v.key)
				if (idx >= 0) nextMeta[idx] = entry
				else nextMeta.push(entry)
			}
			appMeta = nextMeta
			return json(route, 200, {
				env_version: envVersion,
				env: [...appMeta, ...projectRows]
			})
		})

		await page.setViewportSize({ width: 1280, height: 900 })
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)
		// Leaving while the page still loads its modules makes Firefox report an aborted import.
		await page.getByRole('heading', { level: 1 }).waitFor()
		await page.goto('/apps/app_prj_filter/variables')
		// The project's own TZ is hidden behind the one of the app.
		await expect(page.getByText('TZ', { exact: true })).toHaveCount(1)
		await expect(
			page.getByRole('row').filter({ hasText: 'PROJECT_ONLY' })
		).toContainText('Project shop')

		// 1. Add: mode "merge", only APP_ADDED
		await page.getByRole('button', { name: 'Add variable' }).click()
		await page.locator('#variable-key').fill('APP_ADDED')
		await page.locator('#variable-value').fill('hello-world')
		await page.getByRole('button', { name: 'Add', exact: true }).click()
		await expect.poll(() => putPayloads.length).toBe(1)
		expect(putPayloads[0].mode).toBe('merge')
		expect(putPayloads[0].env.map((v) => v.key)).toEqual(['APP_ADDED'])

		// 2. Insert reference: mode "merge", only DB_URL
		await page.getByRole('button', { name: 'Add variable' }).click()
		await page.locator('#variable-key').fill('DB_URL')
		await page
			.getByRole('button', { name: 'Use one from another part' })
			.click()
		await page.getByLabel('Address with password of main').check()
		await page.getByRole('button', { name: 'Add', exact: true }).click()
		await expect.poll(() => putPayloads.length).toBe(2)
		expect(putPayloads[1].mode).toBe('merge')
		expect(putPayloads[1].env.map((v) => v.key)).toEqual(['DB_URL'])

		// 3. Bulk paste: mode "merge", only BULK_KEY
		await page.getByRole('button', { name: 'Paste many' }).click()
		await page.locator('textarea').fill('BULK_KEY=bulk-val')
		await page.getByRole('button', { name: 'Add 1 variable' }).click()
		await expect.poll(() => putPayloads.length).toBe(3)
		expect(putPayloads[2].mode).toBe('merge')
		expect(putPayloads[2].env.map((v) => v.key)).toEqual(['BULK_KEY'])

		// 4. Delete APP_ADDED: mode "replace" with keep_value: true (no reveal calls!)
		await page
			.getByRole('button', { name: 'Delete APP_ADDED', exact: true })
			.click()
		await page
			.getByRole('dialog')
			.getByRole('button', { name: 'Delete', exact: true })
			.click()
		await expect.poll(() => putPayloads.length).toBe(4)

		expect(putPayloads[3].mode).toBe('replace')
		const afterDelete = putPayloads[3].env
		expect(afterDelete.map((v) => v.key)).not.toContain('APP_ADDED')
		expect(afterDelete.find((v) => v.key === 'TZ')).toMatchObject({
			key: 'TZ',
			keep_value: true,
			runtime: true,
			build_time: false
		})
		expect(revealCalls, 'saving must never call /env/reveal').toBe(0)

		for (let i = 0; i < putPayloads.length; i++) {
			const keys = putPayloads[i].env.map((v) => v.key)
			expect(
				keys,
				`PUT #${i + 1} must not copy PROJECT_ONLY into app env`
			).not.toContain('PROJECT_ONLY')
			expect(putPayloads[i].version).toBe(3 + i)
		}
		expect(pageErrors, 'no uncaught page errors (duplicate TZ)').toEqual([])
	})

	test('bulk paste on 409 keeps text, reloads, and re-classifies against new env', async ({
		page
	}) => {
		let envVersion = 1
		let serverEnv: Array<Record<string, unknown>> = [
			{ key: 'EXISTING', runtime: true, build_time: false, source: 'app' }
		]
		const puts: Array<{
			version?: number
			mode?: string
			env: Array<{ key: string; runtime: boolean; build_time: boolean }>
		}> = []

		await page.route('**/api/apps/app_409', (route) =>
			json(route, 200, {
				...app,
				id: 'app_409',
				env_version: envVersion,
				env: serverEnv
			})
		)
		await page.route('**/api/apps/app_409/databases', (route) =>
			json(route, 200, { databases: [] })
		)
		await page.route('**/api/apps/app_409/env', (route) => {
			if (route.request().method() !== 'PUT') return route.fallback()
			const body = route.request().postDataJSON()
			puts.push(body)
			if (puts.length === 1) {
				// Simulate another tab updating EXISTING to build_time: true and bumping version.
				envVersion = 2
				serverEnv = [
					{ key: 'EXISTING', runtime: false, build_time: true, source: 'app' }
				]
				return json(route, 409, { error: 'version conflict' })
			}
			envVersion = 3
			return json(route, 200, { env_version: envVersion, env: serverEnv })
		})

		await page.setViewportSize({ width: 1280, height: 900 })
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)
		await page.goto('/apps/app_409/variables')

		await page.getByRole('button', { name: 'Paste many' }).click()
		const textarea = page.locator('textarea')
		await textarea.fill('EXISTING=new-val')
		await page.getByRole('button', { name: 'Add 1 variable' }).click()

		await expect.poll(() => puts.length).toBe(1)
		// Text must be kept after 409, and wait until the reload finishes before retrying!
		await expect(textarea).toHaveValue('EXISTING=new-val')
		await expect(page.getByText('Someone else changed this list')).toBeVisible()
		await expect(page.getByText('(only while building)')).toBeVisible()
		await expect(
			page.getByRole('button', { name: 'Add 1 variable' })
		).toBeEnabled()

		// Second try must send version 2 and EXISTING with build_time: true (from reloaded env, not old prop!)
		await page.getByRole('button', { name: 'Add 1 variable' }).click()
		await expect.poll(() => puts.length).toBe(2)
		expect(puts[1].version).toBe(2)
		expect(puts[1].mode).toBe('merge')
		expect(puts[1].env).toEqual([
			{
				key: 'EXISTING',
				value: 'new-val',
				runtime: false,
				build_time: true
			}
		])
	})
})
