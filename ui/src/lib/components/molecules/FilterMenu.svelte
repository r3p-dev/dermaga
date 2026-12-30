<script lang="ts" generics="T extends string">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js'

	let {
		value = $bindable(),
		items,
		label,
		align = 'start'
	}: {
		value: T
		items: readonly (readonly [value: T, label: string])[]
		label: string
		align?: 'start' | 'end'
	} = $props()

	let current = $derived(items.find(([key]) => key === value)?.[1] ?? '')
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger>
		{#snippet child({ props })}
			<Button
				{...props}
				variant="secondary"
				size="sm"
				class="max-w-full gap-2"
				aria-label={`${label}: ${current}`}
			>
				<span class="truncate">{current}</span>
				<Icon name="chevron-down" class="size-4" />
			</Button>
		{/snippet}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content {align} sideOffset={6} class="rounded-lg">
		<DropdownMenu.RadioGroup bind:value={() => value, (v) => (value = v as T)}>
			{#each items as [key, text] (key)}
				<DropdownMenu.RadioItem value={key}>{text}</DropdownMenu.RadioItem>
			{/each}
		</DropdownMenu.RadioGroup>
	</DropdownMenu.Content>
</DropdownMenu.Root>
