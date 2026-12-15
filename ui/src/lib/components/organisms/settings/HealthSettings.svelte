<script lang="ts">
	import { getHealthChecks } from '#lib/api.js'
	import type { HealthChecksResponse } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { RefreshCw } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import StatusBadge from '../../atoms/StatusBadge.svelte'

	let data = $state<HealthChecksResponse | null>(null)
	let loading = $state(true)
	let error = $state<string | null>(null)

	async function load() {
		loading = true
		error = null
		try {
			data = await getHealthChecks()
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to run health checks'
		} finally {
			loading = false
		}
	}

	onMount(load)
</script>

<div class="max-w-3xl space-y-6">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div>
			<h2 class="text-sm font-semibold text-foreground">Host health checks</h2>
			<p class="mt-0.5 text-xs text-muted-foreground">
				Diagnostic checks for Podman, Traefik, disk space, and certificates.
			</p>
		</div>
		<Button
			variant="outline"
			size="sm"
			onclick={load}
			disabled={loading}
			class="gap-1.5 text-xs"
		>
			<RefreshCw class="size-3.5 {loading ? 'animate-spin' : ''}" />
			<span>Run checks</span>
		</Button>
	</div>

	{#if error}
		<div
			class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
		>
			{error}
		</div>
	{/if}

	<div
		class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)"
	>
		{#if loading && !data}
			<div class="px-4 py-8 text-center text-[13px] text-muted-foreground">
				Running doctor checks…
			</div>
		{:else}
			{#each data?.checks ?? [] as chk (chk.name)}
				<div
					class="flex items-start justify-between gap-4 border-b border-border px-4 py-3 text-[13px] last:border-b-0"
				>
					<div class="min-w-0">
						<div class="font-medium text-foreground">{chk.name}</div>
						<div class="mt-0.5 text-xs text-muted-foreground">{chk.detail}</div>
						{#if chk.fix}
							<div class="mt-1 font-mono text-xs text-accent-text">
								{chk.fix}
							</div>
						{/if}
					</div>
					<StatusBadge label={chk.status} />
				</div>
			{:else}
				<div class="px-4 py-8 text-center text-[13px] text-muted-foreground">
					No health check results available.
				</div>
			{/each}
		{/if}
	</div>
</div>
