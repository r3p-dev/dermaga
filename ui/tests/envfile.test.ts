import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { classifyEnvEntries, parseEnvFile } from '../src/lib/envfile.ts'
import type { EnvVarMetadata } from '../src/lib/types/api.ts'

interface SharedCase {
	name: string
	input: string
	entries: Array<{ key: string; value: string; line: number }>
	skipped: Array<{ line: number; reason: string }>
	invalid: Array<{ line: number; reason: string }>
}

const casesPath = resolve(
	import.meta.dir,
	'../../internal/envfile/testdata/cases.json'
)
const sharedCases: SharedCase[] = JSON.parse(readFileSync(casesPath, 'utf8'))

describe('parseEnvFile (shared cases.json)', () => {
	test('cases.json is non-empty', () => {
		expect(sharedCases.length).toBeGreaterThan(0)
	})

	for (const tc of sharedCases) {
		test(tc.name, () => {
			const got = parseEnvFile(tc.input)
			expect(got.entries).toEqual(tc.entries)
			expect(got.skipped).toEqual(tc.skipped)
			expect(got.invalid).toEqual(tc.invalid)
		})
	}

	test('never leaks secrets in invalid reasons', () => {
		const wholeLine = 'sk_live_WHOLE_LINE_SECRET_111'
		const keySecret = 'sk_live_KEY_SECRET_222'
		const unclosed = 'sk_live_UNCLOSED_SECRET_333'
		const res = parseEnvFile(
			[wholeLine, `${keySecret}-bad=val`, `TOKEN="${unclosed}`].join('\n')
		)
		const raw = JSON.stringify(res.invalid)
		expect(res.invalid).toHaveLength(3)
		for (const secret of [wholeLine, keySecret, unclosed]) {
			expect(raw).not.toContain(secret)
		}
	})
})

describe('classifyEnvEntries', () => {
	test('classifies new, conflict (preserving flags & reference), set_by_project, skipped, and invalid', () => {
		const existing: EnvVarMetadata[] = [
			{ key: 'BUILD_ONLY', runtime: false, build_time: true, source: 'app' },
			{
				key: 'DB_URL',
				runtime: true,
				build_time: false,
				source: 'reference',
				reference: {
					target_kind: 'database',
					target_id: 'db_1',
					target_name: 'main',
					field: 'url'
				}
			},
			{
				key: 'TZ',
				runtime: true,
				build_time: false,
				source: 'project',
				source_name: 'shop'
			}
		]
		const parsed = parseEnvFile(
			[
				'BRAND_NEW=first',
				'BRAND_NEW=second',
				'BUILD_ONLY=next-val',
				'DB_URL=postgres://override',
				'TZ=UTC',
				'BAD_LINE_NO_EQ'
			].join('\n')
		)
		const c = classifyEnvEntries(parsed, existing)
		expect(c.new).toEqual([
			{
				key: 'BRAND_NEW',
				value: 'second',
				line: 2,
				status: 'new',
				runtime: true,
				build_time: false,
				isReference: false
			}
		])
		expect(c.conflict).toEqual([
			{
				key: 'BUILD_ONLY',
				value: 'next-val',
				line: 3,
				status: 'conflict',
				runtime: false,
				build_time: true,
				isReference: false
			},
			{
				key: 'DB_URL',
				value: 'postgres://override',
				line: 4,
				status: 'conflict',
				runtime: true,
				build_time: false,
				isReference: true
			}
		])
		expect(c.set_by_project).toEqual([
			{
				key: 'TZ',
				value: 'UTC',
				line: 5,
				status: 'set_by_project',
				runtime: true,
				build_time: false,
				isReference: false
			}
		])
		expect(c.skipped).toEqual([{ line: 1, reason: 'duplicate key' }])
		expect(c.invalid).toEqual([{ line: 6, reason: "missing '=' separator" }])
	})
})
