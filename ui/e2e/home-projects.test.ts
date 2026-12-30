import type {
	AppSummary,
	GlobalDeploymentItem,
	NotificationItem
} from '../src/lib/types/api'
import { expect, test, type Page } from './fixtures'
import {
	api,
	checkAxe,
	checkLayout,
	PASSWORD,
	settleTransitions,
	signIn,
	SIZES
} from './helpers'

// Sign-in, projects, shared variables and paging run on the real daemon. The list of apps and the bell
// are answered here: a running, a stopped and an updating app need containers this suite does not start.

const newProject = (page: Page, name: string) =>
	api<{ id: string; name: string }>(page, 'POST', '/api/projects', {
		name,
		description: ''
	})
const deleteProject = (page: Page, p: { id: string; name: string }) =>
	api(page, 'DELETE', `/api/projects/${p.id}`, { confirm_name: p.name })

const running = {
	state: 'running',
	uptime_sec: 60,
	restart_count: 0,
	gave_up: false,
	crashes: 0,
	crash_window_sec: 0
}

function app(name: string, over: Partial<AppSummary> = {}): AppSummary {
	return {
		id: `app_${name}`,
		name,
		project_id: 'prj_default',
		project_name: 'Default',
		source_type: 'github',
		repo_full_name: 'acme/shop',
		branch: 'main',
		primary_domain: `${name}.example.com`,
		internal_only: false,
		port: 3000,
		health_type: 'http',
		live_release_number: 1,
		volume_count: 0,
		display_name: name,
		description: '',
		desired_state: 'running',
		project_color: 'indigo',
		picture: '',
		runtime: running,
		created_at: '2026-12-20T09:00:00Z',
		...over
	} as AppSummary
}

function deployment(
	of: AppSummary,
	status: string,
	message: string
): GlobalDeploymentItem {
	return {
		id: `dep_${of.name}_${status}`,
		app_id: of.id,
		app_name: of.name,
		display_name: of.display_name,
		project_id: of.project_id,
		project_name: of.project_name,
		source_type: 'github',
		release_number: 2,
		status,
		status_label: status,
		trigger: 'push',
		commit_hash: '9a8b7c6',
		commit_message: message,
		started_at: '2026-12-23T09:00:00Z'
	} as GlobalDeploymentItem
}

async function serveApps(
	page: Page,
	state: { apps: AppSummary[]; deployments?: GlobalDeploymentItem[] }
) {
	await page.route(
		(url) => url.pathname === '/api/apps',
		(route) => route.fulfill({ json: { apps: state.apps } })
	)
	await page.route(
		(url) => url.pathname === '/api/deployments',
		(route) => {
			const deployments = state.deployments ?? []
			return route.fulfill({
				json: {
					deployments,
					total: deployments.length,
					limit: 5,
					offset: 0
				}
			})
		}
	)
}

const title = (page: Page) => page.getByRole('heading', { level: 1 })

