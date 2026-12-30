<script lang="ts">
	import type { Snippet } from 'svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import type { IconName } from '#lib/icons.js'

	let {
		tone = 'ok',
		icon,
		title,
		text,
		phoneText = text,
		children
	}: {
		tone?: 'ok' | 'warn' | 'err' | 'muted' | 'accent'
		icon: IconName
		title: string
		text?: string
		phoneText?: string
		children?: Snippet
	} = $props()

	const TONE = {
		ok: 'bg-ok-bg text-ok',
		warn: 'bg-warn-bg text-warn',
		err: 'bg-err-bg text-err',
		muted: 'bg-muted-bg text-muted-ink',
		accent: 'bg-accent-soft text-accent-text'
	}
</script>

<li
	class="flex items-center gap-4 border-b border-border py-3.75 last:border-b-0"
>
	<span
		class={[
			'grid size-10 shrink-0 place-items-center rounded-[12px]',
			TONE[tone]
		]}
	>
		<Icon name={icon} stroke={2} class="size-5" />
	</span>
	<span class="min-w-0 flex-1">
		<b class="block font-semibold wrap-anywhere">{title}</b>
		{#if text}
			<span class="block text-sm wrap-anywhere text-muted-foreground">
				<span class="max-sm:hidden">{text}</span>
				<span class="sm:hidden">{phoneText}</span>
			</span>
		{/if}
	</span>
	{@render children?.()}
</li>
