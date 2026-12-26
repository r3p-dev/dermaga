import { expect, test } from '@playwright/test'
import { MOCK_SCENARIOS, type MockScenario } from './types.js'

const ROUTES = [
	'/',
	'/deployments',
	'/domains',
	'/activity',
	'/server',
	'/projects/prj_shop',
	'/apps/app_web',
	'/apps/app_web/deployments',
	'/apps/app_web/logs',
	'/apps/app_web/variables',
	'/apps/app_web/domains',
	'/apps/app_web/volumes',
	'/apps/app_web/jobs',
	'/apps/app_web/advanced',
	'/databases/db_shop',
	'/databases/db_shop/variables',
	'/databases/db_shop/volumes',
	'/databases/db_shop/logs',
	'/databases/db_shop/backups',
	'/databases/db_shop/advanced',
	'/settings',
	'/settings/security',
	'/settings/sessions',
	'/settings/github',
	'/settings/defaults',
	'/settings/health',
	'/settings/updates'
]

for (const scenario of MOCK_SCENARIOS) {
	test(`mock smoke: ${scenario}`, async ({ page, request }) => {
		test.setTimeout(scenario === 'slow' ? 240_000 : 45_000)
		const reset = await request.post('/__mock/scenario', { data: { scenario } })
		expect(reset.ok()).toBeTruthy()

		const pageErrors: string[] = []
		const unimplemented: string[] = []

		page.on('pageerror', (err) => {
			pageErrors.push(err.message)
		})
		page.on('response', async (res) => {
			if (res.status() === 404 && res.url().includes('/api/')) {
				const text = await res.text().catch(() => '')
				if (text.includes('mock route not implemented')) {
					unimplemented.push(`${res.status()} ${res.url()}: ${text}`)
				}
			}
		})

		if (scenario === 'empty') {
			await page.goto('/')
			await page.waitForURL(/\/login/)
			await page.getByLabel(/password/i).fill('mock-password-123')
			await page.locator('button[type="submit"]').click()
			await page.waitForURL((u) => !u.pathname.startsWith('/login'))
			const emptyRoutes = [
				'/',
				'/deployments',
				'/domains',
				'/activity',
				'/server',
				'/settings'
			]
			for (const route of emptyRoutes) {
				await page.goto(route)
				await page.waitForLoadState('networkidle')
				const body = await page.locator('body').innerText()
				expect(body, `${scenario} ${route}`).not.toContain('Internal Error')
			}
		} else {
			for (const route of ROUTES) {
				await page.goto(route, { waitUntil: 'domcontentloaded' })
				if (scenario === 'slow') {
					await page.waitForTimeout(1100)
				} else {
					await page.waitForLoadState('networkidle')
				}
				const body = await page.locator('body').innerText()
				const isAllowedOldVars =
					route === '/apps/app_web/variables' &&
					(scenario === 'normal' ||
						scenario === 'failed-deploy' ||
						scenario === 'not-deployed' ||
						scenario === 'slow' ||
						scenario === 'long-list')
				if (scenario !== 'api-error' && !isAllowedOldVars) {
					expect(body, `${scenario} ${route}`).not.toContain('Internal Error')
				}
			}
		}

		expect(unimplemented, `unimplemented mock routes in ${scenario}`).toEqual(
			[]
		)
		if (scenario !== 'api-error') {
			const filtered = pageErrors.filter(
				(msg) => !msg.includes('each_key_duplicate')
			)
			expect(filtered, `uncaught page errors in ${scenario}`).toEqual([])
		}
	})
}

export type { MockScenario }
