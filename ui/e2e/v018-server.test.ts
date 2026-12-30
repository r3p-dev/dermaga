import { readFileSync } from 'node:fs'
import { expect, test, type Page } from './fixtures'
import { api, checkAxe, checkLayout, PASSWORD, signIn, SIZES } from './helpers'

// Everything here runs on the real daemon; only the world outside is a stand-in (e2e/host).
test.use({ hostTools: true })

let made = 0
const fresh = (base: string) =>
	`${base}-${test.info().workerIndex}-${Date.now().toString(36)}${made++}`

const newApp = async (page: Page, name: string, project_id: string) =>
	(
		await api<{ app: { id: string } }>(page, 'POST', '/api/apps', {
			name,
			project_id,
			source_type: 'image',
			image_ref: 'registry.example.test/org/search:1.2',
			image_digest: 'sha256:' + 'a'.repeat(64),
			port: 7700,
			health_type: 'none',
			internal_only: true
		})
	).app.id

const choose = async (page: Page, now: string | RegExp, next: string) => {
	await page.getByRole('main').getByRole('button', { name: now }).click()
	await page.getByRole('menuitemradio', { name: next, exact: true }).click()
}

test('Activity: the filters count and show only what matches, and the file has the same rows (AUD-2)', async ({
	page
}) => {
	await signIn(page)
	const one = fresh('one')
	const two = fresh('two')
	for (const [name, count] of [
		[one, 9],
		[two, 1]
	] as const) {
		const { id } = await api<{ id: string }>(page, 'POST', '/api/projects', {
			name,
			description: ''
		})
		for (let i = 0; i < count; i++) await newApp(page, `${name}-${i}`, id)
	}
	await page.goto('/activity')
	const rows = page.getByRole('main').locator('tbody tr')
	const pages = page.getByRole('navigation', { name: 'Pages' })
	// The search starts a moment after the typing, and shows page 1 again.
	const searched = page.waitForResponse((r) => r.url().includes('q=Added'))
	await page.getByLabel('Search activity').fill('Added')
	await searched
	await choose(page, 'All projects', one)
	await expect(rows).toHaveCount(8)
	await expect(rows.filter({ hasText: `Added ${one}-` })).toHaveCount(8)
	await expect(rows.filter({ hasText: two })).toHaveCount(0)
	const total = Number(
		/of (\d+)/.exec((await pages.textContent()) ?? '')?.[1] ?? 0
	)
	expect(total).toBeGreaterThanOrEqual(9)

	// The file has the rows of the filter, not only those of this page.
	const waiting = page.waitForEvent('download')
	await page.getByRole('button', { name: 'Download as a table' }).click()
	const lines = readFileSync(await (await waiting).path(), 'utf8')
		.trim()
		.split('\n')
	expect(lines).toHaveLength(total + 1)
	expect(lines.filter((l) => l.includes(two))).toEqual([])

	// Another project starts on its first page, and the count is its own.
	await pages.getByRole('button', { name: 'Page 2' }).click()
	await expect(rows).toHaveCount(total - 8)
	await choose(page, new RegExp(`: ${one}$`), two)
	await expect(rows.filter({ hasText: `Added ${two}-0` })).toHaveCount(1)
	await expect(rows.filter({ hasText: one })).toHaveCount(0)

	// The panel did nothing with these by itself.
	await choose(page, 'Everyone', 'GitHub')
	await expect(page.getByText('Nothing matches')).toBeVisible()
})

