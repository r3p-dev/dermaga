import { writeFileSync } from 'node:fs'
import type { DatabaseDetailResponse } from '../src/lib/types/api'
import type { DatabaseBackupsResponse } from '../src/lib/backups'
import { expect, test, type Page } from './fixtures'
import { api, checkAxe, checkLayout, signIn, SIZES } from './helpers'

// Everything here runs on the real daemon; only systemd, Podman (with PostgreSQL in it), the image
// registry and GitHub are stand-ins (e2e/host).
test.use({ hostTools: true })

const DIGEST = 'sha256:' + 'a'.repeat(64)
let made = 0
const fresh = (base: string) =>
	`${base}-${test.info().workerIndex}-${Date.now().toString(36)}${made++}`

const getDatabase = (page: Page, id: string) =>
	api<DatabaseDetailResponse>(page, 'GET', `/api/databases/${id}`)

const newProject = (page: Page, name: string) =>
	api<{ id: string }>(page, 'POST', '/api/projects', { name, description: '' })

async function newDatabase(page: Page, project: string, name: string) {
	const { id } = await api<{ id: string }>(page, 'POST', '/api/databases', {
		project_id: project,
		name
	})
	await expect
		.poll(
			async () => {
				const { database: db } = await getDatabase(page, id)
				return [db.operation, db.last_error, db.runtime?.state].join()
			},
			{ timeout: 30_000 }
		)
		.toBe(',,running')
	return id
}

const newApp = async (
	page: Page,
	name: string,
	over: Record<string, unknown> = {}
) =>
	(
		await api<{ app: { id: string } }>(page, 'POST', '/api/apps', {
			name,
			source_type: 'image',
			image_ref: 'registry.example.test/org/search:1.2',
			image_digest: DIGEST,
			port: 7700,
			health_type: 'none',
			internal_only: true,
			...over
		})
	).app.id

test('Domains: the filters count and show only what matches (UI-9)', async ({
	page
}) => {
	await signIn(page)
	const one = fresh('one')
	const two = fresh('two')
	for (const [name, count] of [
		[one, 7],
		[two, 1]
	] as const) {
		const { id } = await newProject(page, name)
		for (let i = 0; i < count; i++)
			await newApp(page, `${name}-${i}`, {
				project_id: id,
				internal_only: false,
				domain: `${name}-${i}.example.test`,
				// Eight versions in the one queue would keep the next test waiting for its own.
				skip_deploy: true
			})
	}
	await page.goto('/domains')
	const rows = page.getByRole('main').locator('tbody tr')
	const pages = page.getByRole('navigation', { name: 'Pages' })
	await page.getByRole('button', { name: 'All projects' }).click()
	await page.getByRole('menuitemradio', { name: one, exact: true }).click()
	await expect(pages).toContainText('1 to 6 of 7')
	await expect(rows).toHaveCount(6)
	await expect(rows.filter({ hasText: two })).toHaveCount(0)
	await pages.getByRole('button', { name: 'Page 2' }).click()
	await expect(rows).toHaveCount(1)

	// Another project starts on its first page, and the count is its own.
	await page.getByRole('button', { name: new RegExp(`: ${one}$`) }).click()
	await page.getByRole('menuitemradio', { name: two, exact: true }).click()
	await expect(rows).toHaveCount(1)
	await expect(rows).toContainText(`${two}-0.example.test`)
	await expect(pages).toContainText('1 address')

	// Nothing is online here, so no address works.
	await page.getByRole('button', { name: 'Any status' }).click()
	await page.getByRole('menuitemradio', { name: 'Works', exact: true }).click()
	await expect(rows).toHaveCount(0)
})

