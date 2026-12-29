import { test, expect, type Page } from './fixtures'
import { checkAxe, databaseDefaults, waitForAPI } from './helpers'

async function login(page: Page) {
	await page.goto('/login')
	await page.fill('#admin-password', 'correct-password-123')
	const projectsRes = waitForAPI(page, '/api/projects')
	await page.click('button[type="submit"]')
	await expect(page).toHaveURL(/\/$/)
	await projectsRes
}

test.describe('Database Backups tab (This server)', () => {
	test('enable schedule, Back up now, Download, Restore with typed name, and failed run with Retry', async ({
		page
	}) => {
		const dbId = 'db_e2e_bk'
		const dbName = 'shop'
		const startedAt = '2026-12-25T02:00:00Z'
		const finishedAt = '2026-12-25T02:00:12Z'

		let schedule = {
			database_id: dbId,
			enabled: false,
			schedule_kind: 'daily',
			daily_time: '03:00',
			interval_hours: 1,
			keep_count: 7,
			destination_ids: ['bdest_local'],
			updated_at: startedAt
		}
		let runs: Array<Record<string, unknown>> = []
		let nextCallShouldFail = false
		let restoreCalledWith: Record<string, unknown> | null = null

		await page.setViewportSize({ width: 1280, height: 800 })
		await login(page)

		await page.route(`**/api/databases/${dbId}`, async (route) => {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					...databaseDefaults,
					backup: {
						state: runs.length ? 'local' : 'none',
						last_good_at: runs.length ? startedAt : undefined,
						next_at: '',
						elsewhere: false
					},
					database: {
						id: dbId,
						name: dbName,
						project_id: 'prj_e2e',
						project_name: 'shop',
						engine: 'postgres',
						version: '18',
						image_ref: 'registry.example.test/library/postgres:18',
						image_digest: 'sha256:' + 'a'.repeat(64),
						is_custom_image: false,
						desired_state: 'running',
						operation: '',
						last_error: '',
						created_at: startedAt,
						runtime: { state: 'running', restart_count: 0 }
					},
					host: 'db-shop',
					port: 5432,
					internal_address: 'shop:5432',
					volume_id: 'vol_e2e',
					volume_name: 'db-shop-data',
					mount_path: '/var/lib/postgresql',
					size_bytes: 10240,
					memory_limit: '512m',
					cpu_limit: '1.0',
					pids_limit: 256,
					env_keys: [],
					linked_apps: []
				})
			})
		})

		await page.route(`**/api/databases/${dbId}/backups?*`, async (route) => {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({
					schedule,
					destinations: [
						{
							id: 'bdest_local',
							name: 'This server',
							kind: 'local',
							endpoint: '',
							region: '',
							bucket: '',
							prefix: '',
							has_credentials: false,
							request_sse: false,
							local_keep_days: 3,
							created_at: startedAt,
							updated_at: startedAt
						}
					],
					runs,
					total: runs.length,
					limit: 4,
					offset: 0,
					local_backups_bytes: runs.length > 0 ? 4096 : 0
				})
			})
		})

		await page.route(
			`**/api/databases/${dbId}/backups/schedule`,
			async (route) => {
				const body = route.request().postDataJSON()
				schedule = { ...schedule, ...body }
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: JSON.stringify(schedule)
				})
			}
		)

		await page.route(`**/api/databases/${dbId}/backups/run`, async (route) => {
			if (nextCallShouldFail) {
				const failRun = {
					id: 'brun_fail',
					database_id: dbId,
					trigger: 'manual',
					status: 'failed',
					format: 'pg_dump_fc',
					encryption: 'none',
					file_name: 'shop-fail.dump',
					size_bytes: 0,
					sha256: '',
					error_message: 'the database is not running; start it first',
					started_at: '2026-12-25T03:00:00Z',
					finished_at: '2026-12-25T03:00:01Z',
					targets: [
						{
							id: 'btgt_fail',
							run_id: 'brun_fail',
							destination_id: 'bdest_local',
							destination_name: 'This server',
							destination_kind: 'local',
							status: 'failed',
							object_key: 'shop/shop-fail.dump',
							error_message: 'the database is not running; start it first',
							created_at: '2026-12-25T03:00:00Z'
						}
					]
				}
				runs = [failRun, ...runs]
				await route.fulfill({
					status: 202,
					contentType: 'application/json',
					body: JSON.stringify(failRun)
				})
				return
			}
			const okRun = {
				id: 'brun_ok',
				database_id: dbId,
				trigger: 'manual',
				status: 'succeeded',
				format: 'pg_dump_fc',
				encryption: 'none',
				file_name: 'shop-ok.dump',
				size_bytes: 4096,
				sha256: 'deadbeef',
				started_at: startedAt,
				finished_at: finishedAt,
				targets: [
					{
						id: 'btgt_ok',
						run_id: 'brun_ok',
						destination_id: 'bdest_local',
						destination_name: 'This server',
						destination_kind: 'local',
						status: 'succeeded',
						object_key: 'shop/shop-ok.dump',
						created_at: startedAt
					}
				]
			}
			runs = [okRun, ...runs]
			await route.fulfill({
				status: 202,
				contentType: 'application/json',
				body: JSON.stringify(okRun)
			})
		})

		await page.route(
			`**/api/databases/${dbId}/backups/brun_ok/targets/btgt_ok/download`,
			async (route) => {
				await route.fulfill({
					status: 200,
					contentType: 'application/octet-stream',
					headers: {
						'Content-Disposition': 'attachment; filename="shop-ok.dump"'
					},
					body: 'PGDMP-TEST'
				})
			}
		)

		await page.route(
			`**/api/databases/${dbId}/backups/brun_ok/targets/btgt_ok/restore`,
			async (route) => {
				restoreCalledWith = route.request().postDataJSON()
				await route.fulfill({
					status: 200,
					contentType: 'application/json',
					body: JSON.stringify({ status: 'succeeded' })
				})
			}
		)

		await page.goto(`/databases/${dbId}/backups`)
		await expect(page.getByText('No automatic backup')).toBeVisible()
		await expect(page.getByText('Kept for 3 days')).toBeVisible()

		// 1. A backup every hour, then turn it on
		const dialog = page.getByRole('dialog')
		await page.getByRole('button', { name: 'Change', exact: true }).click()
		await dialog.getByText('More options').click()
		await dialog.getByRole('button', { name: /^How often/ }).click()
		await page.getByRole('menuitemradio', { name: 'Every few hours' }).click()
		await page.locator('#plan-hours').fill('99')
		await dialog.getByRole('button', { name: 'Save' }).click()
		await expect(page.locator('#plan-hours')).toHaveAttribute(
			'aria-invalid',
			'true'
		)
		await page.locator('#plan-hours').fill('1')
		await checkAxe(page, 'when and how long')
		await dialog.getByRole('button', { name: 'Save' }).click()
		await expect(dialog).toHaveCount(0)
		await page.getByRole('switch', { name: 'Automatic backup' }).click()
		await expect(page.getByText('Automatic backups are on')).toBeVisible()
		await expect(page.getByText('Backed up every hour')).toBeVisible()
		expect(schedule.enabled).toBe(true)
		expect(schedule.schedule_kind).toBe('interval')
		expect(schedule.interval_hours).toBe(1)

		// 2. Back up now -> good row with size, and it says that one place is not safe
		await page.getByRole('button', { name: 'Back up now' }).click()
		await dialog.getByRole('button', { name: 'Back up now' }).click()
		await expect(page.getByRole('cell', { name: 'Good' })).toBeVisible()
		await expect(
			page.getByRole('cell', { name: /4\.0 KiB|4\.1 kB|4 KB/i })
		).toBeVisible()
		await expect(
			page.getByText('If this server is lost, the backups are lost too.')
		).toBeVisible()

		// 3. Download returns the file
		const [download] = await Promise.all([
			page.waitForEvent('download'),
			page.getByRole('link', { name: 'Download' }).click()
		])
		expect(download.suggestedFilename()).toBe('shop-ok.dump')

		// 4. Restore requires typed database name and succeeds
		await page.getByRole('button', { name: 'Restore' }).click()
		await expect(dialog).toBeVisible()
		const confirmBtn = dialog.getByRole('button', { name: 'Restore' })
		await expect(confirmBtn).toBeDisabled()
		await dialog.getByLabel(/to confirm/).fill('wrong')
		await expect(confirmBtn).toBeDisabled()
		await dialog.getByLabel(/to confirm/).fill(dbName)
		await expect(confirmBtn).toBeEnabled()
		await checkAxe(page, 'restore dialog')
		await confirmBtn.click()
		await expect(
			page.getByText(`${dbName} is back to the backup`)
		).toBeVisible()
		expect(restoreCalledWith).toEqual({ confirm_name: dbName, clean: true })

		// 5. Failed run shows reason and Try again
		nextCallShouldFail = true
		await page.getByRole('button', { name: 'Back up now' }).click()
		await dialog.getByRole('button', { name: 'Back up now' }).click()
		await expect(page.getByRole('cell', { name: 'Failed' })).toBeVisible()
		await expect(
			page.getByText('the database is not running; start it first').first()
		).toBeVisible()
		await expect(
			page.getByRole('button', { name: 'Try again' }).first()
		).toBeVisible()
		await checkAxe(page, 'backups')
	})
})
