<script lang="ts">
	import { onMount } from 'svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'

	// `since`: when the data on screen was loaded; null when there is none.
	let {
		since,
		onRetry
	}: {
		since: number | null
		onRetry: () => Promise<void> | void
	} = $props()

	let now = $state(Date.now())
	let trying = $state(false)

	onMount(() => {
		const timer = setInterval(() => (now = Date.now()), 1000)
		return () => clearInterval(timer)
	})

	let age = $derived.by(() => {
		if (since === null) return ''
		const s = Math.max(1, Math.round((now - since) / 1000))
		if (s < 60) return `${s} ${s === 1 ? 'second' : 'seconds'}`
		const m = Math.round(s / 60)
		return `${m} ${m === 1 ? 'minute' : 'minutes'}`
	})

	async function retry() {
		trying = true
		await onRetry()
		trying = false
	}
</script>

<section
	role="alert"
	class="flex flex-wrap items-center gap-x-5 gap-y-3 rounded-xl bg-warn-bg px-6 py-4.5"
>
	<Icon name="server" class="size-7.5 shrink-0 text-warn" />
	<div class="min-w-0 flex-1 basis-60">
		<h2 class="text-lg font-bold">No connection to the server</h2>
		<p class="text-fg2">
			{#if age}You see what we knew {age} ago.{/if}
			Your websites may still work.
		</p>
	</div>
	<Button
		onclick={retry}
		disabled={trying}
		class="bg-background text-foreground hover:bg-muted-bg"
	>
		{trying ? 'Trying…' : 'Try again'}
	</Button>
</section>
