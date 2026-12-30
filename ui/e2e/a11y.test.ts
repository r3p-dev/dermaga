import { expect, test, type Page } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { settleTransitions } from './helpers'

async function checkAxeLightAndDark(page: Page, label: string) {
	await page.evaluate(() => document.documentElement.classList.remove('dark'))
	await settleTransitions(page)
	const light = await new AxeBuilder({ page })
		.withTags(['wcag2a', 'wcag2aa'])
		.analyze()
	expect(light.violations, `${label} (light)`).toEqual([])

	await page.evaluate(() => document.documentElement.classList.add('dark'))
	await settleTransitions(page)
	const dark = await new AxeBuilder({ page })
		.withTags(['wcag2a', 'wcag2aa'])
		.analyze()
	expect(dark.violations, `${label} (dark)`).toEqual([])
}

async function walkKeyboard(page: Page, steps = 6) {
	const visited = new Set<string>()
	for (let i = 0; i < steps; i++) {
		await page.keyboard.press('Tab')
		const tag = await page.evaluate(() => {
			const el = document.activeElement
			if (!el || el === document.body) return 'BODY'
			return `${el.tagName}:${(el.textContent ?? '').trim().slice(0, 24)}`
		})
		if (tag !== 'BODY') visited.add(tag)
	}
	expect(visited.size).toBeGreaterThan(0)
}

test('axe AA and keyboard walk on every panel page', async ({ page }) => {
	test.setTimeout(180_000)

	// 1. Login page
	await page.goto('/login')
	await page.getByLabel('Password').waitFor()
	await checkAxeLightAndDark(page, '/login')
	await walkKeyboard(page, 4)

	// Sign in
	await page.getByLabel('Password').fill('correct-password-123')
	await page.getByRole('button', { name: 'Sign in' }).click()
	await page.waitForURL('/')

	// 2. Main navigation pages. The layout shows <main> while the session check is still running and
	// renders the page (and its <title>) only afterwards; a slow session answer must not let axe scan
	// a page without its title (CI run 49018088827, /server).
	await page.route('**/api/auth/session', async (route) => {
		await new Promise((resolve) => setTimeout(resolve, 1500))
		await route.continue()
	})
	for (const path of [
		'/',
		'/projects',
		'/deployments',
		'/domains',
		'/activity',
		'/server',
		'/apps/new',
		'/settings'
	]) {
		await page.goto(path)
		await page.locator('main').waitFor()
		await expect(page).toHaveTitle(/ • dermaga$/)
		await checkAxeLightAndDark(page, path)
		await walkKeyboard(page, 6)
	}

	// 3. Command palette keyboard open & Escape close
	await page.goto('/')
	await page.locator('h1').waitFor()
	await page.keyboard.press('Control+k')
	await expect(page.getByPlaceholder(/Type a name, an address/i)).toBeVisible()
	await page.keyboard.press('Escape')
	await expect(
		page.getByPlaceholder(/Type a name, an address/i)
	).not.toBeVisible()

	// 4. Settings tabs (except Updates which runs on Chromium in updates.test.ts)
	await page.goto('/settings')
	const tabs = page.getByRole('navigation', { name: 'Settings' })
	for (const tab of [
		'General',
		'Password & security',
		'Signed-in devices',
		'GitHub',
		'New app defaults',
		'Automatic checks',
		'Alerts'
	]) {
		await tabs.getByRole('link', { name: tab }).click()
		await expect(tabs.getByRole('link', { name: tab })).toHaveAttribute(
			'aria-current',
			'page'
		)
		await expect(page.getByText(/^Loading/)).toHaveCount(0)
		await settleTransitions(page)
		await checkAxeLightAndDark(page, `Settings: ${tab}`)
		await walkKeyboard(page, 4)
	}
})
