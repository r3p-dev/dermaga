<script lang="ts">
	import { downloadText, type LogLine } from '#lib/logs.js'

	let {
		lines,
		follow = $bindable(true),
		find = '',
		emptyText = 'No lines yet.',
		class: className = 'h-77.5'
	}: {
		lines: LogLine[]
		follow?: boolean
		find?: string
		emptyText?: string
		class?: string
	} = $props()

	let box = $state<HTMLElement | null>(null)
	// Our own scrolling must not count as the reader's.
	let own = false

	let shown = $derived.by(() => {
		const q = find.trim().toLowerCase()
		return q ? lines.filter((l) => l.text.toLowerCase().includes(q)) : lines
	})

	$effect(() => {
		if (!box || !follow || shown.length === 0) return
		const end = box.scrollHeight - box.clientHeight
		if (Math.abs(box.scrollTop - end) < 1) return
		own = true
		box.scrollTop = end
	})

	function onscroll() {
		if (own || !box) {
			own = false
			return
		}
		if (box.scrollHeight - box.scrollTop - box.clientHeight > 24) follow = false
	}

	export function download(name: string) {
		downloadText(name, shown)
	}

	const LEVEL = {
		plain: 'text-log-fg',
		ok: 'text-log-ok',
		warn: 'text-log-warn',
		err: 'text-log-err'
	}
</script>

<!-- A keyboard needs the focus to scroll it. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div
	bind:this={box}
	{onscroll}
	tabindex="0"
	role="log"
	aria-live="off"
	aria-label="Log"
	class={[
		'overflow-auto rounded-[16px] bg-log-bg px-5.5 py-4.5 font-mono text-xs/[1.55] text-log-fg',
		className
	]}
>
	{#each shown as line, i (i)}
		<div class="flex gap-4.5 py-0.75">
			{#if line.time}<span class="shrink-0 text-log-dim">{line.time}</span>{/if}
			<span class={['wrap-anywhere whitespace-pre-wrap', LEVEL[line.level]]}>
				{line.text}
			</span>
		</div>
	{:else}
		<p class="text-log-dim">{find.trim() ? 'No line matches.' : emptyText}</p>
	{/each}
</div>
