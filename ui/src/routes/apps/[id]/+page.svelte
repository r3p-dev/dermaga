<script lang="ts">
	import { page } from '$app/state'
	import {
		cancelDeployment,
		deleteApp,
		getApp,
		getSession,
		restartApp,
		revealAppEnv,
		streamBuildLogs,
		streamRuntimeLogs,
		updateAppEnv,
		updateAppSettings
	} from '#lib/api.js'
	import DomainsTab from '#lib/components/DomainsTab.svelte'
	import RoutingTab from '#lib/components/RoutingTab.svelte'
	import EnvEditor from '#lib/components/EnvEditor.svelte'
	import PageHeader from '#lib/components/PageHeader.svelte'
	import RedeployDialog from '#lib/components/RedeployDialog.svelte'
	import RollbackDialog from '#lib/components/RollbackDialog.svelte'
	import StatusBadge from '#lib/components/StatusBadge.svelte'
	import SubNav, { type SubNavItem } from '#lib/components/SubNav.svelte'
	import type {
		AppDetailResponse,
		DeploymentInfo,
		EnvVarInput
	} from '#lib/types/api.js'
	import { timeAgo } from '#lib/time.js'
	import { onDestroy, onMount } from 'svelte'

	type TabId =
		| 'overview'
		| 'deployments'
		| 'logs'
		| 'environment'
		| 'domains'
		| 'routing'
		| 'settings'
		| 'danger'
	const tabs: SubNavItem[] = [
		{ id: 'overview', label: 'Overview' },
		{ id: 'deployments', label: 'Deployments' },
		{ id: 'logs', label: 'Logs' },
		{ id: 'environment', label: 'Environment' },
		{ id: 'domains', label: 'Domains' },
		{ id: 'routing', label: 'Headers & Middleware' },
		{ id: 'settings', label: 'Settings' },
		{ id: 'danger', label: 'Danger zone', danger: true }
	]

	let activeTab = $state<TabId>('overview')
	let app = $state<AppDetailResponse | null>(null)
	let loading = $state(true)
	let error = $state<string | null>(null)
	let actionMsg = $state<string | null>(null)
	let actionErr = $state<string | null>(null)

	// Deployments & build log drawer
	let selectedDep = $state<DeploymentInfo | null>(null)
	let liveBuildLogs = $state('')
	let stopBuildStream: (() => void) | null = null
	let redeployOpen = $state(false)
	let redeployMode = $state<'latest' | 'commit'>('latest')
	let rollbackTarget = $state<DeploymentInfo | null>(null)
	let restartOpen = $state(false)
	let restarting = $state(false)

	// Runtime logs
	let runtimeLines = $state(200)
	let runtimeFollow = $state(true)
	let runtimeLogText = $state('')
	let runtimeErr = $state<string | null>(null)
	let stopRuntimeStream: (() => void) | null = null

	// Environment
	let revealedValues = $state<Record<string, string>>({})
	let editingEnv = $state(false)
	let envDraft = $state<EnvVarInput[]>([])
	let savingEnv = $state(false)
	let envChangedNotice = $state(false)

	// Settings
	let sBranch = $state('')
	let sContainerfile = $state('')
	let sBuildContext = $state('.')
	let sPort = $state(8080)
	let sHealthType = $state<'http' | 'cmd' | 'none'>('http')
	let sHealthPath = $state('/health')
	let sHealthCmd = $state('')
	let sHealthTimeout = $state(30)
	let sHealthConsecutive = $state(3)
	let sMemory = $state('512m')
	let sCPUs = $state('1.0')
	let sPids = $state(128)
	let sReadOnly = $state(false)
	let sCaps = $state('')
	let sAutoDeploy = $state(true)
	let sWatchPaths = $state('')
	let savingSettings = $state(false)

	// Danger zone
	let confirmName = $state('')
	let deleting = $state(false)

	let appId = $derived(page.params.id ?? '')

	onMount(async () => {
		try {
			const sess = await getSession()
			if (sess.setup_required) {
				window.location.href = '/setup'
				return
			}
			if (!sess.authenticated) {
				window.location.href = '/login'
				return
			}
			await loadApp()
			pollTimer = setInterval(pollApp, 3000)
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load app'
		} finally {
			loading = false
		}
	})

	// Live deployment status (UI-7): a push can start a deployment at any time, so refresh the app
	// every 3 s while the tab is visible. Only `app` is replaced; the settings form keeps its edits.
	let pollTimer: ReturnType<typeof setInterval> | undefined
	let polling = false
	async function pollApp() {
		if (polling || document.visibilityState !== 'visible') return
		polling = true
		try {
			app = await getApp(appId)
		} catch {
			// the next tick tries again
		} finally {
			polling = false
		}
	}

	onDestroy(() => {
		clearInterval(pollTimer)
		stopBuildStream?.()
		stopRuntimeStream?.()
	})

	async function loadApp() {
		const res = await getApp(appId)
		app = res
		sBranch = res.branch
		sContainerfile = res.containerfile_path
		sBuildContext = res.build_context
		sPort = res.port
		sHealthType = (res.health_type as 'http' | 'cmd' | 'none') || 'http'
		sHealthPath = res.health_path || '/health'
		sHealthCmd = res.health_cmd || ''
		sHealthTimeout = res.health_timeout_sec
		sHealthConsecutive = res.health_consecutive
		sMemory = res.memory_limit
		sCPUs = res.cpu_limit
		sPids = res.pids_limit
		sReadOnly = res.read_only_root
		sCaps = (res.add_capabilities || []).join(', ')
		sAutoDeploy = res.auto_deploy
		sWatchPaths = res.watch_paths
	}

	function selectTab(id: TabId) {
		activeTab = id
		actionMsg = null
		actionErr = null
		if (id === 'logs') {
			startRuntimeLogStream()
		} else {
			stopRuntimeStream?.()
			stopRuntimeStream = null
		}
	}

	function formatDuration(start: string, end?: string): string {
		if (!start || !end) return 'running'
		const ms = new Date(end).getTime() - new Date(start).getTime()
		if (Number.isNaN(ms) || ms < 0) return '-'
		const s = Math.round(ms / 1000)
		return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`
	}

	function openBuildLog(dep: DeploymentInfo) {
		selectedDep = dep
		liveBuildLogs = dep.build_logs || ''
		stopBuildStream?.()
		const terminal = [
			'active',
			'inactive',
			'rolled_back',
			'failed',
			'cancelled',
			'superseded'
		].includes(dep.status)
		if (!terminal) {
			liveBuildLogs = ''
			stopBuildStream = streamBuildLogs(dep.id, {
				onLog: (chunk) => {
					liveBuildLogs += chunk
				},
				onStatus: (label) => {
					if (selectedDep && selectedDep.id === dep.id) {
						selectedDep = { ...selectedDep, status_label: label }
					}
				},
				onDone: async () => {
					await loadApp()
				}
			})
		}
	}

	function openRedeploy(mode: 'latest' | 'commit') {
		actionErr = null
		actionMsg = null
		redeployMode = mode
		redeployOpen = true
	}

	// A deploy or rollback started from a dialog: show its log and live status (UI-7).
	async function onReleaseStarted(dep: DeploymentInfo) {
		envChangedNotice = false
		await loadApp()
		activeTab = 'deployments'
		openBuildLog(dep)
	}

	async function handleCancelDep(depId: string) {
		actionErr = null
		try {
			await cancelDeployment(depId)
			await loadApp()
			actionMsg = 'Deployment cancelled.'
		} catch (err) {
			actionErr =
				err instanceof Error ? err.message : 'Failed to cancel deployment'
		}
	}

	async function handleRestart() {
		if (!app) return
		restarting = true
		actionErr = null
		actionMsg = null
		const res = await restartApp(app.id)
		restarting = false
		if (!res.ok) {
			actionErr = res.error || 'Failed to restart app'
			restartOpen = false
			return
		}
		restartOpen = false
		actionMsg = 'Live release restarted.'
		await loadApp()
	}

	function formatUptime(sec: number): string {
		if (sec < 60) return `${sec}s`
		const m = Math.floor(sec / 60)
		if (m < 60) return `${m}m`
		const h = Math.floor(m / 60)
		if (h < 24) return `${h}h ${m % 60}m`
		const d = Math.floor(h / 24)
		return `${d}d ${h % 24}h`
	}

	function startRuntimeLogStream() {
		if (!app) return
		stopRuntimeStream?.()
		runtimeLogText = ''
		runtimeErr = null
		stopRuntimeStream = streamRuntimeLogs(app.id, runtimeLines, runtimeFollow, {
			onLog: (line) => {
				runtimeLogText += line + '\n'
			},
			onError: (msg) => {
				runtimeErr = msg
			}
		})
	}

	async function handleReveal(key: string, scope: 'runtime' | 'build_time') {
		if (!app) return
		const id = `${key}:${scope}`
		if (revealedValues[id] !== undefined) {
			const copy = { ...revealedValues }
			delete copy[id]
			revealedValues = copy
			return
		}
		try {
			const res = await revealAppEnv(app.id, { key, scope })
			revealedValues = { ...revealedValues, [id]: res.value }
		} catch (err) {
			actionErr =
				err instanceof Error ? err.message : 'Failed to reveal variable'
		}
	}

	async function startEditEnv() {
		if (!app) return
		actionErr = null
		const rows: EnvVarInput[] = []
		for (const m of app.env) {
			const scope = m.runtime ? 'runtime' : 'build_time'
			const res = await revealAppEnv(app.id, { key: m.key, scope })
			rows.push({
				key: m.key,
				value: res.value,
				runtime: m.runtime,
				build_time: m.build_time
			})
		}
		envDraft = rows
		editingEnv = true
	}

	async function handleSaveEnv() {
		if (!app) return
		savingEnv = true
		actionErr = null
		actionMsg = null
		try {
			const cleaned = envDraft.filter((r) => r.key.trim() !== '')
			await updateAppEnv(app.id, { env: cleaned })
			editingEnv = false
			revealedValues = {}
			envChangedNotice = true
			await loadApp()
			actionMsg =
				'Environment variables saved. Changes take effect on the next deploy.'
		} catch (err) {
			actionErr =
				err instanceof Error ? err.message : 'Failed to save environment'
		} finally {
			savingEnv = false
		}
	}

	async function handleSaveSettings(e: SubmitEvent) {
		e.preventDefault()
		if (!app) return
		savingSettings = true
		actionErr = null
		actionMsg = null
		try {
			const caps = sCaps
				.split(',')
				.map((c) => c.trim())
				.filter(Boolean)
			await updateAppSettings(app.id, {
				branch: sBranch.trim(),
				containerfile_path: sContainerfile.trim(),
				build_context: sBuildContext.trim(),
				port: Number(sPort),
				health_type: sHealthType,
				health_path: sHealthPath.trim(),
				health_cmd: sHealthCmd.trim(),
				health_timeout_sec: Number(sHealthTimeout),
				health_consecutive: Number(sHealthConsecutive),
				memory_limit: sMemory.trim(),
				cpu_limit: sCPUs.trim(),
				pids_limit: Number(sPids),
				read_only_root: sReadOnly,
				add_capabilities: caps,
				auto_deploy: sAutoDeploy,
				watch_paths: sWatchPaths
			})
			await loadApp()
			actionMsg = 'Settings saved. Deploy to apply changes.'
		} catch (err) {
			actionErr = err instanceof Error ? err.message : 'Failed to save settings'
		} finally {
			savingSettings = false
		}
	}

	async function handleDelete(e: SubmitEvent) {
		e.preventDefault()
		if (!app) return
		deleting = true
		actionErr = null
		try {
			await deleteApp(app.id, { confirm_name: confirmName.trim() })
			window.location.href = '/'
		} catch (err) {
			actionErr = err instanceof Error ? err.message : 'Failed to delete app'
			deleting = false
		}
	}
</script>

<svelte:head>
	<title>{app ? app.name : 'App'} &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	{#if error}
		<div
			role="alert"
			class="rounded-lg border border-red-200 bg-red-50 p-4 text-sm text-red-800 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300"
		>
			{error}
		</div>
	{:else if loading || !app}
		<div
			class="h-48 animate-pulse rounded-xl bg-stone-100 dark:bg-stone-800/50"
		></div>
	{:else}
		<PageHeader
			title={app.name}
			subtitle="{app.repo_full_name} ({app.branch}) &bull; {app.primary_domain}"
			breadcrumbs={[{ label: 'Dashboard', href: '/' }, { label: app.name }]}
		>
			{#snippet actions()}
				{#if app && app.deployments.length > 0}
					{@const latest = app.deployments[0]}
					<StatusBadge
						label={latest.status_label}
						pulse={latest.status_label === 'queued' ||
							latest.status_label === 'building' ||
							latest.status_label === 'starting' ||
							latest.status_label === 'healthy'}
					/>
				{/if}
				{#if app?.active_release_id}
					<button
						type="button"
						onclick={() => (restartOpen = true)}
						class="w-fit rounded-lg border border-stone-300 bg-white px-3.5 py-2 text-xs font-medium text-stone-700 shadow-sm transition hover:bg-stone-50 focus:ring-2 focus:ring-brand-ring focus:outline-none dark:border-stone-700 dark:bg-stone-900 dark:text-stone-200 dark:hover:bg-stone-800"
					>
						Restart
					</button>
				{/if}
				<button
					type="button"
					onclick={() => openRedeploy('latest')}
					class="w-fit rounded-lg bg-brand-primary px-4 py-2 text-xs font-medium text-brand-btn-text shadow-sm transition-colors hover:bg-brand-hover focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50"
				>
					Deploy
				</button>
			{/snippet}
		</PageHeader>

		<div class="flex flex-col items-start gap-6 md:flex-row">
			<SubNav
				items={tabs}
				active={activeTab}
				onSelect={(id) => selectTab(id as TabId)}
				ariaLabel="App sections"
			/>

			<div class="w-full min-w-0 flex-1 space-y-4">
				{#if actionMsg}
					<div
						role="status"
						class="rounded-lg border border-emerald-200 bg-emerald-50 p-3 text-xs text-emerald-800 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-300"
					>
						{actionMsg}
					</div>
				{/if}
				{#if actionErr}
					<div
						role="alert"
						class="rounded-lg border border-red-200 bg-red-50 p-3 text-xs text-red-800 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300"
					>
						{actionErr}
					</div>
				{/if}

				{#if activeTab === 'overview'}
					{#if app.runtime?.state === 'crash_loop'}
						<div
							role="alert"
							class="space-y-2 rounded-xl border border-red-300 bg-red-50 p-4 text-xs text-red-900 dark:border-red-800 dark:bg-red-950/40 dark:text-red-200"
						>
							<div class="flex flex-wrap items-center justify-between gap-2">
								<p class="font-semibold">
									Crash loop detected: the live release is restarting
									repeatedly.
								</p>
								<button
									type="button"
									onclick={() => selectTab('logs')}
									class="font-medium underline"
								>
									View full logs
								</button>
							</div>
							{#if app.runtime.log_tail?.length}
								<pre
									class="max-h-48 overflow-auto rounded-lg bg-stone-950 p-3 font-mono text-[11px] text-stone-100">{app.runtime.log_tail.join(
										'\n'
									)}</pre>
							{/if}
						</div>
					{/if}
					<div class="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3">
						<div
							class="space-y-2 rounded-xl border border-stone-200 bg-white p-5 text-xs dark:border-stone-800 dark:bg-stone-900"
						>
							<h2 class="text-sm font-semibold">Runtime</h2>
							{#if app.runtime && app.runtime.state !== 'not_deployed'}
								<div class="flex items-center gap-2">
									<StatusBadge
										label={app.runtime.state === 'crash_loop'
											? 'Crash loop'
											: app.runtime.state}
										pulse={app.runtime.state === 'starting' ||
											app.runtime.state === 'restarting'}
									/>
									{#if app.runtime.state === 'running'}
										<span
											class="text-stone-600 tabular-nums dark:text-stone-400"
										>
											Up {formatUptime(app.runtime.uptime_sec)}
										</span>
									{/if}
								</div>
								<p class="text-stone-600 dark:text-stone-400">
									Restarts (unit): <span class="font-mono tabular-nums">
										{app.runtime.restart_count}
									</span>
								</p>
								{#if app.runtime.cpu_percent || app.runtime.memory_usage}
									<p class="text-stone-600 dark:text-stone-400">
										CPU: <span class="font-mono tabular-nums">
											{app.runtime.cpu_percent || '—'}
										</span>
										&bull; Memory:
										<span class="font-mono tabular-nums">
											{app.runtime.memory_usage || '—'}
										</span>
									</p>
								{/if}
							{:else}
								<p class="text-stone-600 dark:text-stone-400">
									Not deployed yet.
								</p>
							{/if}
						</div>
						<div
							class="space-y-2 rounded-xl border border-stone-200 bg-white p-5 text-xs dark:border-stone-800 dark:bg-stone-900"
						>
							<h2 class="text-sm font-semibold">Live Endpoint</h2>
							<p>
								Primary domain:
								<a
									href="https://{app.primary_domain}"
									target="_blank"
									rel="noopener noreferrer"
									class="font-mono text-brand-text underline"
								>
									https://{app.primary_domain}
								</a>
							</p>
							<p class="text-stone-600 dark:text-stone-400">
								Container port: <span class="font-mono">{app.port}</span>
							</p>
							<p class="text-stone-600 dark:text-stone-400">
								Health check: <span class="font-mono">
									{app.health_type}{app.health_type === 'http'
										? ` ${app.health_path}`
										: ''}
								</span>
							</p>
						</div>
						<div
							class="space-y-2 rounded-xl border border-stone-200 bg-white p-5 text-xs dark:border-stone-800 dark:bg-stone-900"
						>
							<h2 class="text-sm font-semibold">Latest Deployment</h2>
							{#if app.deployments.length === 0}
								<p class="text-stone-600 dark:text-stone-400">
									No deployments yet.
								</p>
							{:else}
								{@const latest = app.deployments[0]}
								<p>
									Release <span class="font-mono font-semibold">
										r{latest.release_number}
									</span>
									&mdash;
									<span class="font-mono font-semibold">
										{latest.status_label}
									</span>
								</p>
								<p class="truncate text-stone-600 dark:text-stone-400">
									{latest.commit_message}
								</p>
								{#if latest.error_message}
									<p class="text-red-700 dark:text-red-400">
										{latest.error_message}
									</p>
								{/if}
							{/if}
						</div>
					</div>
				{:else if activeTab === 'deployments'}
					<div class="space-y-4">
						<div class="flex items-center justify-between gap-3">
							<h2 class="text-sm font-semibold">Deployments</h2>
							<details class="relative">
								<summary
									class="cursor-pointer list-none rounded-lg bg-brand-primary px-3.5 py-1.5 text-xs font-medium text-brand-btn-text shadow-sm transition hover:bg-brand-hover focus:ring-2 focus:ring-brand-ring focus:outline-none"
								>
									Redeploy <span aria-hidden="true">▾</span>
								</summary>
								<div
									class="absolute right-0 z-10 mt-1 w-56 rounded-lg border border-stone-200 bg-white p-1 text-xs shadow-lg dark:border-stone-700 dark:bg-stone-900"
								>
									<button
										type="button"
										onclick={(e) => {
											e.currentTarget
												.closest('details')
												?.removeAttribute('open')
											openRedeploy('latest')
										}}
										class="block w-full rounded-md px-3 py-2 text-left hover:bg-stone-100 focus:bg-stone-100 focus:outline-none dark:hover:bg-stone-800 dark:focus:bg-stone-800"
									>
										Latest commit on <span class="font-mono">{app.branch}</span>
									</button>
									<button
										type="button"
										onclick={(e) => {
											e.currentTarget
												.closest('details')
												?.removeAttribute('open')
											openRedeploy('commit')
										}}
										class="block w-full rounded-md px-3 py-2 text-left hover:bg-stone-100 focus:bg-stone-100 focus:outline-none dark:hover:bg-stone-800 dark:focus:bg-stone-800"
									>
										A specific commit...
									</button>
								</div>
							</details>
						</div>
						{#if app.deployments.length === 0}
							<p class="text-xs text-stone-600 dark:text-stone-400">
								No deployments recorded yet.
							</p>
						{:else}
							<div class="space-y-2.5">
								{#each app.deployments as dep}
									<div
										class="flex flex-col justify-between gap-3 rounded-lg border border-stone-200 bg-white p-4 text-xs sm:flex-row sm:items-center dark:border-stone-800 dark:bg-stone-900"
									>
										<div class="min-w-0 space-y-1">
											<div class="flex flex-wrap items-center gap-2">
												<span class="font-mono font-semibold tabular-nums">
													r{dep.release_number}
												</span>
												<StatusBadge label={dep.status_label} />
												<span class="text-stone-500 dark:text-stone-400">
													{dep.trigger}
												</span>
												<span class="text-stone-500 dark:text-stone-400">
													{formatDuration(dep.started_at, dep.finished_at)}
												</span>
												<span class="text-stone-500 dark:text-stone-400">
													{timeAgo(dep.started_at)}
												</span>
											</div>
											<p
												class="truncate font-mono text-stone-600 dark:text-stone-400"
											>
												{dep.commit_hash ? dep.commit_hash.slice(0, 7) : 'HEAD'} &mdash;
												{dep.commit_message}
											</p>
											{#if dep.error_message}
												<p class="text-red-700 dark:text-red-400">
													{dep.error_message}
												</p>
											{/if}
										</div>
										<div class="flex shrink-0 items-center gap-2">
											{#if ['queued', 'building', 'starting', 'healthy'].includes(dep.status_label)}
												<button
													type="button"
													onclick={() => handleCancelDep(dep.id)}
													class="rounded-md border border-red-300 px-3 py-1.5 text-red-700 transition hover:bg-red-50 dark:border-red-800 dark:text-red-300 dark:hover:bg-red-950/40"
												>
													Cancel
												</button>
											{/if}
											{#if dep.rollback_eligible}
												<button
													type="button"
													onclick={() => (rollbackTarget = dep)}
													class="rounded-md border border-stone-300 px-3 py-1.5 transition hover:bg-stone-100 dark:border-stone-700 dark:hover:bg-stone-800"
												>
													Roll back
												</button>
											{/if}
											<button
												type="button"
												onclick={() => openBuildLog(dep)}
												class="rounded-md border border-stone-300 px-3 py-1.5 transition hover:bg-stone-100 dark:border-stone-700 dark:hover:bg-stone-800"
											>
												View log
											</button>
										</div>
									</div>
								{/each}
							</div>
						{/if}

						{#if selectedDep}
							<div class="space-y-2 pt-2">
								<div class="flex items-center justify-between text-xs">
									<span class="font-semibold">
										Build log &mdash; r{selectedDep.release_number} ({selectedDep.status_label})
									</span>
									<button
										type="button"
										onclick={() => {
											selectedDep = null
											stopBuildStream?.()
										}}
										class="text-stone-500 hover:underline"
									>
										Close
									</button>
								</div>
								<pre
									class="max-h-96 overflow-x-auto rounded-lg bg-stone-950 p-4 font-mono text-xs whitespace-pre-wrap text-stone-100">{liveBuildLogs ||
										'No build log output.'}</pre>
							</div>
						{/if}
					</div>
				{:else if activeTab === 'logs'}
					<div class="space-y-3">
						<div
							class="flex flex-wrap items-center justify-between gap-3 text-xs"
						>
							<div class="flex items-center gap-3">
								<label class="inline-flex items-center gap-1.5">
									<span>Lines:</span>
									<select
										bind:value={runtimeLines}
										onchange={startRuntimeLogStream}
										class="rounded border border-stone-300 bg-white px-2 py-1 dark:border-stone-700 dark:bg-stone-950"
									>
										<option value={100}>100</option>
										<option value={200}>200</option>
										<option value={500}>500</option>
									</select>
								</label>
								<label class="inline-flex cursor-pointer items-center gap-1.5">
									<input
										type="checkbox"
										bind:checked={runtimeFollow}
										onchange={startRuntimeLogStream}
									/>
									<span>Follow live</span>
								</label>
							</div>
							<button
								type="button"
								onclick={startRuntimeLogStream}
								class="rounded-md border border-stone-300 px-3 py-1.5 transition hover:bg-stone-100 dark:border-stone-700 dark:hover:bg-stone-800"
							>
								Reconnect
							</button>
						</div>
						{#if runtimeErr}
							<div
								role="alert"
								class="rounded-md border border-amber-200 bg-amber-50 p-3 text-xs text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200"
							>
								{runtimeErr}
							</div>
						{/if}
						<pre
							class="max-h-112 overflow-x-auto rounded-lg bg-stone-950 p-4 font-mono text-xs whitespace-pre-wrap text-stone-100">{runtimeLogText ||
								'Waiting for runtime logs...'}</pre>
					</div>
				{:else if activeTab === 'environment'}
					<div
						class="space-y-4 rounded-xl border border-stone-200 bg-white p-5 dark:border-stone-800 dark:bg-stone-900"
					>
						<div class="flex flex-wrap items-center justify-between gap-2">
							<div>
								<h2 class="text-sm font-semibold">Environment Variables</h2>
								<p class="text-xs text-stone-600 dark:text-stone-400">
									Values are encrypted at rest and hidden by default. Reveals
									are recorded in the audit log.
								</p>
							</div>
							{#if !editingEnv}
								<button
									type="button"
									onclick={startEditEnv}
									class="rounded-md border border-stone-300 px-3 py-1.5 text-xs font-medium transition hover:bg-stone-100 dark:border-stone-700 dark:hover:bg-stone-800"
								>
									Edit variables
								</button>
							{/if}
						</div>

						{#if envChangedNotice}
							<div
								role="status"
								class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-200 bg-amber-50 p-3 text-xs text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200"
							>
								<span>
									Environment updated. Changes take effect on the next deploy.
								</span>
								<button
									type="button"
									onclick={() => openRedeploy('latest')}
									class="rounded bg-brand-primary px-3 py-1 font-medium text-brand-btn-text hover:bg-brand-hover"
								>
									Redeploy now
								</button>
							</div>
						{/if}

						{#if editingEnv}
							<EnvEditor bind:items={envDraft} disabled={savingEnv} />
							<div class="flex justify-end gap-2 pt-2">
								<button
									type="button"
									onclick={() => (editingEnv = false)}
									class="rounded-md border border-stone-300 px-3 py-1.5 text-xs dark:border-stone-700"
								>
									Cancel
								</button>
								<button
									type="button"
									onclick={handleSaveEnv}
									disabled={savingEnv}
									class="rounded-md bg-brand-primary px-4 py-1.5 text-xs font-medium text-brand-btn-text hover:bg-brand-hover disabled:opacity-50"
								>
									{savingEnv ? 'Saving...' : 'Save environment'}
								</button>
							</div>
						{:else if app.env.length === 0}
							<p class="text-xs text-stone-600 dark:text-stone-400">
								No environment variables configured.
							</p>
						{:else}
							<div class="space-y-2">
								{#each app.env as item}
									{@const scope = item.runtime ? 'runtime' : 'build_time'}
									{@const revKey = `${item.key}:${scope}`}
									<div
										class="flex flex-col justify-between gap-2 rounded-lg border border-stone-200 p-3 text-xs sm:flex-row sm:items-center dark:border-stone-800"
									>
										<div class="min-w-0 space-y-1">
											<div class="flex flex-wrap items-center gap-2">
												<span class="font-mono font-semibold">{item.key}</span>
												{#if item.runtime}
													<span
														class="rounded bg-stone-100 px-1.5 py-0.5 text-[10px] dark:bg-stone-800"
													>
														Runtime
													</span>
												{/if}
												{#if item.build_time}
													<span
														class="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] text-amber-800 dark:bg-amber-900/50 dark:text-amber-300"
													>
														Build time (--build-arg)
													</span>
												{/if}
											</div>
											<p
												class="font-mono break-all text-stone-600 dark:text-stone-400"
											>
												{revealedValues[revKey] !== undefined
													? revealedValues[revKey]
													: '••••••••••••'}
											</p>
										</div>
										<button
											type="button"
											onclick={() => handleReveal(item.key, scope)}
											class="w-fit shrink-0 rounded-md border border-stone-300 px-3 py-1.5 hover:bg-stone-100 dark:border-stone-700 dark:hover:bg-stone-800"
										>
											{revealedValues[revKey] !== undefined ? 'Hide' : 'Reveal'}
										</button>
									</div>
								{/each}
							</div>
						{/if}
					</div>
				{:else if activeTab === 'domains'}
					<DomainsTab appId={app.id} />
				{:else if activeTab === 'routing'}
					<RoutingTab appId={app.id} />
				{:else if activeTab === 'settings'}
					<form onsubmit={handleSaveSettings} class="space-y-5">
						<div
							class="space-y-4 rounded-xl border border-stone-200 bg-white p-5 text-xs dark:border-stone-800 dark:bg-stone-900"
						>
							<h2 class="text-sm font-semibold">Health Check</h2>
							<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
								<div>
									<label for="set-htype" class="mb-1 block font-medium">
										Type
									</label>
									<select
										id="set-htype"
										bind:value={sHealthType}
										class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 dark:border-stone-700 dark:bg-stone-950"
									>
										<option value="http">HTTP path</option>
										<option value="cmd">Container command</option>
										<option value="none">None</option>
									</select>
								</div>
								<div>
									<label for="set-port" class="mb-1 block font-medium">
										Container Port
									</label>
									<input
										id="set-port"
										type="number"
										min="1"
										max="65535"
										bind:value={sPort}
										class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
									/>
								</div>
								{#if sHealthType === 'http'}
									<div>
										<label for="set-hpath" class="mb-1 block font-medium">
											HTTP Path
										</label>
										<input
											id="set-hpath"
											type="text"
											bind:value={sHealthPath}
											class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
										/>
									</div>
								{:else if sHealthType === 'cmd'}
									<div>
										<label for="set-hcmd" class="mb-1 block font-medium">
											Command
										</label>
										<input
											id="set-hcmd"
											type="text"
											bind:value={sHealthCmd}
											class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
										/>
									</div>
								{/if}
								<div>
									<label for="set-htimeout" class="mb-1 block font-medium">
										Start Timeout (s)
									</label>
									<input
										id="set-htimeout"
										type="number"
										min="1"
										bind:value={sHealthTimeout}
										class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
									/>
								</div>
								<div>
									<label for="set-hconsec" class="mb-1 block font-medium">
										Consecutive Successes
									</label>
									<input
										id="set-hconsec"
										type="number"
										min="1"
										bind:value={sHealthConsecutive}
										class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
									/>
								</div>
							</div>
						</div>

						<div
							class="space-y-4 rounded-xl border border-stone-200 bg-white p-5 text-xs dark:border-stone-800 dark:bg-stone-900"
						>
							<h2 class="text-sm font-semibold">Resources &amp; Security</h2>
							<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
								<div>
									<label for="set-mem" class="mb-1 block font-medium">
										Memory Limit
									</label>
									<input
										id="set-mem"
										type="text"
										bind:value={sMemory}
										class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
									/>
								</div>
								<div>
									<label for="set-cpu" class="mb-1 block font-medium">
										CPU Limit
									</label>
									<input
										id="set-cpu"
										type="text"
										bind:value={sCPUs}
										class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
									/>
								</div>
								<div>
									<label for="set-pids" class="mb-1 block font-medium">
										PIDs Limit
									</label>
									<input
										id="set-pids"
										type="number"
										min="1"
										bind:value={sPids}
										class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
									/>
								</div>
							</div>
							<div class="flex flex-wrap items-center gap-4">
								<label class="inline-flex cursor-pointer items-center gap-2">
									<input type="checkbox" bind:checked={sReadOnly} />
									<span>Read-only root filesystem</span>
								</label>
							</div>
							<div>
								<label for="set-caps" class="mb-1 block font-medium">
									Extra Capabilities (comma-separated, default none)
								</label>
								<input
									id="set-caps"
									type="text"
									bind:value={sCaps}
									placeholder="NET_BIND_SERVICE"
									class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
								/>
							</div>
						</div>

						<div
							class="space-y-4 rounded-xl border border-stone-200 bg-white p-5 text-xs dark:border-stone-800 dark:bg-stone-900"
						>
							<h2 class="text-sm font-semibold">Build</h2>
							<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
								<div>
									<label for="set-branch" class="mb-1 block font-medium">
										Branch
									</label>
									<input
										id="set-branch"
										type="text"
										bind:value={sBranch}
										class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
									/>
								</div>
								<div>
									<label for="set-cf" class="mb-1 block font-medium">
										Containerfile Path
									</label>
									<input
										id="set-cf"
										type="text"
										bind:value={sContainerfile}
										class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
									/>
								</div>
								<div>
									<label for="set-ctx" class="mb-1 block font-medium">
										Build Context
									</label>
									<input
										id="set-ctx"
										type="text"
										bind:value={sBuildContext}
										class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
									/>
								</div>
							</div>
						</div>

						<div
							class="space-y-4 rounded-xl border border-stone-200 bg-white p-5 text-xs dark:border-stone-800 dark:bg-stone-900"
						>
							<h2 class="text-sm font-semibold">Deploy on push</h2>
							<label class="flex items-center gap-2">
								<input type="checkbox" bind:checked={sAutoDeploy} />
								<span>
									Deploy automatically when <code class="font-mono">
										{app.branch}
									</code> receives a push
								</span>
							</label>
							<div>
								<label for="set-watch" class="mb-1 block font-medium">
									Watch paths
								</label>
								<textarea
									id="set-watch"
									rows="4"
									bind:value={sWatchPaths}
									disabled={!sAutoDeploy}
									aria-describedby="set-watch-help"
									placeholder={'web/\nContainerfile'}
									class="w-full rounded-md border border-stone-300 bg-white px-3 py-2 font-mono disabled:opacity-50 dark:border-stone-700 dark:bg-stone-950"
								></textarea>
								<p
									id="set-watch-help"
									class="mt-1 text-stone-600 dark:text-stone-400"
								>
									One pattern per line. A trailing <code class="font-mono">
										/
									</code>
									means the whole folder;
									<code class="font-mono">*</code> matches within one folder
									only. Leave empty to deploy on every push. Example:
									<code class="font-mono">web/</code> ·
									<code class="font-mono">Containerfile</code> ·
									<code class="font-mono">go.*</code>
								</p>
							</div>
						</div>

						<div class="flex justify-end">
							<button
								type="submit"
								disabled={savingSettings}
								class="rounded-md bg-brand-primary px-4 py-2 text-xs font-medium text-brand-btn-text hover:bg-brand-hover disabled:opacity-50"
							>
								{savingSettings ? 'Saving...' : 'Save settings'}
							</button>
						</div>
					</form>
				{:else if activeTab === 'danger'}
					<form
						onsubmit={handleDelete}
						class="space-y-4 rounded-xl border border-red-200 bg-white p-5 text-xs dark:border-red-900 dark:bg-stone-900"
					>
						<div>
							<h2 class="text-sm font-semibold text-red-700 dark:text-red-400">
								Remove App
							</h2>
							<p class="mt-1 text-stone-600 dark:text-stone-400">
								Permanently removes containers, images, Quadlet units, Traefik
								routes, env files, and the Git mirror for <code
									class="font-mono font-semibold"
								>
									{app.name}
								</code>.
							</p>
						</div>
						<div>
							<label for="confirm-delete" class="mb-1 block font-medium">
								Type <code class="font-mono font-semibold">{app.name}</code> to confirm
							</label>
							<input
								id="confirm-delete"
								type="text"
								bind:value={confirmName}
								placeholder={app.name}
								class="w-full rounded-md border border-red-300 bg-white px-3 py-2 font-mono focus:ring-2 focus:ring-red-500 focus:outline-none sm:w-80 dark:border-red-800 dark:bg-stone-950"
							/>
						</div>
						<button
							type="submit"
							disabled={deleting || confirmName.trim() !== app.name}
							class="rounded-md bg-red-600 px-4 py-2 font-medium text-white transition-colors hover:bg-red-700 disabled:opacity-50"
						>
							{deleting ? 'Removing...' : 'Remove app'}
						</button>
					</form>
				{/if}
			</div>
		</div>

		<RedeployDialog
			appId={app.id}
			appName={app.name}
			branch={app.branch}
			bind:open={redeployOpen}
			bind:mode={redeployMode}
			onstarted={onReleaseStarted}
		/>
		<RollbackDialog
			appId={app.id}
			appName={app.name}
			pushBranch={app.auto_deploy ? app.branch : null}
			bind:target={rollbackTarget}
			onstarted={onReleaseStarted}
		/>
		{#if restartOpen}
			<div
				class="fixed inset-0 z-50 flex items-center justify-center bg-stone-950/60 p-4"
				role="dialog"
				aria-modal="true"
				aria-labelledby="restart-dialog-title"
			>
				<div
					class="w-full max-w-md space-y-4 rounded-xl border border-stone-200 bg-white p-6 text-xs shadow-xl dark:border-stone-800 dark:bg-stone-900"
				>
					<h2 id="restart-dialog-title" class="text-base font-semibold">
						Restart {app.name}?
					</h2>
					<p class="text-stone-600 dark:text-stone-400">
						Restarting the live release causes a brief interruption while the
						container stops and starts again. Use <span class="font-semibold">
							Deploy
						</span>
						(or <span class="font-semibold">Redeploy</span>) for a zero-downtime
						restart.
					</p>
					<div class="flex justify-end gap-2">
						<button
							type="button"
							disabled={restarting}
							onclick={() => (restartOpen = false)}
							class="rounded-lg border border-stone-300 px-3.5 py-2 font-medium text-stone-700 hover:bg-stone-50 disabled:opacity-50 dark:border-stone-700 dark:text-stone-200 dark:hover:bg-stone-800"
						>
							Cancel
						</button>
						<button
							type="button"
							disabled={restarting}
							onclick={handleRestart}
							class="rounded-lg bg-brand-primary px-4 py-2 font-medium text-brand-btn-text hover:bg-brand-hover disabled:opacity-50"
						>
							{restarting ? 'Restarting...' : 'Restart'}
						</button>
					</div>
				</div>
			</div>
		{/if}
	{/if}
</div>
