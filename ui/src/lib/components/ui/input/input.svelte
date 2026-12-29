<script lang="ts">
	import { cn, type WithElementRef } from '#lib/utils.js'
	import type {
		HTMLInputAttributes,
		HTMLInputTypeAttribute
	} from 'svelte/elements'

	type InputType = Exclude<HTMLInputTypeAttribute, 'file'>

	type Props = WithElementRef<
		Omit<HTMLInputAttributes, 'type'> &
			(
				| { type: 'file'; files?: FileList | null }
				| { type?: InputType; files?: undefined }
			)
	>

	let {
		ref = $bindable(null),
		value = $bindable(),
		type,
		files = $bindable(),
		class: className,
		'data-slot': dataSlot = 'input',
		...restProps
	}: Props = $props()
</script>

{#if type === 'file'}
	<input
		bind:this={ref}
		data-slot={dataSlot}
		class={cn(
			'h-12 w-full min-w-0 rounded-[12px] border border-input bg-background px-4 py-1 text-base text-foreground file:mr-3 file:inline-flex file:h-9 file:items-center file:border-0 file:bg-transparent file:text-sm file:font-semibold file:text-foreground placeholder:text-muted-foreground disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-err',
			className
		)}
		type="file"
		bind:files
		bind:value
		{...restProps}
	/>
{:else}
	<input
		bind:this={ref}
		data-slot={dataSlot}
		class={cn(
			'h-12 w-full min-w-0 rounded-[12px] border border-input bg-background px-4 py-1 text-base text-foreground file:mr-3 file:inline-flex file:h-9 file:items-center file:border-0 file:bg-transparent file:text-sm file:font-semibold file:text-foreground placeholder:text-muted-foreground disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-err',
			className
		)}
		{type}
		bind:value
		{...restProps}
	/>
{/if}
