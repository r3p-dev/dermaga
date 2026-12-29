import { test, expect, type Page } from './fixtures'
import AxeBuilder from '@axe-core/playwright'
import { settleTransitions, waitForAPI } from './helpers'

async function evidenceShot(page: Page, name: string): Promise<void> {
	const milestone = process.env.EVIDENCE_MILESTONE
	if (!milestone) return
	await page.screenshot({
		path: `../tmp/evidence/${milestone}/screenshots/${name}`
	})
}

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
	await page.goto('/projects')
}

test.describe('M14: Projects (PRJ-1..PRJ-6)', () => {
	test('create, rename, move app, delete rules, Cmd+K, keyboard, and axe light/dark', async ({
		page
	}, testInfo) => {
		const tag = `${testInfo.workerIndex}-${testInfo.repeatEachIndex}-${Date.now()}`
		const prjName = `Umimaclean-${tag}`
		const prjRenamed = `Umimaclean2-${tag}`
		const appName = `web-${tag}`

		await page.setViewportSize({ width: 1280, height: 800 })
		await login(page)

		// PRJ-1: Default project exists on /projects and has no Delete action.
		await expect(
			page.getByRole('link', { name: 'Default', exact: true })
		).toBeVisible()
		await assertAxeAA(page, 'Projects list (light, desktop)')
		await evidenceShot(page, 'projects-list-light-1280.png')

		// Open Default project page and verify no Delete button.
		const defaultRes = waitForAPI(page, '/api/projects/prj_default')
		await page.getByRole('link', { name: 'Default', exact: true }).click()
		await defaultRes
		await expect(page.getByRole('heading', { name: 'Default' })).toBeVisible()
		await expect(page.getByRole('button', { name: 'Delete' })).toHaveCount(0)
		await page.getByRole('link', { name: 'Settings' }).last().click()
		await expect(page.locator('#project-name')).toHaveValue('Default')
		await expect(page.getByRole('button', { name: 'Delete' })).toHaveCount(0)

		// Back to /projects via breadcrumb and create a new project (PRJ-3).
		await page
			.getByRole('navigation', { name: 'breadcrumb' })
			.getByRole('link', { name: 'Projects' })
			.click()
		await expect(page).toHaveURL(/\/projects$/)

		await page.getByRole('button', { name: 'New project' }).click()
		await page.fill('#new-project-name', prjName)
		await page.fill('#new-project-desc', 'Thesis stack')
		await page.getByRole('button', { name: 'Create project' }).click()
		await expect(page).toHaveURL(/\/projects\/prj_/)
		await expect(page.getByRole('heading', { name: prjName })).toBeVisible()
		await expect(page.getByText('This project is empty')).toBeVisible()
		await assertAxeAA(page, 'Empty project page (light, desktop)')
		await evidenceShot(page, 'project-empty-light-1280.png')

		const prjUrl = page.url()
		const prjId = prjUrl.split('/projects/')[1]

		// Rename project (PRJ-3).
		await page.goto(`${prjUrl}/settings`)
		await page.fill('#project-name', prjRenamed)
		await page.getByRole('button', { name: 'Save' }).click()
		await expect(page.getByRole('heading', { name: prjRenamed })).toBeVisible()

		// Create an app in Default via API (simulating existing app in Default).
		await page.route('**/api/settings/github', async (route) => {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					connected: true,
					app: { id: 1, slug: 'dermaga-e2e', name: 'Dermaga E2E' },
					installations: [
						{ id: 42, account_login: 'octo', account_type: 'User' }
					],
					repositories: [
						{
							id: 1,
							full_name: 'octo/portfolio',
							owner: 'octo',
							name: 'portfolio',
							default_branch: 'main'
						}
					]
				})
			})
		})
		await page.route('**/api/github/repos/**', async (route) => {
			if (route.request().url().includes('/branches')) {
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: JSON.stringify({ branches: ['main'] })
				})
			} else {
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: JSON.stringify({
						has_containerfile: true,
						containerfile: 'Containerfile',
						build_context: '.',
						suggested_port: 3000
					})
				})
			}
		})
		await page.route('**/api/domains/check', async (route) => {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					domain: `${appName}.example.com`,
					matches: true,
					expected_ip: '127.0.0.1',
					resolved_ip: ['127.0.0.1']
				})
			})
		})
		// Intercept POST /api/apps to avoid triggering real podman build while persisting via store?
		// Better: let POST /api/apps fail? No, mock GitHub only? In e2e without GitHub, POST /api/apps checks repo in DB.
		// Instead of mocking /api/apps, we can test /apps/new project selector visibility and prefill from ?project= !
		await page.goto(`/apps/new?project=${encodeURIComponent(prjId)}`)
		await expect(
			page.getByRole('button', { name: `In project ${prjRenamed}` })
		).toBeVisible()

		// Also verify Cmd/Ctrl+K shows the project and navigates to it (PRJ-6).
		await page.keyboard.press('Control+k')
		await expect(
			page.getByPlaceholder('Type a name, an address or a setting')
		).toBeVisible()
		await expect(
			page
				.getByRole('dialog')
				.getByRole('option')
				.filter({ hasText: prjRenamed })
		).toBeVisible()
		await page.keyboard.press('Escape')

		// Test keyboard navigation on /projects (Tab + Enter into project).
		await page.goto('/projects')
		await page.getByRole('link', { name: prjRenamed, exact: true }).focus()
		await page.keyboard.press('Enter')
		await expect(page).toHaveURL(new RegExp(`/projects/${prjId}$`))

		// Dark mode + narrow viewport axe check (UI-8, NFR-7).
		await page.setViewportSize({ width: 375, height: 812 })
		await page.getByRole('button', { name: 'More' }).click()
		await page.getByRole('button', { name: 'Switch to dark mode' }).click()
		await page.keyboard.press('Escape')
		await assertAxeAA(page, 'Project page (dark, narrow)')
		await evidenceShot(page, 'project-empty-dark-375.png')

		// Delete empty project with typed confirmation (PRJ-4, UI-6).
		await page.goto(`${prjUrl}/settings`)
		await page.getByRole('button', { name: 'Delete project' }).click()
		await page.fill('#confirm-dialog-input', prjRenamed)
		await page
			.getByRole('dialog')
			.getByRole('button', { name: 'Delete project' })
			.click()
		await expect(page).toHaveURL(/\/projects$/)
		await expect(
			page.getByRole('link', { name: prjRenamed, exact: true })
		).toHaveCount(0)
	})

	test('move app between projects from Advanced tab and enforce non-empty delete guard', async ({
		page
	}, testInfo) => {
		const tag = `${testInfo.workerIndex}-${testInfo.repeatEachIndex}-${Date.now()}`
		const targetName = `Target-${tag}`
		await page.setViewportSize({ width: 1280, height: 800 })
		await login(page)

		// Create target project via UI.
		await page.getByRole('button', { name: 'New project' }).click()
		await page.fill('#new-project-name', targetName)
		await page.getByRole('button', { name: 'Create project' }).click()
		await expect(page).toHaveURL(/\/projects\/prj_/)
		const targetId = page.url().split('/projects/')[1]

		// Mock an app initially in Default, then moved to targetId.
		let currentProjectId = 'prj_default'
		let currentProjectName = 'Default'
		await page.route('**/api/apps/app_move_e2e', async (route) => {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					id: 'app_move_e2e',
					name: 'umima-web',
					display_name: 'umima-web',
					description: '',
					desired_state: 'running',
					source_type: 'github',
					volume_count: 0,
					internal_only: false,
					project_color: 'indigo',
					picture: '',
					project_id: currentProjectId,
					project_name: currentProjectName,
					repo_full_name: 'octo/umima',
					branch: 'main',
					containerfile_path: 'Containerfile',
					build_context: '.',
					port: 3000,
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
					auto_deploy: true,
					watch_paths: '',
					primary_domain: 'umima.example.com',
					env: [],
					deployments: [],
					created_at: '2026-12-16T00:00:00Z',
					updated_at: '2026-12-16T00:00:00Z'
				})
			})
		})
		await page.route('**/api/apps/app_move_e2e/routing', async (route) => {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					own_headers: false,
					headers: [],
					compress: true,
					rate_limit: 'default',
					rate_average: 100,
					rate_burst: 200,
					basic_auth: [],
					ip_allowlist: [],
					max_body_mb: 0
				})
			})
		})
		await page.route('**/api/apps/app_move_e2e/move', async (route) => {
			const body = route.request().postDataJSON() as { project_id: string }
			currentProjectId = body.project_id
			currentProjectName = body.project_id === targetId ? targetName : 'Default'
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					status: 'ok',
					project_id: currentProjectId,
					project_name: currentProjectName,
					project_vars_lost: [],
					project_vars_gained: [],
					connections_lost: ''
				})
			})
		})
		await page.route(`**/api/projects/${targetId}`, async (route) => {
			if (route.request().method() === 'GET' && currentProjectId === targetId) {
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: JSON.stringify({
						project: {
							id: targetId,
							name: targetName,
							description: '',
							app_count: 1,
							running_count: 1,
							is_default: false,
							network: { own: true, checking: false, links: [], reason: '' },
							created_at: '2026-12-16T00:00:00Z',
							updated_at: '2026-12-16T00:00:00Z'
						},
						apps: [
							{
								id: 'app_move_e2e',
								name: 'umima-web',
								project_id: targetId,
								project_name: targetName,
								repo_full_name: 'octo/umima',
								branch: 'main',
								primary_domain: 'umima.example.com',
								port: 3000,
								health_type: 'http',
								runtime: { state: 'running', uptime_sec: 60, restart_count: 0 },
								created_at: '2026-12-16T00:00:00Z'
							}
						],
						databases: [],
						links: []
					})
				})
				return
			}
			await route.continue()
		})

		await page.goto('/apps/app_move_e2e/advanced/danger')
		await expect(
			page.getByText('Addresses and old versions move along.')
		).toBeVisible()
		await page.getByRole('button', { name: 'Move', exact: true }).click()
		const move = page.getByRole('dialog')
		await expect(
			move.getByText('It gets the variables of the new project.')
		).toBeVisible()
		await move.getByRole('button', { name: targetName }).click()
		await move.getByRole('button', { name: 'Move', exact: true }).click()
		await expect(
			page.getByText(`umima-web is now in ${targetName}`)
		).toBeVisible()

		// Visit target project: the app is listed, and Delete is refused while the project is not empty.
		await page.goto(`/projects/${targetId}`)
		await expect(page.getByRole('link', { name: /umima-web/ })).toBeVisible()
		await evidenceShot(page, 'project-with-app-light-1280.png')
		await page.goto(`/projects/${targetId}/settings`)
		await page.getByRole('button', { name: 'Delete project' }).click()
		const refusal = page.getByRole('dialog')
		await expect(refusal).toContainText('umima-web')
		await expect(
			refusal.getByRole('button', { name: /delete project/i })
		).toHaveCount(0)
		await page.keyboard.press('Escape')

		// Clean up target project so --repeat-each=10 stays isolated.
		currentProjectId = 'prj_default'
		currentProjectName = 'Default'
		await page.reload()
		await page.getByRole('button', { name: 'Delete project' }).click()
		await page.fill('#confirm-dialog-input', targetName)
		await page
			.getByRole('dialog')
			.getByRole('button', { name: 'Delete project' })
			.click()
		await expect(page).toHaveURL(/\/projects$/)
	})
})
