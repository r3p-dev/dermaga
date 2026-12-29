import { test, expect, type Page } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { settleTransitions, waitForAPI } from './helpers'

async function evidenceShot(page: Page, name: string): Promise<void> {
	const milestone = process.env.EVIDENCE_MILESTONE
	if (!milestone) return
	await page.screenshot({
		path: `../tmp/evidence/${milestone}/screenshots/${name}`
	})
}

async function assertAxeAA(page: Page, contextName: string) {
	await settleTransitions(page)
	const results = await new AxeBuilder({ page })
		.withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
		.analyze()
	if (results.violations.length > 0) {
		const summary = results.violations
			.map(
				(v) =>
					`${v.id} (${v.impact}): ${v.description}\n` +
					v.nodes.map((n) => `  - ${n.html}: ${n.failureSummary}`).join('\n')
			)
			.join('\n\n')
		throw new Error(`WCAG AA violations on ${contextName}:\n${summary}`)
	}
}

test.describe('Settings & Narrow Audit Log (M4b: LAP-3, ADM-4, ADM-5, SEC-10, CONVENTIONS §5.2)', () => {
	test('Settings tabs (Access, Security, Panel) and narrow Audit Log stacked rows', async ({
		page
	}) => {
		await page.setViewportSize({ width: 1280, height: 800 })
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)

		// Navigate to Settings -> General (LAP-3 + Panel domain)
		const panelGet = waitForAPI(page, '/api/settings/panel')
		await page.locator('aside a[href="/settings"]:visible').click()
		await expect(page).toHaveURL(/\/settings$/)
		await panelGet
		await expect(page.locator('h1')).toHaveText('Settings')
		await expect(
			page.getByRole('heading', { name: 'Panel domain' })
		).toBeVisible()
		await expect(page.locator('text=Recovery tunnel (SSH)')).toBeVisible()
		await assertAxeAA(page, 'Settings General tab (light, desktop)')
		await evidenceShot(page, 'm4b-settings-general-light-desktop.png')

		// Settings -> Sessions (ADM-5)
		const sessions = waitForAPI(page, '/api/auth/sessions')
		await page.getByRole('link', { name: 'Sessions' }).click()
		await expect(page).toHaveURL(/\/settings\/sessions$/)
		await sessions
		await expect(page.locator('text=Active sessions')).toBeVisible()
		await assertAxeAA(page, 'Settings Sessions tab (light, desktop)')
		await evidenceShot(page, 'm4b-settings-sessions-light-desktop.png')

		// Settings -> Security (dark mode)
		await page
			.locator('button[aria-label="Switch to dark mode"]:visible')
			.click()
		const accessGet = waitForAPI(page, '/api/auth/session')
		await page.getByRole('link', { name: 'Security' }).click()
		await expect(page).toHaveURL(/\/settings\/security$/)
		await accessGet
		await expect(
			page.getByRole('heading', { name: 'Panel password' })
		).toBeVisible()
		await assertAxeAA(page, 'Settings Security tab (dark, desktop)')
		await evidenceShot(page, 'm4b-settings-security-dark-desktop.png')

		// Narrow Activity stacked rows (375x812, no horizontal scroll)
		await page.setViewportSize({ width: 375, height: 812 })
		const auditLogs = waitForAPI(page, '/api/audit-logs')
		await page.goto('/activity')
		await auditLogs
		await expect(page.locator('main .bg-card').first()).toBeVisible()
		const hasOverflow = await page.evaluate(
			() => document.documentElement.scrollWidth > window.innerWidth
		)
		expect(hasOverflow).toBe(false)
		await assertAxeAA(page, 'Audit Log stacked rows (dark, narrow)')
		await evidenceShot(page, 'm4b-audit-logs-narrow-dark.png')
	})
})

