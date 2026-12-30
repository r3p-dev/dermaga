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

<div data-slot="command-input-wrapper" class="mt-2 mb-2.5">
	<CommandPrimitive.Input {value} data-slot="command-input" {...restProps}>
		{#snippet child({ props })}
			<Input {...props} class={className} bind:value bind:ref />
		{/snippet}
	</CommandPrimitive.Input>
</div>
