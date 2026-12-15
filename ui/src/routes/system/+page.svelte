<script lang="ts">
	import { goto } from '$app/navigation'
	import { onMount } from 'svelte'

	onMount(() => {
		goto('/server', { replaceState: true })
	})
</script>

<svelte:head>
	<title>Server &bull; dermaga</title>
</svelte:head>

<div class="py-12 text-center text-[13px] text-muted-foreground">
	Redirecting to <a href="/server" class="text-accent-text hover:underline">
		/server
	</a>…
</div>
