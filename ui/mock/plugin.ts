import type { Plugin } from 'vite'
import { buildAppEnvMetadata, createMockState, type MockState } from './data.js'
import {
	MOCK_SCENARIOS,
	type MockScenario,
	type NotificationSettingsResponse,
	type ProjectEnvVarView,
	type UpdateNotificationSettingsRequest,
	type UpdateProjectEnvRequest
} from './types.js'

interface MiddlewareReq extends AsyncIterable<Uint8Array | string> {
	url?: string
	method?: string
	headers: Record<string, string | string[] | undefined>
}

interface MiddlewareRes {
	statusCode: number
	setHeader(name: string, value: string): unknown
	write(chunk: string): unknown
	end(chunk?: string): unknown
}

function isMockEnabled(): boolean {
	const proc = (
		globalThis as { process?: { env?: Record<string, string | undefined> } }
	).process
	return proc?.env?.DERMAGA_MOCK === '1'
}

const DEFAULT_LIMIT = 25
const MAX_LIMIT = 100

function sendJSON(res: MiddlewareRes, status: number, body: unknown): void {
	res.statusCode = status
	res.setHeader('Content-Type', 'application/json; charset=utf-8')
	res.end(JSON.stringify(body))
}

function sendError(res: MiddlewareRes, status: number, error: string): void {
	sendJSON(res, status, { error })
}

async function readJSON<T>(req: MiddlewareReq): Promise<T> {
	const decoder = new TextDecoder()
	let raw = ''
	for await (const chunk of req) {
		raw +=
			typeof chunk === 'string'
				? chunk
				: decoder.decode(chunk, { stream: true })
	}
	raw += decoder.decode()
	raw = raw.trim()
	return (raw ? JSON.parse(raw) : {}) as T
}

interface PageResult<T> {
	items: T[]
	total: number
	limit: number
	offset: number
}

function parsePagination(
	params: URLSearchParams,
	allowAll = false
):
	| { ok: true; limit: number; offset: number; all: boolean }
	| { ok: false; error: string } {
	if (allowAll && params.get('all') === 'true') {
		return { ok: true, limit: 1000, offset: 0, all: true }
	}
	let limit = DEFAULT_LIMIT
	let offset = 0
	const rawLimit = params.get('limit')
	if (rawLimit !== null && rawLimit !== '') {
		if (!/^-?\d+$/.test(rawLimit)) {
			return { ok: false, error: 'limit must be an integer' }
		}
		limit = Number(rawLimit)
		if (limit < 1) {
			return { ok: false, error: 'limit must be at least 1' }
		}
		if (limit > MAX_LIMIT) {
			limit = MAX_LIMIT
		}
	}
	const rawOffset = params.get('offset')
	if (rawOffset !== null && rawOffset !== '') {
		if (!/^-?\d+$/.test(rawOffset)) {
			return { ok: false, error: 'offset must be an integer' }
		}
		offset = Number(rawOffset)
		if (offset < 0) {
			return { ok: false, error: 'offset must be 0 or greater' }
		}
	}
	return { ok: true, limit, offset, all: false }
}

function paginate<T>(list: T[], limit: number, offset: number): PageResult<T> {
	return {
		items: list.slice(offset, offset + limit),
		total: list.length,
		limit,
		offset
	}
}

function isValidScenario(value: string | null): value is MockScenario {
	return value !== null && MOCK_SCENARIOS.includes(value as MockScenario)
}

function projectEnvViews(
	state: MockState,
	projectId: string
): ProjectEnvVarView[] {
	const rec = state.project_env[projectId]
	if (!rec) return []
	const projectApps = state.apps.filter(
		(a) => a.summary.project_id === projectId
	)
	const sharedWith = projectApps.map((a) => a.summary.name)
	return rec.vars.map((v) => ({
		key: v.key,
		runtime: v.runtime,
		build_time: v.build_time,
		shared_with: sharedWith,
		overridden_by: projectApps
			.filter((a) => a.env.some((e) => e.key === v.key))
			.map((a) => a.summary.name),
		updated_at: v.updated_at
	}))
}

