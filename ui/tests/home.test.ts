import { describe, expect, test } from 'bun:test'
import {
	appBadge,
	describeChange,
	homeProblems,
	homeTitle,
	projectBadge,
	projectContains,
	imageName
} from '../src/lib/home.js'
import { dayAndTime, fullDate, timeAgo } from '../src/lib/time.js'
import type {
	AppSummary,
	GlobalDeploymentItem,
	ProjectSummary
} from '../src/lib/types/api.js'

const calm = { gave_up: false, crashes: 0, crash_window_sec: 0 }

function app(
	state: string,
	over: Partial<AppSummary> & { busy?: boolean } = {}
): AppSummary {
	const { busy, ...rest } = over
	return {
		id: 'a1',
		name: 'web',
		display_name: 'web',
		project_id: 'p1',
		internal_only: false,
		live_release_number: state === 'not_deployed' ? undefined : 1,
		runtime: { state, uptime_sec: 0, restart_count: 0, ...calm },
		last_deployment: { status: busy ? 'building' : 'active' },
		...rest
	} as AppSummary
}
const up = () => app('running')
const down = () => app('stopped')
const fresh = () => app('not_deployed')
const hidden = (state: string) => app(state, { internal_only: true })

describe('homeTitle', () => {
	const cases: [string, AppSummary[]][] = [
		['Let’s put your first app online', []],
		['Your website is online', [up()]],
		['Both websites are online', [up(), up()]],
		['All 3 websites are online', [up(), up(), up()]],
		['Your website needs you', [down()]],
		['1 website online, 1 needs you', [up(), down()]],
		['2 websites online, 1 needs you', [up(), up(), down()]],
		['2 websites online, 2 need you', [up(), up(), down(), app('crash_loop')]],
		['No website is online, 2 need you', [down(), app('down')]],
		['Your website is not online yet', [fresh()]],
		[
			'Your first website is getting ready',
			[app('not_deployed', { busy: true })]
		],
		['1 website online, 1 not online yet', [up(), fresh()]],
		['Your website is starting', [app('starting')]],
		['2 websites online, 1 starting', [up(), up(), app('restarting')]],
		[
			'Your website is online, a new version is on its way',
			[app('running', { busy: true })]
		],
		[
			'All 3 websites are online, 1 updating',
			[up(), up(), app('running', { busy: true })]
		],
		['Your private app is running', [hidden('running')]],
		[
			'All 3 private apps are running',
			[hidden('running'), hidden('running'), hidden('running')]
		],
		[
			'1 private app running, 1 needs you',
			[hidden('running'), hidden('stopped')]
		],
		// A stopped private app is news even when every website is online.
		[
			'Both websites are online, 1 private app needs you',
			[up(), up(), hidden('stopped')]
		],
		[
			'Your website is online, 2 private apps need you',
			[up(), hidden('stopped'), hidden('crash_loop')]
		]
	]
	for (const [title, apps] of cases) {
		test(title, () => expect(homeTitle(apps)).toBe(title))
	}
})

test('a badge says Online only for an app that visitors can open', () => {
	expect(appBadge(up()).label).toBe('Online')
	expect(appBadge(hidden('running')).label).toBe('Running')
	expect(appBadge(app('running', { busy: true })).label).toBe('Updating')
	expect(appBadge(app('not_deployed', { busy: true })).label).toBe(
		'Getting ready'
	)
	expect(appBadge(fresh()).label).toBe('Not online yet')
	expect(appBadge(app('crash_loop'))).toMatchObject({
		label: 'Stopped',
		tone: 'err'
	})
})

describe('homeProblems', () => {
	const text = (a: AppSummary) => homeProblems([a])[0]?.text

	test('says what happened and whether visitors notice', () => {
		const crash = (over: object) =>
			app('crash_loop', {
				runtime: {
					state: 'crash_loop',
					uptime_sec: 0,
					restart_count: 9,
					...calm,
					...over
				}
			})
		const paused = crash({ gave_up: true, crashes: 3, crash_window_sec: 590 })
		expect(text(paused)).toBe(
			'It crashed 3 times in 10 minutes, so dermaga paused it. Visitors see an error page.'
		)
		expect(homeProblems([paused])[0].short).toBe(
			'It crashed 3 times, so dermaga paused it.'
		)
		expect(text(crash({ crashes: 3, crash_window_sec: 600 }))).toBe(
			'It crashed 3 times in 10 minutes. dermaga is still trying. Visitors see an error page.'
		)
		expect(text(crash({}))).toBe(
			'It keeps crashing. dermaga is still trying. Visitors see an error page.'
		)
		expect(text(hidden('stopped'))).toContain('visitors do not see it')
		expect(
			text(
				app('down', {
					runtime: {
						state: 'down',
						uptime_sec: 0,
						restart_count: 0,
						...calm,
						down_reason: 'The old version did not start again'
					}
				})
			)
		).toBe('The old version did not start again. Visitors see an error page.')
	})

	test('an app that runs, waits or is updating is no problem', () => {
		expect(
			homeProblems([
				up(),
				fresh(),
				app('stopped', { busy: true }),
				app('stopped', { desired_state: 'stopped' })
			])
		).toEqual([])
	})
})