test('Alerts: saved for each channel, and the test really arrives (NOTIF)', async ({
	page,
	mail
}) => {
	await signIn(page)
	await page.goto('/settings/alerts')
	await page.getByRole('button', { name: 'Set up email' }).click()
	const dialog = page.getByRole('dialog', { name: 'Alerts by email' })
	await dialog.getByLabel('Send to').fill('me@example.test')
	await dialog.getByLabel('Server').fill('localhost')
	await dialog.getByLabel('Port').fill(String(mail.port))
	await dialog.getByLabel('User name').fill('postman')
	await dialog.getByLabel('Password').fill('mail-secret-1')
	await dialog.getByRole('button', { name: 'Save' }).click()
	await expect(dialog).toHaveCount(0)

	await page.getByRole('button', { name: 'Test email' }).click()
	await expect(
		page.getByText('Sent to me@example.test. Look in your mailbox')
	).toBeVisible()
	expect(mail.letters).toHaveLength(1)
	expect(mail.letters[0]).toMatchObject({
		login: 'postman mail-secret-1',
		to: '<me@example.test>'
	})

	// A switch is saved for its own channel only.
	const byMail = page.getByRole('switch', {
		name: 'A new version went online by email'
	})
	const before = await byMail.isChecked()
	await byMail.click()
	await expect(
		page.getByText(
			`A new version went online: ${before ? 'off' : 'on'} by email`
		)
	).toBeVisible()
	const saved = await api<{ events: Record<string, unknown> }>(
		page,
		'GET',
		'/api/settings/notifications'
	)
	expect(saved.events.deploy_succeeded).toMatchObject({ email: !before })
	expect(JSON.stringify(saved)).not.toContain('mail-secret-1')
	await page.reload()
	await expect(byMail).toBeChecked({ checked: !before })

	// Changing something else keeps the password.
	await page.getByRole('button', { name: 'Change email' }).click()
	await expect(dialog.getByLabel('Password')).toHaveValue('')
	await dialog.getByLabel('Send to').fill('you@example.test')
	await dialog.getByRole('button', { name: 'Save' }).click()
	await expect(dialog).toHaveCount(0)
	await page.getByRole('button', { name: 'Test email' }).click()
	await expect.poll(() => mail.letters.length).toBe(2)
	expect(mail.letters[1]).toMatchObject({
		login: 'postman mail-secret-1',
		to: '<you@example.test>'
	})

	// A chat address on this server is refused, so the panel cannot be used to reach it.
	await page.getByRole('button', { name: 'Set up chat app' }).click()
	const chat = page.getByRole('dialog', { name: 'Alerts in a chat app' })
	await chat.getByLabel('Webhook address').fill('https://127.0.0.1/hook-secret')
	await chat.getByRole('button', { name: 'Save' }).click()
	await expect(chat.getByRole('alert')).toBeVisible()
	expect(
		JSON.stringify(await api(page, 'GET', '/api/settings/notifications'))
	).not.toContain('hook-secret')
})

test('Signed-in devices: one device is signed out, the others stay (ADM-5)', async ({
	page,
	browser,
	baseURL
}) => {
	await signIn(page)
	const other = await browser.newContext({
		baseURL,
		userAgent:
			'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Version/18.0 Mobile/15E148 Safari/604.1'
	})
	const phone = await other.newPage()
	await signIn(phone)
	await page.goto('/settings/sessions')
	const row = page.getByRole('row').filter({ hasText: 'iPhone' })
	await expect(row).toContainText('127.0.0.1')
	await row.getByRole('button', { name: /^Sign out iPhone/ }).click()
	await page
		.getByRole('dialog', { name: 'Sign out this device?' })
		.getByRole('button', { name: 'Sign out' })
		.click()
	await expect(row).toHaveCount(0)
	await phone.goto('/')
	await expect(phone).toHaveURL(/\/login/)
	await page.reload()
	await expect(page.getByText('This device')).toBeVisible()
	await other.close()
})

test('Password & security: a blocked address is listed and unblocked (ADM-2)', async ({
	page,
	playwright,
	baseURL
}) => {
	await signIn(page)
	const guesser = await playwright.request.newContext({
		baseURL,
		extraHTTPHeaders: { Origin: baseURL! }
	})
	const guess = (password: string) =>
		guesser.post('/api/auth/login', { data: { password } })
	await expect
		.poll(async () => (await guess('wrong-password-1')).status())
		.toBe(429)
	await page.goto('/settings/security')
	await page.getByRole('button', { name: 'View blocked' }).click()
	const dialog = page.getByRole('dialog', { name: 'Blocked addresses' })
	await expect(dialog.getByText('127.0.0.1')).toBeVisible()
	await expect(dialog).toContainText(/wrong tries\. Has to wait until/)
	await dialog.getByRole('button', { name: 'Unblock all' }).click()
	await expect(
		page.getByText('Nobody is blocked now', { exact: true })
	).toBeVisible()
	expect((await guess(PASSWORD)).status()).toBe(200)
	await guesser.dispose()
})