test.describe('Home', () => {
	test('no app yet: the first steps, marked from the real server', async ({
		page
	}) => {
		await serveApps(page, { apps: [] })
		await signIn(page)
		await expect(title(page)).toHaveText('Let’s put your first app online')
		const main = page.getByRole('main')
		await expect(
			main.getByRole('link', { name: 'Connect GitHub' })
		).toHaveAttribute('href', '/settings/github')
		await expect(main.getByRole('link', { name: 'Add app' })).toHaveAttribute(
			'href',
			'/apps/new'
		)
		await expect(page.getByRole('region', { name: 'Websites' })).toHaveCount(0)
	})

	test('all online: the title says so and nothing asks for attention', async ({
		page
	}) => {
		await serveApps(page, { apps: [app('shop'), app('blog'), app('docs')] })
		await signIn(page)
		await expect(title(page)).toHaveText('All 3 websites are online')
		const websites = page.getByRole('region', { name: 'Websites' })
		await expect(websites.getByRole('link')).toHaveCount(3)
		await expect(websites.getByText('Online', { exact: true })).toHaveCount(3)
		await expect(
			page.getByRole('button', { name: 'Start it again' })
		).toHaveCount(0)
		// No preview pictures: nothing is loaded from the websites themselves.
		await expect(page.getByRole('main').locator('iframe, img')).toHaveCount(0)
	})

	test('one stopped: says what happened, starts it again, and shows a refusal', async ({
		page
	}) => {
		const paused = app('gallery', {
			runtime: {
				...running,
				state: 'crash_loop',
				gave_up: true,
				crashes: 3,
				crash_window_sec: 600
			}
		})
		const stopped = app('gallery', {
			runtime: { ...paused.runtime!, gave_up: false }
		})
		const state = { apps: [app('shop'), paused] }
		await serveApps(page, state)
		let asked = 0
		await page.route('**/api/apps/app_gallery/restart', async (route) => {
			asked++
			if (asked === 1) {
				await route.fulfill({
					status: 500,
					json: { error: 'the disk is full' }
				})
				return
			}
			state.apps = [app('shop'), app('gallery')]
			await route.fulfill({ json: { status: 'ok' } })
		})
		await signIn(page)
		await expect(title(page)).toHaveText('1 website online, 1 needs you')

		const problem = page.getByRole('region', {
			name: 'gallery stopped working'
		})
		await expect(problem).toContainText(
			'It crashed 3 times in 10 minutes, so dermaga paused it.'
		)
		state.apps = [app('shop'), stopped]
		await page.reload()
		await expect(problem).toContainText(
			'It crashed 3 times in 10 minutes. dermaga is still trying.'
		)
		await expect(problem).toContainText('Visitors see an error page.')
		await expect(problem).not.toContainText('paused')
		await expect(
			problem.getByRole('link', { name: 'See what happened' })
		).toHaveAttribute('href', '/apps/app_gallery/logs')

		await problem.getByRole('button', { name: 'Start it again' }).click()
		await expect(problem.getByRole('alert')).toContainText('the disk is full')
		await problem.getByRole('button', { name: 'Start it again' }).click()
		await expect(title(page)).toHaveText('Both websites are online')
		await expect(problem).toHaveCount(0)
		await expect(page.getByText('gallery is online again')).toBeVisible()
		expect(asked).toBe(2)
	})

	test('one updating, one failed: plain words, and "See why" for the failed one', async ({
		page
	}) => {
		const shop = app('shop')
		const blog = app('blog')
		const updating = deployment(shop, 'building', 'Add checkout page')
		shop.last_deployment = updating
		let asked = ''
		page.on('request', (r) => {
			if (r.url().includes('/api/deployments?')) asked = r.url()
		})
		await serveApps(page, {
			apps: [shop, blog],
			deployments: [updating, deployment(blog, 'failed', 'Move to Node 24')]
		})
		await signIn(page)
		await expect(title(page)).toHaveText('Both websites are online, 1 updating')
		const websites = page.getByRole('region', { name: 'Websites' })
		await expect(websites.getByText('Online', { exact: true })).toHaveCount(2)
		const changes = page.getByRole('region', { name: 'Latest changes' })
		await expect(changes).toContainText('shop is getting a new version')
		await expect(changes).toContainText('blog could not update')
		await expect(changes).toContainText('The old version stayed online.')
		await expect(
			changes.getByRole('link', { name: 'See why' })
		).toHaveAttribute('href', '/deployments/dep_blog_failed')
		expect(asked).toContain('result=versions') // no pushes that changed nothing
	})
})

test('Projects: every project is on exactly one page, and a project page loads once', async ({
	page
}, testInfo) => {
	await signIn(page)
	const tag = `${testInfo.workerIndex}-${testInfo.repeatEachIndex}`
	const made: { id: string; name: string }[] = []
	for (let i = 0; i < 26; i++)
		made.push(await newProject(page, `page-${tag}-${i}`))

	await page.goto('/projects')
	const rows = page.getByRole('main').locator('tbody tr')
	await expect(rows).toHaveCount(25)
	const { total } = await api<{ total: number }>(
		page,
		'GET',
		'/api/projects?limit=25&offset=0'
	)
	const pages = page.getByRole('navigation', { name: 'Pages' })
	await expect(pages).toContainText(`1 to 25 of ${total}`)

	const seen: string[] = []
	const hrefs = () =>
		rows
			.locator('a[href^="/projects/"]')
			.evaluateAll((links) => links.map((a) => a.getAttribute('href')!))
	seen.push(...(await hrefs()))
	for (let n = 2; n <= Math.ceil(total / 25); n++) {
		await pages.getByRole('button', { name: `Page ${n}` }).click()
		await expect(pages.locator('[aria-current="page"]')).toHaveText(String(n))
		await expect(rows).toHaveCount(Math.min(25, total - (n - 1) * 25))
		seen.push(...(await hrefs()))
	}
	expect(new Set(seen).size).toBe(total)
	expect(seen).toHaveLength(total)

	let loads = 0
	page.on('request', (r) => {
		if (new URL(r.url()).pathname === `/api/projects/${made[0].id}`) loads++
	})
	await page.goto(`/projects/${made[0].id}`)
	await expect(page.getByText('This project is empty')).toBeVisible()
	await page.waitForTimeout(500)
	expect(loads, 'the project page must not load in a loop').toBe(1)

	for (const p of made) await deleteProject(page, p)
})

