<script lang="ts">
	import { getSession, getServerStatus, listApps } from '#lib/api.js'
	import type { AppSummary, ServerStatus, SessionInfo } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { ArrowRight, Plus } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import Kbd from '#lib/components/atoms/Kbd.svelte'
	import StatMetric from '#lib/components/molecules/StatMetric.svelte'
	import ProjectsTable from '#lib/components/organisms/ProjectsTable.svelte'
	import DeploymentsTable from '#lib/components/organisms/DeploymentsTable.svelte'
	import NewProjectDialog from '#lib/components/organisms/NewProjectDialog.svelte'
	import {
		MOCK_PROJECTS,
		MOCK_RECENT_DEPLOYMENTS,
		type ProjectSummary
	} from '#lib/mocks/projects.js'

	let session = $state<SessionInfo | null>(null)
	let status = $state<ServerStatus | null>(null)
	let apps = $state<AppSummary[]>([])
	let customProjects = $state<ProjectSummary[]>([])
	let loading = $state(true)
	let error = $state<string | null>(null)
	let newProjectOpen = $state(false)

	let projects = $derived.by<ProjectSummary[]>(() => {
		if (apps.length === 0) {
			return [...customProjects, ...MOCK_PROJECTS]
		}
		// Surface real backend apps alongside project groupings
		const appProject: ProjectSummary = {
			id: 'default',
			name: 'apps',
			description: `${apps.length} deployed ${apps.length === 1 ? 'application' : 'applications'}`,
			color: '#5b58a8',
			environment: 'production',
			services: apps.map((a) => {
				const st = a.runtime?.state?.toLowerCase() ?? a.last_deployment?.status?.toLowerCase() ?? 'running'
				return {
					id: a.id,
					name: a.name,
					kind: 'git' as const,
					status:
						st === 'running' || st === 'live'
							? ('running' as const)
							: st === 'failed' || st === 'error'
								? ('failed' as const)
								: st === 'stopped' || st === 'inactive'
									? ('stopped' as const)
									: ('deploying' as const),
					domain: a.primary_domain || undefined
				}
			}),
			domains: apps.map((a) => a.primary_domain).filter(Boolean),
			lastDeployRelative: 'Live',
			status: apps.some((a) => a.runtime?.state === 'failed' || a.last_deployment?.status === 'failed')
				? 'failed'
				: 'running'
		}
		return [...customProjects, appProject, ...MOCK_PROJECTS]
	})

	let totalServices = $derived(
		projects.reduce((acc, p) => acc + p.services.length, 0)
	)
	let deployingCount = $derived(
		projects.filter((p) => p.status === 'deploying').length
	)

	function formatUptime(seconds: number): string {
		const days = Math.floor(seconds / 86400)
		if (days > 0) return `${days}d up`
		const hours = Math.floor(seconds / 3600)
		if (hours > 0) return `${hours}h up`
		return `${Math.floor(seconds / 60)}m up`
	}

	function formatBytes(bytes?: number): string {
		if (!bytes) return '0 MB'
		const gb = bytes / (1024 * 1024 * 1024)
		if (gb >= 1) return `${gb.toFixed(1)} GB`
		return `${(bytes / (1024 * 1024)).toFixed(0)} MB`
	}

	function handleShortcut(e: KeyboardEvent) {
		const tag = (e.target as HTMLElement | null)?.tagName
		if (tag === 'INPUT' || tag === 'TEXTAREA' || e.metaKey || e.ctrlKey || e.altKey) {
			return
		}
		if (e.key.toLowerCase() === 'n') {
			e.preventDefault()
			newProjectOpen = true
		}
	}

	onMount(async () => {
		try {
			session = await getSession()
			if (!session.authenticated) {
				window.location.href = '/login'
				return
			}

			await Promise.all([
				getServerStatus()
					.then((s) => {
						status = s
					})
					.catch(() => {}),
				listApps()
					.then((res) => {
						apps = res.apps || []
					})
					.catch(() => {})
			])
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load projects'
		} finally {
			loading = false
		}
	})
</script>

<svelte:window onkeydown={handleShortcut} />

<svelte:head>
	<title>Projects &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<!-- Page header -->
	<div class="flex flex-wrap items-center justify-between gap-4">
		<div>
			<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
				Projects
			</h1>
			<p class="mt-0.5 text-[13px] text-muted-foreground">
				{projects.length} projects · {totalServices} services
				{#if deployingCount > 0}
					· {deployingCount} deploying
				{/if}
			</p>
		</div>

		<div class="flex items-center gap-2">
			<Button variant="outline" href="/settings" class="h-[34px] text-[13px]">
				Import from vps-setup
			</Button>
			<Button
				onclick={() => (newProjectOpen = true)}
				class="h-[34px] gap-1.5 text-[13px]"
			>
				<Plus class="size-4" />
				<span>New project</span>
				<Kbd class="ml-0.5 border-primary-foreground/25 bg-transparent text-primary-foreground">
					N
				</Kbd>
			</Button>
		</div>
	</div>

	{#if error}
		<div
			role="alert"
			class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] text-err"
		>
			{error}
		</div>
	{:else if loading}
		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
			{#each [1, 2, 3, 4] as _}
				<Skeleton class="h-[88px] rounded-xl" />
			{/each}
		</div>
		<Skeleton class="h-64 rounded-xl" />
	{:else}
		<!-- Server health strip -->
		<section
			aria-label="Server"
			class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4"
		>
			<StatMetric
				label="Daemon memory"
				value={formatBytes(status?.daemon_rss ?? status?.used_memory)}
				detail={status?.version ? `v${status.version}` : undefined}
				percent={status?.used_memory && status?.total_memory
					? Math.min(100, Math.round((status.used_memory / status.total_memory) * 100))
					: 12}
			/>
			<StatMetric
				label="Applications"
				value={String(apps.length || totalServices)}
				detail={`${deployingCount} deploying`}
				percent={Math.min(100, Math.max(15, (apps.length || totalServices) * 15))}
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
				<div class="mt-2 flex items-center justify-between text-xs">
					<span class="text-muted-foreground">
						{status?.uptime_sec ? formatUptime(status.uptime_sec) : 'Online'}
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

		<!-- Projects table -->
		<section aria-label="Projects list">
			<ProjectsTable
				{projects}
				onNewProject={() => (newProjectOpen = true)}
			/>
		</section>

		<!-- Recent deployments -->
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
			<DeploymentsTable deployments={MOCK_RECENT_DEPLOYMENTS} />
		</section>
	{/if}
</div>

<NewProjectDialog
	bind:open={newProjectOpen}
	onCreate={(p) => {
		customProjects = [
			{
				id: p.name,
				name: p.name,
				description: p.description,
				color: '#5b58a8',
				environment: 'production',
				services: [],
				domains: [],
				lastDeployRelative: 'Never',
				status: 'stopped'
			},
			...customProjects
		]
	}}
/>
