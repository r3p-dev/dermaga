import { getDeploymentStatus, isDeploymentInProgress } from '#lib/status.js'
import type {
	AppSummary,
	GlobalDeploymentItem,
	ProjectSummary
} from '#lib/types/api.js'

export type Tone = 'ok' | 'warn' | 'err' | 'muted'
type Health = 'up' | 'starting' | 'stopped' | 'waiting'

const count = (n: number, one: string, many = `${one}s`) =>
	`${n} ${n === 1 ? one : many}`

// "waiting": nothing of this app has been online yet.
export function appHealth(app: AppSummary): Health {
	switch (app.runtime?.state) {
		case 'running':
			return 'up'
		case 'starting':
		case 'restarting':
			return 'starting'
		case 'stopped':
		case 'down':
		case 'crash_loop':
			return 'stopped'
		default:
			return 'waiting'
	}
}

export const isUpdating = (app: AppSummary) =>
	isDeploymentInProgress(app.last_deployment?.status ?? '')

export function appBadge(app: AppSummary): {
	label: string
	tone: Tone
	pulse: boolean
} {
	const health = appHealth(app)
	if (isUpdating(app))
		return {
			label: health === 'waiting' ? 'Getting ready' : 'Updating',
			tone: 'warn',
			pulse: true
		}
	if (health === 'starting')
		return { label: 'Starting', tone: 'warn', pulse: true }
	if (health === 'stopped')
		return { label: 'Stopped', tone: 'err', pulse: false }
	if (health === 'waiting')
		return { label: 'Not online yet', tone: 'muted', pulse: false }
	return {
		label: app.internal_only ? 'Running' : 'Online',
		tone: 'ok',
		pulse: false
	}
}

// The first line of Home: the news about every app in one sentence.
export function homeTitle(apps: AppSummary[]): string {
	if (apps.length === 0) return 'Let’s put your first app online'

	const web = apps.some((a) => !a.internal_only)
	const main = web ? apps.filter((a) => !a.internal_only) : apps
	const noun = web ? 'website' : 'private app'
	const is = web ? 'online' : 'running'

	const having = (list: AppSummary[], health: Health) =>
		list.filter((a) => appHealth(a) === health).length
	const up = having(main, 'up')
	// A stopped private app counts here too: the websites may depend on it.
	const stopped = having(apps, 'stopped')
	const starting = having(main, 'starting')
	const waiting = having(main, 'waiting')
	const updating = main.filter((a) => isUpdating(a)).length

	if (up === 0 && apps.length === 1) {
		if (stopped) return `Your ${noun} needs you`
		if (starting) return `Your ${noun} is starting`
		return updating
			? `Your first ${noun} is getting ready`
			: `Your ${noun} is not ${is} yet`
	}

	let tail = ''
	if (stopped) tail = `${stopped} ${stopped === 1 ? 'needs' : 'need'} you`
	else if (starting) tail = `${starting} starting`
	else if (waiting) tail = `${waiting} not ${is} yet`

	if (up === main.length) {
		const all =
			up === 1
				? `Your ${noun} is ${is}`
				: up === 2
					? `Both ${noun}s are ${is}`
					: `All ${up} ${noun}s are ${is}`
		if (stopped)
			return `${all}, ${count(stopped, 'private app')} ${stopped === 1 ? 'needs' : 'need'} you`
		return updating
			? `${all}, ${main.length === 1 ? 'a new version is on its way' : `${updating} updating`}`
			: all
	}
	if (up === 0) return `No ${noun} is ${is}, ${tail}`
	return `${count(up, noun)} ${is}, ${tail}`
}

export interface Problem {
	app: AppSummary
	title: string
	text: string
}

export function homeProblems(apps: AppSummary[]): Problem[] {
	return apps
		.filter((a) => appHealth(a) === 'stopped' && !isUpdating(a))
		.map((app) => {
			const rt = app.runtime!
			const what =
				rt.down_reason ||
				(rt.state === 'crash_loop'
					? rt.restart_count > 0
						? `It crashed ${count(rt.restart_count, 'time')}.`
						: 'It crashes right after it starts.'
					: 'It is not running.')
			const visitors = app.internal_only
				? 'It is private, so visitors do not see it, but apps that use it may fail.'
				: 'Visitors see an error page.'
			return {
				app,
				title: `${app.name} stopped working`,
				text: `${what}${/[.!?]$/.test(what) ? '' : '.'} ${visitors}`
			}
		})
}

export interface Change {
	kind: 'busy' | 'ok' | 'failed' | 'skipped'
	title: string
	detail: string
	href: string | null
}

// One row of "Latest changes". `apps` tells whether an older version is still online.
export function describeChange(
	d: GlobalDeploymentItem,
	apps: AppSummary[]
): Change {
	const name = d.app_name
	const back = d.trigger === 'rollback'
	const meta = getDeploymentStatus(d.status)
	const detail =
		d.commit_message.split('\n')[0].trim() || `Version ${d.release_number}`
	const row = (kind: Change['kind'], title: string, extra = ''): Change => ({
		kind,
		title,
		detail: extra
			? `${detail}${/[.!?]$/.test(detail) ? '' : '.'} ${extra}`
			: detail,
		href: kind === 'failed' ? `/deployments/${d.id}` : null
	})

	if (meta.inProgress)
		return row(
			'busy',
			back
				? `${name} is going back to an earlier version`
				: `${name} is getting a new version`
		)
	if (meta.status === 'failed') {
		const app = apps.find((a) => a.id === d.app_id)
		return row(
			'failed',
			back ? `${name} could not go back` : `${name} could not update`,
			app?.live_release_number && appHealth(app) === 'up'
				? 'The old version stayed online.'
				: ''
		)
	}
	if (meta.status === 'cancelled')
		return row('skipped', `An update of ${name} was cancelled`)
	if (meta.status === 'superseded')
		return row('skipped', `A newer version of ${name} came first`)
	return row(
		'ok',
		back
			? `${name} went back to an earlier version`
			: `${name} got a new version`
	)
}

// The same name always gets the same colour. Six tiles exist in app.css; the grey one is kept for
// the Default project.
export function tileNumber(name: string): number {
	let hash = 0
	for (const ch of name) hash = (hash * 31 + ch.codePointAt(0)!) >>> 0
	return (hash % 5) + 1
}

export function projectContains(p: {
	app_count: number
	database_count: number
}): string {
	const parts = [
		p.app_count > 0 && count(p.app_count, 'app'),
		p.database_count > 0 && count(p.database_count, 'database')
	].filter(Boolean)
	return parts.join(', ') || 'Empty'
}

// The status of a project in the list: the worst news of its parts first.
export function projectBadge(
	project: ProjectSummary,
	apps: AppSummary[]
): { label: string; tone: Tone; pulse: boolean } | null {
	const parts = project.app_count + project.database_count
	if (parts === 0) return null
	const own = apps.filter((a) => a.project_id === project.id)
	const stopped = own.filter(
		(a) => appHealth(a) === 'stopped' && !isUpdating(a)
	).length
	if (stopped > 0)
		return { label: `${stopped} stopped`, tone: 'err', pulse: false }
	if (own.some(isUpdating))
		return { label: 'Updating', tone: 'warn', pulse: true }
	if (project.running_count < parts)
		return {
			label: `${project.running_count} of ${parts} running`,
			tone: 'warn',
			pulse: false
		}
	return {
		label: own.some((a) => !a.internal_only) ? 'Online' : 'Running',
		tone: 'ok',
		pulse: false
	}
}
