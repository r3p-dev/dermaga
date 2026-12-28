// Ensures dev-only mock code and canvas fixture strings never leak into production builds.
import { readdirSync, readFileSync, statSync, existsSync } from 'node:fs'
import { join } from 'node:path'

const FORBIDDEN = [
	'DERMAGA_MOCK',
	'DERMAGA_MOCK_REVIEW_MARKER',
	'dermaga-mock-api',
	'__mock/scenario',
	'__mock/review',
	'shop.example.com',
	'acme/shop',
	'example-maps-key-do-not-ship'
]

const REQUIRED_ROOTS = ['build']
const OPTIONAL_ROOTS = ['../internal/server/dist']

function walk(dir, out = []) {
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
for (const root of REQUIRED_ROOTS) {
	if (!existsSync(root)) {
		console.error(
			`check-no-mock failed: required build directory "${root}" does not exist`
		)
		process.exit(1)
	}
	const files = walk(root)
	if (files.length === 0) {
		console.error(
			`check-no-mock failed: required build directory "${root}" is empty`
		)
		process.exit(1)
	}
	for (const file of files) {
		const text = readFileSync(file, 'utf8')
		for (const needle of FORBIDDEN) {
			if (text.includes(needle)) {
				hits.push(`${file}: contains "${needle}"`)
			}
		}
	}
}

for (const root of OPTIONAL_ROOTS) {
	if (!existsSync(root)) continue
	const files = walk(root)
	if (files.length === 0) {
		console.error(
			`check-no-mock failed: build directory "${root}" exists but is empty`
		)
		process.exit(1)
	}
	for (const file of files) {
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
