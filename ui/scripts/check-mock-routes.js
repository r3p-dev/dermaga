// Checks that every /api/* route registered in internal/server/server.go has a mock handler
// in ui/mock/plugin.ts, except entries explicitly allowlisted with a reason.
import { readFileSync } from 'node:fs'

const SERVER_GO = '../internal/server/server.go'
const PLUGIN_TS = 'mock/plugin.ts'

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
const pluginSrc = readFileSync(PLUGIN_TS, 'utf8')

const routeRe = /"(GET|POST|PUT|PATCH|DELETE) (\/api\/[^"]+)"/g
const routes = new Set()
let m
while ((m = routeRe.exec(serverSrc)) !== null) {
	routes.add(`${m[1]} ${m[2]}`)
}

function toSamplePath(template) {
	return template
		.replace('{id}', 'sample_id')
		.replace('{owner}', 'acme')
		.replace('{repo}', 'shop')
		.replace('{volumeId}', 'vol_1')
		.replace('{databaseId}', 'db_1')
		.replace('{runId}', 'run_1')
		.replace('{targetId}', 'tgt_1')
}

// Convert every regex/string route matcher in mock/plugin.ts into a testable predicate.
const staticPaths = new Set()
for (const sm of pluginSrc.matchAll(/path === '(\/api\/[^']+)'/g)) {
	staticPaths.add(sm[1])
}
const regexMatchers = []
for (const rm of pluginSrc.matchAll(
	/path\.match\(\s*(\/\^\\\/api\\\/[^\n]+?\$\/)\s*\)/g
)) {
	const raw = rm[1]
	const body = raw.slice(1, -1)
	regexMatchers.push(new RegExp(body))
}

function isHandled(method, pathTemplate) {
	const sample = toSamplePath(pathTemplate)
	if (staticPaths.has(sample)) {
		return true
	}
	return regexMatchers.some((re) => re.test(sample))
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
	if (isHandled(method, pathTemplate)) {
		covered++
	} else {
		missing.push(entry)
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