test('A database: connect an app and disconnect it (DB-6)', async ({
	page
}) => {
	test.setTimeout(90_000)
	await signIn(page)
	const project = await newProject(page, fresh('link'))
	const name = fresh('web')
	const app = await newApp(page, name, { project_id: project.id })
	const elsewhere = await newApp(page, fresh('other'))
	const id = await newDatabase(page, project.id, fresh('data'))

	await page.goto(`/databases/${id}`)
	await page.getByRole('button', { name: 'Connect an app' }).click()
	const dialog = page.getByRole('dialog', { name: 'Connect an app' })
	// Only the apps of this project.
	await expect(
		dialog.getByRole('group', { name: 'App' }).getByRole('button')
	).toHaveText([name])
	await dialog.getByRole('button', { name: 'Connect', exact: true }).click()
	await expect(dialog).toHaveCount(0)
	await expect(
		page.getByText('Gets the address and password with its next version.')
	).toBeVisible()
	expect((await getDatabase(page, id)).linked_apps).toEqual([
		{ id: app, name, connected: false }
	])

	// Its next version has them, and only then the page says so.
	await api(page, 'POST', `/api/apps/${app}/deploy`)
	await expect(
		page.getByText('Got the address and password by itself.')
	).toBeVisible({ timeout: 45_000 })

	await page.getByRole('button', { name: `Disconnect ${name}` }).click()
	await page
		.getByRole('dialog')
		.getByRole('button', { name: 'Disconnect' })
		.click()
	await expect(page.getByText('No app uses it yet.')).toBeVisible()
	expect((await getDatabase(page, id)).linked_apps).toEqual([])
	expect(elsewhere).toBeTruthy()
})

test('A database: a backup, its restore dialog, and what the page says about safety (BAK)', async ({
	page
}) => {
	test.setTimeout(60_000)
	await signIn(page)
	const project = await newProject(page, fresh('bak'))
	const name = fresh('data')
	const id = await newDatabase(page, project.id, name)
	await page.goto(`/databases/${id}`)
	await expect(page.getByText('Your data has no backup yet')).toBeVisible()
	await page.getByRole('link', { name: 'See backups' }).click()

	await page.getByRole('switch', { name: 'Automatic backup' }).click()
	await expect(page.getByText(/^Backed up every day at/)).toBeVisible()
	await page.getByRole('button', { name: 'Back up now' }).click()
	const dialog = page.getByRole('dialog')
	await dialog.getByRole('button', { name: 'Back up now' }).click()
	await expect(page.getByRole('cell', { name: 'Good' })).toBeVisible({
		timeout: 20_000
	})
	// A copy on this server alone is not called safe.
	await expect(
		page.getByText('Your backups are only on this server')
	).toBeVisible()

	await page.getByRole('button', { name: 'Restore' }).click()
	const restore = dialog.getByRole('button', { name: 'Restore' })
	await expect(restore).toBeDisabled()
	await dialog.getByLabel(/to confirm/).fill(name)
	await restore.click()
	await expect(page.getByText(`${name} is back to the backup`)).toBeVisible({
		timeout: 20_000
	})
	const { runs } = await api<DatabaseBackupsResponse>(
		page,
		'GET',
		`/api/databases/${id}/backups?limit=10&offset=0`
	)
	expect(runs.every((r) => r.status === 'succeeded')).toBe(true)

	// The copy made before it can be put back, once its name is typed.
	await page.getByRole('link', { name: 'Bring data in' }).click()
	await page.getByRole('button', { name: 'Put the old data back' }).click()
	const back = dialog.getByRole('button', { name: 'Put back' })
	await expect(back).toBeDisabled()
	await dialog.getByLabel(/to confirm/).fill(name)
	await back.click()
	await expect(page.getByText('The old data is back')).toBeVisible({
		timeout: 20_000
	})
})