describe('describeChange', () => {
	const dep = (over: Partial<GlobalDeploymentItem>) =>
		({
			id: 'd1',
			app_id: 'a1',
			app_name: 'web',
			display_name: 'shop',
			release_number: 4,
			status: 'active',
			trigger: 'push',
			commit_message: 'Add checkout page\n\nlong text',
			...over
		}) as GlobalDeploymentItem

	test('plain words for every status', () => {
		const title = (over: Partial<GlobalDeploymentItem>) =>
			describeChange(dep(over), []).title
		expect(title({ status: 'queued' })).toBe('shop is getting a new version')
		expect(title({})).toBe('shop got a new version')
		expect(title({ status: 'inactive' })).toBe('shop got a new version')
		expect(title({ status: 'failed' })).toBe('shop could not update')
		expect(title({ status: 'cancelled' })).toBe(
			'An update of shop was cancelled'
		)
		expect(title({ trigger: 'rollback' })).toBe(
			'shop went back to an earlier version'
		)
		expect(describeChange(dep({}), []).detail).toBe('Add checkout page')
		expect(describeChange(dep({ commit_message: '' }), []).detail).toBe(
			'Version 4'
		)
	})

	test('only a version that was online is a success', () => {
		const kind = (status: string) => describeChange(dep({ status }), []).kind
		expect(kind('active')).toBe('ok')
		expect(kind('inactive')).toBe('ok')
		expect(kind('rolled_back')).toBe('ok')
		for (const status of [
			'skipped',
			'cancelled',
			'superseded',
			'new_status',
			''
		])
			expect(kind(status)).toBe('skipped')
		expect(describeChange(dep({ status: 'skipped' }), []).title).toBe(
			'A push to shop changed nothing'
		)
		expect(describeChange(dep({ status: 'new_status' }), []).title).toBe(
			'A version of shop: new_status'
		)
	})

	test('"stayed online" only when an older version is live', () => {
		const failed = dep({ status: 'failed' })
		expect(describeChange(failed, [up()]).detail).toBe(
			'Add checkout page. The old version stayed online.'
		)
		expect(describeChange(failed, [down()]).detail).toBe('Add checkout page')
		expect(describeChange(failed, [fresh()]).detail).toBe('Add checkout page')
		expect(describeChange(failed, []).detail).toBe('Add checkout page')
		expect(describeChange(failed, []).href).toBe('/deployments/d1')
		expect(describeChange(dep({}), []).href).toBeNull()
	})
})

test('projects: contents, status and a stable colour', () => {
	const project = (apps: number, databases: number, running: number) =>
		({
			id: 'p1',
			app_count: apps,
			database_count: databases,
			running_count: running
		}) as ProjectSummary
	expect(projectContains(project(2, 1, 0))).toBe('2 apps, 1 database')
	expect(projectContains(project(1, 0, 0))).toBe('1 app')
	expect(projectContains(project(0, 0, 0))).toBe('Empty')
	expect(projectBadge(project(0, 0, 0), [])).toBeNull()
	expect(projectBadge(project(2, 0, 1), [up(), down()])?.label).toBe(
		'1 stopped'
	)
	expect(projectBadge(project(1, 1, 1), [up()])?.label).toBe('1 of 2 running')
	expect(projectBadge(project(1, 0, 1), [up()])?.label).toBe('Online')
})

test('dates', () => {
	const now = new Date(2026, 11, 23, 18, 0)
	const at = (d: Date) => d.toISOString()
	expect(fullDate(new Date(2026, 11, 23, 16, 2))).toBe('23 Dec 2026, 16:02')
	expect(dayAndTime(at(new Date(2026, 11, 23, 0, 5)), now)).toBe('Today, 00:05')
	expect(dayAndTime(at(new Date(2026, 11, 22, 23, 59)), now)).toBe(
		'Yesterday, 23:59'
	)
	expect(dayAndTime(at(new Date(2026, 11, 21, 9, 0)), now)).toBe(
		'21 Dec 2026, 09:00'
	)
	expect(timeAgo(at(new Date(2026, 11, 23, 15, 0)), now.getTime())).toBe(
		'3 hours ago'
	)
	expect(timeAgo(at(new Date(2026, 11, 25, 19, 0)), now.getTime())).toBe(
		'in 2 days'
	)
})

test('a ready-made app is named by its image, without registry and digest', () => {
	expect(
		imageName(
			'docker.io/getmeili/meilisearch:v1.15@sha256:abababababababababababababababababababababababababababababababab'
		)
	).toBe('Meilisearch 1.15')
	expect(imageName('localhost:5000/nginx:latest')).toBe('Nginx')
	expect(imageName('redis')).toBe('Redis')
})
