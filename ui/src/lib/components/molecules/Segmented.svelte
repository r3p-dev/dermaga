<script lang="ts" generics="T extends string">
	let {
		value = $bindable(),
		items,
		label,
		class: className = ''
	}: {
		value: T
		items: readonly (readonly [value: T, label: string])[]
		label: string
		class?: string
	} = $props()
</script>

<div
	role="group"
	aria-label={label}
	class={[
		'inline-flex max-w-full gap-1 overflow-x-auto rounded-[12px] bg-secondary p-1',
		className
	]}
>
	{#each items as [key, text] (key)}
		<button
			type="button"
			aria-pressed={value === key}
			onclick={() => (value = key)}
			class="h-9 shrink-0 rounded-sm px-4 text-sm font-semibold text-fg2 focus-visible:-outline-offset-3 aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm max-sm:h-11"
		>
			{text}
		</button>
	{/each}
</div>
