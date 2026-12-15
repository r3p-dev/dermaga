<script lang="ts">
	import ServerMetrics from '#lib/components/organisms/ServerMetrics.svelte'
</script>

<svelte:head>
	<title>Server &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<div>
		<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
			Server
		</h1>
		<p class="mt-0.5 text-[13px] text-muted-foreground">
			Host resources, disk usage, Traefik, and doctor checks.
		</p>
	</div>

	<ServerMetrics />
</div>
