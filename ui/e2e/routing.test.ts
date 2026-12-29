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
		const appRt = waitForAPI(page, '/api/apps/app_rt')
		await page.goto('/apps/app_rt')
		await appRt
		const routingGet = waitForAPI(page, '/api/apps/app_rt/routing')
		await page
			.getByRole('navigation', { name: 'App', exact: true })
			.getByRole('link', { name: 'Advanced' })
			.click()
		await page.getByRole('link', { name: 'Visitor protection' }).click()
		await routingGet
		await expect(
			page.getByRole('heading', { name: 'Browser rules' })
		).toBeVisible()
		const compress = page.getByRole('switch', {
			name: 'Make pages load faster'
		})
		await expect(compress).toBeChecked()
		await expect(
			page.getByText('More than 100 pages per second from one address')
		).toBeVisible()
		await expect(page.getByText('Only alice can open it.')).toBeVisible()

		// The rules of the server are the ones that every response carries.
		const preview = page.getByRole('table')
		await expect(preview).toContainText('X-Frame-Options')
		await expect(preview).toContainText('SAMEORIGIN')
		await expect(preview).toContainText('Taken out of every page')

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

		// Custom: prefilled with the defaults; remove one, add a CSP, save.
		await page.getByRole('button', { name: 'Remove X-Frame-Options' }).click()
		await expect(page.getByText('Rule removed')).toBeVisible()
		await expect(preview.getByRole('row').nth(1)).toContainText(
			'Strict-Transport-Security'
		)
		await page.getByRole('button', { name: 'Add rule' }).click()
		const ruleDialog = page.getByRole('dialog', { name: 'Add a browser rule' })
		await ruleDialog.getByLabel('Name').fill('Content-Security-Policy')
		await ruleDialog.getByLabel('Value').fill("default-src 'self'")
		await ruleDialog.getByRole('button', { name: 'Add rule' }).click()
		await expect(page.getByText('Rule added')).toBeVisible()
		await expect(preview).toContainText("default-src 'self'")
		await expect(preview).not.toContainText('SAMEORIGIN')
		const saved = headerPuts.at(-1) as {
			own_headers: boolean
			headers: { name: string; value: string }[]
		}
		expect(saved.own_headers).toBe(true)
		expect(saved.headers.map((h) => h.name)).toEqual([
			'Strict-Transport-Security',
			'X-Content-Type-Options',
			'Referrer-Policy',
			'Permissions-Policy',
			'Server',
			'X-Powered-By',
			'Content-Security-Policy'
		])

		// Turn all off: an empty own list.
		await page.getByText('More options').click()
		await page.getByRole('button', { name: 'Turn all rules off' }).click()
		await expect(
			page.getByText('Pages go out with only the rules that your app sends.')
		).toBeVisible()
		await expect(page.getByText('All rules are off')).toBeVisible()
		expect(headerPuts.at(-1)).toEqual({ own_headers: true, headers: [] })

		// Middleware: compression off, custom rate, a new user with a generated password.
		const people = page.getByRole('dialog', {
			name: 'Ask for a password first'
		})
		await page
			.getByRole('button', { name: 'Change who knows the password' })
			.click()
		await expect(people.getByLabel('Name').first()).toHaveValue('alice')
		await people.getByRole('button', { name: 'Add a person' }).click()
		await people.getByLabel('Name').nth(1).fill('bob')
		const pass = people.getByLabel('Password').nth(1)
		await pass.fill('short')

		// 1) field error from the server, shown at the field.
		await people.getByRole('button', { name: 'Save' }).click()
		await expect(
			people.getByText('Use a password of 12 to 72 characters on one line.')
		).toBeVisible()
		await expect(pass).toHaveAttribute('aria-invalid', 'true')

		// Generate fills a 20-character password and shows it once.
		await people.getByRole('button', { name: 'Make a password' }).nth(1).click()
		await expect(pass).toHaveAttribute('type', 'text')
		expect((await pass.inputValue()).length).toBe(20)
		await expect(
			people.getByText('Copy this password now. dermaga cannot show it again.')
		).toBeVisible()

		// 2) Traefik refusal: the reason is shown and nothing changes in the form.
		await people.getByRole('button', { name: 'Save' }).click()
		await expect(
			people.getByRole('alert').filter({ hasText: 'Traefik' })
		).toContainText('previous route and settings stay in place')
		await assertAxeAA(page, 'Middleware with a Traefik refusal')
		await evidenceShot(page, 'm8b-middleware-refused-1280-light.png')

		// 3) success.
		await people.getByRole('button', { name: 'Save' }).click()
		await expect(people).toBeHidden()
		await expect(page.getByText('Only alice, bob can open it.')).toBeVisible()

		// Each other setting has its own dialog, and sends the rest as it was.
		await compress.click()
		await expect(compress).not.toBeChecked()
		await page
			.getByRole('button', { name: 'Change how much visitors may ask' })
			.click()
		const rate = page.getByRole('dialog', { name: 'Slow down visitors' })
		await rate.getByLabel('Pages per second').fill('10')
		await rate.getByLabel('Short peak').fill('20')
		await rate.getByRole('button', { name: 'Save' }).click()
		await expect(rate).toBeHidden()
		await page
			.getByRole('switch', { name: 'Refuse very large uploads' })
			.click()
		const size = page.getByRole('dialog', { name: 'Refuse large uploads' })
		await size.getByLabel('Largest file').fill('40 MB')
		await size.getByRole('button', { name: 'Save' }).click()
		await expect(
			size.getByText('Write a size from 1 MB to 32 MB.')
		).toBeVisible()
		await size.getByLabel('Largest file').fill('8 MB')
		await size.getByRole('button', { name: 'Save' }).click()
		await expect(size).toBeHidden()
		await page
			.getByRole('switch', { name: 'Allow only some addresses' })
			.click()
		const allow = page.getByRole('dialog', {
			name: 'Allow only some addresses'
		})
		await allow
			.getByLabel('Internet addresses')
			.fill('203.0.113.0/24, 10.0.0.1')
		await allow.getByRole('button', { name: 'Save' }).click()
		await expect(allow).toBeHidden()
		const body = mwPuts.at(-1) as {
			compress: boolean
			rate_limit: string
			rate_average: number
			rate_burst: number
			basic_auth: { username: string; password: string }[]
			ip_allowlist: string[]
			max_body_mb: number
		}
		expect(body.compress).toBe(false)
		expect([body.rate_limit, body.rate_average, body.rate_burst]).toEqual([
			'custom',
			10,
			20
		])
		expect(body.basic_auth[0]).toEqual({ username: 'alice', password: '' })
		expect(body.basic_auth[1].username).toBe('bob')
		const withPassword = mwPuts.findLast(
			(p) => (p as typeof body).basic_auth[1]?.password
		) as typeof body
		expect(withPassword.basic_auth[1].password.length).toBe(20)
		expect(body.basic_auth[1].password).toBe('')
		expect(body.ip_allowlist).toEqual(['203.0.113.0/24', '10.0.0.1'])
		expect(body.max_body_mb).toBe(8)
		await page
			.getByRole('button', { name: 'Change who knows the password' })
			.click()
		await expect(people.getByLabel('Name').nth(1)).toHaveAttribute(
			'readonly',
			''
		)
		await expect(pass).toHaveValue('')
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
		const defsGet = waitForAPI(page, '/api/settings/defaults')
		await page.goto('/settings/defaults')
		await defsGet
		await expect(
			page.getByRole('heading', { name: 'How much an app may use' })
		).toBeVisible()
		await expect(
			page.getByText(
				'They protect visitors and fit almost every website. 1 app follows a change here at once.'
			)
		).toBeVisible()
		await expect(
			page.getByText('2 apps follow a change here at once.')
		).toBeVisible()
		await expect(page.getByLabel('Memory')).toHaveValue('512 MB')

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

		const memory = page.getByLabel('Memory')
		const save = page.getByRole('button', { name: 'Save', exact: true })
		// A size that is no size does not leave the page.
		await memory.fill('lots')
		await save.click()
		await expect(
			page.getByText('Use a size like 512 MB or 1 GB.')
		).toBeVisible()
		expect(puts).toHaveLength(0)

		await memory.fill('1 MB')
		await page.getByRole('switch', { name: 'Do not guess file types' }).click()
		await page.getByText('More options').click()
		await page.getByLabel('Value of header 1').fill('camera=()')
		await save.click()
		await expect(page.getByText('Use a size like 512m or 1g.')).toBeVisible()
		await expect(memory).toHaveAttribute('aria-invalid', 'true')

		await memory.fill('256 MB')
		await save.click()
		await expect(
			page.getByRole('alert').filter({ hasText: 'Traefik' })
		).toContainText('previous defaults stay in place')

		await page.getByRole('switch', { name: 'Slow them down' }).click()
		await save.click()
		await expect(page.getByText('Saved', { exact: true })).toBeVisible()
		const body = puts.at(-1) as {
			memory_limit: string
			rate_limit_off: boolean
			headers: { name: string; value: string }[]
		}
		expect(body.memory_limit).toBe('256m')
		expect(body.rate_limit_off).toBe(true)
		expect(body.headers).toEqual([
			defaultHeaders[0],
			defaultHeaders[2],
			defaultHeaders[3],
			{ name: 'Permissions-Policy', value: 'camera=()' },
			defaultHeaders[5],
			defaultHeaders[6]
		])
	})
})
