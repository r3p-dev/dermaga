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

test.describe('Settings -> GitHub (M5a: GHA-1, GHA-3, GHA-6, GHA-8)', () => {
	test('panel domain blocker, connect only on the panel domain, URL notice, connected repos desktop+narrow light+dark, and typed disconnect (GHA-9)', async ({
		page
	}) => {
		await page.setViewportSize({ width: 1280, height: 800 })
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)

		// 1. Settings -> GitHub without a panel domain (the real daemon has none): blocked
		const ghGet = waitForAPI(page, '/api/settings/github')
		await page.goto('/settings/github')
		await ghGet
		await expect(
			page.getByText('Connecting needs a web address for this panel.')
		).toBeVisible()
		await expect(
			page.getByRole('button', { name: 'Connect GitHub' })
		).toBeDisabled()
		await assertAxeAA(page, 'Settings GitHub blocked (light, desktop)')

		// The notice leads to the address of the panel
		await page.getByRole('link', { name: 'Add one' }).click()
		await expect(page.locator('#panel-domain')).toBeVisible()

		// 2. Through the tunnel: a link to the panel domain instead of Connect GitHub
		let onPanel = false
		await page.route('**/api/settings/github', async (route) => {
			if (route.request().method() === 'GET') {
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: JSON.stringify({
						connected: false,
						hook_domain: '',
						panel_domain: 'panel.example.com',
						on_panel_domain: onPanel,
						installations: [],
						repositories: []
					})
				})
				return
			}
			await route.continue()
		})

		await page.getByRole('link', { name: 'GitHub' }).click()
		await expect(
			page.getByRole('link', {
				name: 'Open the panel at panel.example.com'
			})
		).toHaveAttribute('href', 'https://panel.example.com/settings/github')
		await expect(page.locator('button:has-text("Connect GitHub")')).toHaveCount(
			0
		)
		await assertAxeAA(
			page,
			'Settings GitHub through the tunnel (light, desktop)'
		)

		// on the panel domain: the guided card names the panel domain's URLs
		onPanel = true
		await page.reload()
		await expect(
			page.getByText('GitHub opens and asks for your permission.')
		).toBeVisible()
		await expect(page.getByText('Yours is panel.example.com.')).toBeVisible()
		await expect(
			page.locator('button:has-text("Connect GitHub")')
		).toBeEnabled()
		await assertAxeAA(page, 'Settings GitHub guided card (light, desktop)')
		await evidenceShot(page, 'm5a-github-connect-light-desktop.png')

		// 3. Connected state with installations, repositories, and last delivery
		let noticeShown = true
		await page.route(
			'**/api/settings/github/url-notice/dismiss',
			async (route) => {
				noticeShown = false
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: '{"success":true}'
				})
			}
		)
		await page.unroute('**/api/settings/github')
		await page.route('**/api/settings/github', async (route) => {
			if (route.request().method() === 'GET') {
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: JSON.stringify({
						connected: true,
						hook_domain: '',
						panel_domain: 'panel.example.com',
						on_panel_domain: true,
						webhook_url: 'https://panel.example.com/hooks/github-app',
						url_notice: noticeShown
							? {
									settings_url: 'https://github.com/settings/apps/dermaga-vm',
									homepage_url: 'https://panel.example.com',
									callback_url:
										'https://panel.example.com/settings/github/callback',
									setup_url:
										'https://panel.example.com/settings/github/install-callback'
								}
							: undefined,
						app: {
							id: 12345,
							slug: 'dermaga-vm',
							name: 'Dermaga VM',
							html_url: 'https://github.com/apps/dermaga-vm',
							install_url:
								'https://github.com/apps/dermaga-vm/installations/new'
						},
						installations: [
							{
								id: 99,
								account_login: 'r3p-dev',
								account_type: 'User',
								repository_selection: 'selected',
								html_url: 'https://github.com/settings/installations/99'
							}
						],
						repositories: [
							{
								id: 1,
								installation_id: 99,
								full_name: 'r3p-dev/dermaga-test-app',
								owner: 'r3p-dev',
								name: 'dermaga-test-app',
								private: true,
								default_branch: 'main',
								html_url: 'https://github.com/r3p-dev/dermaga-test-app',
								used_by: [
									{
										app_id: 'app_1',
										app: 'shop',
										project: 'Default',
										branch: 'release'
									}
								]
							}
						],
						last_delivery: null
					})
				})
				return
			}
			if (route.request().method() === 'DELETE') {
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: JSON.stringify({
						success: true,
						delete_app_url: 'https://github.com/apps/dermaga-vm/advanced'
					})
				})
				return
			}
			await route.continue()
		})

		await page.reload()
		await expect(page.getByText('Connected to GitHub')).toBeVisible()
		await expect(
			page.getByText('Account r3p-dev. dermaga can read 1 project.')
		).toBeVisible()
		const repo = page
			.getByRole('row')
			.filter({ hasText: 'r3p-dev/dermaga-test-app' })
		await expect(repo.getByRole('cell').nth(1)).toHaveText('release')
		await expect(
			repo
				.getByRole('cell')
				.nth(2)
				.getByRole('link', { name: 'shop in Default' })
		).toHaveAttribute('href', '/apps/app_1')
		for (const url of [
			'https://panel.example.com',
			'https://panel.example.com/settings/github/callback',
			'https://panel.example.com/settings/github/install-callback'
		])
			await expect(page.getByText(url, { exact: true })).toBeVisible()
		await assertAxeAA(page, 'Settings GitHub connected (light, desktop)')
		await evidenceShot(page, 'm5a-github-connected-light-desktop.png')

		// 4. Dark mode + narrow viewport (375x812) stacked repository rows
		await page.locator('button[aria-label^="Switch to "]:visible').click()
		await page.setViewportSize({ width: 375, height: 812 })
		const hasOverflow = await page.evaluate(
			() => document.documentElement.scrollWidth > window.innerWidth
		)
		expect(hasOverflow).toBe(false)
		await assertAxeAA(page, 'Settings GitHub connected (dark, narrow)')
		await evidenceShot(page, 'm5a-github-connected-dark-narrow.png')

		await page.getByRole('button', { name: 'I changed it' }).click()
		await expect(
			page.getByText('GitHub still has the old address.')
		).toHaveCount(0)

		// 5. Typed-confirmation Disconnect
		await page.getByRole('button', { name: 'Disconnect' }).click()
		const discDialog = page.getByRole('dialog')
		const discBtn = discDialog.getByRole('button', { name: 'Disconnect' })
		await expect(discBtn).toBeDisabled()
		await discDialog.locator('input').fill('DISCONNECT')
		await expect(discBtn).toBeEnabled()
	})
})
