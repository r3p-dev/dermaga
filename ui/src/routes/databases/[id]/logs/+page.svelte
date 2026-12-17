<script lang="ts">
	import { page } from '$app/state'
	import { streamDatabaseLogs } from '#lib/api.js'
	import LogStream from '#lib/components/organisms/LogStream.svelte'

	let id = $derived(page.params.id ?? '')
</script>

<LogStream
	resourceId={id}
	stream={streamDatabaseLogs}
	emptyText="Waiting for PostgreSQL's log…"
/>
