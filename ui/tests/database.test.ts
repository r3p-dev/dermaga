import { describe, expect, test } from 'bun:test'
import {
	databaseLines,
	placeName,
	regionOf,
	safetyNews
} from '../src/lib/database'
import { parseLines } from '../src/lib/logs'

const at = (h: number, day = 23) => new Date(2026, 11, day, h, 0)
const iso = (h: number, day = 23) => at(h, day).toISOString()

describe('safetyNews', () => {
	const base = {
		state: 'safe',
		last_good_at: iso(2),
		next_at: iso(2, 24),
		elsewhere: true
	}
	test('only a good backup elsewhere is safe', () => {
		expect(safetyNews(base, at(17))).toEqual({
			ok: true,
			title: 'Your data is safe',
			text: 'Backed up today at 02:00 to another place. The next backup is tonight.'
		})
		for (const state of ['local', 'off', 'late', 'failed', 'none']) {
			const news = safetyNews({ ...base, state }, at(17))
			expect(news.ok).toBe(false)
			expect(news.title).not.toContain('safe')
		}
	})
	test('says when the next one is', () => {
		expect(safetyNews({ ...base, next_at: iso(20) }, at(17)).text).toContain(
			'The next backup is today at 20:00.'
		)
		expect(safetyNews({ ...base, next_at: iso(9, 24) }, at(17)).text).toContain(
			'The next backup is tomorrow at 09:00.'
		)
	})
	test('names the reason of a failure', () => {
		const news = safetyNews(
			{ ...base, state: 'failed', last_good_at: null, problem: 'No room.' },
			at(17)
		)
		expect(news.text).toBe('No room. There is no good one yet.')
	})
})

test('databaseLines follows what PostgreSQL says, not words in a line', () => {
	const pre =
		'2026-12-23T16:40:26+0700 vm db-db[7]: 2026-12-23 09:40:26.123 UTC [31] '
	const lines = databaseLines(
		parseLines(
			[
				`${pre}LOG:  checkpoint starting: time`,
				`${pre}LOG:  duration: 5002.114 ms  statement: SELECT *`,
				'2026-12-23T16:40:26+0700 vm db-db[7]: 	FROM failed_orders',
				`${pre}ERROR:  relation "x" does not exist`,
				`${pre}STATEMENT:  SELECT * FROM x`,
				`${pre}LOG:  connection of user error closed`
			].join('\n')
		)
	)
	expect(lines.map((l) => l.level)).toEqual([
		'plain',
		'warn',
		'warn',
		'err',
		'err',
		'plain'
	])
	expect(lines[0].text).toBe('checkpoint starting: time')
	expect(lines[1].text).toBe('LOG: duration: 5002.114 ms statement: SELECT *')
	expect(lines[3].text).toBe('ERROR: relation "x" does not exist')
})

test('regionOf and placeName', () => {
	expect(regionOf('https://s3.eu-central-1.amazonaws.com')).toBe('eu-central-1')
	expect(regionOf('https://s3.us-west-004.backblazeb2.com')).toBe('us-west-004')
	expect(regionOf('https://s3.amazonaws.com')).toBe('us-east-1')
	expect(regionOf('https://abc.r2.cloudflarestorage.com')).toBe('auto')
	expect(placeName('https://s3.example.com:9000/x')).toBe('s3.example.com:9000')
})
