import type { AppDetailResponse } from '../src/lib/types/api'
import { expect, test, type Page } from './fixtures'
import { api, checkAxe, checkLayout, signIn, SIZES } from './helpers'

// Everything here runs on the real daemon, which really deploys; only systemd, Podman, the
// image registry and GitHub are stand-ins (e2e/host).
test.use({ hostTools: true })

const DIGEST = 'sha256:' + 'a'.repeat(64)
let made = 0
const fresh = (base: string) =>
	`${base}-${test.info().workerIndex}-${Date.now().toString(36)}${made++}`

const getApp = (page: Page, id: string) =>
	api<AppDetailResponse>(page, 'GET', `/api/apps/${id}`)

async function online(page: Page, id: string, versions = 1) {
	await expect
		.poll(
			async () => {
				const { deployments, runtime } = await getApp(page, id)
				return [
					deployments.length,
					deployments[0].status,
					runtime?.state
				].join()
			},
			{ timeout: 45_000 }
		)
		.toBe(`${versions},active,running`)
}

async function privateApp(
	page: Page,
	name: string,
	over: Record<string, unknown> = {}
): Promise<string> {
	const res = await api<{ app: { id: string } }>(page, 'POST', '/api/apps', {
		name,
		source_type: 'image',
		image_ref: 'registry.example.test/org/search:1.2',
		image_digest: DIGEST,
		port: 7700,
		health_type: 'none',
		internal_only: true,
		deploy: true,
		...over
	})
	if (over.deploy !== false && !String(over.image_ref).includes('broken'))
		await online(page, res.app.id)
	return res.app.id
}

const newProject = (page: Page, name: string) =>
	api<{ id: string }>(page, 'POST', '/api/projects', { name, description: '' })

const menu = (page: Page, name: string) =>
	page
		.getByRole('navigation', { name: 'App', exact: true })
		.getByRole('link', { name, exact: true })

async function tabTo(page: Page, name: string | RegExp) {
	const focused = page.locator(':focus')
	for (let i = 0; i < 60; i++) {
		await page.keyboard.press('Tab')
		if (
			await focused
				.and(page.getByRole('button', { name }))
				.or(focused.and(page.getByRole('link', { name })))
				.or(focused.and(page.getByRole('textbox', { name })))
				.count()
		)
			return
	}
	throw new Error(`Tab never reached "${name}"`)
}

test('Add app: code from GitHub, with the keyboard only, saved for later', async ({
	page
}) => {
	await signIn(page)
	const project = await newProject(page, fresh('keys'))
	const name = fresh('store')
	await page.goto(`/apps/new?project=${project.id}`)

	await tabTo(page, /My website or app/)
	await page.keyboard.press('Enter')
	await tabTo(page, /acme\/storefront/)
	await expect(page.locator(':focus')).toContainText('Updated 2 minutes ago')
	await page.keyboard.press('Enter')

	await tabTo(page, 'Name')
	await expect(page.locator(':focus')).toHaveValue('storefront')
	await page.keyboard.press('Control+a')
	await page.keyboard.type(name)
	await tabTo(page, /Website address/)
	await page.keyboard.type(`${name}.example.test`)

	// The name from the example file is filled in; its value is typed here and shown nowhere later.
	await expect(page.getByText('API_TOKEN').first()).toBeVisible()
	await page.getByRole('button', { name: /^(Fill in|Add variables)/ }).focus()
	await page.keyboard.press('Enter')
	await page
		.getByRole('dialog')
		.getByRole('textbox', { name: 'Variables' })
		.fill('API_TOKEN=first-secret-value')
	await page.getByRole('button', { name: /^Add 1 variable/ }).click()

	// Going back keeps what was typed.
	await tabTo(page, 'Back')
	await page.keyboard.press('Enter')
	await tabTo(page, /acme\/storefront/)
	await page.keyboard.press('Enter')
	await expect(page.locator('#svc-name')).toHaveValue(name)
	await expect(page.locator('#svc-domain')).toHaveValue(`${name}.example.test`)
	expect(page.url()).not.toContain('secret')
	expect(
		await page.evaluate(() =>
			JSON.stringify([{ ...localStorage }, { ...sessionStorage }])
		)
	).not.toContain('first-secret-value')

	await page.locator('#svc-online').focus()
	await page.keyboard.press('Space')
	await tabTo(page, 'Save for later')
	await page.keyboard.press('Enter')
	await expect(page).toHaveURL(/\/apps\/app_/)
	const app = await getApp(page, new URL(page.url()).pathname.split('/')[2])
	expect(app).toMatchObject({
		name,
		project_id: project.id,
		repo_full_name: 'acme/storefront',
		branch: 'main',
		port: 8080,
		primary_domain: `${name}.example.test`,
		internal_only: false,
		deployments: []
	})
	expect(app.env.map((v) => v.key)).toEqual(['API_TOKEN'])
	expect(JSON.stringify(app)).not.toContain('first-secret-value')
})

