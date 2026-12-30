<script lang="ts">
	import type { Snippet } from 'svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import type { IconName } from '#lib/icons.js'

	let {
		title,
		text,
		icon,
		tone = 'muted',
		mono = false,
		children
	}: {
		title: string
		text: string
		icon?: IconName
		tone?: 'ok' | 'err' | 'muted'
		mono?: boolean
		children: Snippet
	} = $props()

	const TONE = {
		ok: 'bg-ok-bg text-ok',
		err: 'bg-err-bg text-err',
		muted: 'bg-accent-soft text-accent-text'
	}
</script>

<li
	class="flex flex-wrap items-center gap-x-4 gap-y-3 border-b border-border py-3.75 last:border-b-0"
>
	{#if icon}
		<span
			class={[
				'grid size-10 shrink-0 place-items-center rounded-lg',
				TONE[tone]
			]}
		>
			<Icon name={icon} stroke={2} class="size-5" />
		</span>
	{/if}
	<span class="min-w-0 flex-1 basis-40">
		<b class="block font-semibold">{title}</b>
		<span
			class={[
				'block wrap-anywhere text-muted-foreground',
				mono ? 'font-mono text-xs' : 'text-sm'
			]}
		>
			{text}
		</span>
	</span>
	<div class="flex items-center gap-3">{@render children()}</div>
</li>
