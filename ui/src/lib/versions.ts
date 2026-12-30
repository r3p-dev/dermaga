import { imageName } from '#lib/home.js'
import { getDeploymentStatus } from '#lib/status.js'
import type { DeploymentInfo, DeploymentStep } from '#lib/types/api.js'

type Version = Pick<
	DeploymentInfo,
	| 'commit_message'
	| 'commit_hash'
	| 'release_number'
	| 'trigger'
	| 'triggered_by'
	| 'status'
>

// The words the server writes when a version has no message of its own.
const BY_SERVER = /^(?:Initial|Manual) deploy(?: \((.+)\))?$/

const isImage = (d: Version) => Boolean(BY_SERVER.exec(d.commit_message)?.[1])

// The change itself, for text that already says it goes back or starts a copy.
export function changeName(d: Version): string {
	const line = d.commit_message.split('\n')[0].trim()
	const own = BY_SERVER.exec(line)
	if (own?.[1]) return imageName(own[1])
	return line && !own ? line : `Version ${d.release_number}`
}

// "Add checkout page", "Meilisearch 1.15", "Went back to “Product filters”"
export function versionName(d: Version): string {
	if (d.trigger === 'rollback') return `Went back to “${changeName(d)}”`
	if (d.trigger === 'copy') return `A fresh copy of “${changeName(d)}”`
	return changeName(d)
}

export const versionCode = (d: Version) =>
	isImage(d) ? 'Ready-made app' : d.commit_hash.slice(0, 7)

export function sentBy(d: Version): string {
	if (!d.triggered_by) return ''
	return `${d.trigger === 'push' ? 'pushed' : 'started'} by ${d.triggered_by}`
}

export function versionBadge(
	status: string,
	stopped = false
): {
	label: string
	tone: 'ok' | 'warn' | 'err' | 'muted'
	pulse: boolean
} | null {
	const meta = getDeploymentStatus(status)
	if (meta.status === 'skipped')
		return { label: 'Skipped', tone: 'muted', pulse: false }
	if (meta.status === 'queued')
		return { label: 'Waiting', tone: 'warn', pulse: false }
	if (meta.inProgress) return { label: 'Updating', tone: 'warn', pulse: true }
	if (meta.live)
		return stopped
			? { label: 'Stopped', tone: 'err', pulse: false }
			: { label: 'Online', tone: 'ok', pulse: false }
	if (meta.status === 'failed')
		return { label: 'Failed', tone: 'err', pulse: false }
	if (meta.status === 'cancelled')
		return { label: 'Cancelled', tone: 'muted', pulse: false }
	if (meta.status === 'superseded')
		return { label: 'Skipped', tone: 'muted', pulse: false }
	return null
}

export function duration(from?: string, to?: string): string {
	if (!from || !to) return ''
	const s = Math.max(
		1,
		Math.round((new Date(to).getTime() - new Date(from).getTime()) / 1000)
	)
	if (s < 90) return `${s} second${s === 1 ? '' : 's'}`
	const m = Math.round(s / 60)
	return `${m} minutes`
}

export interface StepView {
	key: string
	label: string
	note: string
	state: DeploymentStep['state']
}

const LABEL: Record<string, string> = {
	code: 'Get the code',
	build: 'Build',
	prepare: 'Run before going live',
	test: 'Test',
	live: 'Go live',
	tidy: 'Tidy up'
}

// `away`: the app has kept files, so the old copy stops before the new one starts.
export function stepViews(
	steps: DeploymentStep[],
	{ fromImage = false, away = false, short = false } = {}
): StepView[] {
	return steps.map((s) => {
		let note = ''
		if (s.state === 'done') note = duration(s.started_at, s.ended_at)
		else if (s.state === 'stopped') note = 'Stopped here'
		else if (s.state === 'not_reached') note = 'Not reached'
		else if (s.key === 'test' && s.state === 'running') {
			const tries = s.try ? `ry ${s.try} of ${s.tries}` : ''
			if (short) note = tries && `T${tries}`
			else note = `Opening the app${tries && `, t${tries}`}`
		} else if (s.state === 'running') note = 'Working on it'
		else if (short) note = ''
		else if (s.key === 'live')
			note = away ? 'Away for a few seconds' : 'Without downtime'
		else if (s.key === 'tidy') note = 'The old version is kept'
		return {
			key: s.key,
			label:
				s.key === 'code' && fromImage ? 'Download' : (LABEL[s.key] ?? s.key),
			note,
			state: s.state
		}
	})
}