test('Add app: a ready-made app goes online; a name that is taken is refused at the field', async ({
	page
}) => {
	await signIn(page)
	const project = await newProject(page, fresh('ready'))
	const taken = fresh('taken')
	await privateApp(page, taken, { deploy: false, project_id: project.id })
	const name = fresh('search')
	await page.goto(`/projects/${project.id}`)
	await page
		.getByRole('main')
		.getByRole('link', { name: /Add app/ })
		.first()
		.click()
	await page.getByRole('button', { name: 'A ready-made app' }).click()
	await page
		.locator('#svc-image-ref')
		.fill('registry.example.test/org/nothing:1')
	await page.getByRole('button', { name: 'Continue' }).click()
	await expect(page.getByRole('alert')).toContainText(/not found|no image/i)
	await page
		.locator('#svc-image-ref')
		.fill('registry.example.test/org/search:1.2')
	await page.getByRole('button', { name: 'Continue' }).click()

	await page.getByRole('button', { name: /^Only this project/ }).click()
	await page.locator('#svc-name').fill(taken)
	await page.getByRole('button', { name: 'Put it online' }).click()
	await expect(page.locator('#svc-name')).toHaveAttribute(
		'aria-invalid',
		'true'
	)
	await expect(page.locator('#svc-name')).toBeFocused()
	await page.locator('#svc-name').fill(name)
	await page.getByRole('button', { name: 'Put it online' }).click()
	await expect(page).toHaveURL(/\/deployments\/dep_/)
	await expect(
		page.getByRole('heading', { name: /is online$|new version is online/i })
	).toBeVisible({ timeout: 20_000 })
	const { apps } = await api<{ apps: { id: string; name: string }[] }>(
		page,
		'GET',
		'/api/apps'
	)
	const { id } = apps.find((a) => a.name === name)!
	expect(await getApp(page, id)).toMatchObject({
		project_id: project.id,
		internal_only: true,
		port: 7700,
		runtime: { state: 'running' }
	})
})

test('Add app: a database', async ({ page }) => {
	await signIn(page)
	const project = await newProject(page, fresh('data'))
	const name = fresh('data').slice(0, 24)
	await page.goto(`/apps/new?project=${project.id}`)
	await page.getByRole('button', { name: 'A database' }).click()
	await page.locator('#svc-name').fill('Not A Name')
	await page.getByRole('button', { name: 'Create database' }).click()
	await expect(page.locator('#svc-name')).toHaveAttribute(
		'aria-invalid',
		'true'
	)
	await page.locator('#svc-name').fill(name)
	await page.getByRole('button', { name: 'Create database' }).click()
	await expect(page).toHaveURL(/\/databases\/db_/)
	const detail = await api<{
		databases: { name: string; project_id: string }[]
	}>(page, 'GET', `/api/projects/${project.id}`)
	expect(detail.databases).toMatchObject([{ name, project_id: project.id }])
})

test('Stop and start: the app stays stopped, then comes back with the same version (RUN-4)', async ({
	page
}) => {
	await signIn(page)
	const id = await privateApp(page, fresh('stop'))
	const before = await getApp(page, id)
	await page.goto(`/apps/${id}/advanced/danger`)
	await page.getByRole('button', { name: 'Stop', exact: true }).click()
	const dialog = page.getByRole('dialog', { name: `Stop ${before.name}?` })
	await dialog.getByRole('button', { name: 'Stop it' }).click()
	await expect(dialog).toHaveCount(0)
	await expect(
		page
			.getByRole('main')
			.getByRole('listitem')
			.getByRole('button', { name: 'Start', exact: true })
	).toBeVisible()
	expect(await getApp(page, id)).toMatchObject({
		desired_state: 'stopped',
		runtime: { state: 'stopped' },
		active_release_id: before.active_release_id
	})
	await page.goto('/')
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
	await page.goto(`/apps/${id}/advanced/danger`)
	await page
		.getByRole('main')
		.getByRole('listitem')
		.getByRole('button', { name: 'Start', exact: true })
		.click()
	await expect(
		page.getByRole('button', { name: 'Stop', exact: true })
	).toBeVisible()
	await online(page, id)
	expect((await getApp(page, id)).active_release_id).toBe(
		before.active_release_id
	)
	await page.goto('/activity')
	await expect(
		page.getByText(`Stopped ${before.name}`, { exact: true })
	).toBeVisible()
	await expect(
		page.getByText(`Started ${before.name} again`, { exact: true })
	).toBeVisible()
})

