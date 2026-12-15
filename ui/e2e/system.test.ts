import { test, expect, type Page } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { settleTransitions, waitForAPI } from './helpers'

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

test.describe('System page & Settings -> Health (M9b: DASH-1, DISK-3, DOC-1)', () => {
	test('System page, Cleanup action, Settings -> Health, desktop+narrow light+dark', async ({
		page
	}) => {
		test.setTimeout(90_000)

		await page.setViewportSize({ width: 1280, height: 800 })
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)

		// Navigate via Server sidebar link
		const systemInfo = waitForAPI(page, '/api/system')
		await page.locator('aside a[href="/server"]:visible').click()
		await expect(page).toHaveURL(/\/server$/)
		await systemInfo
		await expect(page.locator('h1')).toHaveText('Server')
		await expect(page.locator('text=Versions')).toBeVisible()
		await expect(
			page.getByRole('heading', { name: 'Disk usage' })
		).toBeVisible()
		await expect(
			page.locator('text=Podman images, containers, and build cache')
		).toBeVisible()

		await assertAxeAA(page, 'Server Desktop Light')

		// Trigger Clean up
		await page.click('button:has-text("Clean up unused")')
		await expect(page.locator('text=Reclaimed')).toBeVisible()

		// Narrow + Dark theme on Server
		await page
			.locator('button[aria-label="Switch to dark mode"]:visible')
			.click()
		await page.setViewportSize({ width: 375, height: 667 })
		const overflow = await page.evaluate(
			() => document.documentElement.scrollWidth > window.innerWidth
		)
		expect(overflow).toBe(false)
		await assertAxeAA(page, 'Server Narrow Dark')

		// Settings -> Health
		await page.setViewportSize({ width: 1280, height: 800 })
		const health = waitForAPI(page, '/api/settings/health')
		await page.goto('/settings/health')
		await health
		await expect(page.locator('text=Host health checks')).toBeVisible()
		const runChecks = page.getByRole('button', { name: 'Run checks' })
		await expect(runChecks).toBeEnabled()
		// The first frame after the checks finish must show the button at full contrast: a faded-in
		// opacity (disabled:opacity-50 animated by `transition`) failed axe when it caught that frame.
		const firstFrameOpacity = runChecks.evaluate(
			(b: HTMLButtonElement) =>
				new Promise<string>((resolve) => {
					new MutationObserver(() => {
						if (!b.disabled)
							requestAnimationFrame(() => resolve(getComputedStyle(b).opacity))
					}).observe(b, { attributes: true, attributeFilter: ['disabled'] })
				})
		)
		await runChecks.click()
		expect(await firstFrameOpacity).toBe('1')
		await assertAxeAA(page, 'Settings Health Desktop Dark')

		// Narrow Light on Health
		await page
			.locator('button[aria-label="Switch to light mode"]:visible')
			.click()
		await page.setViewportSize({ width: 375, height: 667 })
		await assertAxeAA(page, 'Settings Health Narrow Light')
	})
})
