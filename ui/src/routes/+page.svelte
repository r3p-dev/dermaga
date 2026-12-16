<script lang="ts">
	import { goto } from '$app/navigation'
	import {
		createProject,
		getSession,
		getServerStatus,
		listApps,
		listProjects
	} from '#lib/api.js'
	import type {
		AppSummary,
		ProjectSummary,
		ServerStatus
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { ArrowRight, FolderPlus, Plus } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import Kbd from '#lib/components/atoms/Kbd.svelte'
	import StatMetric from '#lib/components/molecules/StatMetric.svelte'
	import ProjectsTable from '#lib/components/organisms/ProjectsTable.svelte'
	import DeploymentsTable, {
		type DeploymentRow
	} from '#lib/components/organisms/DeploymentsTable.svelte'

	let status = $state<ServerStatus | null>(null)
	let projects = $state<ProjectSummary[]>([])
	let apps = $state<AppSummary[]>([])
	let projectsLoading = $state(true)
	let statusLoading = $state(true)
	let projectsError = $state<string | null>(null)
	let statusError = $state<string | null>(null)

	let createOpen = $state(false)
	let newName = $state('')
	let newDescription = $state('')
	let creating = $state(false)
	let createError = $state<string | null>(null)

	let deployingCount = $derived(
		apps.filter((a) => {
			const st = a.last_deployment?.status?.toLowerCase() ?? ''
			return st === 'queued' || st === 'building' || st === 'deploying'
		}).length
	)

	let recentDeployments = $derived.by<DeploymentRow[]>(() =>
		apps
			.filter((a) => a.last_deployment)
			.map((a) => {
				const d = a.last_deployment!
				const st = d.status.toLowerCase()
				return {
					id: d.id,
					appId: a.id,
					serviceName: a.name,
					commit: (d.commit_hash || '').slice(0, 7) || 'HEAD',
					branch: a.branch || 'main',
					status:
						st === 'live' || st === 'succeeded'
							? 'running'
							: st === 'failed'
								? 'failed'
								: st === 'cancelled'
									? 'stopped'
									: 'deploying',
					slot: d.release_number % 2 === 0 ? 'green' : 'blue',
					duration: '—',
					relativeTime: new Date(d.started_at).toLocaleDateString()
				}
			})
	)

	function formatBytes(bytes?: number): string {
		if (!bytes) return '0 MB'
		const gb = bytes / (1024 * 1024 * 1024)
		if (gb >= 1) return `${gb.toFixed(1)} GB`
		return `${(bytes / (1024 * 1024)).toFixed(0)} MB`
	}

	function handleShortcut(e: KeyboardEvent) {
		const tag = (e.target as HTMLElement | null)?.tagName
		if (
			tag === 'INPUT' ||
			tag === 'TEXTAREA' ||
			e.metaKey ||
			e.ctrlKey ||
			e.altKey
		) {
			return
		}
		if (e.key.toLowerCase() === 'n') {
			e.preventDefault()
			goto('/apps/new')
		}
	}

	async function loadProjectsAndApps() {
		projectsLoading = true
		projectsError = null
		try {
			const [prjRes, appsRes] = await Promise.all([listProjects(), listApps()])
			projects = prjRes.projects || []
			apps = appsRes.apps || []
		} catch (err) {
			projectsError =
				err instanceof Error ? err.message : 'Failed to load projects'
		} finally {
			projectsLoading = false
		}
	}

	async function handleCreateProject(e: SubmitEvent) {
		e.preventDefault()
		if (!newName.trim() || creating) return
		creating = true
		createError = null
		try {
			const created = await createProject({
				name: newName.trim(),
				description: newDescription.trim()
			})
			createOpen = false
			newName = ''
			newDescription = ''
			await loadProjectsAndApps()
			goto(`/projects/${created.id}`)
		} catch (err) {
			createError =
				err instanceof Error ? err.message : 'Failed to create project'
		} finally {
			creating = false
		}
	}

	onMount(() => {
		getSession()
			.then((s) => {
				if (!s.authenticated) {
					window.location.href = '/login'
				}
			})
			.catch(() => {})

		loadProjectsAndApps()

		getServerStatus()
			.then((s) => {
				status = s
			})
			.catch((err) => {
				statusError =
					err instanceof Error ? err.message : 'Failed to load server status'
			})
			.finally(() => {
				statusLoading = false
			})
	})
</script>

<svelte:window onkeydown={handleShortcut} />

<svelte:head>
	<title>Projects &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<div class="flex flex-wrap items-center justify-between gap-4">
		<div>
			<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
				Projects
			</h1>
			<p class="mt-0.5 text-[13px] text-muted-foreground">
				{projects.length}
				{projects.length === 1 ? 'project' : 'projects'}
				· {apps.length}
				{apps.length === 1 ? 'app' : 'apps'}
				{#if deployingCount > 0}
					· {deployingCount} deploying
				{/if}
			</p>
		</div>

		<div class="flex items-center gap-2">
			<Button
				variant="outline"
				class="h-[34px] gap-1.5 text-[13px]"
				onclick={() => {
					createError = null
					createOpen = true
				}}
			>
				<FolderPlus class="size-4" />
				<span>New project</span>
			</Button>
			<Button href="/apps/new" class="h-[34px] gap-1.5 text-[13px]">
				<Plus class="size-4" />
				<span>New app</span>
				<Kbd
					class="ml-0.5 border-primary-foreground/25 bg-transparent text-primary-foreground"
				>
					N
				</Kbd>
			</Button>
		</div>
	</div>

	{#if statusError}
		<div
			role="alert"
			class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] text-err"
		>
			{statusError}
		</div>
	{:else if statusLoading}
		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
			{#each [1, 2, 3, 4] as _}
				<Skeleton class="h-[88px] rounded-xl" />
			{/each}
		</div>
	{:else}
		<section
			aria-label="Server"
			class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4"
		>
			<StatMetric
				label="Daemon memory"
				value={formatBytes(status?.daemon_rss ?? status?.used_memory)}
				detail={status?.version
					? status.version.startsWith('v')
						? status.version
						: `v${status.version}`
					: undefined}
				percent={status?.used_memory && status?.total_memory
					? Math.min(
							100,
							Math.round((status.used_memory / status.total_memory) * 100)
						)
					: 12}
			/>
			<StatMetric
				label="Applications"
				value={String(apps.length)}
				detail={`${deployingCount} deploying`}
				percent={Math.min(100, Math.max(10, apps.length * 15))}
				tone="ok"
			/>
			<StatMetric
				label="Warnings"
				value={String(status?.warnings?.length ?? 0)}
				detail={status?.certificate_warnings?.length
					? `${status.certificate_warnings.length} cert`
					: 'All clear'}
				tone={(status?.warnings?.length ?? 0) > 0 ? 'warn' : 'ok'}
			/>
			<div
				class="flex flex-col justify-between rounded-xl border border-border bg-card p-4 shadow-(--shadow-panel)"
			>
				<div class="flex items-center justify-between gap-2">
					<span class="text-xs font-medium text-muted-foreground">
						Server
					</span>
					<StatusBadge
						label={status?.database_ok === false ? 'Degraded' : 'Healthy'}
						tone={status?.database_ok === false ? 'warn' : 'ok'}
					/>
				</div>
				<div class="mt-2 flex items-center justify-between gap-2 text-xs">
					<span
						class="text-muted-foreground"
						title={status?.schema_version
							? `Database schema version ${status.schema_version}`
							: undefined}
					>
						Database: {status?.database_ok === false ? 'unhealthy' : 'healthy'}
					</span>
					<a
						href="/server"
						class="inline-flex items-center gap-1 font-medium text-accent-text hover:underline"
					>
						<span>Server</span>
						<ArrowRight class="size-3.5" />
					</a>
				</div>
			</div>
		</section>
	{/if}

	{#if projectsError}
		<div
			role="alert"
			class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] text-err"
		>
			{projectsError}
		</div>
	{:else if projectsLoading}
		<Skeleton class="h-64 rounded-xl" />
	{:else}
		<section aria-label="Projects list">
			<ProjectsTable {projects} />
		</section>

		{#if status?.certificate_warnings?.length}
			<div
				role="alert"
				class="space-y-1 rounded-xl border border-warn/25 bg-warn-bg px-4 py-3 text-[13px] text-warn"
			>
				{#each status.certificate_warnings as cw (cw)}
					<p>{cw}</p>
				{/each}
			</div>
		{/if}

		{#if recentDeployments.length > 0}
			<section aria-label="Recent deployments" class="space-y-3">
				<div class="flex items-center justify-between">
					<h2 class="text-sm font-semibold tracking-tight text-foreground">
						Recent deployments
					</h2>
					<a
						href="/deployments"
						class="inline-flex items-center gap-1 text-xs font-medium text-accent-text hover:underline"
					>
						<span>View all</span>
						<ArrowRight class="size-3.5" />
					</a>
				</div>
				<DeploymentsTable deployments={recentDeployments} />
			</section>
		{/if}
	{/if}
</div>

<Dialog.Root bind:open={createOpen}>
	<Dialog.Content class="rounded-2xl border-border bg-card sm:max-w-[440px]">
		<Dialog.Header>
			<Dialog.Title class="text-base font-semibold text-foreground">
				New project
			</Dialog.Title>
			<Dialog.Description class="text-[13px] text-fg2">
				Group related services under one project.
			</Dialog.Description>
		</Dialog.Header>

		<form onsubmit={handleCreateProject} class="space-y-4">
			<FormField
				label="Project name"
				forId="new-project-name"
				error={createError ?? undefined}
			>
				<Input
					id="new-project-name"
					bind:value={newName}
					placeholder="e.g. Umimaclean"
					required
				/>
			</FormField>

			<FormField label="Description (optional)" forId="new-project-desc">
				<Input
					id="new-project-desc"
					bind:value={newDescription}
					placeholder="Short note about this project"
				/>
			</FormField>

			<Dialog.Footer class="gap-2">
				<Button
					type="button"
					variant="ghost"
					onclick={() => (createOpen = false)}
					disabled={creating}
				>
					Cancel
				</Button>
				<Button type="submit" disabled={creating || !newName.trim()}>
					{creating ? 'Creating…' : 'Create project'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
