<script lang="ts">
	// Response header rows (APP-3), shared by an app's Headers & Middleware tab and Settings ->
	// Defaults. An empty value removes that header from every response (for example Server).
	import type { HeaderRow } from '#lib/types/api.js'

	let {
		rows = $bindable(),
		errors = {},
		idPrefix,
		disabled = false
	}: {
		rows: HeaderRow[]
		errors?: Record<string, string>
		idPrefix: string
		disabled?: boolean
	} = $props()

	function add() {
		rows = [...rows, { name: '', value: '' }]
	}

	function remove(i: number) {
		rows = rows.filter((_, j) => j !== i)
	}
</script>

<div class="space-y-2">
	{#if rows.length === 0}
		<p class="text-xs text-stone-600 dark:text-stone-400">
			No headers: responses carry only what the app sends.
		</p>
	{/if}
	{#each rows as row, i (i)}
		{@const err = errors[`headers.${i}`]}
		<div class="space-y-1">
			<div class="flex flex-col gap-2 sm:flex-row sm:items-center">
				<label class="sr-only" for="{idPrefix}-name-{i}">
					Header name {i + 1}
				</label>
				<input
					id="{idPrefix}-name-{i}"
					type="text"
					bind:value={row.name}
					placeholder="Content-Security-Policy"
					spellcheck="false"
					autocomplete="off"
					{disabled}
					aria-invalid={err ? 'true' : undefined}
					aria-describedby={err ? `${idPrefix}-err-${i}` : undefined}
					class="w-full rounded-md border bg-white px-3 py-2 font-mono sm:w-72 sm:shrink-0 dark:bg-stone-950 {err
						? 'border-red-500'
						: 'border-stone-300 dark:border-stone-700'}"
				/>
				<label class="sr-only" for="{idPrefix}-value-{i}">
					Value of header {i + 1}
				</label>
				<input
					id="{idPrefix}-value-{i}"
					type="text"
					bind:value={row.value}
					placeholder="removed from responses"
					spellcheck="false"
					autocomplete="off"
					{disabled}
					class="w-full min-w-0 rounded-md border border-stone-300 bg-white px-3 py-2 font-mono dark:border-stone-700 dark:bg-stone-950"
				/>
				<button
					type="button"
					onclick={() => remove(i)}
					{disabled}
					aria-label="Remove header {row.name || i + 1}"
					class="w-fit shrink-0 rounded-md border border-stone-300 px-3 py-1.5 transition-colors hover:bg-stone-100 focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50 dark:border-stone-700 dark:hover:bg-stone-800"
				>
					Remove
				</button>
			</div>
			{#if err}
				<p id="{idPrefix}-err-{i}" class="text-red-700 dark:text-red-400">
					{err}
				</p>
			{/if}
		</div>
	{/each}
	{#if errors.headers}
		<p class="text-red-700 dark:text-red-400">{errors.headers}</p>
	{/if}
	<button
		type="button"
		onclick={add}
		{disabled}
		class="rounded-md border border-stone-300 px-3 py-1.5 font-medium transition-colors hover:bg-stone-100 focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50 dark:border-stone-700 dark:hover:bg-stone-800"
	>
		+ Add header
	</button>
	<p class="text-stone-600 dark:text-stone-400">
		Leave a value empty to remove that header from every response.
	</p>
</div>