test('Bell: unread, solved and without a link; refresh on focus and every minute', async ({
	page
}) => {
	const at = new Date(Date.now() - 3_600_000).toISOString()
	const items = [
		{
			id: 'n1',
			event: 'deploy_failed',
			severity: 'error',
			title: 'shop could not update',
			detail: 'The old version stayed online.',
			href: '/domains',
			read: false,
			created_at: at
		},
		{
			id: 'n2',
			event: 'app_crash',
			severity: 'error',
			title: 'gallery stopped working',
			detail: '',
			href: '/activity',
			read: true,
			resolved_at: at,
			created_at: at
		},
		{
			id: 'n3',
			event: 'backup_failed',
			severity: 'warning',
			title: 'The backup of old-db failed',
			detail: '',
			read: true,
			created_at: at
		}
	] as NotificationItem[]
	let feeds = 0
	let down = false
	const reads: unknown[] = []
	await page.route(
		(url) => url.pathname === '/api/notifications',
		(route) => {
			feeds++
			if (down) return route.abort()
			return route.fulfill({
				json: {
					items,
					unread_count: items.filter((n) => !n.read).length,
					total: items.length,
					limit: 8,
					offset: 0
				}
			})
		}
	)
	await page.route('**/api/notifications/read', async (route) => {
		const body = route.request().postDataJSON() as { ids: string[] }
		reads.push(body)
		for (const n of items) if (body.ids.includes(n.id)) n.read = true
		await route.fulfill({ json: { updated: body.ids.length } })
	})
	await page.clock.install()
	await signIn(page)

	await page.getByRole('button', { name: 'Notifications, 1 new' }).click()
	const list = page.getByRole('dialog', { name: 'Notifications' })
	await expect(list.getByRole('listitem')).toHaveCount(3)
	await expect(list.getByRole('listitem').getByRole('link')).toHaveCount(2)
	await expect(
		list.getByRole('listitem').filter({ hasText: 'gallery stopped working' })
	).toContainText('Solved.')
	await expect(
		list
			.getByRole('listitem')
			.filter({ hasText: 'The backup of old-db failed' })
			.getByRole('link')
	).toHaveCount(0)

	await list.getByRole('link', { name: /shop could not update/ }).click()
	await expect(page).toHaveURL(/\/domains$/)
	const bell = page.getByRole('button', { name: 'Notifications', exact: true })
	await expect(bell).toBeVisible()
	expect(reads).toEqual([{ ids: ['n1'] }])

	let before = feeds
	await page.evaluate(() => window.dispatchEvent(new Event('focus')))
	await expect.poll(() => feeds).toBe(before + 1)
	before = feeds
	await page.clock.fastForward(60_000)
	await expect.poll(() => feeds).toBeGreaterThan(before)

	down = true
	await bell.click()
	await expect(list).toContainText('No connection to the server.')
	await expect(list.getByRole('listitem')).toHaveCount(3)
})

