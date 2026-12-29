import { defineConfig, devices } from '@playwright/test'

const isCI = Boolean(
	(globalThis as { process?: { env?: Record<string, string | undefined> } })
		.process?.env?.CI
)

export default defineConfig({
	testDir: './e2e',
	timeout: 30000,
	// Every test starts its own daemon and browser; more than two at once run past the 30 s limit locally.
	...(isCI ? {} : { workers: 2 }),
	use: {
		screenshot: 'only-on-failure'
	},
	projects: [
		{
			name: 'firefox',
			use: { ...devices['Desktop Firefox'] },
			testIgnore: 'updates.test.ts'
		},
		// Firefox's content process segfaults on the Updates tab (docs/evidence/M10/EVIDENCE.md, also in the
		// official Playwright image); owner decision 2026-12-03 (M11): these tests run on Chromium, no further search.
		{
			name: 'chromium',
			use: { ...devices['Desktop Chrome'] },
			...(isCI ? {} : { testMatch: ['updates.test.ts', 'system.test.ts'] })
		}
	]
})
