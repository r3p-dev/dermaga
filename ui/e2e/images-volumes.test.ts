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

async function login(page: Page) {
	await page.goto('/login')
	await page.fill('#admin-password', 'correct-password-123')
	const projectsRes = waitForAPI(page, '/api/projects')
	await page.click('button[type="submit"]')
	await expect(page).toHaveURL(/\/$/)
	await projectsRes
}

test.describe('M15: Image source & volumes (IMG-*, VOL-*)', () => {
	test('wizard image source, volumes CRUD/guard, downtime warnings, digest check, axe light/dark & keyboard', async ({
		page
	}, testInfo) => {
		const tag = `${testInfo.workerIndex}-${testInfo.repeatEachIndex}-${Date.now()}`
		const imgAppName = `caddy-${tag}`.slice(0, 28)
		const secondAppName = `other-${tag}`.slice(0, 28)
		const volName = `vol-${tag}`.slice(0, 28)
		const digest1 = 'sha256:' + 'a'.repeat(64)
		const digest2 = 'sha256:' + 'b'.repeat(64)

		await page.setViewportSize({ width: 1280, height: 800 })
		await login(page)

		const imgRefNoPort = 'registry.example.test/org/custom:v1'
		const imgRefWithPort = 'registry.example.test/org/caddy:2.9.1-alpine'
		// Intercept external registry & DNS calls only; all app/volume/project endpoints hit the real Go backend.
		let inspectMode: 'with-port' | 'no-port' = 'with-port'
		await page.route('**/api/images/inspect', async (route) => {
			if (inspectMode === 'no-port') {
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: JSON.stringify({
						image_ref: imgRefNoPort,
						digest: digest1,
						pinned_ref: `${imgRefNoPort}@${digest1}`,
						suggested_port: 0
					})
				})
				return
			}
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					image_ref: imgRefWithPort,
					digest: digest1,
					pinned_ref: `${imgRefWithPort}@${digest1}`,
					suggested_port: 8080
				})
			})
		})
		await page.route('**/api/domains/check', async (route) => {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					domain: 'caddy.example.test',
					a_matches: true,
					aaaa_mismatch: false,
					resolved_ips: ['203.0.113.10']
				})
			})
		})

		// 1. Wizard: switch to Public container image using keyboard
		await page.goto('/apps/new')
		await page.getByRole('button', { name: 'A ready-made app' }).focus()
		await page.keyboard.press('Enter')
		await expect(
			page.getByRole('heading', { name: 'Which ready-made app?' })
		).toBeVisible()

		// Inspect with no EXPOSE -> port becomes empty & required
		inspectMode = 'no-port'
		await page.fill('#svc-image-ref', imgRefNoPort)
		await page.getByRole('button', { name: 'Continue' }).click()
		await expect(page.getByText(digest1)).toBeVisible()
		await expect(page.locator('#svc-port')).toHaveValue('')
		await page.getByRole('button', { name: 'Back', exact: true }).click()

		// Inspect with EXPOSE 8080 -> port prefilled
		inspectMode = 'with-port'
		await page.fill('#svc-image-ref', 'caddy:2.9.1-alpine')
		await page.getByRole('button', { name: 'Continue' }).click()
		await page.getByText('More options').click()
		await expect(page.getByText(imgRefWithPort)).toBeVisible()
		await expect(page.locator('#svc-port')).toHaveValue('8080')

		await assertAxeAA(page, 'Wizard image source (light)')

		// Fill app name + domain and create image app on real backend ("Put it online right away" is on)
		await page.fill('#svc-name', imgAppName)
		await page.fill('#svc-domain', `${imgAppName}.example.test`)
		await expect(page.locator('#svc-online')).toBeChecked()
		const createRes = page.waitForResponse(
			(r) =>
				new URL(r.url()).pathname === '/api/apps' &&
				r.request().method() === 'POST'
		)
		await page.getByRole('button', { name: 'Put it online' }).click()
		const createdResp = await createRes
		expect(createdResp.status()).toBe(201)
		const createdJson = (await createdResp.json()) as {
			app: { id: string }
			deployment: { id: string }
		}
		const appId = createdJson.app.id

		// 2. The project shows the image the app comes from
		await page.goto('/projects/prj_default')
		const appCard = page.locator(`a[href="/apps/${appId}"]`)
		await expect(appCard).toBeVisible()
		await expect(appCard.getByText('Caddy 2.9.1-alpine')).toBeVisible()

		// 3. Volumes tab: create & attach volume
		await page.goto(`/apps/${appId}/volumes`)
		await expect(
			page.getByRole('heading', { name: 'Kept folders', exact: true })
		).toBeVisible()
		await page.getByText('More options', { exact: true }).click()
		await page.fill('#folder-name', volName)
		await page.fill('#folder-mount', '/data')
		const attRes = page.waitForResponse(
			(r) =>
				new URL(r.url()).pathname === `/api/apps/${appId}/volumes` &&
				r.request().method() === 'POST'
		)
		await page.getByRole('button', { name: 'Keep this folder' }).click()
		expect((await attRes).status()).toBe(201)
		await expect(
			page.getByText('The app reads and writes here: /data')
		).toBeVisible()
		await expect(
			page.getByText('is away for a few seconds at every update', {
				exact: false
			})
		).toBeVisible()

		await assertAxeAA(page, 'Volumes tab (light)')

		// Dark mode axe check on Volumes tab
		await page.evaluate(() => {
			document.documentElement.classList.add('dark')
		})
		await assertAxeAA(page, 'Volumes tab (dark)')
		await page.evaluate(() => {
			document.documentElement.classList.remove('dark')
		})

		// Create a second app via browser fetch (sends exact Origin + cookie) and verify attaching the same volume is refused naming imgAppName
		const app2Result = await page.evaluate(
			async ({ name, imgRef, digest }) => {
				const r = await fetch('/api/apps', {
					method: 'POST',
					headers: { 'Content-Type': 'application/json' },
					body: JSON.stringify({
						name,
						source_type: 'image',
						image_ref: imgRef,
						image_digest: digest,
						port: 80,
						health_type: 'none',
						domain: `${name}.example.test`
					})
				})
				return { status: r.status, body: await r.json() }
			},
			{ name: secondAppName, imgRef: imgRefWithPort, digest: digest1 }
		)
		expect(app2Result.status).toBe(201)
		const app2Id = (app2Result.body as { app: { id: string } }).app.id

		// The list was loaded before the first app took the folder; the server still refuses it.
		await page.route('**/api/volumes?*', async (route) => {
			const res = await route.fetch()
			const data = await res.json()
			for (const v of data.volumes) delete v.app_id
			await route.fulfill({ json: data })
		})
		await page.goto(`/apps/${app2Id}/volumes`)
		await page.getByText('More options', { exact: true }).click()
		await page.getByRole('button', { name: 'One from this server' }).click()
		await page.fill('#folder-mount', '/other')
		await page.getByRole('button', { name: 'Keep this folder' }).click()
		await expect(
			page.getByRole('alert').filter({ hasText: imgAppName })
		).toBeVisible()
		await page.unroute('**/api/volumes?*')

		// 4. Downtime warning where the image is downloaded again
		await page.goto(`/apps/${appId}/deployments`)
		await page.getByText('More options').click()
		await expect(
			page.getByRole('button', { name: 'Download again' })
		).toBeVisible()
		await expect(
			page.getByText('is away for a few seconds, because of its kept files', {
				exact: false
			})
		).toBeVisible()

		// 5. Downtime & data notice on Rollback dialog (using intercepted rollback-preview for retained release)
		await page.route(`**/api/apps/${appId}/deployments?*`, async (route) => {
			const res = await route.fetch()
			const data = await res.json()
			data.deployments[0].rollback_eligible = true
			await route.fulfill({ json: data })
		})
		await page.route(`**/api/apps/${appId}`, async (route) => {
			const res = await route.fetch()
			const data = await res.json()
			if (data.deployments?.length > 0) {
				data.deployments[0].rollback_eligible = true
				data.active_release_id = 'dep_other'
			}
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify(data)
			})
		})
		await page.route(
			`**/api/apps/${appId}/rollback-preview*`,
			async (route) => {
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: JSON.stringify({
						deployment: {
							id: createdJson.deployment.id,
							release_number: 1,
							status: 'inactive',
							trigger: 'manual',
							commit_hash: digest1,
							commit_message: 'Initial',
							started_at: new Date().toISOString(),
							rollback_eligible: true
						},
						env_changes: [],
						memory_check: {
							ok: true,
							available_bytes: 1024 * 1024 * 1024,
							needed_bytes: 256 * 1024 * 1024
						}
					})
				})
			}
		)
		await page.goto(`/apps/${appId}/deployments`)
		await page
			.getByRole('button', { name: /^Go back to this/ })
			.first()
			.click()
		await expect(
			page.getByText('Your data stays', { exact: false })
		).toBeVisible()
		await page.getByRole('button', { name: 'Cancel' }).click()
		await page.unroute(`**/api/apps/${appId}`)
		await page.unroute(`**/api/apps/${appId}/deployments?*`)
		await page.unroute(`**/api/apps/${appId}/rollback-preview*`)

		// 6. Advanced: Look for a newer image & Delete app with checkbox unchecked by default
		await page.route(`**/api/apps/${appId}/image/check`, async (route) => {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					image_ref: imgRefWithPort,
					current_digest: digest2,
					latest_digest: digest2,
					has_update: true
				})
			})
		})
		await page.goto(`/apps/${appId}/advanced`)
		await expect(
			page.getByRole('heading', { name: 'Version', exact: true })
		).toBeVisible()
		await page.getByText('More options').click()
		await page.getByRole('button', { name: 'Look for a newer one' }).click()
		await expect(
			page.getByRole('button', { name: 'Put it online' })
		).toBeVisible()
		await page.getByRole('button', { name: 'Later' }).click()

		// Image apps hide branch/Containerfile/build-context/watch-paths and save settings without branch
		await expect(page.locator('#set-branch')).toHaveCount(0)
		await expect(page.locator('#set-file')).toHaveCount(0)
		await expect(page.locator('#set-folder')).toHaveCount(0)
		await expect(page.locator('#set-watch')).toHaveCount(0)
		await page.fill('#set-port', '8081')
		await page.getByRole('button', { name: 'Do not test' }).click()
		await page.getByRole('button', { name: 'Save changes' }).click()
		await expect(page.getByText('Saved', { exact: true })).toBeVisible()

		await assertAxeAA(page, 'Advanced image source (light)')

		// Delete dialog: "Also delete its kept folder" unchecked by default
		await page.getByRole('link', { name: 'Stop, move or delete' }).click()
		await page.getByRole('button', { name: 'Delete app' }).click()
		const delCheckbox = page.getByLabel(/Also delete its kept folder/i)
		await expect(delCheckbox).toBeVisible()
		await expect(delCheckbox).not.toBeChecked()
		await page.fill('#confirm-dialog-input', imgAppName)
		await page
			.getByRole('dialog')
			.getByRole('button', { name: 'Delete app' })
			.click()
		await expect(page).toHaveURL(/\/projects\/prj_default$/)

		// Verify volume still exists and is now detached, then delete it via UI
		await page.goto(`/apps/${app2Id}/volumes`)
		await page.getByText('More options', { exact: true }).click()
		await expect(page.getByText(volName)).toBeVisible()
		await page.getByRole('button', { name: `Delete ${volName}` }).click()
		await page.fill('#confirm-dialog-input', volName)
		await page
			.getByRole('dialog')
			.getByRole('button', { name: 'Delete folder' })
			.click()
		await expect(
			page.getByRole('listitem').filter({ hasText: volName })
		).toHaveCount(0)
	})
	test('a new app shows its project in the breadcrumb at once', async ({
		page
	}, testInfo) => {
		const name = `crumb-${testInfo.workerIndex}-${Date.now()}`.slice(0, 28)
		await login(page) // the panel loads its app list here, before the app exists
		const created = await page.evaluate(async (name) => {
			const r = await fetch('/api/apps', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({
					name,
					source_type: 'image',
					image_ref: 'registry.example.test/org/caddy:2.9.1-alpine',
					image_digest: 'sha256:' + 'a'.repeat(64),
					port: 80,
					health_type: 'none',
					domain: `${name}.example.test`
				})
			})
			return { status: r.status, body: await r.json() }
		}, name)
		expect(created.status).toBe(201)
		const appId = (created.body as { app: { id: string } }).app.id

		await page.locator('aside a[href="/projects"]').click()
		await page
			.getByRole('link', { name: /Default/ })
			.first()
			.click()
		await expect(page).toHaveURL(/\/projects\/prj_default$/)
		await page.locator(`a[href="/apps/${appId}"]`).click()
		await expect(page).toHaveURL(new RegExp(`/apps/${appId}$`))
		await expect(page.getByRole('heading', { name })).toBeVisible()
		const crumbs = page.getByRole('navigation', { name: 'breadcrumb' })
		await expect(
			crumbs.getByRole('link', { name: 'Default', exact: true })
		).toHaveAttribute('href', '/projects/prj_default')
		await expect(crumbs.getByRole('link', { name, exact: true })).toBeVisible()
	})
})
