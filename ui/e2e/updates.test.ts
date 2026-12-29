import { test, expect, type Page, type Route } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { settleTransitions, waitForAPI } from './helpers'

// Settings → Updates (UPD-1–UPD-3), mockup B. The release page is never contacted in tests: the
// update API is answered here with the shapes the server returns.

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

const base = {
	state: 'idle',
	current: 'v0.10.0-rc.1',
	arch: 'amd64',
	message: ''
}
const release = {
	tag: 'v0.10.0-rc.2',
	prerelease: true,
	published_at: '2026-12-03T10:00:00Z',
	url: 'https://github.com/r3p-dev/dermaga/releases/tag/v0.10.0-rc.2',
	notes:
		'### Fixed\n- Something small.\n\n### Upgrade\n- **No Traefik restart**: nothing in Traefik changes.',
	upgrade_notes: '- **No Traefik restart**: nothing in Traefik changes.'
}

async function login(page: Page) {
	await page.goto('/login')
	await page.fill('#admin-password', 'correct-password-123')
	await page.click('button[type="submit"]')
	await expect(page).toHaveURL(/\/$/)
}

test.describe('Settings -> Updates (UPD-1, UPD-2, UPD-3)', () => {
	test('check, release notes, confirm, restart, result; desktop+narrow light+dark', async ({
		page
	}) => {
		test.setTimeout(90_000)
		let checks = 0
		let applied = ''
		let polls = 0
		await page.route('**/api/updates', (route) => {
			if (!applied) return json(route, 200, { ...base })
			polls++
			if (polls === 1) return route.abort('connectionrefused') // dermaga is restarting
			if (polls === 2) return json(route, 200, { ...base, state: 'restarting' })
			return json(route, 200, {
				...base,
				current: 'v0.10.0-rc.2',
				last_result: {
					outcome: 'updated',
					from: 'v0.10.0-rc.1',
					to: 'v0.10.0-rc.2',
					reason: '',
					database_restored: false,
					finished_at: new Date(Date.now() + 1000).toISOString()
				}
			})
		})
		await page.route('**/api/updates/check', (route) => {
			checks++
			return json(route, 200, {
				...base,
				checked_at: new Date().toISOString(),
				available: release
			})
		})
		await page.route('**/api/updates/apply', async (route) => {
			applied = route.request().postDataJSON().tag
			return json(route, 202, {
				...base,
				state: 'downloading',
				checked_at: new Date().toISOString(),
				available: release
			})
		})

		await page.setViewportSize({ width: 1280, height: 800 })
		await login(page)
		{
			const updatesGet = waitForAPI(page, '/api/updates')
			await page.goto('/settings/updates')
			await updatesGet
		}
		await expect(
			page.getByRole('heading', { name: 'You have dermaga 0.10.0-rc.1' })
		).toBeVisible()
		// Nothing was checked, so the page does not say that this is the newest one.
		await expect(page.getByText('newest version')).toHaveCount(0)
		expect(checks, 'nothing is checked before the click').toBe(0)
		await assertAxeAA(page, 'Updates before check, desktop light')

		await page.getByRole('button', { name: 'Check for updates' }).click()
		await expect(page.getByTestId('update-available')).toContainText(
			'dermaga 0.10.0-rc.2 is ready'
		)
		await expect(page.getByTestId('update-current')).toHaveText('0.10.0-rc.1')
		await expect(page.getByTestId('update-available')).toContainText(
			'This is a test version.'
		)
		await expect(page.getByTestId('release-notes')).toContainText(
			'Something small.'
		)
		await expect(page.getByTestId('upgrade-notes')).toContainText(
			'No Traefik restart'
		)
		await expect(page.getByRole('link', { name: 'Read more' })).toHaveAttribute(
			'href',
			release.url
		)
		await assertAxeAA(page, 'Updates available, desktop light')
		await evidenceShot(page, 'updates-available-1280-light.png')

		await page.getByRole('button', { name: 'Update now' }).click()
		const dialog = page.getByRole('dialog', {
			name: 'Update dermaga to 0.10.0-rc.2?'
		})
		await expect(dialog).toBeVisible()
		await setTheme(page, 'dark')
		await assertAxeAA(page, 'Update confirm dialog, desktop dark')
		await evidenceShot(page, 'updates-confirm-1280-dark.png')
		await dialog.getByRole('button', { name: 'Update now' }).click()
		expect(applied).toBe('v0.10.0-rc.2')

		await expect(page.getByTestId('update-last')).toContainText('Went well', {
			timeout: 15_000
		})
		await expect(page.getByTestId('update-last')).toContainText(
			'0.10.0-rc.1 to 0.10.0-rc.2'
		)
		await expect(
			page.getByRole('heading', { name: 'You have dermaga 0.10.0-rc.2' })
		).toBeVisible()
		await expect(page.getByText('newest version')).toHaveCount(0)
		expect(
			polls,
			'the page kept asking through the restart'
		).toBeGreaterThanOrEqual(3)
		await assertAxeAA(page, 'Updates done, desktop dark')

		await page.setViewportSize({ width: 375, height: 667 })
		const overflow = await page.evaluate(
			() => document.documentElement.scrollWidth > window.innerWidth
		)
		expect(overflow).toBe(false)
		await assertAxeAA(page, 'Updates done, narrow dark')
		await evidenceShot(page, 'updates-done-375-dark.png')
	})

	test('refusals, failed check and a restored update are shown', async ({
		page
	}) => {
		const restored = {
			outcome: 'restored',
			from: 'v0.10.0-rc.1',
			to: 'v0.10.0-rc.2',
			reason: 'v0.10.0-rc.2 did not answer within 1m0s',
			database_restored: true,
			finished_at: '2026-12-03T10:05:00Z'
		}
		await page.route('**/api/updates', (route) =>
			json(route, 200, { ...base, last_result: restored })
		)
		let first = true
		await page.route('**/api/updates/check', (route) => {
			if (first) {
				first = false
				return json(route, 502, {
					error: 'could not reach the release page: api.github.com answered 503'
				})
			}
			return json(route, 200, {
				...base,
				checked_at: new Date().toISOString(),
				available: release,
				last_result: restored // the server always returns the last result
			})
		})
		await page.route('**/api/updates/apply', (route) =>
			json(route, 409, {
				error: 'A deployment is queued. Update when it has finished.'
			})
		)

		await page.setViewportSize({ width: 1280, height: 800 })
		await login(page)
		{
			const updatesGet = waitForAPI(page, '/api/updates')
			await page.goto('/settings/updates')
			await updatesGet
		}
		await expect(page.getByTestId('update-last')).toContainText(
			'Did not work, the old version came back'
		)
		await expect(page.getByTestId('update-last')).toContainText(
			'v0.10.0-rc.2 did not answer within 1m0s'
		)
		await expect(page.getByTestId('update-last')).toContainText(
			'The panel data came back from the backup'
		)

		await page.getByRole('button', { name: 'Check for updates' }).click()
		await expect(
			page.getByRole('alert').filter({ hasText: 'release page' })
		).toBeVisible()

		await page.getByRole('button', { name: 'Check for updates' }).click()
		await page.getByRole('button', { name: 'Update now' }).click()
		await page
			.getByRole('dialog')
			.getByRole('button', { name: 'Update now' })
			.click()
		await expect(
			page.getByRole('alert').filter({ hasText: 'A deployment is queued' })
		).toBeVisible()
		await expect(page.getByTestId('update-last')).toContainText(
			'the old version came back'
		)
		await assertAxeAA(page, 'Updates refused, desktop light')
		await page.setViewportSize({ width: 375, height: 667 })
		await assertAxeAA(page, 'Updates refused, narrow light')
		await evidenceShot(page, 'updates-restored-refused-375-light.png')
	})
})

// Found on dermaga-vm with v0.10.0-rc.1: the two SHA-256 values of a refused download did not wrap
// and ran out of the card.
test('a refusal with SHA-256 values stays inside its card', async ({
	page
}) => {
	const sha = 'a'.repeat(64)
	await page.route('**/api/updates', (route) =>
		json(route, 200, {
			...base,
			state: 'failed',
			message: `Update to v0.10.0-rc.90 refused: checksum not verified: dermaga-linux-amd64 of v0.10.0-rc.90 has SHA-256 ${sha}, checksums.txt says ${'b'.repeat(64)}. Nothing was changed.`
		})
	)
	await page.setViewportSize({ width: 1280, height: 800 })
	await login(page)
	await page.goto('/settings/updates')
	const alert = page
		.getByRole('alert')
		.filter({ hasText: 'Nothing was changed' })
	await expect(alert).toBeVisible()
	for (const width of [1280, 375]) {
		await page.setViewportSize({ width, height: 800 })
		const overflow = await alert.evaluate(
			(el) => el.scrollWidth - el.clientWidth
		)
		expect(
			overflow,
			`alert overflows its box by ${overflow}px at ${width}`
		).toBeLessThanOrEqual(0)
	}
})
