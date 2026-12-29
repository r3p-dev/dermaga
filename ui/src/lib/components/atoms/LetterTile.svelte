<script lang="ts">
	import { tileNumber } from '#lib/home.js'

	let {
		name,
		isDefault = false,
		class: className = ''
	}: {
		name: string
		isDefault?: boolean
		class?: string
	} = $props()

	const COLOUR = [
		'bg-tile-6',
		'bg-tile-1',
		'bg-tile-2',
		'bg-tile-3',
		'bg-tile-4',
		'bg-tile-5'
	]
</script>

<span
	aria-hidden="true"
	class={[
		'grid shrink-0 place-items-center font-bold text-white',
		COLOUR[isDefault ? 0 : tileNumber(name)],
		className
	]}
>
	{[...name][0] ?? '?'}
</span>