test('Automatic checks: a switch stays as it was left', async ({ page }) => {
	await signIn(page)
	await page.goto('/settings/checks')
	const disk = page.getByRole('switch', { name: 'Watch the free space' })
	await expect(disk).toBeChecked()
	await disk.click()
	await expect(page.getByText('Watch the free space is off')).toBeVisible()
	await page.reload()
	await expect(disk).not.toBeChecked()
	await disk.click()
	await expect(page.getByText('Watch the free space is on')).toBeVisible()
})

test('Server: what is ready shows while apt, Podman and the checks are still at work (UX-1)', async ({
	page
}) => {
	await signIn(page)
	let go = () => {}
	const held = new Promise<void>((resolve) => (go = resolve))
	for (const path of ['**/api/system/details', '**/api/settings/health'])
		await page.route(path, async (route) => {
			await held
			await route.continue()
		})
	await page.goto('/server')
	const main = page.getByRole('main')
	await expect(main.getByText('Processor')).toBeVisible()
	await expect(main.getByRole('button', { name: 'Check again' })).toBeDisabled()
	await expect(main.getByText('Checking your server…')).toHaveCount(1)
	await expect(main.getByText('Measuring…')).toHaveCount(1)
	const sidebar = page.getByRole('complementary', { name: 'Sidebar' })
	for (const [width, height] of SIZES) {
		await page.setViewportSize({ width, height })
		// The navigation of the last size still shows for a moment after a resize.
		if (width < 640) await expect(sidebar).toHaveCount(0)
		else
			await expect(sidebar).toHaveCSS('width', width < 1024 ? '80px' : '248px')
		await checkLayout(page, `/server still loading ${width}`, width < 640)
	}
	await checkAxe(page, '/server still loading')
	go()
	await expect(main.getByText('App versions')).toBeVisible()
	await expect(
		main.getByRole('button', { name: /^Show the \d+ fine checks?$/ })
	).toBeVisible()
	await expect(main.getByText(/^(Checking|Measuring)/)).toHaveCount(0)
	await expect(main.getByRole('button', { name: 'Check again' })).toBeEnabled()
})

test('Server, Activity and Settings: every size, light and dark, with the keyboard (UX-1, UX-2)', async ({
	page
}) => {
	test.setTimeout(240_000)
	await signIn(page)
	for (const path of [
		'/server',
		'/activity',
		'/settings',
		'/settings/security',
		'/settings/sessions',
		'/settings/github',
		'/settings/defaults',
		'/settings/checks',
		'/settings/alerts',
		'/settings/updates'
	]) {
		for (const [width, height] of SIZES) {
			// Loaded at this size: right after a resize the navigation of the other size still shows.
			await page.setViewportSize({ width, height })
			await page.goto(path)
			await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
			await expect(page.getByText(/^Loading/)).toHaveCount(0)
			// The checks and the sizes of the server follow later; the test below holds them back.
			await expect(page.getByText(/^(Checking|Measuring)/)).toHaveCount(0, {
				timeout: 20_000
			})
			await checkLayout(page, `${path} ${width}`, width < 640)
			if (width === 390 || width === 1280)
				await checkAxe(page, `${path} ${width}`)
		}
	}

	// Every dialog opens and closes with the keyboard and gives the focus back.
	for (const [path, button, title] of [
		['/server', 'Clean up old versions', 'Clean up old versions?'],
		['/settings/security', 'View blocked', 'Blocked addresses'],
		['/settings/github', 'Disconnect', 'Disconnect GitHub?'],
		['/settings/alerts', /email$/, 'Alerts by email'],
		['/settings/alerts', /chat app$/, 'Alerts in a chat app']
	] as const) {
		await page.goto(path)
		const opener = page
			.getByRole('main')
			.getByRole('button', { name: button })
			.last()
		await opener.focus()
		await page.keyboard.press('Enter')
		const dialog = page.getByRole('dialog', { name: title })
		await expect(dialog).toBeVisible()
		await checkAxe(page, `${path} ${title}`)
		await page.keyboard.press('Escape')
		await expect(dialog).toHaveCount(0)
		await expect(opener).toBeFocused()
	}
})
