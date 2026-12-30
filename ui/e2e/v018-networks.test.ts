import { writeFileSync } from 'node:fs'
import { join } from 'node:path'
import type {
	AppDetailResponse,
	ProjectDetailResponse,
	ProjectNetworkInfo
} from '../src/lib/types/api'
import { expect, test, type Page } from './fixtures'
import { api, checkAxe, checkLayout, signIn, SIZES } from './helpers'

// Projects with a network of their own (NET-1): names, connections and moves. The daemon is real; Podman
// and systemd are stand-ins, so what a network lets through is proven on dermaga-vm instead.
test.use({ hostTools: true })

const DIGEST = 'sha256:' + 'a'.repeat(64)
let made = 0
const fresh = (base: string) =>
	`${base}-${test.info().workerIndex}-${Date.now().toString(36)}${made++}`

const getApp = (page: Page, id: string) =>
	api<AppDetailResponse>(page, 'GET', `/api/apps/${id}`)

const newProject = (page: Page, name: string) =>
	api<{ id: string }>(page, 'POST', '/api/projects', { name, description: '' })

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
	projectId: string,
	deploy = false
) {
	const res = await api<{ app: { id: string } }>(page, 'POST', '/api/apps', {
		name,
		project_id: projectId,
		source_type: 'image',
		image_ref: 'registry.example.test/org/search:1.2',
		image_digest: DIGEST,
		port: 7700,
		health_type: 'none',
		internal_only: true,
		deploy
	})
	if (deploy) await online(page, res.app.id)
	return res.app.id
}

/** App `name` in project `from` uses app `search`; project `to` is empty. */
async function twoProjects(page: Page, name = 'web', deploy = false) {
	const from = fresh('shop')
	const to = fresh('blog')
	const fromId = (await newProject(page, from)).id
	const toId = (await newProject(page, to)).id
	const web = await privateApp(page, name, fromId, deploy)
	const search = await privateApp(page, 'search', fromId)
	await api(page, 'PUT', `/api/apps/${web}/env`, {
		env: [
			{
				key: 'SEARCH_URL',
				runtime: true,
				reference: { target_kind: 'app', target_id: search, field: 'address' }
			}
		]
	})
	return { from, to, fromId, toId, web, search }
}

async function openMove(page: Page, id: string, to: string) {
	await page.goto(`/apps/${id}/advanced/danger`)
	await page.getByRole('button', { name: 'Move', exact: true }).click()
	const dialog = page.getByRole('dialog', { name: /to another project/ })
	await dialog.getByRole('button', { name: to }).click()
	return dialog
}

test('Names: free in another project, taken in the same one (NET-3)', async ({
	page
}) => {
	await signIn(page)
	const { from, toId, fromId, web } = await twoProjects(page)
	const second = await privateApp(page, 'web', toId)
	expect(await getApp(page, second)).toMatchObject({
		name: 'web',
		internal_address: 'http://web:7700'
	})

	await page.goto(`/apps/new?project=${fromId}`)
	await page.getByRole('button', { name: 'A ready-made app' }).click()
	await page
		.locator('#svc-image-ref')
		.fill('registry.example.test/org/search:1.2')
	await page.getByRole('button', { name: 'Continue' }).click()
	await page.locator('#svc-name').fill('web')
	await expect(
		page.getByText('The name web is already used in this project.')
	).toBeVisible()

	// Two parts with one name: the search says which is which.
	await page.goto('/')
	await page
		.getByRole('button', { name: /^Search/ })
		.first()
		.click()
	await page.getByRole('combobox', { name: 'Search' }).fill('web')
	await page.getByRole('option', { name: `web in ${from}` }).click()
	await expect(page).toHaveURL(`/apps/${web}`)
})

