<script lang="ts">
	import { ICONS, type IconName } from '#lib/icons.js'

	let {
		name,
		stroke = 1.8,
		class: className = ''
	}: { name: IconName; stroke?: number; class?: string } = $props()
</script>

<svg
	aria-hidden="true"
	viewBox="0 0 24 24"
	fill="none"
	stroke="currentColor"
	stroke-width={stroke}
	stroke-linecap="round"
	stroke-linejoin="round"
	class={['shrink-0', className]}
>
	<!-- Only constants of icons.ts end up here. -->
	{@html ICONS[name]}
</svg>
