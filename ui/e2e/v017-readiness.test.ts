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
		await page.getByRole('tab', { name: 'Public container image' }).click()
		await page.fill('#svc-image-ref', imgRef)
		await page.getByRole('button', { name: 'Inspect' }).click()
		await expect(page.getByText(digest)).toBeVisible()
		await page.fill('#svc-name', appName)
		await page.getByRole('button', { name: 'Create app' }).click()
		await expect(page.getByText(/primary domain is required/i)).toBeVisible()
		await expect(page.getByText(/^validation failed$/i)).toHaveCount(0)

		// 2. Internal-only image app created without deploying (default checked for image apps).
		await expect(page.locator('#svc-skip-deploy')).toBeChecked()
		await page.check('#svc-internal-only')
		await expect(page.locator('#svc-domain')).toBeDisabled()
		const createReqPromise = page.waitForRequest(
			(req) => req.url().endsWith('/api/apps') && req.method() === 'POST'
		)
		await page.getByRole('button', { name: 'Create app' }).click()
		const createBody = (await createReqPromise).postDataJSON()
		expect(createBody.internal_only).toBe(true)
		expect(createBody.skip_deploy).toBe(true)
		expect(createBody.domain).toBe('')

		// 3. Lands on app page showing "Not deployed yet" with a Deploy button.
		await expect(page).toHaveURL(/\/apps\/app_/)
		const appId = page.url().split('/apps/')[1].split('/')[0]
		await expect(page.getByText('Not deployed yet').first()).toBeVisible()

		// 4. Save a release command in Advanced and confirm persistence after reload.
		await page.goto(`/apps/${appId}/advanced`)
		const releaseCmdInput = page.locator('#adv-release-cmd')
		await expect(releaseCmdInput).toBeVisible()
		await releaseCmdInput.fill('node ace migration:run --force')
		const patchRes = waitForAPI(page, `/api/apps/${appId}`, 'PATCH')
		await page.getByRole('button', { name: 'Save' }).first().click()
		await patchRes
		await page.reload()
		await expect(page.locator('#adv-release-cmd')).toHaveValue(
			'node ace migration:run --force'
		)

		// 5. Return to Overview and click Deploy -> calls POST /api/apps/{id}/deploy.
		await page.goto(`/apps/${appId}`)
		const deployReqPromise = page.waitForRequest(
			(req) =>
				req.url().endsWith(`/api/apps/${appId}/deploy`) &&
				req.method() === 'POST'
		)
		await page.getByRole('button', { name: 'Deploy', exact: true }).click()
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
			page.getByText('Container / release command logs (failed release)')
		).toBeVisible()
		await expect(page.getByText(/database connection refused/)).toBeVisible()
	})
})
