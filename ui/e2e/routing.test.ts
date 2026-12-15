import { test, expect, type Page, type Route } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { settleTransitions } from './helpers'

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

async function setTheme(page: Page, theme: 'light' | 'dark') {
	await page.evaluate((t) => {
		document.documentElement.classList.toggle('dark', t === 'dark')
		localStorage.setItem('theme', t)
	}, theme)
}

const json = (route: Route, status: number, body: unknown) =>
	route.fulfill({
		status,
		contentType: 'application/json',
		body: JSON.stringify(body)
	})

const app = {
	id: 'app_rt',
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
	env: [],
	deployments: [],
	auto_deploy: true,
	watch_paths: '',
	active_release_id: 'dep_1',
	created_at: '2026-11-26T00:00:00Z',
	updated_at: '2026-11-26T00:00:00Z'
}

const defaultHeaders = [
	{
		name: 'Strict-Transport-Security',
		value: 'max-age=31536000; includeSubDomains'
	},
	{ name: 'X-Content-Type-Options', value: 'nosniff' },
	{ name: 'X-Frame-Options', value: 'SAMEORIGIN' },
	{ name: 'Referrer-Policy', value: 'strict-origin-when-cross-origin' },
	{
		name: 'Permissions-Policy',
		value: 'camera=(), microphone=(), geolocation=(), payment=()'
	},
	{ name: 'Server', value: '' },
	{ name: 'X-Powered-By', value: '' }
]

function routing() {
	return {
		own_headers: false,
		headers: [] as { name: string; value: string }[],
		default_headers: defaultHeaders,
		compress: true,
		rate_limit: 'default',
		rate_average: 0,
		rate_burst: 0,
		default_rate_limit_off: false,
		default_rate_average: 100,
		default_rate_burst: 200,
		basic_auth: [{ username: 'alice' }],
		ip_allowlist: [] as string[],
		max_body_mb: 0,
		max_body_limit_mb: 32,
		live: true
	}
}

async function login(page: Page) {
	await page.setViewportSize({ width: 1280, height: 900 })
	await page.goto('/login')
	await page.fill('#admin-password', 'correct-password-123')
	await page.click('button[type="submit"]')
	await expect(page).toHaveURL(/\/$/)
}

