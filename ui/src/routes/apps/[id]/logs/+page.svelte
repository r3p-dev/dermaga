<script lang="ts">
	import { page } from '$app/state'
	import { streamRuntimeLogs } from '#lib/api.js'
	import LogViewer, {
		type LogEntry
	} from '#lib/components/organisms/LogViewer.svelte'

	let appId = $derived(page.params.id ?? '')

	let lines = $state<LogEntry[]>([])
	let follow = $state(true)
	let streamError = $state<string | null>(null)

	$effect(() => {
		const id = appId
		if (!id || !follow) return

		streamError = null
		const stop = streamRuntimeLogs(id, 200, true, {
			onLog: (line) => {
				lines = [
					...lines.slice(-499),
					{
						id: `${Date.now()}-${lines.length}`,
						stream: 'stdout',
						message: line
					}
				]
			},
			onError: (msg) => {
				if (msg) streamError = msg
			}
		})

		return () => stop()
	})
</script>

<div class="space-y-3">
	{#if streamError}
		<div
			class="rounded-lg border border-warn/30 bg-warn-bg px-3 py-2 text-xs text-warn"
		>
			{streamError}
		</div>
	{/if}

	<LogViewer
		{lines}
		streaming={follow}
		bind:follow
		emptyText="Waiting for container stdout/stderr…"
		onClear={() => (lines = [])}
	/>
</div>
