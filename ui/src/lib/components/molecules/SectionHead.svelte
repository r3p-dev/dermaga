<script lang="ts">
	import type { Snippet } from 'svelte'

	let {
		title,
		text,
		children,
		class: className = 'mt-7'
	}: {
		title: string
		text?: string
		children?: Snippet
		class?: string
	} = $props()
</script>

<div class={['mb-3 flex flex-wrap items-end gap-x-4 gap-y-3', className]}>
	<div class={['min-w-0 flex-1 max-sm:basis-full', text && 'basis-72']}>
		<h2
			class="text-xl font-bold max-sm:text-[19px]/normal sm:tracking-[-0.01em]"
		>
			{title}
		</h2>
		{#if text}
			<p class="mt-0.5 max-w-190 text-fg2">{text}</p>
		{/if}
	</div>
	{@render children?.()}
</div>
