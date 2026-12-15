<script lang="ts">
	import { getContext } from 'svelte'
	import type { DatabaseServiceDetail } from '#lib/mocks/databases.js'
	import LogViewer from '#lib/components/organisms/LogViewer.svelte'

	const ctx = getContext<{ readonly db: DatabaseServiceDetail }>('databaseWorkspace')
	let follow = $state(true)
	let lines = $derived(
		ctx.db.logs.map((message, idx) => ({
			id: idx,
			stream: 'stdout',
			message
		}))
	)
</script>

<LogViewer {lines} streaming={false} bind:follow />
