<script lang="ts">
	import { goto } from '$app/navigation'
	import {
		RECREATE_DOWNTIME_ESTIMATE,
		getRollbackPreview,
		rollback
	} from '#lib/api.js'
	import type { RollbackPreview } from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'

	let {
		open = $bindable(false),
		appId,
		deploymentId,
		releaseNumber,
		autoDeploy = false,
		branch = 'main',
		volumeCount = 0
	}: {
		open: boolean
		appId: string
		deploymentId: string
		releaseNumber?: number
		autoDeploy?: boolean
		branch?: string
		volumeCount?: number
	} = $props()

	let preview = $state<RollbackPreview | null>(null)
	let loading = $state(false)
	let submitting = $state(false)
	let error = $state<string | null>(null)

	$effect(() => {
		if (open && deploymentId) {
			loading = true
			error = null
			getRollbackPreview(appId, deploymentId)
				.then((p) => (preview = p))
				.catch((err) => {
					error =
						err instanceof Error
							? err.message
							: 'Failed to load rollback preview'
				})
				.finally(() => {
					loading = false
				})
		}
	})

	let relNum = $derived(releaseNumber ?? preview?.deployment?.release_number)
	let changedKeys = $derived(
		(preview?.env_changes ?? [])
			.filter((c) => c.change === 'changed')
			.map((c) => c.name)
	)

	function changeLabel(change: string): string {
		if (change === 'changed') {
			return relNum ? `value changed since r${relNum}` : 'value changed'
		}
		if (change === 'removed') {
			return relNum ? `removed since r${relNum}` : 'removed'
		}
		if (change === 'added') {
			return relNum ? `added since r${relNum}` : 'added'
		}
		return change
	}

	async function handleRollback() {
		submitting = true
		error = null
		const res = await rollback(appId, deploymentId)
		submitting = false
		if (!res.ok) {
			error = res.error || 'Rollback failed'
			return
		}
		open = false
		if (res.data?.id) {
			goto(`/deployments/${encodeURIComponent(res.data.id)}`)
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="rounded-2xl border-border bg-card sm:max-w-[460px]">
		<Dialog.Header>
			<Dialog.Title class="text-base font-semibold text-foreground">
				Roll back to release #{releaseNumber ??
					preview?.deployment?.release_number ??
					''}
			</Dialog.Title>
			<Dialog.Description class="text-[13px] text-fg2">
				{#if volumeCount > 0}
					Restores the previous container image and environment snapshot using
					the recreate strategy.
				{:else}
					Restores the previous container image and environment snapshot with
					zero downtime.
				{/if}
			</Dialog.Description>
		</Dialog.Header>

		{#if volumeCount > 0}
			<div
				role="alert"
				class="rounded-lg border border-warn/30 bg-warn-bg px-3 py-2 text-xs text-warn"
			>
				<strong>Recreate downtime &amp; data notice:</strong> Expect
				{RECREATE_DOWNTIME_ESTIMATE} of downtime during rollback, longer if the app
				is slow to start. Volume data on disk is not rolled back — only the container
				image and runtime configuration return to this release.
			</div>
		{/if}

		{#if loading}
			<div class="py-4 text-xs text-muted-foreground">
				Loading release diff…
			</div>
		{:else if error}
			<div
				role="alert"
				class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
			>
				{error}
			</div>
		{:else if preview}
			<div
				class="space-y-2 rounded-xl border border-border bg-muted/40 p-3 text-xs"
			>
				<div class="flex justify-between">
					<span class="text-muted-foreground">Target commit</span>
					<span class="font-mono text-foreground">
						{preview.deployment?.commit_hash?.slice(0, 7) || '—'}
					</span>
				</div>
				<div class="flex justify-between">
					<span class="text-muted-foreground">Env changes</span>
					<span class="font-mono text-foreground">
						{preview.env_changes?.length ?? 0}
					</span>
				</div>
				{#if preview.env_changes && preview.env_changes.length > 0}
					<ul class="space-y-1 border-t border-border/60 pt-2">
						{#each preview.env_changes as ch (ch.name)}
							<li class="flex items-center justify-between gap-2">
								<span class="font-mono text-foreground">{ch.name}</span>
								<span class="text-muted-foreground">
									{changeLabel(ch.change)}
								</span>
							</li>
						{/each}
					</ul>
				{/if}
			</div>
			{#if autoDeploy}
				<div
					role="note"
					class="rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs text-fg2"
				>
					The next push to {branch} will deploy over this rollback.
				</div>
			{/if}
			{#if changedKeys.length > 0 && relNum}
				<div
					role="note"
					class="rounded-lg border border-warn/30 bg-warn-bg px-3 py-2 text-xs text-warn"
				>
					{changedKeys.join(', ')} changed after r{relNum}. Rolling back
					restores the r{relNum} values.
				</div>
			{/if}
		{/if}

		<Dialog.Footer class="gap-2">
			<Button
				type="button"
				variant="ghost"
				onclick={() => (open = false)}
				disabled={submitting}
			>
				Cancel
			</Button>
			<Button onclick={handleRollback} disabled={loading || submitting}>
				{submitting
					? 'Rolling back…'
					: relNum
						? `Roll back to r${relNum}`
						: 'Roll back'}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
