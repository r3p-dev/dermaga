import { expect, test, type Page } from './fixtures'
import { api, checkAxe, signIn } from './helpers'

// The daemon really asks the website, which a stand-in for Traefik answers (e2e/host/outside.ts).
test.use({ hostTools: true })

const online = async (page: Page, name: string) => {
	const { app } = await api<{ app: { id: string } }>(
		page,
		'POST',
		'/api/apps',
		{
			name,
			source_type: 'image',
			image_ref: 'registry.example.test/org/search:1.2',
			image_digest: 'sha256:' + 'a'.repeat(64),
			port: 7700,
			health_type: 'none',
			domain: `pic-${name}.example.test`
		}
	)
	await expect
		.poll(
			async () =>
				(
					await api<{ active_release_id?: string }>(
						page,
						'GET',
						`/api/apps/${app.id}`
					)
				).active_release_id,
			{ timeout: 45_000 }
		)
		.toBeTruthy()
	return app.id
}

test('A website shows its own picture, or the coloured tile (Home, app page)', async ({
	page
}) => {
	test.setTimeout(240_000)
	await signIn(page)
	const stamp = Date.now().toString(36)
	const site = await online(page, `site-${stamp}`)
	const plain = await online(page, `none-${stamp}`)

	// The daemon looks once a minute.
	const pictureOf = async (id: string) =>
		(await api<{ picture: string }>(page, 'GET', `/api/apps/${id}`)).picture
	await expect
		.poll(() => pictureOf(site), { timeout: 100_000, intervals: [2000] })
		.toMatch(/^\/api\/apps\/.+\/picture\?v=\d+$/)

	const outside: string[] = []
	page.on('request', (r) => {
		if (new URL(r.url()).hostname !== '127.0.0.1') outside.push(r.url())
	})
	await page.goto('/')
	const card = (id: string) =>
		page.locator(`main a[href="/apps/${id}"]`).first()
	const loaded = (id: string) =>
		card(id)
			.locator('img')
			.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth)
	await expect.poll(() => loaded(site)).toBe(960)
	await expect(card(plain).locator('[data-picture]')).toBeVisible()
	await expect(card(plain).locator('img')).toHaveCount(0)
	await checkAxe(page, 'Home with a picture')

	await page.goto(`/apps/${site}`)
	const picture = page.locator('main [data-picture] img').first()
	await expect
		.poll(() => picture.evaluate((img: HTMLImageElement) => img.naturalWidth))
		.toBe(960)

	// A stopped app keeps it, in grey.
	await api(page, 'POST', `/api/apps/${site}/stop`)
	await page.reload()
	await expect(page.locator('main [data-picture]').first()).toHaveCSS(
		'filter',
		'grayscale(1)'
	)

	// A picture that does not load gives the tile.
	await page.route('**/picture?*', (route) => route.fulfill({ status: 404 }))
	await page.reload()
	await expect(page.locator('main [data-picture]').first()).toBeVisible()
	await expect(picture).toHaveCount(0)
	expect(outside).toEqual([])

	// Without sign-in there is no picture.
	const url = await pictureOf(site)
	await page.context().clearCookies()
	expect((await page.request.get(url)).status()).toBe(401)
})
