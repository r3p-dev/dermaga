import { getContext } from 'svelte'
import type { LogLine } from '#lib/logs.js'
import { dayAndTime } from '#lib/time.js'
import type {
	BackupSafety,
	DatabaseDetailResponse,
	DatabaseSummary
} from '#lib/types/api.js'

export interface DatabaseWorkspace {
	readonly detail: DatabaseDetailResponse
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
	changing: 'Restarting',
	password: 'New password',
	copying: 'Copying files',
	restoring: 'Bringing data in',
	deleting: 'Deleting',
	dumping: 'Running'
}

export function databaseStatus(db: DatabaseSummary): {
	label: string
	tone: 'ok' | 'warn' | 'err' | 'muted'
	pulse: boolean
} {
	const working = OPERATIONS[db.operation]
	if (db.operation === 'dumping')
		return { label: working, tone: 'ok', pulse: false }
	if (working) return { label: working, tone: 'warn', pulse: true }
	const state = db.runtime?.state
	if (state === 'running') return { label: 'Running', tone: 'ok', pulse: false }
	if (state === 'starting' || state === 'restarting')
		return { label: 'Starting', tone: 'warn', pulse: true }
	if (db.last_error || state === 'crash_loop' || db.desired_state === 'running')
		return { label: 'Failed', tone: 'err', pulse: false }
	return { label: 'Stopped', tone: 'muted', pulse: false }
}

const lower = (text: string) => text.charAt(0).toLowerCase() + text.slice(1)
const at = (iso: string, now: Date) =>
	lower(dayAndTime(iso, now)).replace(', ', ' at ')

function nextOne(iso: string, now: Date): string {
	if (!iso) return ''
	const next = new Date(iso)
	const hours = (next.getTime() - now.getTime()) / 3_600_000
	return next.getHours() < 6 && hours < 24 && now.getHours() >= 6
		? ' The next backup is tonight.'
		: ` The next backup is ${at(iso, now)}.`
}

// Whether the data is safe, from the backups that really exist. Only "safe" is good news.
export function safetyNews(
	b: BackupSafety,
	now = new Date()
): { ok: boolean; title: string; text: string } {
	const last = b.last_good_at ? at(b.last_good_at, now) : ''
	switch (b.state) {
		case 'safe':
			return {
				ok: true,
				title: 'Your data is safe',
				text: `Backed up ${last} to another place.${nextOne(b.next_at, now)}`
			}
		case 'local':
			return {
				ok: false,
				title: 'Your backups are only on this server',
				text: `Backed up ${last}. If this server is lost, the backups are lost too. Add another place.`
			}
		case 'off':
			return {
				ok: false,
				title: 'No new backups are made',
				text: `The last one is from ${last}. Turn on the daily backup.`
			}
		case 'late':
			return {
				ok: false,
				title: 'A backup is missing',
				text: `The last good one is from ${last}. The one planned after it was not made.`
			}
		case 'failed':
			return {
				ok: false,
				title: 'The last backup failed',
				text: `${b.problem ? `${b.problem.replace(/\.$/, '')}. ` : ''}${last ? `The last good one is from ${last}.` : 'There is no good one yet.'}`
			}
		default:
			return {
				ok: false,
				title: 'Your data has no backup yet',
				text: 'When this server is lost, the data is lost too.'
			}
	}
}

const STAMP = /^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\.\d+ \S+ \[\d+\] /
const DETAILS = /^(?:STATEMENT|DETAIL|HINT|CONTEXT|QUERY|LOCATION):/

// PostgreSQL writes its own time and process before every line, and says itself what is an error.
export function databaseLines(lines: LogLine[]): LogLine[] {
	let last: LogLine['level'] = 'plain'
	return lines.map((l) => {
		const own = STAMP.test(l.text)
		const text = l.text.replace(STAMP, '')
		if (/^(?:ERROR|FATAL|PANIC):/.test(text)) last = 'err'
		else if (/^LOG: {2}duration: /.test(text)) last = 'warn'
		// What follows an error, and further lines of the same statement, belong to it.
		else if (own && !DETAILS.test(text)) last = 'plain'
		return {
			time: l.time,
			text: text
				.replace(/^LOG: {2}(?!duration: )/, '')
				.replace(/^([A-Z]+): {2}/, '$1: ')
				.replace(/( ms) {2}/, '$1 '),
			level: last
		}
	})
}

// S3 needs a region. Amazon and Backblaze have it in the address, the others accept "auto".
export const regionOf = (address: string): string =>
	/\bs3[.-]([a-z0-9-]+)\.(?:amazonaws|backblazeb2)\.com/i.exec(address)?.[1] ??
	(/amazonaws\.com/i.test(address) ? 'us-east-1' : 'auto')

export const placeName = (endpoint: string): string =>
	endpoint.replace(/^https?:\/\//, '').replace(/\/.*$/, '')
