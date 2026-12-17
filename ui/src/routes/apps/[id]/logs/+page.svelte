<script lang="ts">
	import { page } from '$app/state'
	import { streamRuntimeLogs } from '#lib/api.js'
	import LogStream from '#lib/components/organisms/LogStream.svelte'

	let appId = $derived(page.params.id ?? '')
</script>

<LogStream
	resourceId={appId}
	stream={streamRuntimeLogs}
	emptyText="Waiting for container stdout/stderr…"
/>
