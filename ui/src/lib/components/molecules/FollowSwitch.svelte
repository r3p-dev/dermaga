<script lang="ts">
	import { Switch } from '#lib/components/ui/switch/index.js'

	let { follow = $bindable(true) }: { follow?: boolean } = $props()
</script>

<div class="flex min-h-11 items-center gap-2 sm:min-h-0">
	<Switch bind:checked={follow} aria-label="Follow new lines" />
	<span aria-hidden="true" class="text-sm text-muted-foreground">Follow</span>
</div>
