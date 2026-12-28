import { describe, expect, test } from 'bun:test'
import {
	DEPLOYMENT_STATUSES,
	DEPLOYMENT_STATUS_MAP,
	getDeploymentStatus,
	isDeploymentInProgress
} from '../src/lib/status.js'

const MIGRATION_0005_STATUSES = [
	'queued',
	'building',
	'starting',
	'probing',
	'switching',
	'active',
	'inactive',
	'rolled_back',
	'failed',
	'cancelled',
	'superseded'
] as const

describe('deployment status mapping (migration 0005)', () => {
	test('covers every status in migration 0005', () => {
		expect(new Set(DEPLOYMENT_STATUSES)).toEqual(
			new Set(MIGRATION_0005_STATUSES)
		)
		for (const status of MIGRATION_0005_STATUSES) {
			const meta = getDeploymentStatus(status)
			expect(meta.status).toBe(status)
			expect(meta.label.length).toBeGreaterThan(0)
			expect(DEPLOYMENT_STATUS_MAP[status]).toBe(meta)
		}
	})

	test('maps live and past releases accurately (never as deploying)', () => {
		expect(getDeploymentStatus('active').label).toBe('Live')
		expect(getDeploymentStatus('active').live).toBe(true)
		expect(getDeploymentStatus('active').inProgress).toBe(false)
		expect(getDeploymentStatus('inactive').label).toBe('Previous')
		expect(getDeploymentStatus('inactive').inProgress).toBe(false)
		expect(getDeploymentStatus('rolled_back').label).toBe('Rolled back')
		expect(getDeploymentStatus('rolled_back').inProgress).toBe(false)
		expect(getDeploymentStatus('superseded').label).toBe('Superseded')
		expect(getDeploymentStatus('superseded').inProgress).toBe(false)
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

	test('throws on an unknown status', () => {
		expect(() => getDeploymentStatus('mystery_state')).toThrow(
			/unknown deployment status/i
		)
		expect(() => getDeploymentStatus('')).toThrow(/unknown deployment status/i)
	})
})
