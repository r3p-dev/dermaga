<script lang="ts">
	import type { Snippet } from 'svelte'

	let {
		open = $bindable(false),
		children,
		class: className = 'mt-6'
	}: { open?: boolean; children: Snippet; class?: string } = $props()
</script>

<details bind:open class={['border-t border-border pt-4', className]}>
	<summary
		class="cursor-pointer rounded-sm font-semibold text-accent-text max-sm:min-h-11"
	>
		More options
	</summary>
	<div class="mt-4.5 grid grid-cols-1 gap-4.5">{@render children()}</div>
</details>
