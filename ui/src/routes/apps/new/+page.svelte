<script lang="ts">
	import { page } from '$app/state'
	import AddApp from '#lib/components/organisms/AddApp.svelte'
</script>

<svelte:head>
	<title>Add app &bull; dermaga</title>
</svelte:head>

<!-- The phone menu can open this page again with another kind of app. -->
{#key page.url.search}
	<AddApp />
{/key}
