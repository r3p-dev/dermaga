<script lang="ts">
	import { pushToast } from '#lib/toast.svelte.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import IconTip from './IconTip.svelte'

	let {
		command,
		what = 'command',
		class: className = ''
	}: { command: string; what?: string; class?: string } = $props()

	async function copy() {
		try {
			await navigator.clipboard.writeText(command)
			pushToast('Copied', 'ok')
		} catch {
			pushToast('Not copied. The browser refused.', 'warn')
		}
	}
</script>

<div
	class={[
		'flex items-center gap-2 rounded-[12px] bg-secondary py-1.5 pr-1.5 pl-4 text-foreground',
		className
	]}
>
	<span
		class="max-h-32 min-w-0 flex-1 overflow-y-auto font-mono text-xs wrap-anywhere"
	>
		{command}
	</span>
	<IconTip label={`Copy ${what}`}>
		{#snippet children({ props })}
			<Button
				{...props}
				variant="ghost"
				size="icon"
				aria-label={`Copy ${what}`}
				onclick={copy}
			>
				<Icon name="copy" class="size-5" />
			</Button>
		{/snippet}
	</IconTip>
</div>
