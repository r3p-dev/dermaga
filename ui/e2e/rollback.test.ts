import { test, expect, type Page, type Route } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { settleTransitions, waitForAPI } from './helpers'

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

// Same effect as the theme toggle (class on <html> + localStorage); works while a modal dialog
// blocks clicks on the page behind it.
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

function dep(
	n: number,
	status: string,
	label: string,
	eligible: boolean,
	extra: Record<string, unknown> = {}
) {
	return {
		id: `dep_${n}`,
		app_id: 'app_rb',
		release_number: n,
		status,
		status_label: label,
		trigger: n === 4 ? 'rollback' : 'push',
		commit_hash: `${n}${n}${n}${n}abc`,
		commit_message: `change ${n}`,
		build_logs: '==> Deployment is live\n',
		started_at: new Date(Date.now() - n * 3600_000).toISOString(),
		finished_at: new Date(Date.now() - n * 3600_000 + 90_000).toISOString(),
		rollback_eligible: eligible,
		...extra
	}
}

const baseApp = {
	id: 'app_rb',
	name: 'shop',
	display_name: 'shop',
	project_id: 'prj_default',
	project_name: 'Default',
	project_color: 'indigo',
	picture: '',
	source_type: 'github',
	volume_count: 0,
	internal_only: false,
	description: '',
	desired_state: 'running',
	runtime: { state: 'running', uptime_sec: 60, restart_count: 0 },
	repo_full_name: 'r3p-dev/dermaga-test-app',
	branch: 'main',
	containerfile_path: 'Containerfile',
	build_context: '.',
	port: 8080,
	health_type: 'http',
	health_path: '/health',
	health_cmd: '',
	health_timeout_sec: 30,
	health_consecutive: 3,
	memory_limit: '512m',
	cpu_limit: '1.0',
	pids_limit: 128,
	read_only_root: false,
	add_capabilities: [],
	primary_domain: 'shop.example.com',
	env: [{ key: 'API_KEY', runtime: true, build_time: false }],
	created_at: '2026-11-26T00:00:00Z',
	updated_at: '2026-11-26T00:00:00Z'
}

