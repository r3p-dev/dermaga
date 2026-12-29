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

test.describe('System page & Automatic checks (M9b: DASH-1, DISK-3, DOC-1)', () => {
	test('System page, Cleanup action, Automatic checks, desktop+narrow light+dark', async ({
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
		// The title tells the news of the real checks (DOC-1).
		const { checks } = await (
			await page.request.get('/api/settings/health')
		).json()
		await expect(page.locator('h1')).toHaveText(
			checks.some((c: { status: string }) => c.status === 'fail')
				? /^Your server needs you$|^\d+ things on your server need you$/
				: 'Your server is healthy'
		)
		const fine = checks.filter((c: { status: string }) => c.status === 'ok')
		await page
			.getByRole('button', {
				name: new RegExp(`^Show the ${fine.length} fine checks?$`)
			})
			.click()
		await expect(
			page.getByRole('heading', { name: 'What takes up space' })
		).toBeVisible()
		await page.getByText('Technical details').click()
		await expect(page.getByText('Podman', { exact: true })).toBeVisible()

		await assertAxeAA(page, 'Server Desktop Light')

		// Trigger Clean up
		await page.getByRole('button', { name: 'Clean up old versions' }).click()
		const clean = page.getByRole('dialog', { name: 'Clean up old versions?' })
		await expect(clean).toContainText(/This frees about [\d.]+ \w+\./, {
			timeout: 30_000
		})
		await clean.getByRole('button', { name: 'Clean up' }).click()
		await expect(page.getByText(/^[\d.]+ \w+ freed$/)).toBeVisible({
			timeout: 30_000
		})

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

		await page.setViewportSize({ width: 1280, height: 800 })
		const runChecks = page.getByRole('button', { name: /^Check(ing…| again)$/ })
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

		// Settings -> Automatic checks
		const auto = waitForAPI(page, '/api/settings/checks')
		await page.goto('/settings/checks')
		await auto
		await expect(page.getByText('Watch the free space')).toBeVisible()
		await assertAxeAA(page, 'Automatic checks Desktop Dark')

		// Narrow Light
		await page
			.locator('button[aria-label="Switch to light mode"]:visible')
			.click()
		await page.setViewportSize({ width: 375, height: 667 })
		await assertAxeAA(page, 'Automatic checks Narrow Light')
	})
})
