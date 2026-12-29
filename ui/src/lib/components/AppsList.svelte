<script lang="ts">
	import type { AppSummary } from '#lib/types/api.js'
	import { appBadge } from '#lib/home.js'
	import StatusBadge from './atoms/StatusBadge.svelte'
	import EmptyState from './atoms/EmptyState.svelte'
	import { Button } from './ui/button/index.js'
	import { Skeleton } from './ui/skeleton/index.js'

	let {
		apps,
		loading = false,
		error = null
	}: {
		apps: AppSummary[]
		loading?: boolean
		error?: string | null
	} = $props()

	function formatUptime(sec: number): string {
		if (sec < 60) return `${sec}s`
		const m = Math.floor(sec / 60)
		if (m < 60) return `${m}m`
		const h = Math.floor(m / 60)
		if (h < 24) return `${h}h ${m % 60}m`
		const d = Math.floor(h / 24)
		return `${d}d ${h % 24}h`
	}
</script>

{#if error}
	<div role="alert" class="rounded-xl bg-err-bg px-6 py-4 text-err">
		{error}
	</div>
{:else if loading}
	<div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
		{#each [1, 2] as n (n)}<Skeleton class="h-32 rounded-xl" />{/each}
	</div>
{:else if apps.length === 0}
	<EmptyState
		title="No apps yet"
		description="Put your code or a ready-made app online."
	>
		{#snippet actions()}
			<Button href="/apps/new">Add app</Button>
		{/snippet}
	</EmptyState>
{:else}
	<div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
		{#each apps as app (app.id)}
			{@const release =
				app.live_release_number ?? app.last_deployment?.release_number}
			<a
				href="/apps/{app.id}"
				class="block space-y-3 rounded-xl bg-secondary p-5 hover:bg-muted-bg"
			>
				<div class="flex items-start justify-between gap-3">
					<div class="min-w-0">
						<h2 class="truncate text-lg font-bold">{app.name}</h2>
						<p class="truncate text-sm text-fg2">
							{app.repo_full_name
								? `${app.repo_full_name} (${app.branch})`
								: app.image_ref}
						</p>
					</div>
					<StatusBadge {...appBadge(app)} />
				</div>
				{#if app.runtime && app.runtime.state !== 'not_deployed'}
					<div class="flex flex-wrap gap-x-3 gap-y-1 text-sm text-fg2">
						{#if app.runtime.state === 'running'}
							<span>Up {formatUptime(app.runtime.uptime_sec)}</span>
						{/if}
						{#if app.runtime.cpu_percent}
							<span>CPU {app.runtime.cpu_percent}</span>
						{/if}
						{#if app.runtime.memory_usage}
							<span>{app.runtime.memory_usage}</span>
						{/if}
						{#if app.runtime.state === 'crash_loop'}
							<span class="font-semibold text-err">
								Keeps crashing. See its logs.
							</span>
						{/if}
					</div>
				{/if}
				<div class="flex flex-wrap justify-between gap-2 text-sm text-fg2">
					<span class="truncate">{app.primary_domain || 'No address'}</span>
					{#if release}<span>Version {release}</span>{/if}
				</div>
			</a>
		{/each}
	</div>
{/if}
