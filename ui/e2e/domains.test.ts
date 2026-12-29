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
	id: 'app_dm',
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

const dnsWaiting = {
	domain: 'new.example.com',
	server_ip: '203.0.113.10',
	a_records: [],
	aaaa_records: [],
	a_matches: false,
	aaaa_mismatch: false,
	warning:
		'No A record found yet. Create an A record for new.example.com pointing to 203.0.113.10.'
}

function domains() {
	const list = [
		{
			domain: 'shop.example.com',
			role: 'primary',
			path_prefix: '',
			strip_prefix: false,
			dns_verified: true,
			certificate: {
				status: 'active',
				expires_at: '2027-02-25T04:31:50Z',
				expiring_soon: false
			}
		},
		{
			domain: 'www.shop.example.com',
			role: 'redirect',
			path_prefix: '',
			strip_prefix: false,
			dns_verified: true,
			certificate: { status: 'requesting', expiring_soon: false }
		},
		{
			domain: 'new.example.com',
			role: 'alias',
			path_prefix: '',
			strip_prefix: false,
			dns_verified: false,
			dns: dnsWaiting,
			certificate: { status: 'waiting_dns', expiring_soon: false }
		},
		{
			domain: 'old.example.net',
			role: 'redirect',
			path_prefix: '',
			strip_prefix: false,
			dns_verified: true,
			certificate: {
				status: 'failed',
				expiring_soon: false,
				reason:
					'The certificate authority could not reach this server on port 80 in time.',
				fix: 'Check that the A record points to this server and that no firewall or proxy blocks port 80, then press Check again.',
				detail:
					'acme: error: 400 :: urn:ietf:params:acme:error:connection :: context deadline exceeded',
				next_retry_at: '2026-11-27T05:31:00Z'
			}
		}
	]
	return {
		domains: list,
		server_ip: '203.0.113.10',
		panel_domain: '',
		live: true
	}
}