test('Move: the dialog names what is lost, and the copy runs in the new project (PRJ-5)', async ({
	page
}) => {
	test.slow() // two versions, and the old one gets 10 s to finish its work
	await signIn(page)
	const { from, to, toId, web, search } = await twoProjects(page, 'web', true)

	// The part that others use says who loses it.
	let dialog = await openMove(page, search, to)
	await expect(dialog).toContainText(
		`web in ${from} uses search and cannot reach it any more.`
	)
	await page.keyboard.press('Escape')

	dialog = await openMove(page, web, to)
	await expect(dialog).toContainText(
		`web loses its connection to search in ${from}. Connect it again in the new project.`
	)
	for (const [width, height] of SIZES) {
		await page.setViewportSize({ width, height })
		dialog = await openMove(page, web, to)
		await checkLayout(page, `move dialog at ${width}`, width < 500)
		await checkAxe(page, `move dialog at ${width}`)
	}
	await dialog.getByRole('button', { name: 'Move', exact: true }).click()
	await expect(page.getByText(`web is starting in ${to}`)).toBeVisible()
	await online(page, web, 2)
	const app = await getApp(page, web)
	expect(app.project_id).toBe(toId)
	expect(app.env).toEqual([])
	await page.goto('/activity')
	await expect(page.getByText(`Moved web to ${to}`).first()).toBeVisible()
})

test('Move: when the copy does not start, everything goes back (PRJ-5)', async ({
	page,
	units
}) => {
	test.slow() // two versions, and the old one gets 10 s to finish its work
	await signIn(page)
	const name = fresh('front') // no other app has it, so its unit has it too
	const { from, to, fromId, web } = await twoProjects(page, name, true)
	writeFileSync(join(units, `broken-app-${name}-r2.service`), '')
	const dialog = await openMove(page, web, to)
	await dialog.getByRole('button', { name: 'Move', exact: true }).click()
	const toast = page.getByText(
		`${name} did not start in ${to}, so it is in ${from} again.`
	)
	await expect(toast).toBeVisible({ timeout: 20_000 })
	await expect(toast).toContainText(
		`In ${to} it had no connection to search. To connect it first, stop it before you move it.`
	)
	const app = await getApp(page, web)
	expect(app).toMatchObject({
		project_id: fromId,
		runtime: { state: 'running' }
	})
	expect(app.env.map((v) => v.key)).toEqual(['SEARCH_URL'])
})

/** Shows a project as one that still shares its network; the daemon of the tests has none. */
async function shared(page: Page, id: string, network: ProjectNetworkInfo) {
	await page.route(`**/api/projects/${id}`, async (route) => {
		const res = await route.fetch()
		const body = (await res.json()) as ProjectDetailResponse
		body.project.network = network
		await route.fulfill({ response: res, json: body })
	})
}

test('A project that others can still reach says who, and tries again (NET-1)', async ({
	page
}) => {
	await signIn(page)
	const { from, to, fromId, toId } = await twoProjects(page)
	const link = {
		from: 'web',
		from_project_id: toId,
		from_project: to,
		to: 'search',
		to_project_id: fromId,
		to_project: from,
		how: 'the variable SEARCH_URL'
	}
	const network = { own: false, checking: false, links: [link], reason: '' }
	await shared(page, fromId, network)
	for (const [width, height] of SIZES) {
		await page.setViewportSize({ width, height })
		await page.goto(`/projects/${fromId}`)
		const notice = page.getByText(`Other projects can still reach ${from}.`)
		await expect(notice).toBeVisible()
		await expect(
			page.getByRole('listitem').filter({ hasText: 'SEARCH_URL' })
		).toContainText(
			new RegExp(`web in ${to}\\s+uses\\s+search\\s*: the variable`)
		)
		await checkLayout(page, `shared project at ${width}`, width < 500)
		await checkAxe(page, `shared project at ${width}`)
	}

	const asked = page.waitForRequest(
		(r) => r.method() === 'POST' && r.url().endsWith(`/${fromId}/network`)
	)
	network.checking = true
	const again = page.getByRole('button', { name: 'Try again' })
	await again.focus()
	await page.keyboard.press('Enter')
	await asked
	await expect(
		page.getByText(`${from} is getting its own network.`)
	).toBeVisible()
	await expect(again).toHaveCount(0)

	Object.assign(network, { checking: false, links: [], reason: 'netavark: no' })
	await page.reload()
	await page.getByText('Technical details').click()
	await expect(page.getByText('netavark: no')).toBeVisible()
})