test.describe('M7a: Deployments tab, redeploy and rollback (DEP-1, DEP-4, DEP-9, UI-3, UI-7, UI-8)', () => {
	test('rollback and redeploy dialogs, refusals, live status, desktop+narrow light+dark', async ({
		page
	}) => {
		test.setTimeout(120_000)
		let rolledBack = false
		let memoryOK = true
		let rollbackBodies: unknown[] = []
		let rollbackConflict = true

		const versions = () =>
			rolledBack
				? [
						dep(5, 'switching', 'Switching traffic', false, {
							trigger: 'rollback',
							finished_at: undefined
						}),
						dep(3, 'active', 'live', false),
						dep(2, 'inactive', 'Previous release', true),
						dep(1, 'failed', 'failed', false, {
							error_message: 'HTTP health check /health timed out after 30s'
						})
					]
				: [
						dep(3, 'active', 'live', false),
						dep(2, 'inactive', 'Previous release', true),
						dep(1, 'failed', 'failed', false, {
							error_message: 'HTTP health check /health timed out after 30s'
						})
					]
		await page.route('**/api/apps/app_rb/deployments*', (route) => {
			const deployments = versions()
			return json(route, 200, {
				deployments,
				total: deployments.length,
				limit: 6,
				offset: 0
			})
		})
		await page.route('**/api/apps/app_rb', (route) =>
			json(route, 200, {
				...baseApp,
				active_release_id: rolledBack ? 'dep_5' : 'dep_3',
				deployments: versions()
			})
		)
		await page.route('**/api/apps/app_rb/memory-check', (route) =>
			json(route, 200, {
				available_bytes: memoryOK ? 1536 * 1048576 : 300 * 1048576,
				needed_bytes: 512 * 1048576,
				ok: memoryOK,
				memory_limit: '512m'
			})
		)
		await page.route('**/api/apps/app_rb/rollback-preview*', (route) =>
			json(route, 200, {
				deployment: dep(2, 'inactive', 'Previous release', true),
				env_changes: [
					{ name: 'API_KEY', change: 'changed' },
					{ name: 'NEW_FLAG', change: 'added' },
					{ name: 'OLD_FLAG', change: 'removed' }
				],
				memory: {
					available_bytes: 1536 * 1048576,
					needed_bytes: 512 * 1048576,
					ok: true,
					memory_limit: '512m'
				}
			})
		)
		await page.route('**/api/apps/app_rb/rollback', async (route) => {
			rollbackBodies.push(route.request().postDataJSON())
			if (rollbackConflict) {
				await json(route, 409, { error: 'Cancel the running build first' })
				return
			}
			rolledBack = true
			await json(
				route,
				202,
				dep(5, 'starting', 'starting', false, { trigger: 'rollback' })
			)
		})
		await page.route('**/api/apps/app_rb/deploy', async (route) => {
			const body = route.request().postDataJSON() as { commit?: string }
			if (body.commit && body.commit !== 'abc1234') {
				await json(route, 400, {
					error: 'validation failed',
					fields: {
						commit: `commit ${body.commit} was not found in r3p-dev/dermaga-test-app`
					}
				})
				return
			}
			await json(route, 202, dep(6, 'queued', 'queued', false))
		})
		await page.route('**/api/deployments/dep_*', (route) => {
			const id = new URL(route.request().url()).pathname.split('/').pop()
			const found = versions().find((d) => d.id === id)
			return found
				? json(route, 200, { ...found, steps: [] })
				: json(route, 200, dep(6, 'queued', 'queued', false))
		})
		await page.route('**/api/deployments/*/logs/stream', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'text/event-stream',
				body: route.request().url().includes('/dep_5/')
					? 'event: log\ndata: "==> Rolling back to r2: image localhost/dermaga/shop:r2, its environment and settings (no rebuild)\\n"\n\n' +
						'event: status\ndata: "Switching traffic"\n\n'
					: 'event: status\ndata: "queued"\n\n'
			})
		)

		await page.setViewportSize({ width: 1280, height: 900 })
		await page.goto('/login')
		await page.fill('#admin-password', 'correct-password-123')
		await page.click('button[type="submit"]')
		await expect(page).toHaveURL(/\/$/)

		{
			const appRb = waitForAPI(page, '/api/apps/app_rb')
			await page.goto('/apps/app_rb')
			await appRb
		}
		await page
			.getByRole('navigation', { name: 'App', exact: true })
			.getByRole('link', { name: 'Versions' })
			.click()
		const rows = page.locator('tbody tr', { hasText: 'change ' })
		await expect(rows).toHaveCount(3)
		await expect(
			page.getByRole('button', { name: /^Go back to this/ })
		).toHaveCount(1)
		await expect(
			rows.nth(0).getByRole('cell', { name: 'Online' })
		).toBeVisible()
		await expect(
			rows.nth(2).getByRole('cell', { name: 'Failed' })
		).toBeVisible()
		await expect(
			rows.nth(2).getByRole('link', { name: /^Open log/ })
		).toHaveAttribute('href', '/deployments/dep_1')

		for (const theme of ['light', 'dark'] as const) {
			for (const width of [1280, 375]) {
				await page.setViewportSize({ width, height: 900 })
				await setTheme(page, theme)
				await assertAxeAA(page, `Deployments tab ${width} ${theme}`)
				await evidenceShot(page, `m7a-deployments-${width}-${theme}.png`)
			}
		}

		// Why a version failed stands on its own page.
		await page.setViewportSize({ width: 1280, height: 900 })
		await rows
			.nth(2)
			.getByRole('link', { name: /^Open log/ })
			.click()
		await expect(
			page.getByText('HTTP health check /health timed out after 30s').first()
		).toBeVisible()
		await page.goBack()
		await expect(rows).toHaveCount(3)

		// Rollback dialog: preview, warning for a changed secret, 409 refusal.
		await page.setViewportSize({ width: 1280, height: 900 })
		await setTheme(page, 'light')
		await page.getByRole('button', { name: /^Go back to this/ }).click()
		const rbDialog = page.getByRole('dialog')
		await expect(rbDialog).toBeVisible()
		await rbDialog.getByText('3 variables change').click()
		await expect(rbDialog.getByText('API_KEY', { exact: true })).toBeVisible()
		await expect(
			rbDialog.getByRole('listitem').filter({ hasText: 'API_KEY' })
		).toContainText('gets its old value back')
		await expect(
			rbDialog.getByRole('listitem').filter({ hasText: 'NEW_FLAG' })
		).toContainText('is not used again until the next version')
		await expect(
			rbDialog.getByRole('listitem').filter({ hasText: 'OLD_FLAG' })
		).toContainText('comes back')
		for (const theme of ['light', 'dark'] as const) {
			for (const width of [1280, 375]) {
				await page.setViewportSize({ width, height: 900 })
				await setTheme(page, theme)
				await assertAxeAA(page, `Rollback dialog ${width} ${theme}`)
				await evidenceShot(page, `m7a-rollback-dialog-${width}-${theme}.png`)
			}
		}
		await page.setViewportSize({ width: 1280, height: 900 })
		await rbDialog.getByRole('button', { name: 'Go back' }).click()
		await expect(rbDialog.getByRole('alert')).toHaveText(
			'Cancel the running build first'
		)
		await page.keyboard.press('Escape')
		await expect(rbDialog).toBeHidden()

		// Confirm: the rollback starts, its log and live status show without a reload (UI-7).
		rollbackConflict = false
		await page.getByRole('button', { name: /^Go back to this/ }).click()
		await rbDialog.getByRole('button', { name: 'Go back' }).click()
		await expect(rbDialog).toBeHidden()
		expect(rollbackBodies.at(-1)).toEqual({ deployment_id: 'dep_2' })
		await expect(page).toHaveURL(/\/deployments\/dep_5/)
		await expect(
			page.getByRole('heading', { name: 'Going back to an earlier version' })
		).toBeVisible()
		await expect(page.getByText('Rolling back to r2').first()).toBeVisible()
		{
			const appRb = waitForAPI(page, '/api/apps/app_rb')
			await page.goto('/apps/app_rb')
			await appRb
		}
		await page
			.getByRole('navigation', { name: 'App', exact: true })
			.getByRole('link', { name: 'Versions' })
			.click()

		await expect(rows).toHaveCount(4)
		await expect(
			rows.nth(0).getByRole('cell', { name: 'Updating' })
		).toBeVisible()

		// More options → a specific commit: server field error (UI-3).
		await setTheme(page, 'light')
		await page.getByText('More options').click()
		const commit = page.getByLabel('Build a change again')
		await commit.fill('deadbee')
		await page.getByRole('button', { name: 'Build', exact: true }).click()
		await expect(page.getByText('commit deadbee was not found')).toBeVisible()
		await expect(commit).toHaveAttribute('aria-invalid', 'true')
		await assertAxeAA(page, 'Build a change again with a field error')
		await evidenceShot(page, 'm7a-redeploy-commit-error-1280-light.png')
		await commit.fill('abc1234')
		await page.getByRole('button', { name: 'Build', exact: true }).click()
		await expect(page).toHaveURL(/\/deployments\/dep_6/)

		// Enough memory (1536 MiB free): a fresh copy may start.
		{
			const appRb = waitForAPI(page, '/api/apps/app_rb')
			await page.goto('/apps/app_rb')
			await appRb
		}
		const rdDialog = page.getByRole('dialog', {
			name: 'Put the current version online again?'
		})
		const openFreshCopy = async () => {
			const checked = waitForAPI(page, '/api/apps/app_rb/memory-check')
			await page.getByRole('button', { name: 'More', exact: true }).click()
			await page.getByRole('menuitem', { name: 'Start a fresh copy' }).click()
			await checked
		}
		await openFreshCopy()
		await expect(
			rdDialog.getByRole('button', { name: 'Start again' })
		).toBeEnabled()
		await expect(rdDialog.getByRole('alert')).toHaveCount(0)
		await rdDialog.getByRole('button', { name: 'Cancel' }).click()
		await expect(rdDialog).toBeHidden()

		// Memory refusal shown before a fresh copy starts: the button is disabled.
		memoryOK = false
		await openFreshCopy()
		await expect(rdDialog.getByRole('alert')).toContainText(
			'Not enough free memory: 315 MB is free and a new copy needs 537 MB'
		)
		await expect(
			rdDialog.getByRole('button', { name: 'Start again' })
		).toBeDisabled()
		for (const theme of ['light', 'dark'] as const) {
			await setTheme(page, theme)
			await assertAxeAA(page, `Redeploy memory refusal ${theme}`)
			await evidenceShot(page, `m7a-redeploy-memory-1280-${theme}.png`)
		}
		await rdDialog.getByRole('button', { name: 'Cancel' }).click()
		await expect(rdDialog).toBeHidden()
	})
})
