// Checks that every /api/* route registered in internal/server/server.go is actually handled
// (method + path) by ui/mock/plugin.ts by invoking the real middleware with existing fixture IDs
// and resetting mock state before each route so handlers reach their method check.
import { readFileSync } from 'node:fs'

process.env.DERMAGA_MOCK = '1'
const { mockApiPlugin } = await import('../mock/plugin.ts')

const SERVER_GO = '../internal/server/server.go'

const ALLOWLIST = new Map([
	[
		'POST /api/apps/{id}/env/reveal',
		'Old reveal endpoint removed in v0.18 UI; replaced by POST /api/apps/{id}/env/copy.'
	],
	[
		'POST /api/databases/{id}/env/reveal',
		'Old reveal endpoint removed in v0.18 UI; replaced by POST /api/databases/{id}/env/copy.'
	],
	[
		'POST /api/databases/{id}/reveal',
		'Old reveal endpoint removed in v0.18 UI; replaced by POST /api/databases/{id}/copy.'
	]
])

const serverSrc = readFileSync(SERVER_GO, 'utf8')
const routeRe = /"(GET|POST|PUT|PATCH|DELETE) (\/api\/[^"]+)"/g
const routes = new Set()
let m
while ((m = routeRe.exec(serverSrc)) !== null) {
	routes.add(`${m[1]} ${m[2]}`)
}

let middleware = null
const plugin = mockApiPlugin()
plugin.configureServer({
	middlewares: {
		use(fn) {
			middleware = fn
		}
	}
})
if (typeof middleware !== 'function') {
	console.error(
		'check-mock-routes failed: mockApiPlugin did not register a middleware'
	)
	process.exit(1)
}

function toFixturePath(template) {
	let id = 'app_web'
	if (template.includes('/databases/{id}')) id = 'db_shop'
	else if (template.includes('/projects/{id}')) id = 'prj_shop'
	else if (template.includes('/volumes/{id}')) id = 'vol_uploads'
	else if (template.includes('/deployments/{id}')) id = 'dep_48'
	else if (template.includes('/jobs/{id}')) id = 'job_cleanup'
	else if (template.includes('/backup-destinations/{id}')) id = 'bdest_s3'
	else if (template.includes('/auth/sessions/{id}')) id = 'sess_current'
	else if (template.includes('/uploads/{id}')) id = 'up_101'

	return template
		.replace('{id}', id)
		.replace('{owner}', 'acme')
		.replace('{repo}', 'shop')
		.replace('{volumeId}', 'vol_uploads')
		.replace('{databaseId}', 'db_shop')
		.replace('{runId}', 'brun_1')
		.replace('{targetId}', 'bt_local_1')
}

async function invoke(method, urlPath, bodyObj) {
	let body = ''
	let statusCode = 200
	let nextCalled = false
	const payload = bodyObj
		? JSON.stringify(bodyObj)
		: JSON.stringify({ name: 'test-name' })
	const req = {
		url: urlPath,
		method,
		headers: { 'content-type': 'application/json' },
		async *[Symbol.asyncIterator]() {
			if (method !== 'GET' && method !== 'DELETE') {
				yield Buffer.from(payload)
			} else if (method === 'DELETE') {
				yield Buffer.from(JSON.stringify({ confirm_name: 'x' }))
			}
		}
	}
	const res = {
		get statusCode() {
			return statusCode
		},
		set statusCode(v) {
			statusCode = v
		},
		setHeader() {},
		write(chunk) {
			body += String(chunk)
		},
		end(chunk) {
			if (chunk !== undefined) body += String(chunk)
		}
	}
	await middleware(req, res, () => {
		nextCalled = true
	})
	return { statusCode, body, nextCalled }
}

const missing = []
let covered = 0
let allowlisted = 0

for (const entry of Array.from(routes).sort()) {
	const [method, pathTemplate] = entry.split(' ')
	if (ALLOWLIST.has(entry)) {
		allowlisted++
		continue
	}
	// Reset mock state before each route so fixture IDs always exist.
	await invoke('POST', '/__mock/scenario', { scenario: 'normal' })
	const res = await invoke(method, toFixturePath(pathTemplate))
	if (res.nextCalled || res.body.includes('mock route not implemented')) {
		missing.push(
			`${entry} -> status=${res.statusCode} next=${res.nextCalled} body=${res.body.slice(0, 80)}`
		)
	} else {
		covered++
	}
}

console.log(
	`check-mock-routes: ${covered} covered, ${allowlisted} allowlisted, ${missing.length} missing (of ${routes.size} server.go routes)`
)
for (const [route, reason] of ALLOWLIST.entries()) {
	console.log(`  allowlist: ${route} — ${reason}`)
}
if (missing.length > 0) {
	console.error('check-mock-routes failed: missing mock handlers for:')
	for (const r of missing) console.error('  ' + r)
	process.exit(1)
}
