<script lang="ts">
	import { page } from '$app/state'
	import DomainsManager from '#lib/components/organisms/DomainsManager.svelte'

	let appId = $derived(page.params.id ?? '')
</script>

{#if appId}
	<DomainsManager {appId} />
{/if}
