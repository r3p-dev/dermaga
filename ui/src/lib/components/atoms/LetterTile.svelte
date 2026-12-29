<script lang="ts">
	import { TILE } from '#lib/home.js'

	let {
		name,
		color,
		picture = false,
		class: className = ''
	}: {
		name: string
		color: string
		picture?: boolean // stands in for the picture of a website
		class?: string
	} = $props()
</script>

<span
	aria-hidden="true"
	data-picture={picture || undefined}
	class={[
		'grid shrink-0 place-items-center font-bold text-white',
		TILE[color] ?? 'bg-tile-6',
		className
	]}
>
	{[...name][0] ?? '?'}
</span>
