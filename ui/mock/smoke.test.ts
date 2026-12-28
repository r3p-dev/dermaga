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

		const pageErrors: Array<{ route: string; message: string }> = []
		const internalErrors: string[] = []
		const unimplemented: string[] = []
		let currentRoute = '/'

		page.on('pageerror', (err) => {
			pageErrors.push({ route: currentRoute, message: err.message })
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
			currentRoute = '/login'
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
				currentRoute = route
				await page.goto(route)
				await page.waitForLoadState('networkidle')
				const body = await page.locator('body').innerText()
				if (body.includes('Internal Error')) internalErrors.push(route)
			}
		} else {
			for (const route of ROUTES) {
				currentRoute = route
				if (scenario === 'slow') {
					await page.goto(route, { waitUntil: 'domcontentloaded' })
					await page.waitForTimeout(1100)
				} else {
					await page.goto(route)
					await page.waitForLoadState('networkidle')
				}
				const body = await page.locator('body').innerText()
				if (body.includes('Internal Error')) {
					internalErrors.push(route)
				}
			}
		}

		expect(unimplemented, `unimplemented mock routes in ${scenario}`).toEqual(
			[]
		)

		const unexpectedPageErrors = pageErrors.filter((e) => {
			// Old UI keys App Variables rows by `key` alone; TZ exists in both project and app scope.
			if (
				e.route === '/apps/app_web/variables' &&
				e.message.includes('each_key_duplicate')
			) {
				return false
			}
			return true
		})

		const unexpectedInternalErrors = internalErrors.filter((route) => {
			if (
				route === '/apps/app_web/variables' &&
				(scenario === 'normal' ||
					scenario === 'failed-deploy' ||
					scenario === 'not-deployed' ||
					scenario === 'slow' ||
					scenario === 'long-list')
			) {
				return false
			}
			return true
		})

		if (scenario === 'api-error') {
			// Report what the old UI does on API errors without hiding it.
			console.log(
				`[api-error report] internalErrors=${JSON.stringify(internalErrors)} pageErrors=${JSON.stringify(unexpectedPageErrors)}`
			)
		} else {
			expect(
				unexpectedInternalErrors,
				`Internal Error pages in ${scenario}`
			).toEqual([])
			expect(
				unexpectedPageErrors,
				`uncaught page errors in ${scenario}`
			).toEqual([])
		}
	})
}

export type { MockScenario }
