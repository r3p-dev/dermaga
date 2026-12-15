<script lang="ts">
	import { cn } from '#lib/utils.js'

	let {
		color = '#7c78ee',
		class: className = ''
	}: {
		color?: string
		class?: string
	} = $props()
</script>

<span
	class={cn('inline-block size-2 shrink-0 rounded-[3px]', className)}
	style:background-color={color}
	aria-hidden="true"
></span>
