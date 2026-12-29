<script lang="ts">
	import { Command as CommandPrimitive } from 'bits-ui'
	import { Input } from '#lib/components/ui/input/index.js'

	let {
		ref = $bindable(null),
		class: className,
		value = $bindable(''),
		...restProps
	}: CommandPrimitive.InputProps = $props()
</script>

<!-- p-1.5 leaves room for the focus outline inside the clipped command box. -->
<div data-slot="command-input-wrapper" class="p-1.5">
	<CommandPrimitive.Input {value} data-slot="command-input" {...restProps}>
		{#snippet child({ props })}
			<Input {...props} class={className} bind:value bind:ref />
		{/snippet}
	</CommandPrimitive.Input>
</div>
