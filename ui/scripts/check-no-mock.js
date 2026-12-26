// Ensures dev-only mock code and canvas fixture strings never leak into production builds.
import { readdirSync, readFileSync, statSync, existsSync } from 'node:fs'
import { join } from 'node:path'

const FORBIDDEN = [
	'DERMAGA_MOCK',
	'dermaga-mock-api',
	'__mock/scenario',
	'shop.example.com',
	'acme/shop',
	'example-maps-key-do-not-ship'
]

const ROOTS = ['build', '../internal/server/dist']

function walk(dir, out = []) {
	if (!existsSync(dir)) return out
	for (const name of readdirSync(dir)) {
		const full = join(dir, name)
		const st = statSync(full)
		if (st.isDirectory()) {
			walk(full, out)
		} else if (/\.(js|mjs|css|html|json|txt)$/i.test(name)) {
			out.push(full)
		}
	}
	return out
}

const hits = []
for (const root of ROOTS) {
	for (const file of walk(root)) {
		const text = readFileSync(file, 'utf8')
		for (const needle of FORBIDDEN) {
			if (text.includes(needle)) {
				hits.push(`${file}: contains "${needle}"`)
			}
		}
	}
}

if (hits.length > 0) {
	console.error(
		'check-no-mock failed: mock code or fixture data found in production build:'
	)
	for (const h of hits) console.error('  ' + h)
	process.exit(1)
}
console.log('check-no-mock: production build is clean')
