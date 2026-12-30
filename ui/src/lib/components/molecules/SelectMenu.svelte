<script lang="ts" generics="T extends string">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js'

	// Looks like a text field and stands in a form; FilterMenu is the button of a list.
	let {
		value = $bindable(),
		items,
		id,
		label
	}: {
		value: T
		items: readonly (readonly [value: T, label: string])[]
		id: string
		label: string
	} = $props()

	let current = $derived(items.find(([key]) => key === value)?.[1] ?? '')
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger>
		{#snippet child({ props })}
			<button
				{...props}
				{id}
				type="button"
				aria-label={`${label}: ${current}`}
				class="flex h-12 w-full min-w-0 items-center gap-2 rounded-[12px] border border-input bg-background px-4 text-left"
			>
				<span class="min-w-0 flex-1 truncate">{current}</span>
				<Icon name="chevron-down" class="size-4.5" />
			</button>
		{/snippet}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content align="start" sideOffset={6} class="rounded-lg">
		<DropdownMenu.RadioGroup bind:value={() => value, (v) => (value = v as T)}>
			{#each items as [key, text] (key)}
				<DropdownMenu.RadioItem value={key}>{text}</DropdownMenu.RadioItem>
			{/each}
		</DropdownMenu.RadioGroup>
	</DropdownMenu.Content>
</DropdownMenu.Root>
