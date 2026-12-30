<script lang="ts">
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { cn, type WithoutChildrenOrChild } from '#lib/utils.js'
	import Command from './command.svelte'
	import type {
		Command as CommandPrimitive,
		Dialog as DialogPrimitive
	} from 'bits-ui'
	import type { Snippet } from 'svelte'

	let {
		open = $bindable(false),
		ref = $bindable(null),
		value = $bindable(''),
		title = 'Find anything',
		description = 'Type to search, then choose with the arrow keys and Enter.',
		showCloseButton = true,
		portalProps,
		children,
		class: className,
		...restProps
	}: WithoutChildrenOrChild<DialogPrimitive.RootProps> &
		WithoutChildrenOrChild<CommandPrimitive.RootProps> & {
			portalProps?: DialogPrimitive.PortalProps
			children: Snippet
			title?: string
			description?: string
			showCloseButton?: boolean
			class?: string
		} = $props()
</script>

<Dialog.Root bind:open {...restProps}>
	<Dialog.Content
		class={cn('gap-2', className)}
		{showCloseButton}
		{portalProps}
	>
		<Dialog.Header>
			<Dialog.Title>{title}</Dialog.Title>
			<Dialog.Description class="sr-only">{description}</Dialog.Description>
		</Dialog.Header>
		<Command {...restProps} bind:value bind:ref {children} />
	</Dialog.Content>
</Dialog.Root>
