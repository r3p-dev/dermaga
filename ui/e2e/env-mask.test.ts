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
		await page.getByRole('link', { name: 'Variables' }).click()

		const value = page.locator('#env-val-new')
		await value.fill('b2')
		const hint = page.locator('#env-val-short')
		await expect(hint).toHaveText(
			'Shorter than 4 characters: this value is not masked in build and runtime logs.'
		)
		await expect(value).toHaveAttribute('aria-describedby', 'env-val-short')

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
		{ name: 'error', status: 500, body: '{"error":"failed to decrypt"}' },
		{ name: 'cut-off answer', status: 200, body: '{"key":"OTHER_VAR"' }
	]
	for (const failure of failures) {
		test(`app: add, bulk paste and delete are refused (${failure.name})`, async ({
			page
		}) => {
			const saved: unknown[] = []
			let broken = true
			const env = [
				{ key: 'BUILD_VAR', runtime: false, build_time: true },
				{ key: 'OTHER_VAR', runtime: true, build_time: false }
			]
			await page.route('**/api/apps/app_env', (route) =>
				json(route, 200, { ...app, env })
			)
			await page.route('**/api/apps/app_env/env/reveal', (route) => {
				const { key, scope } = route.request().postDataJSON()
				if (key === 'OTHER_VAR' && broken)
					return route.fulfill({
						status: failure.status,
						contentType: 'application/json',
						body: failure.body
					})
				return json(route, 200, { key, scope, value: `stored-${key}` })
			})
			await page.route('**/api/apps/app_env/env', (route) => {
				const body = route.request().postDataJSON()
				saved.push(body)
				return json(route, 200, {
					env: body.env.map(
						(v: { key: string; runtime: boolean; build_time: boolean }) => ({
							key: v.key,
							runtime: v.runtime,
							build_time: v.build_time
						})
					)
				})
			})

			await page.goto('/login')
			await page.fill('#admin-password', 'correct-password-123')
			await page.click('button[type="submit"]')
			await expect(page).toHaveURL(/\/$/)
			await page.goto('/apps/app_env/variables')
			const alert = page.getByRole('alert').filter({ hasText: 'OTHER_VAR' })
			const refused = async () => {
				await expect(alert.or(page.getByText('Saved. Redeploy'))).toBeVisible()
				expect(saved).toEqual([])
				await expect(alert).toContainText('Nothing was saved')
			}

			await page.getByPlaceholder('KEY').fill('NEW_VAR')
			await page.locator('#env-val-new').fill('new-value')
			await page.getByRole('button', { name: 'Add', exact: true }).click()
			await refused()
			await expect(page.getByPlaceholder('KEY')).toHaveValue('NEW_VAR')
			await assertAxeAA(page, 'refused save')

			await page.reload()
			await page.getByRole('button', { name: 'Delete BUILD_VAR' }).click()
			await refused()

			await page.reload()
			await page.getByRole('button', { name: 'Bulk paste .env' }).click()
			await page.getByRole('textbox').fill('NEW_VAR=new-value')
			await page.getByRole('button', { name: 'Merge & save' }).click()
			await refused()

			// Readable again: the stored values are sent back unchanged.
			broken = false
			await page.getByRole('button', { name: 'Merge & save' }).click()
			await expect(page.getByText('Saved. Redeploy to apply')).toBeVisible()
			expect(saved).toEqual([
				{
					env: [
						{
							key: 'BUILD_VAR',
							value: 'stored-BUILD_VAR',
							runtime: false,
							build_time: true
						},
						{
							key: 'OTHER_VAR',
							value: 'stored-OTHER_VAR',
							runtime: true,
							build_time: false
						},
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
	test('editing another variable keeps the database password reference', async ({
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
		const saved: { env: Record<string, unknown>[] }[] = []
		const revealed: string[] = []
		await page.route('**/api/apps/app_env', (route) =>
			json(route, 200, { ...app, env })
		)
		await page.route('**/api/apps/app_env/env/reveal', (route) => {
			const { key, scope } = route.request().postDataJSON()
			revealed.push(key)
			// The daemon reveals a reference's current value (APP-13).
			const value = key === 'DB_PASSWORD' ? password : `stored-${key}`
			return json(route, 200, { key, scope, value })
		})
		// Answers like the daemon: a reference is listed with its target, a typed variable without.
		await page.route('**/api/apps/app_env/env', (route) => {
			const body = route.request().postDataJSON()
			saved.push(body)
			env = body.env.map(
				(v: {
					key: string
					runtime: boolean
					build_time: boolean
					reference?: { target_kind: string; target_id: string; field: string }
				}) =>
					v.reference
						? {
								key: v.key,
								runtime: true,
								build_time: false,
								reference: { ...v.reference, target_name: 'main' }
							}
						: { key: v.key, runtime: v.runtime, build_time: v.build_time }
			)
			return json(route, 200, { env })
		})

		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)
		const appEnv = waitForAPI(page, '/api/apps/app_env')
		await page.goto('/apps/app_env/variables')
		await appEnv

		await page.getByPlaceholder('KEY').fill('OTHER_VAR')
		await page.locator('#env-val-new').fill('changed-value')
		const put = page.waitForResponse(
			(r) =>
				new URL(r.url()).pathname === '/api/apps/app_env/env' &&
				r.request().method() === 'PUT'
		)
		await page.getByRole('button', { name: 'Add', exact: true }).click()
		const answer = await (await put).json()
		await expect(page.getByText('Saved. Redeploy to apply')).toBeVisible()

		expect(saved).toHaveLength(1)
		expect(JSON.stringify(saved[0])).not.toContain(password)
		const sent = saved[0].env.find((v) => v.key === 'DB_PASSWORD')
		expect(sent).toEqual({
			key: 'DB_PASSWORD',
			value: '',
			runtime: true,
			build_time: false,
			reference: {
				target_kind: 'database',
				target_id: 'db_main',
				field: 'password'
			}
		})
		expect(
			answer.env.find((v: { key: string }) => v.key === 'DB_PASSWORD').reference
		).toEqual(reference)
		expect(revealed).not.toContain('DB_PASSWORD')
	})

	test('EnvEditor filters project rows from PUT payload across add, delete, reference, and bulk paste', async ({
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
			env: Array<{ key: string; value?: string }>
		}> = []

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
						fields: ['url', 'password']
					}
				]
			})
		)
		await page.route('**/api/apps/app_prj_filter/env/reveal', (route) => {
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
				env: Array<{
					key: string
					value?: string
					runtime: boolean
					build_time: boolean
					reference?: unknown
				}>
			}
			putPayloads.push(body)
			envVersion++
			appMeta = body.env.map((v) => {
				if (v.value !== undefined) appValues[v.key] = v.value
				return {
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
			})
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
		await page.goto('/apps/app_prj_filter/variables')
		await expect(page.getByText('TZ')).toBeVisible()
		await expect(page.getByText('PROJECT_ONLY')).toHaveCount(0)

		// 1. Add
		await page.getByPlaceholder('KEY').fill('APP_ADDED')
		await page.locator('#env-val-new').fill('hello-world')
		await page.getByRole('button', { name: 'Add', exact: true }).click()
		await expect.poll(() => putPayloads.length).toBe(1)

		// 2. Insert reference
		await page.getByRole('button', { name: 'Insert reference' }).click()
		await page.getByLabel('Reference variable name').fill('DB_URL')
		await page.getByRole('button', { name: 'Save reference' }).click()
		await expect.poll(() => putPayloads.length).toBe(2)

		// 3. Bulk paste
		await page.getByRole('button', { name: 'Bulk paste .env' }).click()
		await page.locator('textarea').fill('BULK_KEY=bulk-val')
		await page.getByRole('button', { name: 'Merge & save' }).click()
		await expect.poll(() => putPayloads.length).toBe(3)

		// 4. Delete APP_ADDED specifically (not whichever Delete button appears first)
		await page
			.getByRole('button', { name: 'Delete APP_ADDED', exact: true })
			.click()
		await expect.poll(() => putPayloads.length).toBe(4)

		const afterDelete = putPayloads[3].env
		expect(afterDelete.map((v) => v.key)).not.toContain('APP_ADDED')
		expect(afterDelete.find((v) => v.key === 'TZ')?.value).toBe('Asia/Jakarta')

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
})
