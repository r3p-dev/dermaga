import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import {
	DEPLOYMENT_STATUS_MAP,
	getDeploymentStatus,
	isDeploymentInProgress
} from '../src/lib/status.js'

function readMigration0005Statuses(): string[] {
	const sqlPath = resolve(
		import.meta.dir,
		'../../internal/store/migrations/0005_m7_releases.sql'
	)
	const sql = readFileSync(sqlPath, 'utf8')
	const match = sql.match(/CHECK\s*\(\s*status\s+IN\s*\(([\s\S]*?)\)\s*\)/i)
	if (!match) {
		throw new Error(
			'Could not find status CHECK constraint in 0005_m7_releases.sql'
		)
	}
	const statuses = Array.from(match[1].matchAll(/'([^']+)'/g), (m) => m[1])
	if (statuses.length === 0) {
		throw new Error('No statuses parsed from 0005_m7_releases.sql')
	}
	return statuses
}

describe('deployment status mapping (migration 0005)', () => {
	test('maps every status from 0005_m7_releases.sql directly', () => {
		const migrationStatuses = readMigration0005Statuses()
		expect(migrationStatuses.length).toBeGreaterThanOrEqual(11)
		for (const status of migrationStatuses) {
			const meta =
				DEPLOYMENT_STATUS_MAP[status as keyof typeof DEPLOYMENT_STATUS_MAP]
			expect(meta, `missing status mapping for "${status}"`).toBeDefined()
			expect(meta.status).toBe(status)
			expect(meta.label.length).toBeGreaterThan(0)
		}
	})

	test('maps live and past releases accurately with muted tone (never yellow/deploying)', () => {
		expect(getDeploymentStatus('active').label).toBe('Live')
		expect(getDeploymentStatus('active').tone).toBe('ok')
		expect(getDeploymentStatus('active').live).toBe(true)
		expect(getDeploymentStatus('active').inProgress).toBe(false)

		expect(getDeploymentStatus('inactive').label).toBe('Previous release')
		expect(getDeploymentStatus('inactive').tone).toBe('muted')
		expect(getDeploymentStatus('inactive').inProgress).toBe(false)

		expect(getDeploymentStatus('rolled_back').label).toBe('Rolled back')
		expect(getDeploymentStatus('rolled_back').tone).toBe('muted')
		expect(getDeploymentStatus('rolled_back').inProgress).toBe(false)

		expect(getDeploymentStatus('superseded').label).toBe('Superseded')
		expect(getDeploymentStatus('superseded').tone).toBe('muted')
		expect(getDeploymentStatus('superseded').inProgress).toBe(false)

		expect(getDeploymentStatus('cancelled').label).toBe('Cancelled')
		expect(getDeploymentStatus('cancelled').tone).toBe('muted')
	})

	test('identifies in-progress states', () => {
		for (const s of [
			'queued',
			'building',
			'starting',
			'probing',
			'switching'
		]) {
			expect(isDeploymentInProgress(s)).toBe(true)
		}
		for (const s of [
			'active',
			'inactive',
			'rolled_back',
			'failed',
			'cancelled',
			'superseded'
		]) {
			expect(isDeploymentInProgress(s)).toBe(false)
		}
	})

	test('returns a calm muted fallback for unknown statuses without throwing', () => {
		const unknown = getDeploymentStatus('mystery_state')
		expect(unknown.label).toBe('mystery_state')
		expect(unknown.tone).toBe('muted')
		expect(unknown.inProgress).toBe(false)
		expect(unknown.live).toBe(false)

		const empty = getDeploymentStatus('')
		expect(empty.label).toBe('Unknown')
		expect(empty.tone).toBe('muted')
	})
})
