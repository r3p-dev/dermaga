<script lang="ts">
	import { Check, Copy, Pause, Play, Search, Trash2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import LogLine from '../molecules/LogLine.svelte'
	import { cn } from '#lib/utils.js'

	export interface LogEntry {
		id?: string | number
		timestamp?: string
		stream?: string
		message: string
	}

	let {
		lines = [],
		streaming = false,
		follow = $bindable(true),
		emptyText = 'Waiting for log output…',
		onToggleFollow,
		onClear,
		class: className = ''
	}: {
		lines: LogEntry[]
		streaming?: boolean
		follow?: boolean
		emptyText?: string
		onToggleFollow?: () => void
		onClear?: () => void
		class?: string
	} = $props()

	let filter = $state('')
	let copied = $state(false)
	let viewport = $state<HTMLDivElement | null>(null)

	let filteredLines = $derived.by(() => {
		const q = filter.trim().toLowerCase()
		if (!q) return lines
		return lines.filter((l) => l.message.toLowerCase().includes(q))
	})

	$effect(() => {
		// Re-run when filteredLines length or follow changes
		const count = filteredLines.length
		if (follow && count > 0 && viewport) {
			viewport.scrollTop = viewport.scrollHeight
		}
	})

	async function copyAll() {
		const text = filteredLines
			.map((l) => [l.timestamp, l.message].filter(Boolean).join(' '))
			.join('\n')
		await navigator.clipboard.writeText(text)
		copied = true
		setTimeout(() => {
			copied = false
		}, 1500)
	}
</script>

<div
	class={cn(
		'flex flex-col overflow-hidden rounded-xl border border-border bg-log-bg text-log-fg shadow-(--shadow-panel)',
		className
	)}
>
	<!-- Toolbar -->
	<div
		class="flex flex-wrap items-center justify-between gap-2 border-b border-white/10 px-3 py-2"
	>
		<div class="relative min-w-[180px] flex-1 sm:max-w-[260px]">
			<Search
				class="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-log-dim"
			/>
			<Input
				bind:value={filter}
				placeholder="Filter logs…"
				class="h-7 border-white/10 bg-white/5 pl-8 font-mono text-xs text-log-fg placeholder:text-log-dim"
			/>
		</div>

		<div class="flex items-center gap-1.5">
			{#if streaming}
				<span
					class="mr-1 inline-flex items-center gap-1.5 text-[11px] font-medium text-log-fg"
				>
					<span class="size-1.5 animate-pulse rounded-full bg-ok"></span>
					Live
				</span>
			{/if}

			<Button
				variant="ghost"
				size="sm"
				onclick={() => {
					follow = !follow
					onToggleFollow?.()
				}}
				class="h-7 gap-1.5 px-2 text-xs text-log-fg hover:bg-white/10 hover:text-white"
			>
				{#if follow}
					<Pause class="size-3.5" />
					<span>Pause</span>
				{:else}
					<Play class="size-3.5" />
					<span>Follow</span>
				{/if}
			</Button>

			<Button
				variant="ghost"
				size="sm"
				onclick={copyAll}
				class="h-7 gap-1.5 px-2 text-xs text-log-fg hover:bg-white/10 hover:text-white"
			>
				{#if copied}
					<Check class="size-3.5 text-ok" />
					<span>Copied</span>
				{:else}
					<Copy class="size-3.5" />
					<span>Copy</span>
				{/if}
			</Button>

			{#if onClear}
				<Button
					variant="ghost"
					size="icon-sm"
					onclick={onClear}
					aria-label="Clear logs"
					class="size-7 text-log-dim hover:bg-white/10 hover:text-white"
				>
					<Trash2 class="size-3.5" />
				</Button>
			{/if}
		</div>
	</div>

	<!-- Terminal viewport -->
	<div
		bind:this={viewport}
		class="max-h-[520px] min-h-[280px] overflow-y-auto py-2"
	>
		{#if filteredLines.length === 0}
			<div class="px-4 py-8 font-mono text-xs text-log-dim">
				{filter ? 'No log lines match your filter.' : emptyText}
			</div>
		{:else}
			{#each filteredLines as line, idx (line.id ?? idx)}
				<LogLine
					timestamp={line.timestamp}
					stream={line.stream}
					message={line.message}
					highlighted={Boolean(filter.trim())}
				/>
			{/each}
		{/if}
	</div>
</div>
