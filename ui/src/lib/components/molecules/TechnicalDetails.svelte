<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'

	let {
		items,
		class: className = 'mt-7 border-t border-border pt-2'
	}: {
		items: readonly (readonly [label: string, value: string])[]
		class?: string
	} = $props()
</script>

<details class={['group', className]}>
	<summary
		class="-ml-2 inline-flex h-11 cursor-pointer list-none items-center gap-2 rounded-md px-2 text-sm font-semibold text-accent-text hover:underline [&::-webkit-details-marker]:hidden"
	>
		Technical details
		<Icon
			name="chevron-down"
			class="size-4.5 transition-transform group-open:rotate-180"
		/>
	</summary>
	<dl class="mt-2 grid grid-cols-1 gap-x-7 gap-y-4.5 sm:grid-cols-3">
		{#each items as [label, value] (label)}
			<div class="min-w-0">
				<dt class="text-sm text-muted-foreground">{label}</dt>
				<dd class="mt-0.5 font-mono text-xs wrap-anywhere">{value}</dd>
			</div>
		{/each}
	</dl>
</details>
