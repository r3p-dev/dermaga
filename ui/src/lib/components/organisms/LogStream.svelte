<script lang="ts">
	import type { streamDatabaseLogs } from '#lib/api.js'
	import LogViewer, { type LogEntry } from './LogViewer.svelte'

	let {
		resourceId,
		stream,
		emptyText
	}: {
		resourceId: string
		stream: typeof streamDatabaseLogs
		emptyText: string
	} = $props()

	let lines = $state<LogEntry[]>([])
	let follow = $state(true)
	let streamError = $state<string | null>(null)

	$effect(() => {
		const id = resourceId
		if (!id || !follow) return

		streamError = null
		const stop = stream(id, 200, true, {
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
		{emptyText}
		onClear={() => (lines = [])}
	/>
</div>
