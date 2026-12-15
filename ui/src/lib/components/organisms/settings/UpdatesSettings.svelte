<script lang="ts">
	import { applyUpdate, checkForUpdates, getUpdates } from '#lib/api.js'
	import type { UpdateStatusResponse } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { RefreshCw, Upload } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import StatusBadge from '../../atoms/StatusBadge.svelte'
	import KeyValueRow from '../../molecules/KeyValueRow.svelte'
	import ConfirmDialog from '../../molecules/ConfirmDialog.svelte'

	let status = $state<UpdateStatusResponse | null>(null)
	let loading = $state(true)
	let checking = $state(false)
	let applying = $state(false)
	let confirmOpen = $state(false)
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
		confirmOpen = false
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
					<div class="flex flex-wrap items-center justify-between gap-2">
						<div class="flex flex-wrap items-center gap-2">
							<span class="text-[13px] font-semibold text-foreground">
								{status.available.tag} available
							</span>
							{#if status.available.prerelease}
								<StatusBadge label="pre-release" tone="warn" dot={false} />
							{/if}
						</div>
						<div class="flex items-center gap-2">
							{#if status.available.url}
								<a
									href={status.available.url}
									target="_blank"
									rel="noreferrer"
									class="text-xs font-medium text-accent-text hover:underline"
								>
									View on GitHub
								</a>
							{/if}
							<Button
								size="sm"
								onclick={() => (confirmOpen = true)}
								disabled={applying}
								class="gap-1.5 text-xs"
							>
								<Upload class="size-3.5" />
								<span>
									{applying ? 'Updating…' : `Update to ${status.available.tag}`}
								</span>
							</Button>
						</div>
					</div>
					{#if status.available.notes}
						<div
							data-testid="release-notes"
							class="text-xs whitespace-pre-wrap text-fg2"
						>
							{status.available.notes}
						</div>
					{/if}
					{#if status.available.upgrade_notes}
						<div
							data-testid="upgrade-notes"
							class="rounded-md border border-border bg-card px-3 py-2 text-xs text-fg2"
						>
							{status.available.upgrade_notes}
						</div>
					{/if}
					<div class="text-xs text-muted-foreground">
						Automatic database backup runs before binary replacement.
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
				<KeyValueRow
					label="Outcome"
					value={status.last_result.outcome === 'restored'
						? 'Did not start; previous version restored'
						: status.last_result.outcome === 'updated'
							? 'Updated'
							: status.last_result.outcome}
				/>
				<KeyValueRow
					label="Version"
					value={`${status.last_result.from} → ${status.last_result.to}`}
					mono
				/>
				{#if status.last_result.reason}
					<KeyValueRow
						label="Reason"
						value={`Reason: ${status.last_result.reason}`}
					/>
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

{#if status?.available}
	<ConfirmDialog
		bind:open={confirmOpen}
		title={`Update dermaga to ${status.available.tag}?`}
		description="The daemon will download, verify, back up the database, and restart. Apps stay running."
		confirmLabel={`Update to ${status.available.tag}`}
		loading={applying}
		onConfirm={handleApply}
	/>
{/if}
