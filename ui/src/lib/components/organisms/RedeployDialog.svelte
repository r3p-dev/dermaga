<script lang="ts">
	import { goto } from '$app/navigation'
	import {
		RECREATE_DOWNTIME_ESTIMATE,
		getMemoryCheck,
		redeploy
	} from '#lib/api.js'
	import type { MemoryCheckResponse } from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '../molecules/FormField.svelte'

	let {
		open = $bindable(false),
		appId,
		appName,
		branch = 'main',
		sourceType = 'github',
		imageRef = '',
		imageDigest = '',
		volumeCount = 0,
		onStarted
	}: {
		open: boolean
		appId: string
		appName: string
		branch?: string
		sourceType?: string
		imageRef?: string
		imageDigest?: string
		volumeCount?: number
		onStarted?: (deploymentId: string) => void
	} = $props()

	let commit = $state('')
	let memCheck = $state<MemoryCheckResponse | null>(null)
	let submitting = $state(false)
	let error = $state<string | null>(null)
	let commitError = $state<string | null>(null)

	$effect(() => {
		if (open) {
			error = null
			commitError = null
			commit = ''
			getMemoryCheck(appId)
				.then((m) => (memCheck = m))
				.catch(() => (memCheck = null))
		}
	})

	async function handleRedeploy(e: SubmitEvent) {
		e.preventDefault()
		submitting = true
		error = null
		commitError = null
		const res = await redeploy(appId, commit.trim() || undefined)
		submitting = false
		if (!res.ok) {
			commitError = res.fields?.commit ?? null
			error =
				(res.fields && Object.values(res.fields)[0]) ||
				res.error ||
				'Failed to start deployment'
			return
		}
		open = false
		if (res.data?.id) {
			onStarted?.(res.data.id)
			goto(`/deployments/${encodeURIComponent(res.data.id)}`)
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="rounded-2xl border-border bg-card sm:max-w-[460px]">
		<Dialog.Header>
			<Dialog.Title class="text-base font-semibold text-foreground">
				Redeploy {appName}
			</Dialog.Title>
			<Dialog.Description class="text-[13px] text-fg2">
				{#if sourceType === 'image'}
					Pulls pinned image
					<span class="font-mono text-foreground">{imageRef}</span>
					{#if imageDigest}
						(<span class="font-mono">{imageDigest.slice(0, 19)}…</span>)
					{/if}
					and {volumeCount > 0
						? 'recreates the container.'
						: 'switches traffic after the health check passes.'}
				{:else}
					Builds from <span class="font-mono text-foreground">{branch}</span>
					and
					{volumeCount > 0
						? 'recreates the container.'
						: 'switches traffic only after the health check passes.'}
				{/if}
			</Dialog.Description>
		</Dialog.Header>

		{#if volumeCount > 0}
			<div
				role="alert"
				class="rounded-lg border border-warn/30 bg-warn-bg px-3 py-2 text-xs text-warn"
			>
				<strong>Recreate downtime warning:</strong> This app has {volumeCount}
				attached {volumeCount === 1 ? 'volume' : 'volumes'}. Expect
				{RECREATE_DOWNTIME_ESTIMATE} of downtime while the live container stops and
				the new release starts, longer if the app is slow to start.
			</div>
		{/if}

		{#if memCheck}
			{#if memCheck.ok === false}
				<div
					role="alert"
					class="rounded-lg border border-warn/30 bg-warn-bg px-3 py-2 text-xs text-warn"
				>
					Not enough free memory: {Math.round(
						memCheck.available_bytes / 1048576
					)} MiB available, the new release needs {Math.round(
						memCheck.needed_bytes / 1048576
					)} MiB.
				</div>
			{:else}
				<div class="text-xs text-muted-foreground">
					Free memory: {Math.round(memCheck.available_bytes / 1048576)} MiB
				</div>
			{/if}
		{/if}

		{#if error}
			<div
				role="alert"
				class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
			>
				{error}
			</div>
		{/if}

		<form onsubmit={handleRedeploy} class="space-y-4">
			{#if sourceType !== 'image'}
				<FormField
					label="Commit SHA"
					forId="redeploy-commit"
					hint="Optional. Leave blank to deploy the latest commit on the branch."
				>
					<Input
						id="redeploy-commit"
						bind:value={commit}
						aria-invalid={commitError ? 'true' : undefined}
						placeholder="Latest HEAD"
						class="font-mono text-[13px]"
					/>
				</FormField>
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
				<Button type="submit" disabled={submitting || memCheck?.ok === false}>
					{submitting ? 'Starting…' : 'Start deploy'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
