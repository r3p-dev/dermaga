<script lang="ts">
	import { MoreVertical } from '@lucide/svelte'
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js'
	import { Button } from '#lib/components/ui/button/index.js'

	export interface MenuAction {
		label: string
		destructive?: boolean
		disabled?: boolean
		onclick: () => void
	}

	let {
		actions,
		label = 'More actions'
	}: {
		actions: MenuAction[]
		label?: string
	} = $props()
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger>
		{#snippet child({ props })}
			<Button
				{...props}
				variant="outline"
				size="icon-sm"
				aria-label={label}
				class="text-fg2"
			>
				<MoreVertical class="size-4" />
			</Button>
		{/snippet}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content
		align="end"
		class="min-w-44 rounded-xl shadow-(--shadow-pop)"
	>
		{#each actions as action (action.label)}
			<DropdownMenu.Item
				disabled={action.disabled}
				onclick={action.onclick}
				class={action.destructive
					? 'text-err focus:bg-err-bg focus:text-err'
					: ''}
			>
				{action.label}
			</DropdownMenu.Item>
		{/each}
	</DropdownMenu.Content>
</DropdownMenu.Root>