test('Rename: the new name works, the old one stays taken (APP-17)', async ({
	page
}) => {
	await signIn(page)
	const old = fresh('old')
	const name = fresh('new')
	const id = await privateApp(page, old)
	await page.goto(`/apps/${id}/advanced/danger`)
	await page.getByRole('button', { name: 'Rename', exact: true }).click()
	const dialog = page.getByRole('dialog', { name: `Rename ${old}` })
	await dialog.getByLabel('New name').fill(name)
	await dialog.getByLabel('What it does (optional)').fill('Search engine')
	await dialog.getByRole('button', { name: 'Rename', exact: true }).click()
	await expect(dialog).toHaveCount(0)
	await expect(
		page.getByRole('heading', { level: 1, name: name, exact: true })
	).toBeVisible()
	await online(page, id, 2)
	expect(await getApp(page, id)).toMatchObject({
		name,
		description: 'Search engine',
		internal_address: `http://${name}:7700`
	})
	const refused = await page.evaluate(
		async ([name, digest]) => {
			const res = await fetch('/api/apps', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({
					name,
					source_type: 'image',
					image_ref: 'registry.example.test/org/search:1.2',
					image_digest: digest,
					port: 80,
					health_type: 'none',
					internal_only: true
				})
			})
			return { status: res.status, body: await res.text() }
		},
		[old, DIGEST]
	)
	expect([400, 409]).toContain(refused.status)
	expect(refused.body).toContain('name')
})

test('Rename: when the copy does not start, the app gets its old name back (APP-17)', async ({
	page,
	units
}) => {
	const { writeFileSync } = await import('node:fs')
	const { join } = await import('node:path')
	await signIn(page)
	const old = fresh('keeps')
	const name = fresh('never')
	const id = await privateApp(page, old)
	writeFileSync(join(units, `broken-app-${old}-r2.service`), '')
	await page.goto(`/apps/${id}/advanced/danger`)
	await page.getByRole('button', { name: 'Rename', exact: true }).click()
	const dialog = page.getByRole('dialog', { name: `Rename ${old}` })
	await dialog.getByLabel('New name').fill(name)
	await dialog.getByRole('button', { name: 'Rename', exact: true }).click()
	await expect(dialog).toHaveCount(0)
	await expect(page.getByText(`so the app is called ${old} again`)).toBeVisible(
		{ timeout: 20_000 }
	)
	await expect(
		page.getByRole('heading', { level: 1, name: old, exact: true })
	).toBeVisible()
	const app = await getApp(page, id)
	expect(app).toMatchObject({ name: old, runtime: { state: 'running' } })
	expect(app.deployments[0]).toMatchObject({ status: 'failed' })
	expect(app.deployments[0].error_message).toContain(`called ${old} again`)
	await page.goto('/activity')
	await expect(page.getByText(`Put the name ${old} back`)).toBeVisible()
})

test('Deployments: the filter counts and shows only what matches (UI-9)', async ({
	page
}) => {
	await signIn(page)
	const projectName = fresh('filter')
	const project = await newProject(page, projectName)
	const good = fresh('good')
	const bad = fresh('bad')
	await privateApp(page, good, { project_id: project.id })
	const badId = await privateApp(page, bad, {
		project_id: project.id,
		image_ref: 'registry.example.test/org/broken:1'
	})
	await expect
		.poll(async () => (await getApp(page, badId)).deployments[0].status, {
			timeout: 20_000
		})
		.toBe('failed')

	await page.goto('/deployments')
	const rows = page.getByRole('main').locator('tbody tr')
	await page.getByRole('button', { name: /^Project:/ }).click()
	await page
		.getByRole('menuitemradio', { name: projectName, exact: true })
		.click()
	await expect(rows).toHaveCount(2)
	await page.getByRole('button', { name: /^Result:/ }).click()
	await page.getByRole('menuitemradio', { name: 'Failed' }).click()
	await expect(rows).toHaveCount(1)
	await expect(rows).toContainText(bad)
	await expect(page.getByRole('navigation', { name: 'Pages' })).toContainText(
		/^\s*1 [a-z]+\s+1\s*$/
	)

	// Why it failed is on its own page.
	await rows.getByRole('link', { name: /^Open log/ }).click()
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
	await expect(page.getByText(/broken/).first()).toBeVisible()
})

