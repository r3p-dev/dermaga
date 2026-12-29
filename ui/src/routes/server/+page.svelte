<script lang="ts">
	import ServerMetrics from '#lib/components/organisms/ServerMetrics.svelte'
	import ServerOverview from '#lib/components/organisms/ServerOverview.svelte'
	import PageHeader from '#lib/components/PageHeader.svelte'
</script>

<svelte:head>
	<title>Server &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<PageHeader
		title="Server"
		subtitle="Memory, space and checks of the machine your websites run on."
	/>

	<ServerOverview />
	<ServerMetrics />
</div>
