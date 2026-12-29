<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { Dialog as DialogPrimitive } from 'bits-ui'
	import { Button } from '#lib/components/ui/button/index.js'
	import { cn, type WithoutChildrenOrChild } from '#lib/utils.js'
	import DialogOverlay from './dialog-overlay.svelte'
	import DialogPortal from './dialog-portal.svelte'
	import type { Snippet } from 'svelte'
	import type { ComponentProps } from 'svelte'

	let {
		ref = $bindable(null),
		class: className,
		portalProps,
		children,
		showCloseButton = true,
		...restProps
	}: WithoutChildrenOrChild<DialogPrimitive.ContentProps> & {
		portalProps?: WithoutChildrenOrChild<ComponentProps<typeof DialogPortal>>
		children: Snippet
		showCloseButton?: boolean
	} = $props()
</script>

<DialogPortal {...portalProps}>
	<DialogOverlay />
	<DialogPrimitive.Content
		bind:ref
		data-slot="dialog-content"
		class={cn(
			'data-open:animate-in data-closed:animate-out data-closed:fade-out-0 data-open:fade-in-0 data-closed:zoom-out-95 data-open:zoom-in-95 fixed top-1/2 left-1/2 z-50 grid max-h-[88dvh] w-full max-w-[min(540px,calc(100%-2rem))] -translate-x-1/2 -translate-y-1/2 grid-cols-[minmax(0,1fr)] gap-4.5 overflow-y-auto rounded-2xl bg-popover p-7 text-base text-fg2 shadow-(--shadow-dialog) duration-100 outline-none',
			className
		)}
		{...restProps}
	>
		{@render children?.()}
		{#if showCloseButton}
			<DialogPrimitive.Close data-slot="dialog-close">
				{#snippet child({ props })}
					<Button
						variant="ghost"
						class="absolute top-6.5 right-6.5 sm:top-7 sm:right-7"
						size="icon-sm"
						{...props}
					>
						<Icon name="close" class="size-5" />
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</DialogPrimitive.Close>
		{/if}
	</DialogPrimitive.Content>
</DialogPortal>
