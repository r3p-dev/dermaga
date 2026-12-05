import { defineConfig, devices } from '@playwright/test'

const isCI = Boolean(
	(globalThis as { process?: { env?: Record<string, string | undefined> } })
		.process?.env?.CI
)

export default defineConfig({
	testDir: './e2e',
	timeout: 30000,
	use: {
		baseURL: 'http://127.0.0.1:7070',
		screenshot: 'only-on-failure'
	},
	webServer: {
		command:
			"sh -c 'mkdir -p /tmp/dermaga-e2e/data /tmp/dermaga-e2e/config /tmp/dermaga-e2e/run && echo correct-password-123 | ../bin/dermaga admin set-password && ../bin/dermaga daemon'",
		url: 'http://127.0.0.1:7070',
		reuseExistingServer: false,
		env: {
			XDG_DATA_HOME: '/tmp/dermaga-e2e/data',
			XDG_CONFIG_HOME: '/tmp/dermaga-e2e/config',
			XDG_RUNTIME_DIR: '/tmp/dermaga-e2e/run'
		}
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
