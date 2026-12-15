<script lang="ts">
	import { applyUpdate, checkForUpdates, getUpdates } from '#lib/api.js'
	import type { UpdateStatusResponse } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { RefreshCw, Upload } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import StatusBadge from '../../atoms/StatusBadge.svelte'
	import KeyValueRow from '../../molecules/KeyValueRow.svelte'

	let status = $state<UpdateStatusResponse | null>(null)
	let loading = $state(true)
	let checking = $state(false)
	let applying = $state(false)
	let error = $state<string | null>(null)

	async function load() {
		loading = true
		error = null
		try {
			status = await getUpdates()
		} catch (err) {
			error =
				err instanceof Error ? err.message : 'Failed to load update status'
		} finally {
			loading = false
		}
	}

	onMount(load)

	async function handleCheck() {
		checking = true
		error = null
		const res = await checkForUpdates()
		checking = false
		if (!res.ok) {
			error = res.error || 'Check failed'
			return
		}
		if (res.data) status = res.data
	}

	async function handleApply() {
		if (!status?.available?.tag) return
		applying = true
		error = null
		const res = await applyUpdate(status.available.tag)
		applying = false
		if (!res.ok) {
			error = res.error || 'Update failed'
			return
		}
		if (res.data) status = res.data
	}

	$effect(() => {
		if (status?.state === 'downloading' || status?.state === 'restarting') {
			const timer = setInterval(async () => {
				try {
					const next = await getUpdates()
					status = next
				} catch {
					// daemon may be restarting
				}
			}, 1000)
			return () => clearInterval(timer)
		}
	})
</script>

<div class="max-w-2xl space-y-6">
	{#if error || (status?.state === 'failed' && status?.message)}
		<div
			role="alert"
			class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs wrap-anywhere text-err"
		>
			{error || status?.message}
		</div>
	{/if}

	{#if loading && !status}
		<div
			class="rounded-xl border border-border bg-card p-8 text-center text-[13px] text-muted-foreground"
		>
			Checking dermaga version…
		</div>
	{:else if status}
		<section
			class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<div class="flex flex-wrap items-center justify-between gap-3">
				<div>
					<div class="flex items-center gap-2.5">
						<h2 class="text-sm font-semibold text-foreground">
							dermaga version
						</h2>
						<span data-testid="update-current">
							<StatusBadge
								label={status.current.startsWith('v')
									? status.current
									: `v${status.current}`}
								tone="muted"
								dot={false}
							/>
						</span>
					</div>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Architecture: <span class="font-mono">{status.arch}</span>
					</p>
				</div>

				<Button
					variant="outline"
					size="sm"
					onclick={handleCheck}
					disabled={checking}
					class="gap-1.5 text-xs"
				>
					<RefreshCw class="size-3.5 {checking ? 'animate-spin' : ''}" />
					<span>Check for updates</span>
				</Button>
			</div>

			{#if status.available}
				<div
					data-testid="update-available"
					class="space-y-3 rounded-lg border border-border bg-muted/40 p-4"
				>
					<div class="flex items-center justify-between gap-2">
						<div>
							<div class="text-[13px] font-semibold text-foreground">
								{status.available.tag} available
							</div>
							<div class="text-xs text-muted-foreground">
								Automatic database backup runs before binary replacement.
							</div>
						</div>
						<Button
							size="sm"
							onclick={handleApply}
							disabled={applying}
							class="gap-1.5 text-xs"
						>
							<Upload class="size-3.5" />
							<span>{applying ? 'Updating…' : 'Install update'}</span>
						</Button>
					</div>
				</div>
			{:else}
				<p data-testid="update-available" class="text-xs text-muted-foreground">
					{status.message || 'You are running the latest version.'}
				</p>
			{/if}
		</section>

		{#if status.last_result}
			<section
				data-testid="update-last"
				class="rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
			>
				<h2 class="mb-2 text-sm font-semibold text-foreground">Last update</h2>
				<KeyValueRow label="Outcome" value={status.last_result.outcome} />
				<KeyValueRow
					label="Version"
					value={`${status.last_result.from} → ${status.last_result.to}`}
					mono
				/>
				{#if status.last_result.reason}
					<KeyValueRow label="Detail" value={status.last_result.reason} />
				{/if}
				{#if status.last_result.database_restored}
					<p class="mt-2 text-xs text-muted-foreground">
						The database was restored from the backup.
					</p>
				{/if}
			</section>
		{/if}
	{/if}
</div>
