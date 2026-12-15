<script lang="ts">
	import { Search } from '@lucide/svelte'
	import Kbd from '../atoms/Kbd.svelte'
	import { cn } from '#lib/utils.js'

	let {
		onclick,
		placeholder = 'Search or jump to…',
		class: className = ''
	}: {
		onclick: () => void
		placeholder?: string
		class?: string
	} = $props()
</script>

<button
	type="button"
	{onclick}
	class={cn(
		'flex h-[34px] w-full items-center gap-2 rounded-md border border-border bg-card px-2.5 text-[13px] text-muted-foreground transition hover:bg-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
		className
	)}
>
	<Search class="size-[15px] shrink-0" />
	<span class="flex-1 truncate text-left">{placeholder}</span>
	<Kbd>⌘K</Kbd>
</button>
