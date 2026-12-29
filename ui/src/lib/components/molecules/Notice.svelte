<script lang="ts">
	import type { Snippet } from 'svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import type { IconName } from '#lib/icons.js'

	let {
		tone = 'muted',
		icon = 'alert',
		title,
		text,
		phoneText,
		alert = false,
		children,
		class: className = ''
	}: {
		tone?: 'ok' | 'warn' | 'err' | 'muted'
		icon?: IconName
		title?: string
		text?: string
		/** Said on a phone instead of the title and the text. */
		phoneText?: string
		alert?: boolean
		children?: Snippet
		class?: string
	} = $props()

	const TONE = {
		ok: ['bg-ok-bg', 'text-ok'],
		warn: ['bg-warn-bg', 'text-warn'],
		err: ['bg-err-bg', 'text-err'],
		muted: ['bg-secondary', 'text-accent-text']
	}
</script>

<div
	role={alert ? 'alert' : undefined}
	class={[
		'flex flex-wrap items-center gap-x-4 gap-y-3 rounded-[16px] px-5 py-4',
		TONE[tone][0],
		className
	]}
>
	<Icon name={icon} class={`mb-1.75 size-6 ${TONE[tone][1]}`} />
	{#if title || text || phoneText}
		<div class="min-w-0 flex-1 basis-60 wrap-anywhere text-fg2">
			{#if phoneText}<span class="sm:hidden">{phoneText}</span>{/if}
			<span class={[phoneText && 'max-sm:hidden']}>
				{#if title}<b class="font-semibold text-foreground">{title}</b>{/if}
				{text}
			</span>
		</div>
	{/if}
	{@render children?.()}
</div>
