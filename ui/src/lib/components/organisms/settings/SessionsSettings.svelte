<script lang="ts">
	import { getSessions, revokeOtherSessions, revokeSession } from '#lib/api.js'
	import type { ActiveSessionEntry } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Trash2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import StatusBadge from '../../atoms/StatusBadge.svelte'

	let sessions = $state<ActiveSessionEntry[]>([])
	let loading = $state(true)
	let error = $state<string | null>(null)
	let working = $state(false)

	async function load() {
		loading = true
		error = null
		try {
			const res = await getSessions()
			sessions = res.sessions || []
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load sessions'
		} finally {
			loading = false
		}
	}

	onMount(load)

	async function handleRevoke(id: string) {
		working = true
		try {
			await revokeSession(id)
			await load()
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to revoke session'
		} finally {
			working = false
		}
	}

	async function handleRevokeOthers() {
		working = true
		try {
			await revokeOtherSessions()
			await load()
		} catch (err) {
			error =
				err instanceof Error ? err.message : 'Failed to revoke other sessions'
		} finally {
			working = false
		}
	}
</script>

<div class="max-w-3xl space-y-4">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div>
			<h2 class="text-sm font-semibold text-foreground">Active sessions</h2>
			<p class="mt-0.5 text-xs text-muted-foreground">
				Browsers currently signed in to this dermaga panel.
			</p>
		</div>
		{#if sessions.length > 1}
			<Button
				variant="outline"
				size="sm"
				onclick={handleRevokeOthers}
				disabled={working}
				class="text-xs"
			>
				Sign out other sessions
			</Button>
		{/if}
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
		{#if loading}
			<div class="px-4 py-8 text-center text-[13px] text-muted-foreground">
				Loading sessions…
			</div>
		{:else}
			{#each sessions as s (s.id)}
				<div
					class="flex items-center justify-between gap-4 border-b border-border px-4 py-3 text-[13px] last:border-b-0"
				>
					<div class="min-w-0">
						<div class="flex items-center gap-2">
							<span class="truncate font-medium text-foreground">
								{s.user_agent || 'Browser session'}
							</span>
							{#if s.current}
								<StatusBadge label="Current" tone="accent" dot={false} />
							{/if}
						</div>
						<div class="mt-0.5 font-mono text-xs text-muted-foreground">
							Last seen {new Date(s.last_seen_at).toLocaleString()}
						</div>
					</div>
					{#if !s.current}
						<Button
							variant="ghost"
							size="icon-sm"
							onclick={() => handleRevoke(s.id)}
							disabled={working}
							aria-label="Revoke session"
							class="text-muted-foreground hover:text-err"
						>
							<Trash2 class="size-3.5" />
						</Button>
					{/if}
				</div>
			{:else}
				<div class="px-4 py-8 text-center text-[13px] text-muted-foreground">
					No active sessions found.
				</div>
			{/each}
		{/if}
	</div>
</div>
