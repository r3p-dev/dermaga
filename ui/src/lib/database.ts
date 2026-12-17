import { getContext } from 'svelte'
import type { DatabaseDetailResponse, DatabaseSummary } from '#lib/types/api.js'

export interface DatabaseWorkspace {
	readonly detail: DatabaseDetailResponse | null
	refresh: () => Promise<void>
}

export const DATABASE_WORKSPACE = 'databaseWorkspace'

export const databaseWorkspace = () =>
	getContext<DatabaseWorkspace>(DATABASE_WORKSPACE)

const OPERATIONS: Record<string, string> = {
	creating: 'Creating',
	starting: 'Starting',
	stopping: 'Stopping',
	restarting: 'Restarting',
	updating: 'Updating',
	deleting: 'Deleting',
	dumping: 'Dumping'
}

export function databaseStatus(db: DatabaseSummary): {
	label: string
	tone: 'ok' | 'warn' | 'err' | 'muted'
	pulse: boolean
} {
	const working = OPERATIONS[db.operation]
	if (working) return { label: working, tone: 'warn', pulse: true }
	const state = db.runtime?.state
	if (state === 'running') return { label: 'Running', tone: 'ok', pulse: false }
	if (state === 'starting' || state === 'restarting')
		return { label: 'Starting', tone: 'warn', pulse: true }
	if (db.last_error || state === 'crash_loop' || db.desired_state === 'running')
		return { label: 'Failed', tone: 'err', pulse: false }
	return { label: 'Stopped', tone: 'muted', pulse: false }
}

export function formatBytes(bytes: number): string {
	if (bytes < 1024) return `${bytes} B`
	if (bytes < 1048576) return `${(bytes / 1024).toFixed(1)} KiB`
	if (bytes < 1073741824) return `${(bytes / 1048576).toFixed(1)} MiB`
	return `${(bytes / 1073741824).toFixed(2)} GiB`
}
