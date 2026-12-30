<script lang="ts">
	import { Input } from '#lib/components/ui/input/index.js'

	let {
		value = $bindable(''),
		label = 'Find in the log',
		class: className = 'sm:w-55'
	}: { value?: string; label?: string; class?: string } = $props()
</script>

<Input
	bind:value
	type="search"
	aria-label={label}
	placeholder={label}
	class={`h-9.5 text-sm max-sm:h-11 ${className}`}
/>