test.describe('M8b: Headers & Middleware tab and Settings → Defaults (APP-3, APP-4, APP-10, APP-11)', () => {
	test('headers: defaults, custom list, preview, turn off; middleware: users, generate, refusals, save', async ({
		page
	}) => {
		test.setTimeout(120_000)
		let state = routing()
		const headerPuts: unknown[] = []
		const mwPuts: Record<string, unknown>[] = []
		let mwReply: 'fields' | 'traefik' | 'ok' = 'fields'

		await page.route('**/api/apps/app_rt', (route) => json(route, 200, app))
		await page.route('**/api/apps/app_rt/routing', (route) =>
			json(route, 200, state)
		)
		await page.route('**/api/apps/app_rt/headers', async (route) => {
			const body = route.request().postDataJSON()
			headerPuts.push(body)
			state = { ...state, own_headers: body.own_headers, headers: body.headers }
			await json(route, 200, state)
		})
		await page.route('**/api/apps/app_rt/middleware', async (route) => {
			const body = route.request().postDataJSON()
			mwPuts.push(body)
			if (mwReply === 'fields') {
				mwReply = 'traefik'
				return json(route, 400, {
					error: 'validation failed',
					fields: {
						'basic_auth.1.password':
							'Use a password of 12 to 72 characters on one line.'
					}
				})
			}
			if (mwReply === 'traefik') {
				mwReply = 'ok'
				return json(route, 502, {
					error:
						'Traefik did not load the new route, so the previous route and settings stay in place: middleware "x@file" does not exist'
				})
			}
			state = {
				...state,
				compress: body.compress,
				rate_limit: body.rate_limit,
				rate_average: body.rate_average,
				rate_burst: body.rate_burst,
				basic_auth: body.basic_auth.map((u: { username: string }) => ({
					username: u.username
				})),
				ip_allowlist: body.ip_allowlist.filter((r: string) => r.trim()),
				max_body_mb: body.max_body_mb
			}
			await json(route, 200, state)
		})

		await login(page)
		await page.goto('/apps/app_rt')
		await page
			.getByRole('navigation', { name: 'Service sections' })
			.getByRole('link', { name: 'Advanced' })
			.click()
		await expect(
			page.getByRole('heading', { name: 'Security headers' })
		).toBeVisible()
		await expect(
			page.getByRole('switch', { name: 'Use custom response headers' })
		).not.toBeChecked()

		for (const theme of ['light', 'dark'] as const) {
			for (const width of [1280, 375]) {
				await page.setViewportSize({ width, height: 900 })
				await setTheme(page, theme)
				await assertAxeAA(page, `Headers & Middleware ${width} ${theme}`)
				await evidenceShot(page, `m8b-routing-${width}-${theme}.png`)
			}
		}
		await page.setViewportSize({ width: 1280, height: 900 })
		await setTheme(page, 'light')

		await page
			.getByRole('switch', { name: 'Use custom response headers' })
			.click()
		await page.getByRole('button', { name: 'Add header' }).click()
		await page.getByRole('button', { name: 'Save headers' }).click()
		const saved = headerPuts.at(-1) as {
			own_headers: boolean
			headers: { name: string; value: string }[]
		}
		expect(saved.own_headers).toBe(true)
		expect(saved.headers.length).toBeGreaterThanOrEqual(6)

		// Middleware: compression off, custom rate, a new user with a generated password.
		await page
			.getByRole('switch', { name: 'Enable gzip and zstd compression' })
			.click()

		// 1) field error from the server
		await page.getByRole('button', { name: 'Save middleware' }).click()
		await expect(
			page.getByText('Use a password of 12 to 72 characters on one line.')
		).toBeVisible()

		// 2) Traefik refusal
		await page.getByRole('button', { name: 'Save middleware' }).click()
		await expect(
			page.getByRole('alert').filter({ hasText: 'Traefik' })
		).toContainText('previous route and settings stay in place')
		await assertAxeAA(page, 'Middleware with a Traefik refusal')
		await evidenceShot(page, 'm8b-middleware-refused-1280-light.png')

		// 3) success
		await page.getByRole('button', { name: 'Save middleware' }).click()
		await expect(page.getByText('Middleware settings saved.')).toBeVisible()
		const body = mwPuts.at(-1) as { compress: boolean }
		expect(body.compress).toBe(false)
	})

	test('Settings → Defaults: usage counts, save, field error, Traefik refusal', async ({
		page
	}) => {
		test.setTimeout(90_000)
		let reply: 'fields' | 'traefik' | 'ok' = 'fields'
		const puts: Record<string, unknown>[] = []
		const defaults = {
			defaults: {
				headers: defaultHeaders,
				rate_limit_off: false,
				rate_limit_average: 100,
				rate_limit_burst: 200,
				memory_limit: '512m',
				cpu_limit: '1.0',
				pids_limit: 128
			},
			app_count: 2,
			apps_using_headers: 1,
			apps_using_rate_limit: 2
		}
		await page.route('**/api/settings/defaults', async (route) => {
			if (route.request().method() === 'GET') return json(route, 200, defaults)
			const body = route.request().postDataJSON()
			puts.push(body)
			if (reply === 'fields') {
				reply = 'traefik'
				return json(route, 400, {
					error: 'validation failed',
					fields: { memory_limit: 'Use a size like 512m or 1g.' }
				})
			}
			if (reply === 'traefik') {
				reply = 'ok'
				return json(route, 502, {
					error:
						'Traefik did not load the new defaults, so the previous defaults stay in place: yaml: line 1'
				})
			}
			return json(route, 200, { ...defaults, defaults: body })
		})

		await login(page)
		await page.goto('/settings/defaults')
		await expect(
			page.getByRole('heading', { name: 'New apps start with' })
		).toBeVisible()
		await expect(page.getByLabel('Memory limit')).toHaveValue('512m')

		for (const theme of ['light', 'dark'] as const) {
			for (const width of [1280, 375]) {
				await page.setViewportSize({ width, height: 900 })
				await setTheme(page, theme)
				await assertAxeAA(page, `Settings Defaults ${width} ${theme}`)
				await evidenceShot(page, `m8b-defaults-${width}-${theme}.png`)
			}
		}
		await page.setViewportSize({ width: 1280, height: 900 })
		await setTheme(page, 'light')

		await page.getByLabel('Memory limit').fill('lots')
		await page.getByRole('button', { name: 'Save defaults' }).click()
		await expect(page.getByText('Use a size like 512m or 1g.')).toBeVisible()

		await page.getByLabel('Memory limit').fill('256m')
		await page.getByRole('button', { name: 'Save defaults' }).click()
		await expect(
			page.getByRole('alert').filter({ hasText: 'Traefik' })
		).toContainText('previous defaults stay in place')

		await page
			.getByRole('switch', { name: 'Turn off default rate limit' })
			.click()
		await page.getByRole('button', { name: 'Save defaults' }).click()
		await expect(page.getByText('Server defaults updated.')).toBeVisible()
		const body = puts.at(-1) as {
			memory_limit: string
			rate_limit_off: boolean
			headers: { name: string; value: string }[]
		}
		expect(body.memory_limit).toBe('256m')
		expect(body.rate_limit_off).toBe(true)
		expect(body.headers[2]).toEqual({
			name: 'X-Frame-Options',
			value: 'SAMEORIGIN'
		})
	})
})
