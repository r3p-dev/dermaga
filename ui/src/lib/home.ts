import { getDeploymentStatus, isDeploymentInProgress } from '#lib/status.js'
import type {
	AppRuntimeInfo,
	AppSummary,
	GlobalDeploymentItem,
	ProjectSummary
} from '#lib/types/api.js'

export type Tone = 'ok' | 'warn' | 'err' | 'muted'
type Health = 'up' | 'starting' | 'stopped' | 'waiting' | 'off'

const count = (n: number, one: string, many = `${one}s`) =>
	`${n} ${n === 1 ? one : many}`

// "waiting": nothing of this app has been online yet. "off": the owner stopped it.
export function appHealth(app: AppSummary): Health {
	if (app.desired_state === 'stopped') return 'off'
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

// Home asks "is it up?", so there an update of a website that is online is no news of its own.
export function appBadge(
	app: AppSummary,
	onHome = false
): {
	label: string
	tone: Tone
	pulse: boolean
} {
	const health = appHealth(app)
	if (isUpdating(app) && !(onHome && health === 'up'))
		return {
			label: health === 'waiting' ? 'Getting ready' : 'Updating',
			tone: 'warn',
			pulse: true
		}
	if (health === 'starting')
		return { label: 'Starting', tone: 'warn', pulse: true }
	if (health === 'stopped')
		return { label: 'Stopped', tone: 'err', pulse: false }
	if (health === 'off') return { label: 'Stopped', tone: 'muted', pulse: false }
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
	const off = having(main, 'off')
	const updating = main.filter((a) => isUpdating(a)).length

	if (up === 0 && apps.length === 1) {
		if (stopped) return `Your ${noun} needs you`
		if (starting) return `Your ${noun} is starting`
		if (off) return `Your ${noun} is stopped`
		return updating
			? `Your first ${noun} is getting ready`
			: `Your ${noun} is not ${is} yet`
	}

	let tail = ''
	if (stopped) tail = `${stopped} ${stopped === 1 ? 'needs' : 'need'} you`
	else if (starting) tail = `${starting} starting`
	else if (waiting) tail = `${waiting} not ${is} yet`
	else if (off) tail = `${off} stopped`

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
	short: string // for a phone
}

// "3 times in 10 minutes", from what the server counted.
export function crashCount(rt: AppRuntimeInfo): string {
	const minutes = Math.max(1, Math.round(rt.crash_window_sec / 60))
	return rt.crashes > 1
		? `${count(rt.crashes, 'time')} in ${count(minutes, 'minute')}`
		: 'once'
}

export function homeProblems(apps: AppSummary[]): Problem[] {
	return apps
		.filter((a) => appHealth(a) === 'stopped' && !isUpdating(a))
		.map((app) => {
			const rt = app.runtime!
			let what = rt.down_reason || 'It is not running.'
			let short = what
			if (rt.gave_up || rt.state === 'crash_loop') {
				const then = rt.gave_up
					? ', so dermaga paused it.'
					: '. dermaga is still trying.'
				const often = rt.crashes > 1 ? count(rt.crashes, 'time') : 'once'
				what = `It ${rt.crashes > 0 ? `crashed ${crashCount(rt)}` : 'keeps crashing'}${then}`
				short = `It ${rt.crashes > 0 ? `crashed ${often}` : 'keeps crashing'}${then}`
			}
			const end = (t: string) => (/[.!?]$/.test(t) ? t : `${t}.`)
			const visitors = app.internal_only
				? 'It is private, so visitors do not see it, but apps that use it may fail.'
				: 'Visitors see an error page.'
			return {
				app,
				title: `${app.display_name} stopped working`,
				text: `${end(what)} ${visitors}`,
				short: end(short)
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
	const name = d.display_name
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
	if (meta.status === 'skipped')
		return row('skipped', `A push to ${name} changed nothing`)
	if (!['active', 'inactive', 'rolled_back'].includes(meta.status))
		return row('skipped', `A version of ${name}: ${meta.label}`)
	return row(
		'ok',
		back
			? `${name} went back to an earlier version`
			: `${name} got a new version`
	)
}

// Tile classes for the colours of a project (store.ProjectColors), in the order of Settings.
export const TILE: Record<string, string> = {
	indigo: 'bg-tile-1',
	teal: 'bg-tile-2',
	orange: 'bg-tile-3',
	berry: 'bg-tile-4',
	blue: 'bg-tile-5',
	grey: 'bg-tile-6'
}

// What a part does, in its owner's words or in ours (APP-17).
export const whatItDoes = (app: AppSummary) =>
	app.description || (app.internal_only ? 'Private app' : 'The website')

// "getmeili/meilisearch:v1.15@sha256:…" is "Meilisearch 1.15". The full name is in the app's details.
export function imageName(ref: string): string {
	const [path, tag = ''] = ref.split('@')[0].split('/').at(-1)!.split(':')
	const name = path.charAt(0).toUpperCase() + path.slice(1)
	const version = tag.replace(/^v(?=\d)/, '')
	return version && version !== 'latest' ? `${name} ${version}` : name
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
	const off = own.filter((a) => appHealth(a) === 'off').length
	if (off > 0 && project.running_count + off >= parts)
		return { label: `${off} stopped`, tone: 'muted', pulse: false }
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
