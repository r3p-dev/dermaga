import { test, expect, type Page } from './fixtures'
import { waitForAPI } from './helpers'

async function login(page: Page) {
	await page.goto('/login')
	await page.fill('#admin-password', 'correct-password-123')
	const projectsRes = waitForAPI(page, '/api/projects')
	await page.click('button[type="submit"]')
	await expect(page).toHaveURL(/\/$/)
	await projectsRes
}

test.describe('v0.17.0 readiness flows', () => {
	test('internal-only create without deploy, server field reason, Not deployed yet -> Deploy, failed-start logs, and release command', async ({
		page
	}, testInfo) => {
		const tag = `${testInfo.workerIndex}-${testInfo.repeatEachIndex}-${Date.now()}`
		const appName = `v17-${tag}`.slice(0, 28)
		const digest = 'sha256:' + 'c'.repeat(64)
		const imgRef = 'registry.example.test/org/web:1.0'

		await page.setViewportSize({ width: 1280, height: 800 })
		await login(page)

		await page.route('**/api/images/inspect', async (route) => {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					image_ref: imgRef,
					digest,
					pinned_ref: `${imgRef}@${digest}`,
					suggested_port: 3000
				})
			})
		})

		// 1. Server field validation reason shown instead of "validation failed".
		await page.goto('/apps/new')
		await page.getByRole('button', { name: 'A ready-made app' }).click()
		await page.fill('#svc-image-ref', imgRef)
		await page.getByRole('button', { name: 'Continue' }).click()
		await page.getByText('More options').click()
		await expect(page.getByText(digest)).toBeVisible()
		await page.fill('#svc-name', appName)
		await page.fill('#svc-domain', 'not an address')
		await page.getByRole('button', { name: 'Put it online' }).click()
		await expect(page.locator('#svc-domain')).toHaveAttribute(
			'aria-invalid',
			'true'
		)
		await expect(page.locator('form').getByRole('alert')).toBeVisible()
		await expect(page.getByText(/^validation failed$/i)).toHaveCount(0)

		// 2. Internal-only image app created without deploying ("Put it online right away" is off).
		await page.uncheck('#svc-online')
		await page.getByRole('button', { name: 'Only this project' }).click()
		await expect(page.locator('#svc-domain')).toHaveCount(0)
		const createReqPromise = page.waitForRequest(
			(req) => req.url().endsWith('/api/apps') && req.method() === 'POST'
		)
		await page.getByRole('button', { name: 'Save for later' }).click()
		const createBody = (await createReqPromise).postDataJSON()
		expect(createBody.internal_only).toBe(true)
		expect(createBody.skip_deploy).toBe(true)
		expect(createBody.domain).toBe('')

		// 3. Lands on app page that says what is left, with a button to put it online.
		await expect(page).toHaveURL(/\/apps\/app_/)
		const appId = page.url().split('/apps/')[1].split('/')[0]
		await expect(
			page.getByRole('heading', { name: 'Ready when you are' })
		).toBeVisible()

		// 4. Save a release command in Advanced and confirm persistence after reload.
		await page.goto(`/apps/${appId}/advanced`)
		await page.getByText('More options').click()
		const releaseCmdInput = page.locator('#set-prepare')
		await expect(releaseCmdInput).toBeVisible()
		await releaseCmdInput.fill('node ace migration:run --force')
		const patchRes = waitForAPI(page, `/api/apps/${appId}`, 'PATCH')
		await page.getByRole('button', { name: 'Save changes' }).click()
		await patchRes
		await page.reload()
		await page.getByText('More options').click()
		await expect(page.locator('#set-prepare')).toHaveValue(
			'node ace migration:run --force'
		)

		// 5. Return to Overview and press "Put it online" -> calls POST /api/apps/{id}/deploy.
		await page.goto(`/apps/${appId}`)
		const deployReqPromise = page.waitForRequest(
			(req) =>
				req.url().endsWith(`/api/apps/${appId}/deploy`) &&
				req.method() === 'POST'
		)
		await page
			.getByRole('button', { name: 'Put it online', exact: true })
			.click()
		await deployReqPromise
		await expect(page).toHaveURL(/\/deployments\/dep_/)
		const depId = page.url().split('/deployments/')[1].split('/')[0]

		// 6. Deployment page renders failed-start startup_logs returned by GET /api/deployments/{id}.
		await page.route(`**/api/deployments/${depId}`, async (route) => {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					id: depId,
					app_id: appId,
					release_number: 1,
					status: 'failed',
					status_label: 'failed',
					trigger: 'manual',
					commit_hash: digest,
					commit_message: 'Initial deploy',
					error_message: 'HTTP health check /health/live timed out after 30s',
					startup_logs:
						'Error: database connection refused\nsecret=***REDACTED***',
					started_at: new Date().toISOString(),
					rollback_eligible: false
				})
			})
		})
		await page.reload()
		await expect(
			page.getByRole('heading', { name: 'This version did not go online' })
		).toBeVisible()
		await expect(
			page.getByRole('log').getByText(/database connection refused/)
		).toBeVisible()
	})
})
