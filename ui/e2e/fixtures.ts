import { test as base, expect, type Page, type Route } from '@playwright/test'
import { spawn, execFileSync } from 'node:child_process'
import { mkdtempSync, mkdirSync, rmSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

export { expect, type Page, type Route }

async function getFreePort(): Promise<number> {
	return new Promise((resolve, reject) => {
		const srv = createServer()
		srv.unref()
		srv.on('error', reject)
		srv.listen(0, '127.0.0.1', () => {
			const addr = srv.address()
			if (!addr || typeof addr === 'string') {
				srv.close(() => reject(new Error('failed to allocate free port')))
				return
			}
			const { port } = addr
			srv.close((err) => (err ? reject(err) : resolve(port)))
		})
	})
}

async function waitForHealth(url: string): Promise<void> {
	const deadline = Date.now() + 15_000
	while (Date.now() < deadline) {
		try {
			const res = await fetch(`${url}/api/health`)
			if (res.ok) return
		} catch {
			// daemon still starting
		}
		await new Promise((r) => setTimeout(r, 100))
	}
	throw new Error(`dermaga daemon at ${url} did not become healthy in time`)
}

export const test = base.extend<
	Record<string, never>,
	{ workerBaseURL: string }
>({
	workerBaseURL: [
		// eslint-disable-next-line no-empty-pattern
		async ({}, use) => {
			const port = await getFreePort()
			const url = `http://127.0.0.1:${port}`
			const root = mkdtempSync(join(tmpdir(), 'dermaga-e2e-w-'))
			const dataDir = join(root, 'data')
			const configDir = join(root, 'config')
			const runDir = join(root, 'run')
			mkdirSync(dataDir, { recursive: true })
			mkdirSync(configDir, { recursive: true })
			mkdirSync(runDir, { recursive: true })

			const env = {
				...process.env,
				XDG_DATA_HOME: dataDir,
				XDG_CONFIG_HOME: configDir,
				XDG_RUNTIME_DIR: runDir
			}

			execFileSync('../bin/dermaga', ['admin', 'set-password'], {
				input: 'correct-password-123\n',
				env
			})

			const proc = spawn(
				'../bin/dermaga',
				['daemon', '--addr', `127.0.0.1:${port}`],
				{
					env,
					stdio: 'ignore',
					detached: true
				}
			)

			try {
				await waitForHealth(url)
				await use(url)
			} finally {
				const pid = proc.pid
				if (pid && proc.exitCode === null && proc.signalCode === null) {
					try {
						process.kill(-pid, 'SIGTERM')
					} catch {
						// already exited
					}
					await new Promise<void>((resolve) => {
						const t = setTimeout(() => {
							try {
								process.kill(-pid, 'SIGKILL')
							} catch {
								// already exited
							}
							setTimeout(resolve, 100)
						}, 1000)
						proc.once('exit', () => {
							clearTimeout(t)
							resolve()
						})
					})
				} else if (pid) {
					try {
						process.kill(-pid, 'SIGKILL')
					} catch {
						// no remaining process group
					}
				}
				try {
					rmSync(root, {
						recursive: true,
						force: true,
						maxRetries: 10,
						retryDelay: 100
					})
				} catch {
					try {
						execFileSync('podman', ['unshare', 'rm', '-rf', root], {
							stdio: 'ignore'
						})
					} catch (cleanupErr) {
						console.warn(
							`warning: could not remove e2e temp dir ${root}: ${cleanupErr}`
						)
					}
				}
			}
		},
		{ scope: 'worker' }
	],
	baseURL: async ({ workerBaseURL }, use) => {
		await use(workerBaseURL)
	}
})
