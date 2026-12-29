<script lang="ts">
	import { Button } from '#lib/components/ui/button/index.js'

	let { text, onRetry }: { text: string; onRetry: () => void } = $props()
</script>

<div
	role="alert"
	class="flex flex-wrap items-center gap-3 rounded-xl bg-err-bg px-6 py-4 text-err"
>
	<p class="min-w-0 flex-1 basis-60 wrap-anywhere">{text}</p>
	<Button variant="secondary" onclick={onRetry}>Try again</Button>
</div>