test('Shared variables: a second tab cannot undo the change of the first', async ({
	page,
	context
}, testInfo) => {
	await signIn(page)
	const project = await newProject(
		page,
		`vars-${testInfo.workerIndex}-${Date.now()}`
	)
	const { id } = project
	const url = `/projects/${id}/variables`
	await page.goto(url)
	const other = await context.newPage()
	await other.goto(url)

	async function fill(tab: Page, name: string, value: string) {
		await tab.getByRole('button', { name: 'Add variable' }).click()
		const dialog = tab.getByRole('dialog', { name: 'Add a shared variable' })
		await dialog.getByLabel('Name').fill(name)
		await dialog.getByLabel('Value').fill(value)
		return dialog
	}
	// Both tabs have loaded the empty list before either of them saves.
	const first = await fill(page, 'TZ', 'Asia/Jakarta')
	const second = await fill(other, 'MAPS_KEY', 'typed-in-tab-two')

	await first.getByRole('button', { name: 'Add', exact: true }).click()
	await expect(
		page.getByRole('cell', { name: 'TZ', exact: true })
	).toBeVisible()

	await second.getByRole('button', { name: 'Add', exact: true }).click()
	await expect(second.getByRole('alert')).toContainText(
		'Someone else changed this list, so nothing was saved.'
	)
	await expect(second.getByLabel('Name')).toHaveValue('MAPS_KEY')
	await expect(second.getByLabel('Value')).toHaveValue('typed-in-tab-two')
	await second.getByRole('button', { name: 'Add', exact: true }).click()
	await expect(
		other.getByRole('cell', { name: 'MAPS_KEY', exact: true })
	).toBeVisible()
	await expect(
		other.getByRole('cell', { name: 'TZ', exact: true })
	).toBeVisible()

	// Changing only "while building" keeps the value that nobody typed again.
	await other.getByRole('button', { name: 'Change value of TZ' }).click()
	const change = other.getByRole('dialog', { name: 'Change value' })
	await change.getByLabel('Also needed while building').check()
	await change.getByRole('button', { name: 'Save' }).click()
	await expect(change).toHaveCount(0)

	const env = await api<{ variables: { key: string }[] }>(
		other,
		'GET',
		`/api/projects/${id}/env`
	)
	expect(env.variables.map((v) => v.key).sort()).toEqual(['MAPS_KEY', 'TZ'])
	expect(JSON.stringify(env)).not.toContain('Asia/Jakarta')
	const copied = await api<{ value: string }>(
		other,
		'POST',
		`/api/projects/${id}/env/copy`,
		{ key: 'TZ', scope: 'runtime' }
	)
	expect(copied.value).toBe('Asia/Jakarta')
	await deleteProject(other, project)
})

for (const [width, height] of SIZES) {
	test(`layout and axe at ${width}x${height}: every page of sign-in, Home and Projects`, async ({
		page
	}, testInfo) => {
		test.setTimeout(120_000)
		const phone = width < 640
		await page.setViewportSize({ width, height })
		await page.goto('/login')
		await page.getByLabel('Password').waitFor()
		await checkLayout(page, '/login', phone)
		await checkAxe(page, '/login')

		// Other tests of this worker may have left an app on the daemon.
		await serveApps(page, { apps: [] })
		await signIn(page)
		await checkLayout(page, 'first run', phone)
		await checkAxe(page, 'first run')
		await page.unrouteAll()

		const project = await newProject(
			page,
			`layout-${testInfo.workerIndex}-${Date.now()}`
		)
		const { id } = project
		const env = await api<{ version: number }>(
			page,
			'GET',
			`/api/projects/${id}/env`
		)
		await api(page, 'PUT', `/api/projects/${id}/env`, {
			version: env.version,
			mode: 'merge',
			variables: [
				{ key: 'UPLOAD_MAX_MB', value: '25', runtime: true, build_time: true }
			]
		})
		await page.goto(`/projects/${id}`)
		await page.getByText('This project is empty').waitFor()
		await checkLayout(page, 'empty project', phone)
		await checkAxe(page, 'empty project')

		const inProject = { project_id: id, project_name: 'layout' }
		const shop = app('shop', inProject)
		const gallery = app('a-rather-long-app-name-for-a-phone', {
			...inProject,
			primary_domain: 'a-rather-long-address-for-a-phone.shop.example.com',
			runtime: { ...running, state: 'crash_loop', crashes: 3 }
		})
		const search = app('search', {
			...inProject,
			internal_only: true,
			primary_domain: ''
		})
		const apps = [shop, gallery, search]
		await serveApps(page, {
			apps,
			deployments: [
				deployment(shop, 'active', 'Faster product pages'),
				deployment(shop, 'failed', 'Move to Node 24')
			]
		})
		await page.route(`**/api/projects/${id}`, async (route) => {
			if (route.request().method() !== 'GET') return route.continue()
			const res = await route.fetch()
			await route.fulfill({
				response: res,
				json: { ...(await res.json()), apps, links: [] }
			})
		})

		for (const [path, ready] of [
			['/', 'Latest changes'],
			['/projects', 'Default'],
			[`/projects/${id}`, 'How it fits together'],
			[`/projects/${id}/variables`, 'UPLOAD_MAX_MB'],
			[`/projects/${id}/settings`, 'Delete this project'],
			['/two-factor', 'Protect your panel']
		]) {
			await page.goto(path)
			await page.getByText(ready).first().waitFor()
			await expect(page.getByRole('status').getByText('Loading…')).toHaveCount(
				0
			)
			await checkLayout(page, path, phone)
			await checkAxe(page, path)
		}

		if (phone) {
			// The bar stays below the last line, also when the page is scrolled to its end.
			await page.goto(`/projects/${id}/settings`)
			const last = page.getByRole('button', { name: 'Delete project' })
			await last.waitFor()
			await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
			const bar = await page
				.getByRole('navigation', { name: 'Main', exact: true })
				.boundingBox()
			const box = await last.boundingBox()
			expect(box!.y + box!.height).toBeLessThanOrEqual(bar!.y)
			expect(Math.round(bar!.y + bar!.height)).toBe(height)

			await page.getByRole('button', { name: 'More' }).click()
			const more = page.getByRole('dialog', { name: 'More' })
			for (const label of ['Deployments', 'Domains', 'Activity', 'Settings'])
				await expect(more.getByRole('link', { name: label })).toBeVisible()
			await expect(more.getByRole('button', { name: 'Sign out' })).toBeVisible()
			await settleTransitions(page)
			await checkLayout(page, 'More', true)
			await checkAxe(page, 'More')
		}
		await page.unrouteAll()
		await deleteProject(page, project)
	})
}

