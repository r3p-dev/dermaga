<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { cn, type WithElementRef } from '#lib/utils.js'
	import type { HTMLLiAttributes } from 'svelte/elements'

	let {
		ref = $bindable(null),
		class: className,
		children,
		...restProps
	}: WithElementRef<HTMLLiAttributes> = $props()
</script>

<li
	bind:this={ref}
	data-slot="breadcrumb-separator"
	role="presentation"
	aria-hidden="true"
	class={cn('[&>svg]:size-3.75', className)}
	{...restProps}
>
	{#if children}
		{@render children?.()}
	{:else}
		<Icon name="chevron-right" class="cn-rtl-flip" />
	{/if}
</li>