test('Variables: a second tab does not overwrite the first (APP-16)', async ({
	page,
	context
}) => {
	await signIn(page)
	const id = await privateApp(page, fresh('tabs'), { deploy: false })
	const second = await context.newPage()
	for (const tab of [page, second]) {
		await tab.goto(`/apps/${id}/variables`)
		await tab.getByText('No variables yet').waitFor()
	}
	const add = async (tab: Page, key: string, value: string) => {
		await tab.getByRole('button', { name: 'Add variable' }).click()
		await tab.locator('#variable-key').fill(key)
		await tab.locator('#variable-value').fill(value)
		await tab.getByRole('button', { name: 'Add', exact: true }).click()
	}
	await add(page, 'FIRST', 'first-value')
	await expect(page.getByRole('row').filter({ hasText: 'FIRST' })).toBeVisible()
	await add(second, 'SECOND', 'second-value')
	await expect(second.getByText('Someone else changed this list')).toBeVisible()
	await expect(second.locator('#variable-key')).toHaveValue('SECOND')
	await expect(second.locator('#variable-value')).toHaveValue('second-value')
	expect((await getApp(page, id)).env.map((v) => v.key)).toEqual(['FIRST'])
	await second.getByRole('button', { name: 'Add', exact: true }).click()
	await expect(
		second.getByRole('row').filter({ hasText: 'SECOND' })
	).toBeVisible()
	expect((await getApp(page, id)).env.map((v) => v.key).sort()).toEqual([
		'FIRST',
		'SECOND'
	])
	await second.close()
})

test('Home: "Start it again" starts an app that went down', async ({
	page,
	units
}) => {
	const { readdirSync, writeFileSync } = await import('node:fs')
	const { join } = await import('node:path')
	await signIn(page)
	const name = fresh('down')
	const id = await privateApp(page, name)
	const unit = readdirSync(units).find((u) => u.includes(name))!
	writeFileSync(join(units, unit), 'failed')
	expect((await getApp(page, id)).runtime?.state).not.toBe('running')
	await page.goto('/')
	const problem = page.getByRole('region').filter({ hasText: name }).first()
	await problem.getByRole('button', { name: /Start it again/ }).click()
	await expect(page.getByText(`${name} is running again`)).toBeVisible({
		timeout: 20_000
	})
	await online(page, id)
})

test('Project: "Update all apps" starts a new version of every app', async ({
	page
}) => {
	await signIn(page)
	const project = await newProject(page, fresh('all'))
	const ids = []
	// One app at a time: the second waits for the first.
	test.setTimeout(90_000)
	for (const n of ['one', 'two'])
		ids.push(await privateApp(page, fresh(n), { project_id: project.id }))
	await page.goto(`/projects/${project.id}/variables`)
	await page.getByRole('button', { name: 'Update all apps' }).click()
	await page
		.getByRole('dialog')
		.getByRole('button', { name: 'Update all' })
		.click()
	await expect(page.getByRole('dialog')).toHaveCount(0)
	for (const id of ids) await online(page, id, 2)
})

