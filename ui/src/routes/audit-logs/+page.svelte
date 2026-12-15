<script lang="ts">
	import { goto } from '$app/navigation'
	import { onMount } from 'svelte'

	onMount(() => {
		goto('/activity', { replaceState: true })
	})
</script>

<svelte:head>
	<title>Activity &bull; dermaga</title>
</svelte:head>

<div class="py-12 text-center text-[13px] text-muted-foreground">
	Redirecting to <a href="/activity" class="text-accent-text hover:underline">
		/activity
	</a>…
</div>
