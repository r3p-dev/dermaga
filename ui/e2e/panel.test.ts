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

async function getComputedRgb(page: Page, selector: string): Promise<string> {
	return await page.evaluate((sel) => {
		const el = sel === 'body' ? document.body : document.querySelector(sel)
		if (!el) return ''
		const bg = window.getComputedStyle(el).backgroundColor
		const canvas = document.createElement('canvas')
		canvas.width = 1
		canvas.height = 1
		const ctx = canvas.getContext('2d')
		if (!ctx) return bg
		ctx.fillStyle = bg
		ctx.fillRect(0, 0, 1, 1)
		const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data
		return `rgb(${r}, ${g}, ${b})`
	}, selector)
}

async function assertThemeBackgrounds(
	page: Page,
	expectedTheme: 'light' | 'dark'
) {
	const expectedBodyBg =
		expectedTheme === 'dark' ? 'rgb(18, 17, 28)' : 'rgb(255, 255, 255)'
	const expectedCardBg =
		expectedTheme === 'dark' ? 'rgb(18, 17, 28)' : 'rgb(255, 255, 255)'
	const expectedSidebarBg =
		expectedTheme === 'dark' ? 'rgb(18, 17, 28)' : 'rgb(255, 255, 255)'

	const bodyBg = await getComputedRgb(page, 'body')
	expect(bodyBg).toBe(expectedBodyBg)

	if (await page.locator('aside').first().isVisible()) {
		const asideBg = await getComputedRgb(page, 'aside')
		expect(asideBg).toBe(expectedSidebarBg)
	}

	const card = page.locator('.bg-card').first()
	if (await card.isVisible()) {
		await expect(card).toHaveCSS('background-color', expectedCardBg)
	}
}

async function assertAxeAA(page: Page, contextName: string) {
	await settleTransitions(page)
	const results = await new AxeBuilder({ page })
		.withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
		.analyze()

	if (results.violations.length > 0) {
		const violationSummary = results.violations
			.map(
				(v) =>
					`${v.id} (${v.impact}): ${v.description}\n` +
					v.nodes.map((n) => `  - ${n.html}: ${n.failureSummary}`).join('\n')
			)
			.join('\n\n')
		throw new Error(
			`WCAG AA accessibility/contrast violations on ${contextName}:\n${violationSummary}`
		)
	}
}

