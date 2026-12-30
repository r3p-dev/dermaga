<script lang="ts">
	import Icon from './Icon.svelte'
	import { cn } from '#lib/utils.js'

	let {
		kind,
		size = 'md',
		class: className = ''
	}: {
		kind: 'website' | 'private' | 'database'
		size?: 'sm' | 'md'
		class?: string
	} = $props()

	const ICON = {
		website: 'globe',
		private: 'box',
		database: 'database'
	} as const
</script>

<span
	class={cn(
		'inline-flex shrink-0 items-center justify-center bg-accent-soft text-accent-text',
		size === 'sm' ? 'size-9.5 rounded-[10px]' : 'size-13 rounded-[13px]',
		className
	)}
	aria-hidden="true"
>
	<Icon name={ICON[kind]} class={size === 'sm' ? 'size-4.5' : 'size-1/2'} />
</span>
