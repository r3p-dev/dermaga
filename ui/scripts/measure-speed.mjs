// Measures Slow 4G panel load speed against a real dermaga binary (median of 3 runs).
// Usage: bun ./scripts/measure-speed.mjs --bin /path/to/dermaga
import { chromium } from '@playwright/test'
import { spawn, execFileSync } from 'node:child_process'
import { mkdtempSync, mkdirSync, rmSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const args = process.argv.slice(2)
const binIdx = args.indexOf('--bin')
const binPath = binIdx >= 0 ? args[binIdx + 1] : '../bin/dermaga'
const RUNS = 3

// Chrome DevTools Slow 4G + 4x CPU slowdown
const SLOW_4G = {
	offline: false,
	downloadThroughput: (1.6 * 1000 * 1000) / 8, // 200 KB/s (1.6 Mbps)
	uploadThroughput: (750 * 1000) / 8, // 93.75 KB/s (750 kbps)
	latency: 150 // ms RTT
}
const CPU_RATE = 4

function median(values) {
	const sorted = [...values].sort((a, b) => a - b)
	const mid = Math.floor(sorted.length / 2)
	return sorted.length % 2 === 1
		? sorted[mid]
		: (sorted[mid - 1] + sorted[mid]) / 2
}

async function getFreePort() {
	return new Promise((resolve, reject) => {
		const srv = createServer()
		srv.unref()
		srv.on('error', reject)
		srv.listen(0, '127.0.0.1', () => {
			const addr = srv.address()
			if (!addr || typeof addr === 'string') return reject(new Error('no port'))
			const { port } = addr
			srv.close((err) => (err ? reject(err) : resolve(port)))
		})
	})
}

async function waitForHealth(url) {
	const deadline = Date.now() + 15_000
	while (Date.now() < deadline) {
		try {
			const res = await fetch(`${url}/api/health`)
			if (res.ok) return
		} catch {}
		await new Promise((r) => setTimeout(r, 100))
	}
	throw new Error(`daemon at ${url} not healthy`)
}

async function measureVisit(context, url, throttle = true) {
	const page = await context.newPage()
	const cdp = await context.newCDPSession(page)
	await cdp.send('Network.enable')
	if (throttle) {
		await cdp.send('Network.emulateNetworkConditions', SLOW_4G)
		await cdp.send('Emulation.setCPUThrottlingRate', { rate: CPU_RATE })
	}

	let requests = 0
	let bytes = 0
	cdp.on('Network.loadingFinished', (ev) => {
		requests++
		bytes += ev.encodedDataLength || 0
	})

	const start = performance.now()
	await page.goto(url, { waitUntil: 'networkidle' })
	const durationMs = Math.round(performance.now() - start)
	await page.close()
	return { requests, kb: Number((bytes / 1024).toFixed(1)), ms: durationMs }
}

const port = await getFreePort()
const baseURL = `http://127.0.0.1:${port}`
const root = mkdtempSync(join(tmpdir(), 'dermaga-speed-'))
const env = {
	...process.env,
	XDG_DATA_HOME: join(root, 'data'),
	XDG_CONFIG_HOME: join(root, 'config'),
	XDG_RUNTIME_DIR: join(root, 'run')
}
mkdirSync(env.XDG_DATA_HOME, { recursive: true })
mkdirSync(env.XDG_CONFIG_HOME, { recursive: true })
mkdirSync(env.XDG_RUNTIME_DIR, { recursive: true })

execFileSync(binPath, ['admin', 'set-password'], {
	input: 'correct-password-123\n',
	env
})
const proc = spawn(binPath, ['daemon', '--addr', `127.0.0.1:${port}`], {
	env,
	stdio: 'ignore',
	detached: true
})

let browser
try {
	await waitForHealth(baseURL)
	const version = execFileSync(binPath, ['version'], { env }).toString().trim()
	console.log(`Binary: ${binPath} (${version})`)
	console.log(
		`Throttling: Slow 4G (down=${SLOW_4G.downloadThroughput} B/s, up=${SLOW_4G.uploadThroughput} B/s, latency=${SLOW_4G.latency} ms), CPU=${CPU_RATE}x, runs=${RUNS}`
	)

	// Log in and create one app without deploying so /apps/<id> exists.
	const loginRes = await fetch(`${baseURL}/api/auth/login`, {
		method: 'POST',
		headers: { 'Content-Type': 'application/json', Origin: baseURL },
		body: JSON.stringify({ password: 'correct-password-123' })
	})
	const cookieHeader = loginRes.headers.get('set-cookie') || ''
	const [cookiePair] = cookieHeader.split(';')
	const [cookieName, cookieValue] = cookiePair.split('=')

	const appRes = await fetch(`${baseURL}/api/apps`, {
		method: 'POST',
		headers: {
			'Content-Type': 'application/json',
			Origin: baseURL,
			Cookie: cookiePair
		},
		body: JSON.stringify({
			name: 'speed-app',
			source_type: 'image',
			image_ref:
				'docker.io/library/nginx:alpine@sha256:0000000000000000000000000000000000000000000000000000000000000001',
			image_digest:
				'sha256:0000000000000000000000000000000000000000000000000000000000000001',
			repo_full_name: '',
			branch: '',
			containerfile_path: '',
			build_context: '',
			port: 80,
			health_type: 'http',
			health_path: '/',
			health_cmd: '',
			health_timeout_sec: 30,
			health_consecutive: 3,
			domain: '',
			internal_only: true,
			skip_deploy: true,
			env: []
		})
	})
	if (!appRes.ok) {
		throw new Error(
			`failed to create speed-app: ${appRes.status} ${await appRes.text()}`
		)
	}
	const created = await appRes.json()
	const appPath = `/apps/${created.app.id}`

	browser = await chromium.launch()
	const targets = [
		{ name: '/login', path: '/login', auth: false },
		{ name: '/', path: '/', auth: true },
		{ name: appPath, path: appPath, auth: true }
	]

	for (const t of targets) {
		const firstRuns = []
		const repeatRuns = []
		for (let i = 0; i < RUNS; i++) {
			const ctx = await browser.newContext()
			if (t.auth) {
				await ctx.addCookies([
					{ name: cookieName.trim(), value: cookieValue.trim(), url: baseURL }
				])
			}
			firstRuns.push(await measureVisit(ctx, `${baseURL}${t.path}`))
			repeatRuns.push(await measureVisit(ctx, `${baseURL}${t.path}`))
			await ctx.close()
		}
		console.log(
			`${t.name} | first median: req=${median(firstRuns.map((r) => r.requests))} kb=${median(firstRuns.map((r) => r.kb))} ms=${median(firstRuns.map((r) => r.ms))} | repeat median: req=${median(repeatRuns.map((r) => r.requests))} kb=${median(repeatRuns.map((r) => r.kb))} ms=${median(repeatRuns.map((r) => r.ms))}`
		)
	}
} finally {
	if (browser) await browser.close()
	if (proc.pid) {
		try {
			process.kill(-proc.pid, 'SIGTERM')
		} catch {}
	}
	rmSync(root, { recursive: true, force: true })
}
