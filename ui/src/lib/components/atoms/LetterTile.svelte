<script lang="ts">
	import { TILE } from '#lib/home.js'

	let {
		name,
		color,
		picture,
		class: className = ''
	}: {
		name: string
		color: string
		picture?: string // address of a website's own picture; without one the letter shows
		class?: string
	} = $props()

	let broken = $state<string>()
</script>

<span
	aria-hidden="true"
	data-picture={picture === undefined ? undefined : true}
	class={[
		'relative grid shrink-0 place-items-center overflow-hidden font-bold text-white',
		TILE[color] ?? 'bg-tile-6',
		className
	]}
>
	{[...name][0] ?? '?'}
	{#if picture && picture !== broken}
		<img
			src={picture}
			alt=""
			loading="lazy"
			class="absolute inset-0 size-full bg-background object-cover"
			onerror={() => (broken = picture)}
		/>
	{/if}
</span>