test.describe('Dermaga Theme & Panel Journeys (M13)', () => {
	test('system preference prefers-color-scheme: dark produces fully dark page without saved choice', async ({
		browser
	}) => {
		const context = await browser.newContext({
			colorScheme: 'dark',
			viewport: { width: 1280, height: 800 }
		})
		const page = await context.newPage()
		await page.goto('/login')

		await expect(page.locator('html')).toHaveClass(/dark/)
		await assertThemeBackgrounds(page, 'dark')
		await assertAxeAA(page, 'Login page on first visit with dark OS preference')
		await context.close()
	})

	test('unauthenticated access redirects to /login', async ({ page }) => {
		await page.goto('/')
		await expect(page).toHaveURL(/.*\/login/)
		await expect(page.locator('h1')).toHaveText('Welcome back')
	})

	test('full panel journeys, theme switching, computed backgrounds, and axe AA contrast', async ({
		page
	}) => {
		test.setTimeout(90_000)
		// 1. Unauthenticated Login page (Light Theme by default)
		await page.setViewportSize({ width: 1280, height: 800 })
		await page.goto('/login')
		await expect(page.locator('h1')).toHaveText('Welcome back')
		await expect(page.locator('img[alt="dermaga"]')).toBeVisible()

		await assertThemeBackgrounds(page, 'light')
		await assertAxeAA(page, 'Login Desktop Light')
		await evidenceShot(page, 'login-desktop-light.png')

		await page.setViewportSize({ width: 375, height: 667 })
		await assertAxeAA(page, 'Login Narrow Light')
		await evidenceShot(page, 'login-narrow-light.png')

		// Set dark theme via localStorage and reload on login
		await page.evaluate(() => {
			localStorage.setItem('theme', 'dark')
		})
		await page.reload()
		await expect(page.locator('html')).toHaveClass(/dark/)

		await page.setViewportSize({ width: 1280, height: 800 })
		await assertThemeBackgrounds(page, 'dark')
		await assertAxeAA(page, 'Login Desktop Dark')
		await evidenceShot(page, 'login-desktop-dark.png')

		await page.setViewportSize({ width: 375, height: 667 })
		await assertAxeAA(page, 'Login Narrow Dark')
		await evidenceShot(page, 'login-narrow-dark.png')

		// 2. Submit invalid password
		await page.setViewportSize({ width: 1280, height: 800 })
		await page.fill('#admin-password', 'wrong-password-test')
		await page.click('button[type="submit"]')

		const alert = page.getByRole('alert')
		await expect(alert).toBeVisible()
		await expect(alert).toContainText('That did not work.')
		await assertAxeAA(page, 'Login Alert Dark')

		// 3. Submit valid password
		await page.fill('#admin-password', 'correct-password-123')
		const serverStatus = waitForAPI(page, '/api/server/status')
		const appsList = waitForAPI(page, '/api/apps')
		await page.click('button[type="submit"]')

		await expect(page).toHaveURL(/\/$/)
		await Promise.all([serverStatus, appsList])
		await expect(page.locator('h1')).toHaveText(
			// Other tests of this worker may have left an app on the daemon.
			/^Let’s put your first app online$|websites? (is|are)? ?online|not online yet$|getting ready$/
		)
		await expect(page).toHaveTitle('Home • dermaga')
		await expect(page.locator('aside img[alt="dermaga"]')).toBeVisible()

		await assertThemeBackgrounds(page, 'dark')
		await assertAxeAA(page, 'Dashboard Desktop Dark')
		await evidenceShot(page, 'dashboard-desktop-dark.png')

		await page.setViewportSize({ width: 375, height: 667 })
		await assertAxeAA(page, 'Dashboard Narrow Dark')
		await evidenceShot(page, 'dashboard-narrow-dark.png')

		// Switch Dashboard to Light Theme via sidebar toggle
		await page.setViewportSize({ width: 1280, height: 800 })
		await page
			.locator('button[aria-label="Switch to light mode"]:visible')
			.click()
		await expect(page.locator('html')).not.toHaveClass(/dark/)
		await assertThemeBackgrounds(page, 'light')
		await assertAxeAA(page, 'Dashboard Desktop Light')
		await evidenceShot(page, 'dashboard-desktop-light.png')

		await page.setViewportSize({ width: 375, height: 667 })
		await assertAxeAA(page, 'Dashboard Narrow Light')
		await evidenceShot(page, 'dashboard-narrow-light.png')

		// 4. Navigate to Deployments and Domains
		await page.setViewportSize({ width: 1280, height: 800 })
		const deployments = waitForAPI(page, '/api/deployments')
		await page.locator('aside a[href="/deployments"]:visible').click()
		await expect(page).toHaveURL(/\/deployments$/)
		await deployments
		await expect(page.locator('h1')).toHaveText('Deployments')
		await assertAxeAA(page, 'Deployments Desktop Light')
		await evidenceShot(page, 'deployments-desktop-light.png')

		const domains = waitForAPI(page, '/api/domains')
		await page.locator('aside a[href="/domains"]:visible').click()
		await expect(page).toHaveURL(/\/domains$/)
		await domains
		await expect(page.locator('h1')).toHaveText('Domains')
		await assertAxeAA(page, 'Domains Desktop Light')

		// 5. Navigate to Activity directly (old /audit-logs path is removed)
		const auditLogs = waitForAPI(page, '/api/audit-logs')
		await page.locator('aside a[href="/activity"]:visible').click()
		await expect(page).toHaveURL(/\/activity$/)
		await auditLogs
		await expect(page.locator('h1')).toHaveText('Activity')
		await expect(page.locator('main tbody tr').first()).toBeVisible()

		await assertThemeBackgrounds(page, 'light')
		await assertAxeAA(page, 'Activity Desktop Light')
		await evidenceShot(page, 'activity-desktop-light.png')

		await page.setViewportSize({ width: 375, height: 667 })
		await assertAxeAA(page, 'Activity Narrow Light')
		await evidenceShot(page, 'activity-narrow-light.png')

		// Check filters (AUD-2)
		await page.setViewportSize({ width: 1280, height: 800 })
		for (const [now, next] of [
			['Everyone', 'You'],
			['Last 7 days', 'All time']
		]) {
			await page.getByRole('button', { name: now }).click()
			await page.getByRole('menuitemradio', { name: next, exact: true }).click()
			await expect(page.getByRole('button', { name: next })).toBeVisible()
		}
		await expect(
			page.getByRole('button', { name: 'All projects' })
		).toBeVisible()
		await expect(page.locator('main tbody tr').first()).toBeVisible()

		// Switch Activity to Dark Theme
		await page.setViewportSize({ width: 1280, height: 800 })
		await page
			.locator('button[aria-label="Switch to dark mode"]:visible')
			.click()
		await expect(page.locator('html')).toHaveClass(/dark/)
		await assertThemeBackgrounds(page, 'dark')
		await assertAxeAA(page, 'Activity Desktop Dark')
		await evidenceShot(page, 'activity-desktop-dark.png')

		// 6. Logout
		await page.locator('button[aria-label="Sign out"]:visible').click()
		await expect(page).toHaveURL(/.*\/login/)
	})
})
