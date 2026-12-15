<script lang="ts">
	import { goto } from '$app/navigation'
	import { getRollbackPreview, rollback } from '#lib/api.js'
	import type { RollbackPreview } from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'

	let {
		open = $bindable(false),
		appId,
		deploymentId,
		releaseNumber
	}: {
		open: boolean
		appId: string
		deploymentId: string
		releaseNumber?: number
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
				Restores the previous container image and environment snapshot with zero
				downtime.
			</Dialog.Description>
		</Dialog.Header>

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
			</div>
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
				{submitting ? 'Rolling back…' : 'Roll back'}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
