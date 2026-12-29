<script lang="ts">
	import type { Snippet } from 'svelte'

	let {
		title,
		text,
		children
	}: { title: string; text?: string; children: Snippet } = $props()
</script>

<section
	class="grid grid-cols-1 gap-x-12 gap-y-4 border-b border-border py-6.5 lg:grid-cols-[300px_minmax(0,1fr)]"
>
	<div>
		<h2 class="text-[20px]/7.5 font-bold">{title}</h2>
		{#if text}<p class="text-fg2">{text}</p>{/if}
	</div>
	<div class="grid content-start gap-4.5">{@render children()}</div>
</section>