for (const [width, height] of SIZES) {
	test(`layout and axe at ${width}x${height}: Add app, app pages and Deployments`, async ({
		page
	}) => {
		test.setTimeout(240_000)
		const phone = width < 640
		await page.setViewportSize({ width, height })
		await signIn(page)
		const check = async (where: string) => {
			await expect(page.getByRole('status').getByText('Loading…')).toHaveCount(
				0
			)
			await checkLayout(page, where, phone)
			await checkAxe(page, where)
		}

		await page.goto('/apps/new')
		await page.getByRole('button', { name: 'My website or app' }).waitFor()
		await check('Add app, step 1')
		await page.getByRole('button', { name: 'My website or app' }).click()
		await page.getByRole('button', { name: 'acme/storefront' }).waitFor()
		await check('Add app, step 2')
		await page.getByRole('button', { name: 'acme/storefront' }).click()
		await page.getByText('API_TOKEN').first().waitFor()
		await page.getByText('More options').click()
		await check('Add app, step 3')
		await page.goto('/apps/new')
		await page.getByRole('button', { name: 'A database' }).click()
		await page.getByRole('button', { name: 'Create database' }).waitFor()
		await check('Add app, database')

		const project = await newProject(page, fresh('sizes'))
		const id = await privateApp(page, fresh('long-name'), {
			project_id: project.id
		})
		const site = fresh('site')
		const siteId = await privateApp(page, site, {
			project_id: project.id,
			internal_only: false,
			domain: `${site}.a-rather-long-address-for-a-phone.example.test`,
			deploy: false
		})
		await api(page, 'PUT', `/api/apps/${id}/env`, {
			version: 1,
			mode: 'merge',
			env: [
				{ key: 'UPLOAD_MAX_MB', value: '25', runtime: true, build_time: false }
			]
		})
		await api(page, 'POST', `/api/apps/${id}/jobs`, {
			name: 'clean-up',
			command: 'true',
			schedule: '*-*-* 03:00:00',
			time_limit_sec: 60
		})
		await api(page, 'POST', `/api/apps/${id}/volumes`, {
			name: fresh('files'),
			mount_path: '/data'
		})
		const dep = (await getApp(page, id)).active_release_id!
		for (const [path, ready] of [
			[`/apps/${id}`, 'Its address inside the project'],
			[`/apps/${id}/deployments`, 'Open log'],
			[`/apps/${id}/logs`, 'No lines in this period'],
			[`/apps/${id}/variables`, 'UPLOAD_MAX_MB'],
			[`/apps/${id}/volumes`, 'Kept folders'],
			[`/apps/${id}/jobs`, 'clean-up'],
			[`/apps/${id}/advanced`, 'Who can open it'],
			[`/apps/${id}/advanced/protection`, 'no visitors'],
			[`/apps/${id}/advanced/danger`, 'Move to another project'],
			[`/deployments/${dep}`, 'Deployment is live|is online'],
			['/deployments', 'Every new version'],
			[`/apps/${siteId}`, site],
			[`/apps/${siteId}/domains`, 'Where visitors find it'],
			[`/apps/${siteId}/advanced`, 'Building your app|Version'],
			[`/apps/${siteId}/advanced/protection`, 'Slow down']
		]) {
			await page.goto(path)
			await page
				.getByRole('main')
				.getByText(new RegExp(ready))
				.first()
				.waitFor({ timeout: 10_000 })
				.catch(() => expect.soft(path, `never showed ${ready}`).toBe(''))
			const more = page.getByText('More options', { exact: true })
			for (const m of await more.all()) await m.click()
			await check(path.replace(id, 'app').replace(siteId, 'site'))
		}
	})
}

test('keyboard: every kind of dialog on the app pages opens, keeps the focus and gives it back', async ({
	page
}) => {
	test.setTimeout(90_000)
	await signIn(page)
	const id = await privateApp(page, fresh('keys'))
	await privateApp(page, fresh('site'), { deploy: false })
	for (const [path, opener, dialogName] of [
		['', 'Restart', /^Restart/],
		['/variables', 'Add variable', /variable/i],
		['/variables', 'Paste many', /^Paste many/],
		['/jobs', 'Add task', /task/i],
		['/advanced/danger', 'Rename', /^Rename/],
		['/advanced/danger', 'Delete app', /^Delete/]
	] as const) {
		await page.goto(`/apps/${id}${path}`)
		await page
			.getByRole('button', { name: opener, exact: true })
			.first()
			.waitFor()
		await tabTo(page, opener)
		await page.keyboard.press('Enter')
		const dialog = page.getByRole('dialog', { name: dialogName })
		await expect(dialog).toBeVisible()
		for (let i = 0; i < 12; i++) {
			await page.keyboard.press('Tab')
			expect(
				await dialog.evaluate((el) => el.contains(document.activeElement)),
				`${path} ${opener}: focus stays inside`
			).toBe(true)
		}
		await page.keyboard.press('Escape')
		await expect(dialog).toHaveCount(0)
		await expect(
			page.getByRole('button', { name: opener, exact: true }).first()
		).toBeFocused()
	}
	// The menu of the app, and the links of a page.
	await page.goto(`/apps/${id}`)
	await tabTo(page, 'More')
	await page.keyboard.press('Enter')
	await expect(page.getByRole('menu')).toBeVisible()
	await page.keyboard.press('ArrowDown')
	await expect(page.locator(':focus')).toHaveRole('menuitem')
	await page.keyboard.press('Escape')
	await expect(page.getByRole('button', { name: 'More' })).toBeFocused()
	await menu(page, 'Logs').focus()
	await page.keyboard.press('Enter')
	await expect(page).toHaveURL(/\/logs$/)
})