// Presses Tab until the wanted control has the focus, and checks that the focus can be seen.
async function tabTo(page: Page, role: 'link' | 'button', name: string) {
	const target = page.getByRole(role, { name, exact: true }).first()
	for (let i = 0; i < 40; i++) {
		if (await target.evaluate((el) => el === document.activeElement)) {
			expect(
				await target.evaluate((el) => {
					const s = getComputedStyle(el)
					return s.outlineStyle !== 'none' || s.boxShadow !== 'none'
				}),
				`${name}: visible focus`
			).toBe(true)
			return target
		}
		await page.keyboard.press('Tab')
	}
	throw new Error(`Tab never reached ${role} "${name}"`)
}

test('keyboard: sidebar, bell, search, icon rail, bottom bar and dialogs', async ({
	page
}) => {
	// Other tests of this worker may have left an unread notification, which changes the bell's name.
	await page.route(
		(url) => url.pathname === '/api/notifications',
		(route) =>
			route.fulfill({
				json: { items: [], unread_count: 0, total: 0, limit: 8, offset: 0 }
			})
	)
	await page.setViewportSize({ width: 1280, height: 800 })
	await signIn(page)

	const bell = await tabTo(page, 'button', 'Notifications')
	await page.keyboard.press('Enter')
	const list = page.getByRole('dialog', { name: 'Notifications' })
	await expect(list).toBeVisible()
	await page.keyboard.press('Escape')
	await expect(list).toHaveCount(0)
	await expect(bell).toBeFocused()

	await page.keyboard.press('Control+k')
	const search = page.getByRole('dialog', { name: 'Find anything' })
	await expect(search).toBeVisible()
	await page.keyboard.type('two-step')
	await page.keyboard.press('Enter')
	await expect(page).toHaveURL(/\/settings\/security$/)
	await expect(search).toHaveCount(0)

	for (const [label, path] of [
		['Projects', '/projects'],
		['Domains', '/domains'],
		['Server', '/server'],
		['Home', '/']
	]) {
		await tabTo(page, 'link', label)
		await page.keyboard.press('Enter')
		await expect(page).toHaveURL((url) => url.pathname === path)
		await expect(
			page
				.getByRole('navigation', { name: 'Main', exact: true })
				.getByRole('link', { name: label })
		).toHaveAttribute('aria-current', 'page')
	}

	// A dialog keeps the focus inside and gives it back.
	await page.goto('/projects')
	const open = await tabTo(page, 'button', 'New project')
	await page.keyboard.press('Enter')
	const dialog = page.getByRole('dialog', { name: 'New project' })
	await expect(dialog).toBeVisible()
	for (let i = 0; i < 6; i++) {
		await page.keyboard.press('Tab')
		expect(
			await dialog.evaluate((el) => el.contains(document.activeElement))
		).toBe(true)
	}
	await page.keyboard.press('Escape')
	await expect(dialog).toHaveCount(0)
	await expect(open).toBeFocused()

	// Icon rail: the name of an icon also shows on focus.
	await page.setViewportSize({ width: 834, height: 1112 })
	await page.goto('/projects')
	await tabTo(page, 'link', 'Deployments')
	// The tooltip of the icon before may still fade out; one must be left.
	await expect(page.getByRole('tooltip')).toHaveText(['Deployments'])
	await page.keyboard.press('Enter')
	await expect(page).toHaveURL(/\/deployments$/)

	// Phone: the bottom bar and its sheet.
	await page.setViewportSize({ width: 390, height: 844 })
	await page.goto('/')
	const more = await tabTo(page, 'button', 'More')
	await page.keyboard.press('Enter')
	const sheet = page.getByRole('dialog', { name: 'More' })
	await expect(sheet).toBeVisible()
	await page.keyboard.press('Escape')
	await expect(sheet).toHaveCount(0)
	await expect(more).toBeFocused()
	await page.keyboard.press('Enter')
	await sheet.getByRole('link', { name: 'Activity' }).focus()
	await page.keyboard.press('Enter')
	await expect(page).toHaveURL(/\/activity$/)
})

