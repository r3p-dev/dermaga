import { describe, expect, test } from 'bun:test'
import {
	coreLimit,
	coreWords,
	memoryUse,
	processorUse,
	secondsOf,
	sizeLimit,
	sizeWords
} from '../src/lib/app.js'
import { lastError, parseLine, parseLines } from '../src/lib/logs.js'
import {
	nextTime,
	readSchedule,
	scheduleWords,
	writeSchedule
} from '../src/lib/schedule.js'
import { duration, sentBy, versionName } from '../src/lib/versions.js'

describe('limits in words', () => {
	test('what Podman reads and what the page says are the same size', () => {
		for (const limit of ['512m', '2g', '64k'])
			expect(sizeLimit(sizeWords(limit))).toBe(limit)
		expect(sizeWords('512m')).toBe('512 MB')
		expect(sizeLimit('1.5 GB')).toBe('1536m')
		expect(sizeLimit('512')).toBeNull()
		expect(sizeLimit('0 MB')).toBeNull()
		expect(sizeLimit('lots')).toBeNull()
		expect(coreWords('1.0')).toBe('1 core')
		expect(coreWords('0.5')).toBe('0.5 cores')
		expect(coreLimit('2 cores')).toBe('2')
		expect(coreLimit('0')).toBeNull()
		expect(secondsOf('10 s')).toBe(10)
		expect(secondsOf('0 s')).toBeNull()
	})

	test('usage is a part of what the app may use', () => {
		expect(memoryUse('256MB / 512MB')).toEqual({
			text: '256 of 512 MB',
			percent: 50
		})
		expect(memoryUse('')).toBeNull()
		expect(processorUse('50.00%', '0.5')).toBe(100)
		expect(processorUse(undefined, '1')).toBeNull()
	})
})

describe('log lines', () => {
	test('time, text and level of both kinds of line', () => {
		const line = parseLine(
			'2026-12-23T16:02:11+0700 host app[12]: warn: slow query'
		)
		expect(line).toMatchObject({ text: 'warn: slow query', level: 'warn' })
		expect(line.time).toMatch(/^\d\d:\d\d:11$/)
		expect(parseLine('==> ✓ Fetched in 1.2 s')).toEqual({
			time: '',
			text: '✓ Fetched in 1.2 s',
			level: 'ok'
		})
		expect(
			parseLine('==> Health check GET / · attempt 1 of 10 · answered 503').level
		).toBe('warn')
	})

	test('the stack belongs to its error, and the quote is the last real error', () => {
		const lines = parseLines(
			'Error: no such table\n    at query (db.js:1)\nDeployment failed: exit 1'
		)
		expect(lines.map((l) => l.level)).toEqual(['err', 'err', 'err'])
		expect(lastError(lines.filter((l) => !l.text.includes('at ')))).toBe(
			'Error: no such table'
		)
	})
})

describe('tasks', () => {
	test('every choice of the form reads back as itself', () => {
		for (const s of [
			'manual',
			'*:0/15',
			'hourly',
			'*-*-* 02:00:00',
			'Fri *-*-* 09:30:00',
			'*-*-01 06:00:00'
		])
			expect(writeSchedule(readSchedule(s))).toBe(s)
		expect(scheduleWords('Fri *-*-* 09:30:00')).toBe('Every Friday at 09:30')
	})

	test('the next time counts from now', () => {
		const now = new Date(2026, 11, 23, 16, 2) // a Wednesday
		const next = (s: string) => nextTime(readSchedule(s), now)
		expect(next('*-*-* 02:00:00')).toBe('tomorrow, 02:00')
		expect(next('*-*-* 23:00:00')).toBe('today, 23:00')
		expect(next('Thu *-*-* 02:00:00')).toBe('tomorrow, 02:00')
		expect(next('Wed *-*-* 02:00:00')).toBe('Wednesday, 02:00')
		expect(nextTime({ ...readSchedule('daily'), time: '25:00' }, now)).toBe('')
	})
})

describe('versions', () => {
	const v = {
		commit_message: 'Add checkout page\n\nbody',
		commit_hash: 'a3f9c21',
		release_number: 48,
		trigger: 'push',
		triggered_by: 'acme-dev',
		status: 'active'
	}
	test('names', () => {
		expect(versionName(v)).toBe('Add checkout page')
		expect(versionName({ ...v, trigger: 'rollback' })).toBe(
			'Went back to “Add checkout page”'
		)
		expect(
			versionName({
				...v,
				commit_message:
					'Initial deploy (docker.io/getmeili/meilisearch:v1.15@sha256:abababababababababababababababababababababababababababababababab)'
			})
		).toBe('Meilisearch 1.15')
		expect(versionName({ ...v, commit_message: 'Manual deploy' })).toBe(
			'Version 48'
		)
		expect(sentBy(v)).toBe('pushed by acme-dev')
		expect(sentBy({ ...v, triggered_by: '' })).toBe('')
	})
	test('an old version has no duration', () => {
		expect(duration(undefined, '2026-12-23T09:00:00Z')).toBe('')
		expect(duration('2026-12-23T09:00:00Z', '2026-12-23T09:00:52Z')).toBe(
			'52 seconds'
		)
		expect(duration('2026-12-23T09:00:00Z', '2026-12-23T09:04:00Z')).toBe(
			'4 minutes'
		)
	})
})