test.describe('2FA banner and the separate password (ADM-7, ADM-4)', () => {
	test('ADM-7: a two-step sign-in reminder on every page until TOTP is on; ADM-4: the panel password is separate', async ({
		page
	}) => {
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)
		for (const [path, href] of [
			['/', '/two-factor'],
			['/deployments', '/settings/security'],
			['/settings', '/settings/security']
		]) {
			await page.goto(path)
			const link = page.getByRole('link', { name: 'Set up two-step sign-in' })
			await expect(link, path).toBeVisible()
			await expect(link).toHaveAttribute('href', href)
		}
		// "Not now" is for this visit only.
		await page.getByRole('button', { name: 'Not now' }).click()
		await expect(
			page.getByRole('link', { name: 'Set up two-step sign-in' })
		).toHaveCount(0)
		await page.reload()
		await page.getByRole('link', { name: 'Set up two-step sign-in' }).click()
		await expect(
			page.getByRole('heading', { name: 'Panel password' })
		).toBeVisible()
		await expect(
			page.getByText("separate from the server's Linux password")
		).toBeVisible()

		// With TOTP on, the banner is gone.
		await page.route('**/api/auth/session', async (route) => {
			const res = await route.fetch()
			const body = await res.json()
			await route.fulfill({
				response: res,
				json: { ...body, totp_enabled: true }
			})
		})
		await page.goto('/deployments')
		await expect(page.locator('h1')).toBeVisible()
		await expect(
			page.getByRole('link', { name: 'Set up two-step sign-in' })
		).toHaveCount(0)
	})
})

test.describe('Settings -> Panel (M12b: INST-13, GHA-9)', () => {
	test('the hook domain is suggested, a refusal is shown as the server says it, a save names the new address', async ({
		page
	}) => {
		const puts: string[] = []
		let state = {
			panel_domain: '',
			suggested: 'hooks.example.com',
			server_ip: '203.0.113.10',
			on_panel_domain: false,
			webhook_url: 'https://hooks.example.com/hooks/github-app'
		}
		await page.route('**/api/settings/panel', async (route) => {
			if (route.request().method() === 'GET') {
				await route.fulfill({ json: state })
				return
			}
			const body = route.request().postDataJSON() as { domain: string }
			puts.push(body.domain)
			if (puts.length === 1) {
				await route.fulfill({
					status: 502,
					json: {
						error:
							'Traefik did not load the panel route, so the previous one stays in place: timeout'
					}
				})
				return
			}
			state = {
				...state,
				panel_domain: body.domain,
				suggested: '',
				webhook_url: `https://${body.domain}/hooks/github-app`
			}
			await route.fulfill({ json: state })
		})
		await page.setViewportSize({ width: 1280, height: 800 })
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)

		await page.goto('/settings')
		await expect(page.locator('#panel-domain')).toHaveValue('hooks.example.com')
		await expect(
			page.getByText('Use it as the panel domain and the webhook stays')
		).toBeVisible()
		for (const theme of ['light', 'dark'] as const) {
			for (const width of [1280, 375]) {
				await page.setViewportSize({ width, height: 800 })
				await page.evaluate((t) => {
					document.documentElement.classList.toggle('dark', t === 'dark')
					localStorage.setItem('theme', t)
				}, theme)
				await assertAxeAA(page, `Settings Panel ${width} ${theme}`)
				await evidenceShot(page, `m12b-settings-panel-${width}-${theme}.png`)
			}
		}
		await page.setViewportSize({ width: 1280, height: 800 })

		await page.click('button:has-text("Save domain")')
		await expect(
			page.getByRole('alert').filter({ hasText: 'Traefik did not load' })
		).toContainText('the previous one stays in place')
		await page.click('button:has-text("Save domain")')
		await expect(
			page.getByRole('status').filter({ hasText: 'The panel answers on' })
		).toContainText('https://hooks.example.com')
		await expect(
			page.getByText('https://hooks.example.com/hooks/github-app')
		).toBeVisible()
		expect(puts).toEqual(['hooks.example.com', 'hooks.example.com'])
	})
})
