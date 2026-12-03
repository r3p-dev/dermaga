<script lang="ts">
	import { getHealthChecks } from '#lib/api.js'
	import StatusBadge from '#lib/components/StatusBadge.svelte'
	import type { HealthChecksResponse } from '#lib/types/api.js'
	import { onMount } from 'svelte'

	let health = $state<HealthChecksResponse | null>(null)
	let loading = $state(true)
	let refreshing = $state(false)
	let error = $state<string | null>(null)

	async function loadHealth(isRefresh = false) {
		if (isRefresh) {
			refreshing = true
		} else {
			loading = true
		}
		error = null
		try {
			health = await getHealthChecks()
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to run health checks'
		} finally {
			loading = false
			refreshing = false
		}
	}

	onMount(() => {
		loadHealth()
	})
</script>

<section
	class="space-y-4 rounded-xl border border-stone-200 bg-white p-6 shadow-sm dark:border-stone-800 dark:bg-stone-900"
>
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div>
			<h2 class="text-base font-semibold">Host Health Checks</h2>
			<p class="text-xs text-stone-600 dark:text-stone-400">
				Checks host configuration, Traefik, DNS, GitHub connectivity, and
				certificates.
			</p>
		</div>
		<button
			type="button"
			disabled={loading || refreshing}
			onclick={() => loadHealth(true)}
			class="rounded-lg bg-brand-primary px-4 py-2 text-xs font-medium text-brand-btn-text shadow-sm transition-colors hover:bg-brand-hover focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50"
		>
			{refreshing ? 'Running...' : 'Run checks'}
		</button>
	</div>

	{#if error}
		<div
			role="alert"
			class="rounded-lg border border-red-200 bg-red-50 p-3 text-xs text-red-800 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300"
		>
			{error}
		</div>
	{:else if loading}
		<div class="space-y-2">
			{#each [1, 2, 3, 4] as _}
				<div
					class="h-12 animate-pulse rounded-lg bg-stone-100 dark:bg-stone-800/50"
				></div>
			{/each}
		</div>
	{:else if health}
		<div class="divide-y divide-stone-100 dark:divide-stone-800">
			{#each health.checks as c}
				<div class="space-y-1.5 py-3 text-xs first:pt-0 last:pb-0">
					<div class="flex flex-wrap items-center justify-between gap-2">
						<div class="flex items-center gap-2.5">
							<span
								class="font-semibold text-stone-900 capitalize dark:text-stone-100"
							>
								{c.name}
							</span>
							<StatusBadge label={c.status} />
						</div>
						<span class="font-mono text-stone-600 dark:text-stone-400">
							{c.detail}
						</span>
					</div>
					{#if c.status !== 'ok' && c.fix}
						<p
							class="rounded-md bg-stone-50 px-3 py-2 text-stone-700 dark:bg-stone-950 dark:text-stone-300"
						>
							{c.fix}
						</p>
					{/if}
				</div>
			{/each}
		</div>
	{/if}
</section>
