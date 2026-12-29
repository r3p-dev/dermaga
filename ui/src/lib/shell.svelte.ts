import {
	getSession,
	getUpdates,
	listApps,
	listDatabases,
	listProjects
} from '#lib/api.js'
import type {
	AppSummary,
	DatabaseSummary,
	ProjectSummary,
	SessionInfo
} from '#lib/types/api.js'

export interface Crumb {
	label: string
	href?: string
}

// Lists that the shell (search, breadcrumbs) and the pages both show: loaded once, kept here.
export const shell = $state<{
	session: SessionInfo | null
	projects: ProjectSummary[]
	apps: AppSummary[]
	databases: DatabaseSummary[]
	updateTag: string | null
	crumbs: Crumb[] // the path of a page that only the page itself knows
}>({
	session: null,
	projects: [],
	apps: [],
	databases: [],
	updateTag: null,
	crumbs: []
})

// Two callers in the same moment share one request.
function shared(load: () => Promise<void>): () => Promise<void> {
	let running: Promise<void> | null = null
	return () => (running ??= load().finally(() => (running = null)))
}

export const loadSession = shared(async () => {
	shell.session = await getSession()
})
export const loadProjects = shared(async () => {
	shell.projects = (await listProjects()).projects
})
export const loadApps = shared(async () => {
	shell.apps = (await listApps()).apps
})
export const loadDatabases = shared(async () => {
	shell.databases = (await listDatabases()).databases
})
export const loadUpdate = shared(async () => {
	shell.updateTag = (await getUpdates()).available?.tag ?? null
})