test.describe('M8a: Domains tab, certificate status, panel domain and dashboard warnings (APP-2, APP-10, TLS-2–TLS-5, UI-3, UI-8)', () => {
	test('domain rows, add with www redirect, make primary, Traefik refusal, check again, prefix error', async ({
		page
	}) => {
		test.setTimeout(120_000)
		const puts: unknown[] = []
		let checks = 0
		let state: ReturnType<typeof domains> = domains()
		let refuseNext: 'field' | 'traefik' | null = 'field'

		await page.route('**/api/apps/app_dm', (route) => json(route, 200, app))
		await page.route('**/api/domains/check', (route) =>
			json(route, 200, {
				domain: 'api.example.com',
				matches: false,
				expected_ip: '203.0.113.10',
				message: 'No A record found yet.'
			})
		)
		await page.route('**/api/apps/app_dm/domains/check', async (route) => {
			checks++
			await json(route, 200, state)
		})
		await page.route('**/api/apps/app_dm/domains', async (route) => {
			if (route.request().method() === 'GET') {
				await json(route, 200, state)
				return
			}
			const body = route.request().postDataJSON() as {
				domains: {
					domain: string
					role: string
					path_prefix: string
					strip_prefix: boolean
				}[]
			}
			puts.push(body)
			const wrong = body.domains.findIndex((d) => d.path_prefix === '/blog/')
			if (wrong >= 0) {
				await json(route, 400, {
					error: 'validation failed',
					fields: {
						[`path_prefix.${wrong}`]:
							'Use a path like /blog: it starts with /, has no spaces and does not end with /.'
					}
				})
				return
			}
			if (refuseNext === 'field') {
				refuseNext = null
				await json(route, 400, {
					error: 'validation failed',
					fields: { 'domains.4': 'This domain already belongs to another app.' }
				})
				return
			}
			if (refuseNext === 'traefik') {
				refuseNext = null
				await json(route, 502, {
					error:
						'Traefik did not load the new route, so the previous route and settings stay in place: middleware "x@file" does not exist'
				})
				return
			}
			// Keep known domains with their new role; new ones wait for DNS.
			state = {
				...state,
				domains: body.domains.map((d) => {
					const known = state.domains.find((x) => x.domain === d.domain)
					return known
						? { ...known, ...d }
						: {
								...d,
								dns_verified: false,
								dns: { ...dnsWaiting, domain: d.domain },
								certificate: { status: 'waiting_dns', expiring_soon: false }
							}
				})
			}
			await json(route, 200, state)
		})

		await page.setViewportSize({ width: 1280, height: 900 })
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		const dashStatus = waitForAPI(page, '/api/server/status')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)
		await dashStatus

		{
			const appDm = waitForAPI(page, '/api/apps/app_dm')
			await page.goto('/apps/app_dm')
			await appDm
		}
		{
			const domainsGet = waitForAPI(page, '/api/apps/app_dm/domains')
			await page
				.getByRole('navigation', { name: 'App', exact: true })
				.getByRole('link', { name: 'Domains' })
				.click()
			await domainsGet
		}
		await expect(
			page.getByRole('row').filter({ hasText: 'Main address' })
		).toContainText('Works, secure')
		await page.getByText('More options').click()
		await expect(
			page.getByText('shop.example.com, until 25 Feb 2027')
		).toBeVisible()
		await expect(
			page.getByRole('row').filter({ hasText: 'www.shop.example.com' })
		).toContainText('Getting a secure connection')
		await expect(
			page.getByRole('row').filter({ hasText: 'new.example.com' })
		).toContainText('Waiting for your domain provider')
		const record = page.locator('section').filter({
			has: page.getByRole('heading', {
				name: 'new.example.com does not point here yet'
			})
		})
		await expect(record).toContainText('Add this record')
		await expect(record.getByText('new', { exact: true })).toBeVisible()
		await expect(record.getByText('203.0.113.10').first()).toBeVisible()
		await expect(
			page.getByText('could not reach this server on port 80 in time')
		).toBeVisible()
		await expect(
			page.getByText('Visitors cannot open it until this works.')
		).toContainText(/tries again by itself:\s+.*\d\d:\d\d\./)

		for (const theme of ['light', 'dark'] as const) {
			for (const width of [1280, 375]) {
				await page.setViewportSize({ width, height: 900 })
				await setTheme(page, theme)
				await assertAxeAA(page, `Domains tab ${width} ${theme}`)
				await evidenceShot(page, `m8a-domains-${width}-${theme}.png`)
			}
		}
		await page.setViewportSize({ width: 1280, height: 900 })
		await setTheme(page, 'light')

		// Check again (the whole app at once).
		await page.getByRole('button', { name: 'Check now' }).first().click()
		await expect(
			page.getByText('Checked. Not every address works yet')
		).toBeVisible()
		expect(checks).toBe(1)

		// Add a domain with its www redirect; first save gets a field error.
		await page.getByRole('button', { name: 'Add address' }).click()
		const addDialog = page.getByRole('dialog', { name: 'Add an address' })
		await addDialog.locator('#address-name').fill('api.example.com')
		await expect(
			addDialog.getByText('It does not point here yet. You can still add it.')
		).toBeVisible()
		await addDialog.getByText('More options').click()
		await addDialog.getByLabel('Also add www.api.example.com').check()
		await addDialog.getByRole('button', { name: 'Add address' }).click()
		await expect(
			addDialog.getByText('This domain already belongs to another app.')
		).toBeVisible()
		await addDialog.getByRole('button', { name: 'Add address' }).click()
		await expect(addDialog).toBeHidden()
		await expect(
			page.getByRole('row').filter({ hasText: 'www.api.example.com' })
		).toBeVisible()
		const whole = { path_prefix: '', strip_prefix: false }
		expect(puts.at(-1)).toEqual({
			domains: [
				{ domain: 'shop.example.com', role: 'primary', ...whole },
				{ domain: 'www.shop.example.com', role: 'redirect', ...whole },
				{ domain: 'new.example.com', role: 'alias', ...whole },
				{ domain: 'old.example.net', role: 'redirect', ...whole },
				{ domain: 'api.example.com', role: 'alias' },
				{ domain: 'www.api.example.com', role: 'redirect' }
			]
		})

		// Make primary from the row.
		await page.getByRole('button', { name: 'More for new.example.com' }).click()
		await page
			.getByRole('menuitem', { name: 'Make it the main address' })
			.click()
		await expect(
			page.getByText('new.example.com is the main address now')
		).toBeVisible()
		const roles = (
			puts.at(-1) as { domains: { domain: string; role: string }[] }
		).domains
		expect(roles.find((d) => d.domain === 'new.example.com')?.role).toBe(
			'primary'
		)
		expect(roles.find((d) => d.domain === 'shop.example.com')?.role).toBe(
			'alias'
		)
		// Traefik refuses: the reason is shown and nothing changes.
		refuseNext = 'traefik'
		await page
			.getByRole('button', { name: 'More for shop.example.com' })
			.click()
		await page.getByRole('menuitem', { name: 'Remove' }).click()
		const removeDialog = page.getByRole('dialog', {
			name: 'Remove this address?'
		})
		await removeDialog.getByRole('button', { name: 'Remove' }).click()
		await expect(page.getByText('Traefik did not load')).toContainText(
			'previous route and settings stay in place: middleware "x@file" does not exist'
		)
		await expect(
			page.getByText('shop.example.com', { exact: true }).first()
		).toBeVisible()
		await assertAxeAA(page, 'Domains tab with a Traefik refusal')
		await evidenceShot(page, 'm8a-domains-refused-1280-light.png')
		await removeDialog.getByRole('button', { name: 'Cancel' }).click()

		// Path prefix error next to its field.
		await page
			.getByRole('textbox', { name: 'Only for pages under' })
			.fill('/blog/')
		await page.getByRole('button', { name: 'Save', exact: true }).click()
		await expect(
			page.getByText('it starts with /, has no spaces')
		).toBeVisible()
		await expect(
			page.getByRole('textbox', { name: 'Only for pages under' })
		).toHaveAttribute('aria-invalid', 'true')
		// Only the chosen address got it; the others keep their pages.
		expect(
			(puts.at(-1) as { domains: { path_prefix: string }[] }).domains.filter(
				(d) => d.path_prefix
			)
		).toHaveLength(1)
	})

	test('the panel domain is refused before saving (APP-2, PNL-1)', async ({
		page
	}) => {
		const puts: unknown[] = []
		await page.route('**/api/apps/app_dm', (route) => json(route, 200, app))
		await page.route('**/api/apps/app_dm/domains', async (route) => {
			if (route.request().method() !== 'GET')
				puts.push(route.request().postDataJSON())
			await json(route, 200, { ...domains(), panel_domain: 'www.example.com' })
		})
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		const dashStatus = waitForAPI(page, '/api/server/status')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)
		await dashStatus
		{
			const appDm = waitForAPI(page, '/api/apps/app_dm')
			await page.goto('/apps/app_dm')
			await appDm
		}
		{
			const domainsGet = waitForAPI(page, '/api/apps/app_dm/domains')
			await page
				.getByRole('navigation', { name: 'App', exact: true })
				.getByRole('link', { name: 'Domains' })
				.click()
			await domainsGet
		}
		await page.getByRole('button', { name: 'Add address' }).click()
		const dialog = page.getByRole('dialog', { name: 'Add an address' })
		const addBtn = dialog.getByRole('button', { name: 'Add address' })
		const refusal = dialog.getByText(
			'www.example.com opens this panel, so an app cannot use it.'
		)
		await dialog.locator('#address-name').fill('WWW.example.com.')
		await addBtn.click()
		await expect(refusal).toBeVisible()
		await dialog.locator('#address-name').fill('example.com')
		await expect(refusal).toBeHidden()
		await dialog.getByText('More options').click()
		await dialog.getByLabel('Also add www.example.com').check()
		await addBtn.click()
		await expect(refusal).toBeVisible()
		expect(puts).toEqual([])
	})

	test('dashboard certificate warning and panel domain certificate (TLS-4, TLS-5)', async ({
		page
	}) => {
		await page.route('**/api/server/status', (route) =>
			json(route, 200, {
				version: 'v0.8.0-test',
				commit: 'abc1234',
				started_at: new Date().toISOString(),
				uptime_sec: 60,
				database_ok: true,
				schema_version: 6,
				daemon_rss: 15 * 1048576,
				certificate_warnings: [
					'The certificate for shop.example.com expires in 6 days (3 Dec 2026) and has not been renewed.'
				]
			})
		)
		await page.route('**/api/settings/panel', (route) =>
			json(route, 200, {
				panel_domain: 'panel.example.com',
				server_ip: '203.0.113.10',
				on_panel_domain: false,
				webhook_url: 'https://panel.example.com/hooks/github-app',
				dns_check: {
					domain: 'panel.example.com',
					server_ip: '203.0.113.10',
					a_records: ['203.0.113.10'],
					aaaa_records: [],
					a_matches: true,
					aaaa_mismatch: false
				},
				certificate: {
					status: 'active',
					expires_at: '2027-02-25T04:31:50Z',
					expiring_soon: false
				}
			})
		)
		await page.setViewportSize({ width: 1280, height: 900 })
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		const dashStatus = waitForAPI(page, '/api/server/status')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)
		await dashStatus
		await expect(
			page
				.getByRole('region', { name: 'Worth doing' })
				.getByRole('listitem')
				.filter({ hasText: 'The certificate for' })
		).toContainText('The certificate for shop.example.com expires in 6 days')
		for (const theme of ['light', 'dark'] as const) {
			for (const width of [1280, 375]) {
				await page.setViewportSize({ width, height: 900 })
				await setTheme(page, theme)
				await assertAxeAA(
					page,
					`Dashboard certificate warning ${width} ${theme}`
				)
				await evidenceShot(
					page,
					`m8a-dashboard-cert-warning-${width}-${theme}.png`
				)
			}
		}
		await page.setViewportSize({ width: 1280, height: 900 })
		await setTheme(page, 'light')
		const panelGet = waitForAPI(page, '/api/settings/panel')
		await page.goto('/settings')
		await panelGet
		await expect(
			page.getByText('Secure until 25 Feb 2027. It renews by itself.')
		).toBeVisible()
		await assertAxeAA(page, 'Panel domain certificate')
		await evidenceShot(page, 'm12b-panel-cert-1280-light.png')
	})
})
