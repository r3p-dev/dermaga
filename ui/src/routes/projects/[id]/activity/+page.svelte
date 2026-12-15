<script lang="ts">
	import { page } from '$app/state'
	import { getAuditLogs } from '#lib/api.js'
	import type { AuditLogEntry } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'

	let projectId = $derived(page.params.id ?? 'default')
	let logs = $state<AuditLogEntry[]>([])
	let loading = $state(true)

	onMount(async () => {
		try {
			const res = await getAuditLogs(undefined, undefined, undefined, undefined, 30)
			logs = res.logs || []
		} catch {
			logs = []
		} finally {
			loading = false
		}
	})
</script>

<div class="space-y-4">
	<div>
		<h2 class="text-sm font-semibold tracking-tight text-foreground">
			Project activity
		</h2>
		<p class="mt-0.5 text-[13px] text-muted-foreground">
			Recent deploys, config changes, and events for {projectId}.
		</p>
	</div>

	<div class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)">
		{#if loading}
			<div class="px-4 py-8 text-center text-[13px] text-muted-foreground">
				Loading activity…
			</div>
		{:else if logs.length === 0}
			<div class="px-4 py-8 text-center text-[13px] text-muted-foreground">
				No activity recorded yet.
			</div>
		{:else}
			{#each logs as entry (entry.id)}
				<div class="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-3 text-[13px] last:border-b-0">
					<div class="min-w-0">
						<div class="font-medium text-foreground">
							{entry.description || entry.event}
						</div>
						<div class="mt-0.5 text-xs text-muted-foreground">
							{entry.actor || 'system'} · {entry.origin || 'panel'}
						</div>
					</div>
					<div class="flex items-center gap-2.5">
						<StatusBadge label={entry.event || 'event'} tone="muted" dot={false} />
						<span class="font-mono text-xs text-muted-foreground">
							{new Date(entry.created_at).toLocaleString()}
						</span>
					</div>
				</div>
			{/each}
		{/if}
	</div>
</div>