test('A database: bring data in, with a pause (DB-10)', async ({ page }) => {
	test.setTimeout(60_000)
	await signIn(page)
	const project = await newProject(page, fresh('in'))
	const id = await newDatabase(page, project.id, fresh('data'))
	await page.goto(`/databases/${id}/volumes`)
	const picker = page.getByLabel('File to bring in')
	await picker.setInputFiles({
		name: 'notes.txt',
		mimeType: 'text/plain',
		buffer: Buffer.from('no')
	})
	await expect(page.getByRole('alert')).toContainText('ends in .dump')

	// The first part waits, so the pause falls in the middle.
	await page.route('**/api/uploads/*/parts*', () => {})
	const file = test.info().outputPath('shop.sql')
	writeFileSync(file, 'CREATE TABLE orders (id int);\n')
	await picker.setInputFiles(file)
	await expect(page.getByText('shop.sql')).toBeVisible()
	await page.getByRole('button', { name: 'Bring data in' }).click()
	await page.getByRole('button', { name: 'Pause' }).click()
	await expect(page.getByText('Paused', { exact: true })).toBeVisible()
	await page.unroute('**/api/uploads/*/parts*')

	// After a reload it is still there and asks for the same file.
	await page.reload()
	await expect(page.getByText('Paused', { exact: true })).toBeVisible()
	await picker.setInputFiles({
		name: 'shop.sql',
		mimeType: 'application/sql',
		buffer: Buffer.from('DROP TABLE orders;\n')
	})
	await expect(page.getByRole('alert')).toContainText('not the same file')
	await picker.setInputFiles(file)
	await expect(page.getByText('Done.')).toBeVisible({ timeout: 30_000 })
	await expect(
		page.getByRole('row').filter({ hasText: 'shop.sql' })
	).toContainText('Good')
})

for (const [width, height] of SIZES) {
	test(`layout and axe at ${width}x${height}: Domains and the database pages`, async ({
		page
	}) => {
		test.setTimeout(180_000)
		await page.setViewportSize({ width, height })
		await signIn(page)
		const project = await newProject(page, fresh('sizes'))
		const name = fresh('long-name')
		const site = fresh('site')
		const app = await newApp(page, site, {
			project_id: project.id,
			internal_only: false,
			domain: `${site}.a-rather-long-address-for-a-phone.example.test`
		})
		const id = await newDatabase(page, project.id, name)
		await api(page, 'POST', `/api/apps/${app}/databases`, { database_id: id })
		await api(page, 'POST', `/api/databases/${id}/backups/run`)
		for (const [path, ready] of [
			['/domains', 'Every address'],
			[`/databases/${id}`, site],
			[`/databases/${id}/backups`, 'Restore'],
			[`/databases/${id}/volumes`, 'Drop your file here'],
			[`/databases/${id}/logs`, 'Everything'],
			[`/databases/${id}/variables`, 'POSTGRES_PASSWORD'],
			[`/databases/${id}/advanced`, 'How much it may use']
		]) {
			await page.goto(path)
			await page
				.getByRole('main')
				.getByText(ready)
				.first()
				.waitFor({ timeout: 10_000 })
				.catch(() => expect.soft(path, `never showed ${ready}`).toBe(''))
			const more = page.getByText('More options', { exact: true })
			for (const m of await more.all()) await m.click()
			await checkLayout(page, path.replace(id, 'db'), width < 640)
			await checkAxe(page, path.replace(id, 'db'))
		}
	})
}

test('keyboard: every kind of dialog on the database pages keeps the focus and gives it back', async ({
	page
}) => {
	test.setTimeout(90_000)
	await signIn(page)
	const project = await newProject(page, fresh('keys'))
	const id = await newDatabase(page, project.id, fresh('data'))
	for (const [path, opener] of [
		['', 'Restart'],
		['', 'Download a copy'],
		['', 'Connect an app'],
		['/backups', 'Change'],
		['/backups', 'Add a place'],
		['/backups', 'Back up now'],
		['/volumes', 'Download raw files'],
		['/variables', 'Add variable'],
		['/advanced', 'Save changes'],
		['/advanced', 'Delete database']
	]) {
		await page.goto(`/databases/${id}${path}`)
		const button = page
			.getByRole('main')
			.getByRole('button', { name: opener, exact: true })
		await expect(button).toBeEnabled()
		await button.focus()
		await page.keyboard.press('Enter')
		const dialog = page.getByRole('dialog')
		await expect(dialog).toBeVisible()
		for (let i = 0; i < 10; i++) {
			await page.keyboard.press('Tab')
			expect(
				await dialog.evaluate((el) => el.contains(document.activeElement)),
				`${path} ${opener}: focus stays inside`
			).toBe(true)
		}
		await page.keyboard.press('Escape')
		await expect(dialog).toHaveCount(0)
		await expect(button).toBeFocused()
	}
})
