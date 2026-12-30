import { defineConfig } from '@playwright/test'

export default defineConfig({
	testDir: './mock',
	testMatch: 'smoke.test.ts',
	timeout: 30_000,
	workers: 1,
	reporter: 'list',
	use: {
		baseURL: 'http://127.0.0.1:5198',
		viewport: { width: 1440, height: 900 }
	},
	webServer: {
		command: 'bun run dev:mock -- --host 127.0.0.1 --port 5198 --strictPort',
		url: 'http://127.0.0.1:5198/__mock/scenario',
		reuseExistingServer: false,
		timeout: 30_000
	}
})
