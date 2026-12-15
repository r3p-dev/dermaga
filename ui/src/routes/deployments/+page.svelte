<script lang="ts">
	import { getApp, listApps } from '#lib/api.js'
	import { onMount } from 'svelte'
	import { Rocket } from '@lucide/svelte'
	import { Input } from '#lib/components/ui/input/index.js'
	import DeploymentsTable from '#lib/components/organisms/DeploymentsTable.svelte'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import {
		MOCK_RECENT_DEPLOYMENTS,
		type RecentDeploymentSummary
	} from '#lib/mocks/projects.js'

	let search = $state('')
	let statusFilter = $state<'all' | 'deploying' | 'failed'>('all')
	let realDeployments = $state<RecentDeploymentSummary[]>([])
	let loading = $state(true)

	onMount(async () => {
		try {
			const res = await listApps()
			const apps = res.apps || []
			const fetched = await Promise.all(
				apps.slice(0, 10).map(async (app) => {
					try {
						const detail = await getApp(app.id)
						const deps = detail.deployments || []
						return deps.slice(0, 5).map((d) => {
							const dur =
								d.finished_at && d.started_at
									? `${Math.max(1, Math.round((new Date(d.finished_at).getTime() - new Date(d.started_at).getTime()) / 1000))}s`
									: '—'
							return {
								id: d.id,
								projectId: 'default',
								projectName: 'apps',
								serviceName: app.name,
								commit: (d.commit_hash || '').slice(0, 7) || 'HEAD',
								branch: app.branch || 'main',
								status: (d.status === 'live' || d.status === 'succeeded'
									? 'running'
									: d.status === 'failed'
										? 'failed'
										: d.status === 'cancelled'
											? 'stopped'
											: 'deploying') as RecentDeploymentSummary['status'],
								slot: (d.release_number % 2 === 0 ? 'green' : 'blue') as 'blue' | 'green',
								duration: dur,
								relativeTime: new Date(d.started_at).toLocaleDateString()
							}
						})
					} catch {
						return []
					}
				})
			)
			realDeployments = fetched.flat()
		} catch {
			// Fall back to isolated mock list
		} finally {
			loading = false
		}
	})

	let allDeployments = $derived(
		realDeployments.length > 0 ? realDeployments : MOCK_RECENT_DEPLOYMENTS
	)

	let filtered = $derived.by(() => {
		const q = search.trim().toLowerCase()
		return allDeployments.filter((d) => {
			if (statusFilter === 'deploying' && d.status !== 'deploying') return false
			if (statusFilter === 'failed' && d.status !== 'failed') return false
			if (!q) return true
			return (
				d.serviceName.toLowerCase().includes(q) ||
				d.projectName.toLowerCase().includes(q) ||
				d.commit.toLowerCase().includes(q) ||
				d.id.toLowerCase().includes(q)
			)
		})
	})
</script>

<svelte:head>
	<title>Deployments &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<div class="flex flex-wrap items-center justify-between gap-4">
		<div>
			<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
				Deployments
			</h1>
			<p class="mt-0.5 text-[13px] text-muted-foreground">
				Every build and release across your projects.
			</p>
		</div>

		<div class="flex flex-wrap items-center gap-2">
			<div class="inline-flex rounded-lg border border-border bg-card p-0.5">
				{#each ['all', 'deploying', 'failed'] as f (f)}
					<button
						type="button"
						onclick={() => (statusFilter = f as typeof statusFilter)}
						class="rounded-md px-2.5 py-1 text-xs font-medium capitalize transition {statusFilter === f ? 'bg-muted text-foreground' : 'text-muted-foreground hover:text-foreground'}"
					>
						{f}
					</button>
				{/each}
			</div>
			<Input
				bind:value={search}
				placeholder="Filter by service or commit…"
				class="h-8 w-[220px] text-xs"
			/>
		</div>
	</div>

	{#if loading}
		<div class="rounded-xl border border-border bg-card p-8 text-center text-[13px] text-muted-foreground">
			Loading deployments…
		</div>
	{:else if filtered.length === 0}
		<EmptyState
			title="No matching deployments"
			description="Adjust your filters or trigger a new deployment from a service."
		>
			{#snippet icon()}
				<Rocket class="size-5" />
			{/snippet}
		</EmptyState>
	{:else}
		<DeploymentsTable deployments={filtered} />
	{/if}
</div>
