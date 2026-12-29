<script lang="ts" generics="T extends string">
	let {
		value = $bindable(),
		items,
		label
	}: {
		value: T
		items: readonly (readonly [value: T, title: string, text: string])[]
		label: string
	} = $props()
</script>

<div
	role="group"
	aria-label={label}
	class="grid grid-cols-1 gap-3 sm:grid-cols-2"
>
	{#each items as [key, title, text] (key)}
		<button
			type="button"
			aria-pressed={value === key}
			onclick={() => (value = key)}
			class="block w-full rounded-lg border-2 border-border bg-background px-4.5 py-4 text-left text-foreground hover:border-primary aria-pressed:border-primary aria-pressed:bg-accent-soft"
		>
			<b class="block font-semibold">{title}</b>
			<span class="block text-sm/6 text-muted-foreground">{text}</span>
		</button>
	{/each}
</div>
