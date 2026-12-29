<script lang="ts">
	import { appWorkspace } from '#lib/app.js'
	import AppNotOnline from '#lib/components/organisms/AppNotOnline.svelte'
	import AppOverview from '#lib/components/organisms/AppOverview.svelte'

	const workspace = appWorkspace()
</script>

{#if workspace.app.active_release_id}
	<AppOverview />
{:else}
	<AppNotOnline />
{/if}
