<script lang="ts">
	let {
		checked = $bindable(false),
		title,
		text,
		id,
		disabled = false,
		onchange
	}: {
		checked?: boolean
		title: string
		text?: string
		id?: string
		disabled?: boolean
		onchange?: () => void
	} = $props()
</script>

<label class="flex min-h-11 items-start gap-3">
	<input
		type="checkbox"
		{id}
		{disabled}
		{onchange}
		bind:checked
		class="mt-0.5 size-5 shrink-0 accent-primary"
	/>
	<span class="min-w-0">
		<b class="font-semibold wrap-anywhere">{title}</b>
		{#if text}
			<span class="block text-sm wrap-anywhere text-muted-foreground">
				{text}
			</span>
		{/if}
	</span>
</label>
