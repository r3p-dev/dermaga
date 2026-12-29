<script lang="ts">
	import { untrack } from 'svelte'
	import { getMemoryCheck, startFreshCopy } from '#lib/api.js'
	import { bytes } from '#lib/app.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		AppDetailResponse,
		MemoryCheckResponse
	} from '#lib/types/api.js'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'

	let {
		open = $bindable(false),
		app
	}: { open: boolean; app: AppDetailResponse } = $props()

	let memory = $state<MemoryCheckResponse | null>(null)
	let busy = $state(false)
	let error = $state<string | null>(null)

	function reset() {
		error = null
		getMemoryCheck(app.id)
			.then((m) => (memory = m))
			.catch(() => (memory = null))
	}
	// Only when it opens: the page behind it refreshes, and that must not clear what was typed.
	$effect(() => {
		if (open) untrack(reset)
	})

	async function start() {
		busy = true
		error = null
		try {
			await startFreshCopy(app.id)
			open = false
			pushToast(`A fresh copy of ${app.name} is starting`, 'ok')
		} catch (err) {
			error = err instanceof Error ? err.message : 'Nothing was started.'
		} finally {
			busy = false
		}
	}
</script>

<ConfirmDialog
	bind:open
	title="Put the current version online again?"
	description={`dermaga starts a fresh copy of the same version. ${
		app.volume_count > 0
			? `${app.name} is away for a few seconds, because of its kept files.`
			: 'The one that is online now keeps working until the new copy is ready.'
	}`}
	confirmLabel="Start again"
	disabled={memory?.ok === false}
	loading={busy}
	{error}
	onConfirm={start}
>
	{#if memory && !memory.ok}
		<p role="alert" class="rounded-lg bg-warn-bg px-4 py-3 text-warn">
			Not enough free memory: {bytes(memory.available_bytes)} is free and a new copy
			needs {bytes(memory.needed_bytes)}.
		</p>
	{/if}
</ConfirmDialog>