function notificationSettingsPublic(
	state: MockState
): NotificationSettingsResponse {
	const s = state.notification_settings
	return {
		smtp: { ...s.smtp },
		has_webhook: s.has_webhook,
		webhook_host: s.webhook_host,
		events: structuredClone(s.events),
		updated_at: s.updated_at
	}
}

function streamMockSSE(res: MiddlewareRes, lines: string[]): void {
	res.statusCode = 200
	res.setHeader('Content-Type', 'text/event-stream; charset=utf-8')
	res.setHeader('Cache-Control', 'no-cache')
	res.setHeader('Connection', 'keep-alive')
	for (const line of lines) {
		res.write(`data: ${JSON.stringify({ line })}\n\n`)
	}
	res.write('event: done\ndata: {}\n\n')
	res.end()
}

export function mockApiPlugin(): Plugin {
	const enabled = isMockEnabled()
	let state: MockState = createMockState('normal')

	function switchScenario(next: MockScenario): void {
		state = createMockState(next)
	}

	return {
		name: 'dermaga-mock-api',
		apply: 'serve',
		configureServer(server) {
			if (!enabled) return

			console.log(
				`[dermaga mock] active (scenario: ${state.scenario}). Switch via POST /__mock/scenario or ?__scenario=<name>.`
			)

			server.middlewares.use(async (rawReq, rawRes, next) => {
				const req = rawReq as unknown as MiddlewareReq
				const res = rawRes as unknown as MiddlewareRes
				const rawUrl = req.url ?? '/'
				const url = new URL(rawUrl, 'http://localhost')
				const path = url.pathname
				const method = (req.method ?? 'GET').toUpperCase()

				// Optional query param or header switch for convenient browser review.
				const qScenario = url.searchParams.get('__scenario')
				if (isValidScenario(qScenario) && qScenario !== state.scenario) {
					switchScenario(qScenario)
				}
				const hScenario = req.headers['x-mock-scenario']
				if (
					typeof hScenario === 'string' &&
					isValidScenario(hScenario) &&
					hScenario !== state.scenario
				) {
					switchScenario(hScenario)
				}

				if (path === '/__mock/scenario') {
					if (method === 'GET') {
						return sendJSON(res, 200, {
							scenario: state.scenario,
							scenarios: MOCK_SCENARIOS
						})
					}
					if (method === 'POST') {
						const body = await readJSON<{ scenario?: string }>(req)
						if (!isValidScenario(body.scenario ?? null)) {
							return sendError(
								res,
								400,
								`unknown scenario; expected one of: ${MOCK_SCENARIOS.join(', ')}`
							)
						}
						switchScenario(body.scenario as MockScenario)
						return sendJSON(res, 200, {
							scenario: state.scenario,
							scenarios: MOCK_SCENARIOS
						})
					}
				}

				if (path === '/__mock/reset' && method === 'POST') {
					switchScenario(state.scenario)
					return sendJSON(res, 200, { scenario: state.scenario })
				}

				if (!path.startsWith('/api/')) {
					return next()
				}

				// Simulate slow responses when requested.
				if (state.scenario === 'slow') {
					await new Promise((r) => setTimeout(r, 900))
				}

				// Simulate API errors (keep session and health reachable so UI can render error states).
				if (
					state.scenario === 'api-error' &&
					path !== '/api/auth/session' &&
					path !== '/api/auth/login' &&
					path !== '/api/health'
				) {
					return sendError(
						res,
						500,
						'Mock API error scenario: simulated daemon failure.'
					)
				}

				// Health & Auth
				if (path === '/api/health' && method === 'GET') {
					return sendJSON(res, 200, { ok: true, version: '0.18.0-mock' })
				}
				if (path === '/api/auth/session' && method === 'GET') {
					return sendJSON(res, 200, {
						authenticated: state.authenticated,
						totp_enabled: state.totp_enabled,
						expires_at: state.session.expires_at
					})
				}
				if (path === '/api/auth/login' && method === 'POST') {
					const body = await readJSON<{
						password?: string
						totp_code?: string
					}>(req)
					if (!body.password) return sendError(res, 400, 'password is required')
					state.authenticated = true
					state.session.authenticated = true
					state.addAudit('login', 'Signed in to panel (mock)')
					return sendJSON(res, 200, {
						authenticated: true,
						totp_enabled: state.totp_enabled,
						expires_at: state.session.expires_at
					})
				}
				if (path === '/api/auth/logout' && method === 'POST') {
					state.authenticated = false
					state.session.authenticated = false
					return sendJSON(res, 200, { ok: true })
				}
				if (path === '/api/auth/sessions' && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.sessions, page.limit, page.offset)
					return sendJSON(res, 200, {
						sessions: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				const sessDelete = path.match(/^\/api\/auth\/sessions\/([^/]+)$/)
				if (sessDelete && method === 'DELETE') {
					state.sessions = state.sessions.filter((s) => s.id !== sessDelete[1])
					return sendJSON(res, 200, { ok: true })
				}
				if (path === '/api/auth/sessions/revoke-others' && method === 'POST') {
					state.sessions = state.sessions.filter((s) => s.current)
					return sendJSON(res, 200, { ok: true })
				}

				// Projects & Project Variables
				if (path === '/api/projects' && method === 'GET') {
					const page = parsePagination(url.searchParams, true)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.projects, page.limit, page.offset)
					return sendJSON(res, 200, {
						projects: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				if (path === '/api/projects' && method === 'POST') {
					const body = await readJSON<{ name?: string; description?: string }>(
						req
					)
					const name = (body.name ?? '').trim()
					if (!name) return sendError(res, 400, 'project name is required')
					if (state.projects.some((p) => p.name === name)) {
						return sendError(res, 409, `project "${name}" already exists`)
					}
					const now = new Date().toISOString()
					const created = {
						id: state.nextId('prj'),
						name,
						description: body.description ?? '',
						is_default: false,
						app_count: 0,
						database_count: 0,
						running_count: 0,
						created_at: now,
						updated_at: now
					}
					state.projects.unshift(created)
					state.project_env[created.id] = { version: 1, vars: [] }
					state.addAudit('project_create', `Created project ${name}`)
					return sendJSON(res, 201, created)
				}
				const prjEnvCopy = path.match(/^\/api\/projects\/([^/]+)\/env\/copy$/)
				if (prjEnvCopy && method === 'POST') {
					const body = await readJSON<{
						key?: string
						scope?: 'runtime' | 'build_time'
					}>(req)
					const rec = state.project_env[prjEnvCopy[1]]
					const found = rec?.vars.find((v) => v.key === body.key)
					if (!found) return sendError(res, 404, 'variable not found')
					const scope = body.scope === 'build_time' ? 'build_time' : 'runtime'
					state.addAudit(
						'secret_copy',
						`Copied project variable ${found.key} (${scope})`
					)
					return sendJSON(res, 200, {
						key: found.key,
						scope,
						value: found.value
					})
				}
				const prjEnvDel = path.match(/^\/api\/projects\/([^/]+)\/env\/([^/]+)$/)
				if (prjEnvDel && method === 'DELETE') {
					const [_, prjId, key] = prjEnvDel
					const rec = state.project_env[prjId]
					if (!rec) return sendError(res, 404, 'project not found')
					const qVer = url.searchParams.get('version')
					if (qVer !== null && Number(qVer) !== rec.version) {
						return sendError(
							res,
							409,
							'project variables changed; reload and try again'
						)
					}
					rec.vars = rec.vars.filter((v) => v.key !== key)
					rec.version++
					const affected = state.apps
						.filter((a) => a.summary.project_id === prjId)
						.map((a) => ({ id: a.summary.id, name: a.summary.name }))
					state.addAudit('env_change', `Deleted project variable ${key}`)
					return sendJSON(res, 200, {
						version: rec.version,
						variables: projectEnvViews(state, prjId),
						affected_apps: affected
					})
				}
				const prjEnv = path.match(/^\/api\/projects\/([^/]+)\/env$/)
				if (prjEnv) {
					const prjId = prjEnv[1]
					const prj = state.projects.find((p) => p.id === prjId)
					if (!prj) return sendError(res, 404, 'project not found')
					if (!state.project_env[prjId])
						state.project_env[prjId] = { version: 1, vars: [] }
					const rec = state.project_env[prjId]
					const affected = state.apps
						.filter((a) => a.summary.project_id === prjId)
						.map((a) => ({ id: a.summary.id, name: a.summary.name }))
					if (method === 'GET') {
						return sendJSON(res, 200, {
							version: rec.version,
							variables: projectEnvViews(state, prjId),
							affected_apps: affected
						})
					}
					if (method === 'PUT') {
						const body = await readJSON<UpdateProjectEnvRequest>(req)
						if (body.version !== rec.version) {
							return sendError(
								res,
								409,
								'project variables changed; reload and try again'
							)
						}
						const now = new Date().toISOString()
						const existing = new Map(rec.vars.map((v) => [v.key, v]))
						if (body.mode === 'replace') {
							rec.vars = (body.variables ?? []).map((input) => {
								const prev = existing.get(input.key)
								return {
									key: input.key,
									value:
										input.keep_value && prev ? prev.value : (input.value ?? ''),
									runtime: input.runtime,
									build_time: input.build_time,
									source: 'project',
									source_name: prj.name,
									updated_at: now
								}
							})
						} else {
							for (const input of body.variables ?? []) {
								const prev = existing.get(input.key)
								existing.set(input.key, {
									key: input.key,
									value:
										input.keep_value && prev ? prev.value : (input.value ?? ''),
									runtime: input.runtime,
									build_time: input.build_time,
									source: 'project',
									source_name: prj.name,
									updated_at: now
								})
							}
							rec.vars = Array.from(existing.values())
						}
						rec.version++
						state.addAudit(
							'env_change',
							`Updated project variables on ${prj.name}`
						)
						return sendJSON(res, 200, {
							version: rec.version,
							variables: projectEnvViews(state, prjId),
							affected_apps: affected
						})
					}
				}
				const prjMatch = path.match(/^\/api\/projects\/([^/]+)$/)
				if (prjMatch) {
					const prjId = prjMatch[1]
					const prj = state.projects.find((p) => p.id === prjId)
					if (!prj) return sendError(res, 404, 'project not found')
					if (method === 'GET') {
						return sendJSON(res, 200, {
							project: prj,
							apps: state.apps
								.filter((a) => a.summary.project_id === prjId)
								.map((a) => a.summary),
							databases: state.databases
								.filter((d) => d.summary.project_id === prjId)
								.map((d) => d.summary)
						})
					}
					if (method === 'PATCH') {
						const body = await readJSON<{
							name?: string
							description?: string
						}>(req)
						if (body.name) prj.name = body.name.trim()
						if (typeof body.description === 'string')
							prj.description = body.description
						prj.updated_at = new Date().toISOString()
						state.addAudit('project_update', `Updated project ${prj.name}`)
						return sendJSON(res, 200, prj)
					}
					if (method === 'DELETE') {
						if (prj.is_default)
							return sendError(res, 400, 'default project cannot be deleted')
						const hasServices =
							state.apps.some((a) => a.summary.project_id === prjId) ||
							state.databases.some((d) => d.summary.project_id === prjId)
						if (hasServices)
							return sendError(res, 409, 'delete all apps and databases first')
						state.projects = state.projects.filter((p) => p.id !== prjId)
						state.addAudit('project_delete', `Deleted project ${prj.name}`)
						return sendJSON(res, 200, { ok: true })
					}
				}

				// Apps & App variables
				if (path === '/api/apps' && method === 'GET') {
					return sendJSON(res, 200, { apps: state.apps.map((a) => a.summary) })
				}
				const appEnvCopy = path.match(/^\/api\/apps\/([^/]+)\/env\/copy$/)
				if (appEnvCopy && method === 'POST') {
					const app = state.apps.find((a) => a.summary.id === appEnvCopy[1])
					if (!app) return sendError(res, 404, 'app not found')
					const body = await readJSON<{
						key?: string
						scope?: 'runtime' | 'build_time'
					}>(req)
					const scope = body.scope === 'build_time' ? 'build_time' : 'runtime'
					const own = app.env.find((v) => v.key === body.key)
					const proj = state.project_env[app.summary.project_id]?.vars.find(
						(v) => v.key === body.key
					)
					const found = own ?? proj
					if (!found) return sendError(res, 404, 'variable not found')
					state.addAudit(
						'secret_copy',
						`Copied variable ${found.key} (${scope}) on ${app.summary.name}`,
						app.summary.id
					)
					return sendJSON(res, 200, {
						key: found.key,
						scope,
						value: found.value
					})
				}
				const appEnvExample = path.match(/^\/api\/apps\/([^/]+)\/env-example$/)
				if (appEnvExample && method === 'GET') {
					const app = state.apps.find((a) => a.summary.id === appEnvExample[1])
					if (!app) return sendError(res, 404, 'app not found')
					const entries = state.env_examples[app.summary.id]
					return sendJSON(res, 200, {
						found: Boolean(entries),
						path: '.env.example',
						branch: app.summary.branch || 'main',
						entries: entries ?? []
					})
				}
				const appEnvPut = path.match(/^\/api\/apps\/([^/]+)\/env$/)
				if (appEnvPut && method === 'PUT') {
					const app = state.apps.find((a) => a.summary.id === appEnvPut[1])
					if (!app) return sendError(res, 404, 'app not found')
					const body = await readJSON<{
						version?: number
						mode?: 'replace' | 'merge'
						variables?: Array<{
							key: string
							value?: string
							keep_value?: boolean
							runtime: boolean
							build_time: boolean
						}>
					}>(req)
					if (
						typeof body.version === 'number' &&
						body.version !== app.env_version
					) {
						return sendError(
							res,
							409,
							'variables changed; reload and try again'
						)
					}
					const now = new Date().toISOString()
					const existing = new Map(app.env.map((v) => [v.key, v]))
					const mode = body.mode ?? 'replace'
					if (mode === 'replace') {
						app.env = (body.variables ?? []).map((input) => {
							const prev = existing.get(input.key)
							return {
								key: input.key,
								value:
									input.keep_value && prev ? prev.value : (input.value ?? ''),
								runtime: input.runtime,
								build_time: input.build_time,
								source: 'app',
								updated_at: now
							}
						})
					} else {
						for (const input of body.variables ?? []) {
							const prev = existing.get(input.key)
							existing.set(input.key, {
								key: input.key,
								value:
									input.keep_value && prev ? prev.value : (input.value ?? ''),
								runtime: input.runtime,
								build_time: input.build_time,
								source: 'app',
								updated_at: now
							})
						}
						app.env = Array.from(existing.values())
					}
					app.env_version++
					state.addAudit(
						'env_change',
						`Updated variables on ${app.summary.name}`,
						app.summary.id
					)
					return sendJSON(res, 200, {
						version: app.env_version,
						env: buildAppEnvMetadata(state, app)
					})
				}
				const appDeps = path.match(/^\/api\/apps\/([^/]+)\/deployments$/)
				if (appDeps && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const list = state.deployments.filter((d) => d.app_id === appDeps[1])
					const p = paginate(list, page.limit, page.offset)
					return sendJSON(res, 200, {
						deployments: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				const appDomains = path.match(/^\/api\/apps\/([^/]+)\/domains$/)
				if (appDomains && method === 'GET') {
					const app = state.apps.find((a) => a.summary.id === appDomains[1])
					if (!app) return sendError(res, 404, 'app not found')
					return sendJSON(res, 200, {
						domains: state.domains.filter((d) => d.app_id === app.summary.id),
						path_prefix: '',
						strip_prefix: false,
						server_ip: state.server_ip,
						panel_domain: state.panel_domain,
						live: Boolean(app.active_release_id)
					})
				}
				const appLogs = path.match(/^\/api\/apps\/([^/]+)\/logs\/stream$/)
				if (appLogs && method === 'GET') {
					return streamMockSSE(res, [
						'[mock] starting container',
						'[mock] listening on port 3333',
						'[mock] GET /health 200 1.2ms'
					])
				}
				const appMatch = path.match(/^\/api\/apps\/([^/]+)$/)
				if (appMatch) {
					const app = state.apps.find((a) => a.summary.id === appMatch[1])
					if (!app) return sendError(res, 404, 'app not found')
					if (method === 'GET') {
						return sendJSON(res, 200, {
							...app.summary,
							containerfile_path: app.containerfile_path,
							build_context: app.build_context,
							health_path: app.health_path,
							health_cmd: app.health_cmd,
							health_timeout_sec: app.health_timeout_sec,
							health_consecutive: app.health_consecutive,
							memory_limit: app.memory_limit,
							cpu_limit: app.cpu_limit,
							pids_limit: app.pids_limit,
							read_only_root: app.read_only_root,
							add_capabilities: app.add_capabilities,
							auto_deploy: app.auto_deploy,
							watch_paths: app.watch_paths,
							command: app.command,
							release_command: app.release_command,
							internal_address: app.internal_address,
							active_release_id: app.active_release_id,
							env_version: app.env_version,
							env: buildAppEnvMetadata(state, app),
							deployments: state.deployments.filter(
								(d) => d.app_id === app.summary.id
							),
							updated_at: app.updated_at
						})
					}
					if (method === 'DELETE') {
						state.apps = state.apps.filter(
							(a) => a.summary.id !== app.summary.id
						)
						state.addAudit('app_delete', `Deleted app ${app.summary.name}`)
						return sendJSON(res, 200, { ok: true })
					}
				}

				// Global Deployments & Domains (new)
				if (path === '/api/deployments' && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.deployments, page.limit, page.offset)
					return sendJSON(res, 200, {
						deployments: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				const depLogs = path.match(
					/^\/api\/deployments\/([^/]+)\/logs\/stream$/
				)
				if (depLogs && method === 'GET') {
					const dep = state.deployments.find((d) => d.id === depLogs[1])
					const lines = (
						dep?.build_logs ?? '[mock] build started\n[mock] build finished'
					).split('\n')
					return streamMockSSE(res, lines)
				}
				const depMatch = path.match(/^\/api\/deployments\/([^/]+)$/)
				if (depMatch && method === 'GET') {
					const dep = state.deployments.find((d) => d.id === depMatch[1])
					if (!dep) return sendError(res, 404, 'deployment not found')
					return sendJSON(res, 200, dep)
				}
				if (path === '/api/domains' && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.domains, page.limit, page.offset)
					return sendJSON(res, 200, {
						domains: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset,
						server_ip: state.server_ip,
						panel_domain: state.panel_domain
					})
				}

				// Databases & Backups
				if (path === '/api/databases' && method === 'GET') {
					return sendJSON(res, 200, {
						databases: state.databases.map((d) => d.summary)
					})
				}
				const dbCopy = path.match(/^\/api\/databases\/([^/]+)\/copy$/)
				if (dbCopy && method === 'POST') {
					const db = state.databases.find((d) => d.summary.id === dbCopy[1])
					if (!db) return sendError(res, 404, 'database not found')
					const body = await readJSON<{ field?: 'password' | 'url' }>(req)
					const field = body.field === 'url' ? 'url' : 'password'
					const value =
						field === 'url'
							? `postgres://${db.username}:${db.password}@${db.summary.name}:5432/${db.database_name}`
							: db.password
					state.addAudit(
						'secret_copy',
						`Copied database ${field} on ${db.summary.name}`
					)
					return sendJSON(res, 200, { field, value })
				}
				const dbEnvCopy = path.match(/^\/api\/databases\/([^/]+)\/env\/copy$/)
				if (dbEnvCopy && method === 'POST') {
					const db = state.databases.find((d) => d.summary.id === dbEnvCopy[1])
					if (!db) return sendError(res, 404, 'database not found')
					const body = await readJSON<{ key?: string }>(req)
					const found = db.env.find((v) => v.key === body.key)
					if (!found) return sendError(res, 404, 'variable not found')
					state.addAudit(
						'secret_copy',
						`Copied database variable ${found.key} on ${db.summary.name}`
					)
					return sendJSON(res, 200, { key: found.key, value: found.value })
				}
				const dbBackups = path.match(/^\/api\/databases\/([^/]+)\/backups$/)
				if (dbBackups && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const runs = state.backup_runs[dbBackups[1]] ?? []
					const p = paginate(runs, page.limit, page.offset)
					return sendJSON(res, 200, {
						schedule: {
							database_id: dbBackups[1],
							enabled: true,
							schedule: 'daily',
							time_of_day: '02:30',
							local_keep_days: 7,
							destination_ids: ['bdest_s3']
						},
						destinations: state.backup_destinations,
						runs: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset,
						local_backups_bytes: 18_420_000
					})
				}
				const dbLogs = path.match(/^\/api\/databases\/([^/]+)\/logs\/stream$/)
				if (dbLogs && method === 'GET') {
					return streamMockSSE(res, [
						'[mock] database system is ready to accept connections',
						'[mock] checkpoint complete'
					])
				}
				const dbMatch = path.match(/^\/api\/databases\/([^/]+)$/)
				if (dbMatch && method === 'GET') {
					const db = state.databases.find((d) => d.summary.id === dbMatch[1])
					if (!db) return sendError(res, 404, 'database not found')
					return sendJSON(res, 200, {
						...db.summary,
						username: db.username,
						database_name: db.database_name,
						memory_limit: db.memory_limit,
						cpu_limit: db.cpu_limit,
						pids_limit: db.pids_limit,
						env: db.env.map((e) => ({ key: e.key })),
						linked_apps: state.apps
							.filter((a) => a.linked_database_ids.includes(db.summary.id))
							.map((a) => ({ id: a.summary.id, name: a.summary.name })),
						updated_at: db.updated_at
					})
				}

				// Volumes, Jobs, Uploads
				if (path === '/api/volumes' && method === 'GET') {
					const page = parsePagination(url.searchParams, true)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.volumes, page.limit, page.offset)
					return sendJSON(res, 200, {
						volumes: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				if (path === '/api/uploads' && method === 'GET') {
					return sendJSON(res, 200, { upload: null })
				}
				const jobRuns = path.match(/^\/api\/jobs\/([^/]+)\/runs$/)
				if (jobRuns && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const runs = state.job_runs[jobRuns[1]] ?? []
					const p = paginate(runs, page.limit, page.offset)
					return sendJSON(res, 200, {
						runs: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				const appJobs = path.match(/^\/api\/apps\/([^/]+)\/jobs$/)
				if (appJobs && method === 'GET') {
					return sendJSON(res, 200, {
						jobs: state.jobs.filter((j) => j.app_id === appJobs[1])
					})
				}

				// Notifications
				if (path === '/api/notifications' && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.notifications, page.limit, page.offset)
					const unread = state.notifications.filter((n) => !n.read).length
					return sendJSON(res, 200, {
						unread_count: unread,
						items: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				if (path === '/api/notifications/read' && method === 'POST') {
					const body = await readJSON<{ ids?: string[] }>(req)
					const idSet =
						body.ids && body.ids.length > 0 ? new Set(body.ids) : null
					for (const n of state.notifications) {
						if (!idSet || idSet.has(n.id)) n.read = true
					}
					return sendJSON(res, 200, {
						unread_count: state.notifications.filter((n) => !n.read).length
					})
				}
				if (path === '/api/settings/notifications' && method === 'GET') {
					return sendJSON(res, 200, notificationSettingsPublic(state))
				}
				if (path === '/api/settings/notifications' && method === 'PUT') {
					const body = await readJSON<UpdateNotificationSettingsRequest>(req)
					if (body.webhook_url) {
						let parsed: URL
						try {
							parsed = new URL(body.webhook_url)
						} catch {
							return sendError(res, 400, 'webhook URL is invalid')
						}
						if (parsed.protocol !== 'https:') {
							return sendError(res, 400, 'webhook URL must use https://')
						}
						state.notification_settings.webhook_url = body.webhook_url
						state.notification_settings.webhook_host = parsed.host
						state.notification_settings.has_webhook = true
					} else if (body.clear_webhook) {
						state.notification_settings.webhook_url = ''
						state.notification_settings.webhook_host = ''
						state.notification_settings.has_webhook = false
					}
					state.notification_settings.smtp = {
						host: body.smtp.host,
						port: body.smtp.port,
						username: body.smtp.username,
						has_password: body.smtp.clear_password
							? false
							: Boolean(
									body.smtp.password ||
									state.notification_settings.smtp.has_password
								),
						from: body.smtp.from,
						to: body.smtp.to
					}
					if (body.smtp.password)
						state.notification_settings.smtp_password = body.smtp.password
					state.notification_settings.events = structuredClone(body.events)
					state.notification_settings.updated_at = new Date().toISOString()
					state.addAudit(
						'notifications_update',
						'Updated notification settings'
					)
					return sendJSON(res, 200, notificationSettingsPublic(state))
				}
				if (path === '/api/settings/notifications/test' && method === 'POST') {
					const body = await readJSON<{
						channel?: 'email' | 'webhook' | 'all'
					}>(req)
					const ch = body.channel ?? 'all'
					const results = []
					if (ch === 'email' || ch === 'all') {
						results.push({
							channel: 'email',
							ok: Boolean(state.notification_settings.smtp.host)
						})
					}
					if (ch === 'webhook' || ch === 'all') {
						results.push({
							channel: 'webhook',
							ok: state.notification_settings.has_webhook
						})
					}
					state.addAudit('notifications_test', `Sent test notification (${ch})`)
					return sendJSON(res, 200, { results })
				}

				// Audit Logs, Server Status, System, Health, Settings
				if (path === '/api/audit-logs' && method === 'GET') {
					const page = parsePagination(url.searchParams)
					if (!page.ok) return sendError(res, 400, page.error)
					const p = paginate(state.audit_logs, page.limit, page.offset)
					return sendJSON(res, 200, {
						logs: p.items,
						total: p.total,
						limit: p.limit,
						offset: p.offset
					})
				}
				if (path === '/api/server/status' && method === 'GET') {
					return sendJSON(res, 200, {
						cpu_percent: 12.4,
						mem_used_bytes: 780_000_000,
						mem_total_bytes: 2_048_000_000,
						mem_available_bytes: 1_268_000_000,
						swap_used_bytes: 0,
						swap_total_bytes: 1_024_000_000,
						disk_used_bytes: 16_400_000_000,
						disk_total_bytes: 40_000_000_000,
						uptime_sec: 60 * 60 * 24 * 12,
						security_updates: 0,
						reboot_required: false,
						warnings: state.notifications.filter(
							(n) => !n.read && n.severity !== 'info'
						)
					})
				}
				if (path === '/api/settings/health' && method === 'GET') {
					return sendJSON(res, 200, { checks: state.doctor_checks })
				}
				if (path === '/api/settings/github' && method === 'GET') {
					return sendJSON(res, 200, {
						connected: state.github_connected,
						app: state.github_connected
							? { name: 'dermaga-example', slug: 'dermaga-example' }
							: null,
						installations: state.github_connected
							? [
									{
										id: 1,
										account_login: 'acme',
										account_type: 'Organization',
										repository_selection: 'selected'
									}
								]
							: [],
						repositories: state.github_connected
							? [
									{
										id: 101,
										installation_id: 1,
										full_name: 'acme/shop',
										owner: 'acme',
										name: 'shop',
										private: true,
										default_branch: 'main'
									}
								]
							: []
					})
				}
				if (path === '/api/settings/panel' && method === 'GET') {
					return sendJSON(res, 200, {
						panel_domain: state.panel_domain,
						server_ip: state.server_ip
					})
				}
				if (path === '/api/settings/defaults' && method === 'GET') {
					return sendJSON(res, 200, { defaults: state.defaults })
				}
				if (path === '/api/settings/access' && method === 'GET') {
					return sendJSON(res, 200, { totp_enabled: state.totp_enabled })
				}
				if (path === '/api/backup-destinations' && method === 'GET') {
					return sendJSON(res, 200, { destinations: state.backup_destinations })
				}
				if (path === '/api/updates' && method === 'GET') {
					return sendJSON(res, 200, {
						current_version: '0.17.1',
						state: 'idle',
						available_version: '0.18.0'
					})
				}

				return sendError(
					res,
					404,
					`mock route not implemented: ${method} ${path}`
				)
			})
		}
	}
}