test('sign-in: a wrong password is answered next to the field, without saying what was wrong', async ({
	page
}) => {
	await page.goto('/login')
	const password = page.getByLabel('Password')
	await expect(password).toHaveAttribute('autocomplete', 'current-password')
	await page.route('**/api/auth/login', async (route) => {
		const body = route.request().postDataJSON() as { totp_code?: string }
		await route.fulfill({
			status: 401,
			json: body.totp_code
				? { success: false, error: 'Invalid code' }
				: { success: false, totp_required: true }
		})
	})
	await password.fill(PASSWORD)
	await page.getByRole('button', { name: 'Sign in' }).click()
	const code = page.getByLabel('6-digit code')
	await expect(code).toBeFocused()
	await expect(code).toHaveAttribute('autocomplete', 'one-time-code')
	// Pasted the way an authenticator shows it.
	await code.fill('123 456')
	await expect(code).toHaveValue('123456')
	await page.getByRole('button', { name: 'Continue' }).click()
	const alert = page.getByRole('alert')
	await expect(alert).toHaveText('That did not work. Try again.')
	await expect(code).toHaveAttribute('aria-describedby', 'sign-in-error')
	await expect(alert).toHaveId('sign-in-error')

	await page.getByRole('button', { name: 'Back to password' }).click()
	await page.getByRole('button', { name: 'I forgot my password' }).click()
	await expect(
		page.getByRole('dialog', { name: 'Set a new password' })
	).toContainText('dermaga admin set-password')
})

test('sign-in: pressing the button with an empty field says so at the field', async ({
	page
}) => {
	await page.goto('/login')
	const button = page.getByRole('button', { name: 'Sign in' })
	await expect(button).toBeEnabled()
	await button.click()
	await expect(page.getByRole('alert')).toHaveText('Enter your password.')
	await expect(page.getByLabel('Password')).toBeFocused()
})

test('project colour: picked with the keyboard, the same on every page and after a reload', async ({
	page
}) => {
	await signIn(page)
	const project = await newProject(page, `colour-${Date.now()}`)
	await page.goto(`/projects/${project.id}/settings`)
	await page.getByRole('radio', { checked: true }).focus()
	const before = await page
		.getByRole('radio', { checked: true })
		.getAttribute('value')
	await page.keyboard.press('ArrowRight')
	const picked = await page
		.getByRole('radio', { checked: true })
		.getAttribute('value')
	expect(picked).not.toBe(before)
	await page.getByRole('button', { name: 'Save' }).click()
	await expect
		.poll(
			async () =>
				(
					await api<{ project: { color: string } }>(
						page,
						'GET',
						`/api/projects/${project.id}`
					)
				).project.color
		)
		.toBe(picked)
	await page.reload()
	await expect(page.getByRole('radio', { checked: true })).toHaveValue(picked!)
	await deleteProject(page, project)
})
