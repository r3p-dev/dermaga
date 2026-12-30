<script lang="ts">
	import type { Snippet } from 'svelte'
	import type { IconName } from '#lib/icons.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import type { Tone } from '#lib/home.js'

	let {
		icon,
		tone,
		title,
		heading,
		detail,
		aside
	}: {
		icon: IconName
		tone: Tone | 'accent'
		title: string
		heading?: Snippet
		detail: Snippet
		aside?: Snippet
	} = $props()

	const TONES = {
		ok: 'bg-ok-bg text-ok',
		warn: 'bg-warn-bg text-warn',
		err: 'bg-err-bg text-err',
		muted: 'bg-secondary text-fg2',
		accent: 'bg-accent-soft text-accent-text'
	}
</script>

<li
	class="relative flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-border py-3.75 last:border-b-0"
>
	<span
		aria-hidden="true"
		class="grid size-10 shrink-0 place-items-center rounded-[12px] {TONES[
			tone
		]}"
	>
		<Icon name={icon} stroke={2} class="size-5" />
	</span>
	<div class="min-w-0 flex-1 basis-48">
		<b class="block font-semibold wrap-anywhere">
			{#if heading}{@render heading()}{:else}{title}{/if}
		</b>
		<span class="block text-sm wrap-anywhere text-muted-foreground">
			{@render detail()}
		</span>
	</div>
	{@render aside?.()}
</li>
