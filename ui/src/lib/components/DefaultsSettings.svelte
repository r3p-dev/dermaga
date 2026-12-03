<script lang="ts">
	// Settings -> Defaults (APP-11, mockup in the M8 plan): resource limits new apps start with, and
	// the response headers and rate limit of every app that does not set its own. Saving rewrites
	// 00-global.yml and checks through Traefik that it is live before it is stored (APP-10).
	import { getDefaults, updateDefaults } from '#lib/api.js'
	import HeaderListEditor from '#lib/components/HeaderListEditor.svelte'
	import type { DefaultsResponse, HeaderRow } from '#lib/types/api.js'
	import { onMount } from 'svelte'

	let data = $state<DefaultsResponse | null>(null)
	let loadErr = $state<string | null>(null)
	let busy = $state(false)
	let err = $state<string | null>(null)
	let msg = $state<string | null>(null)
	let fields = $state<Record<string, string>>({})

	let memory = $state('')
	let cpu = $state('')
	let pids = $state(128)
	let rows = $state<HeaderRow[]>([])
	let rateOff = $state(false)
	let rateAverage = $state(100)
	let rateBurst = $state(200)

	onMount(async () => {
		try {
			apply(await getDefaults())
		} catch (e) {
			loadErr =
				e instanceof Error ? e.message : 'Failed to load the server defaults'
		}
	})

	function apply(res: DefaultsResponse) {
		data = res
		const d = res.defaults
		memory = d.memory_limit
		cpu = d.cpu_limit
		pids = d.pids_limit
		rows = d.headers.map((h) => ({ ...h }))
		rateOff = d.rate_limit_off
		rateAverage = d.rate_limit_average
		rateBurst = d.rate_limit_burst
	}

	async function save(e: SubmitEvent) {
		e.preventDefault()
		busy = true
		err = null
		msg = null
		fields = {}
		const res = await updateDefaults({
			headers: rows,
			rate_limit_off: rateOff,
			rate_limit_average: Number(rateAverage),
			rate_limit_burst: Number(rateBurst),
			memory_limit: memory.trim(),
			cpu_limit: cpu.trim(),
			pids_limit: Number(pids)
		})
		busy = false
		if (res.ok) {
			apply(res.data)
			msg = 'Saved and live.'
		} else {
			if (res.fields) fields = res.fields
			err = res.fields ? 'Check the highlighted fields.' : res.error
		}
	}

	function used(n: number, total: number): string {
		return `Used by ${n} of ${total} app${total === 1 ? '' : 's'}`
	}

	const input =
		'rounded-md border bg-white px-3 py-2 dark:bg-stone-950 border-stone-300 dark:border-stone-700'
</script>

{#snippet fieldError(id: string, e: string | undefined)}
	{#if e}
		<p {id} class="text-red-700 dark:text-red-400">{e}</p>
	{/if}
{/snippet}

{#if loadErr}
	<p role="alert" class="text-sm text-red-700 dark:text-red-400">{loadErr}</p>
{:else if !data}
	<p class="text-sm text-stone-600 dark:text-stone-400">
		Loading the server defaults...
	</p>
{:else}
	<form
		onsubmit={save}
		class="space-y-6 rounded-xl border border-stone-200 bg-white p-6 text-xs shadow-sm dark:border-stone-800 dark:bg-stone-900"
	>
		<div class="flex items-center justify-between gap-3">
			<h2 class="text-base font-semibold">Defaults</h2>
			<button
				type="submit"
				disabled={busy}
				class="rounded-lg bg-brand-primary px-4 py-2 font-medium text-brand-btn-text shadow-sm transition-colors hover:bg-brand-hover focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50"
			>
				{busy ? 'Saving...' : 'Save defaults'}
			</button>
		</div>
		{#if busy}
			<p role="status" class="text-stone-600 dark:text-stone-400">
				Saving the defaults... checking that Traefik serves them.
			</p>
		{/if}

		<fieldset class="space-y-2">
			<legend class="mb-1 text-sm font-semibold">New apps start with</legend>
			<div class="flex flex-wrap items-start gap-4">
				<div class="space-y-1">
					<label for="def-memory" class="block font-medium">Memory</label>
					<input
						id="def-memory"
						type="text"
						bind:value={memory}
						aria-invalid={fields.memory_limit ? 'true' : undefined}
						aria-describedby={fields.memory_limit
							? 'def-memory-err'
							: undefined}
						class="w-28 {input} font-mono"
					/>
					{@render fieldError('def-memory-err', fields.memory_limit)}
				</div>
				<div class="space-y-1">
					<label for="def-cpu" class="block font-medium">CPU</label>
					<input
						id="def-cpu"
						type="text"
						bind:value={cpu}
						aria-invalid={fields.cpu_limit ? 'true' : undefined}
						aria-describedby={fields.cpu_limit ? 'def-cpu-err' : undefined}
						class="w-28 {input} font-mono"
					/>
					{@render fieldError('def-cpu-err', fields.cpu_limit)}
				</div>
				<div class="space-y-1">
					<label for="def-pids" class="block font-medium">Processes</label>
					<input
						id="def-pids"
						type="number"
						min="16"
						bind:value={pids}
						aria-invalid={fields.pids_limit ? 'true' : undefined}
						aria-describedby={fields.pids_limit ? 'def-pids-err' : undefined}
						class="w-28 {input}"
					/>
					{@render fieldError('def-pids-err', fields.pids_limit)}
				</div>
			</div>
			<p class="text-stone-600 dark:text-stone-400">
				Existing apps keep their own limits (app → Settings).
			</p>
		</fieldset>

		<fieldset class="space-y-2">
			<legend class="mb-1 text-sm font-semibold">Security headers</legend>
			<p class="text-stone-600 dark:text-stone-400">
				{used(data.apps_using_headers, data.app_count)}. Apps with their own
				headers do not change.
			</p>
			<HeaderListEditor
				bind:rows
				errors={fields}
				idPrefix="def-header"
				disabled={busy}
			/>
		</fieldset>

		<fieldset class="space-y-2">
			<legend class="mb-1 text-sm font-semibold">
				Rate limit (per visitor IP)
			</legend>
			<p class="text-stone-600 dark:text-stone-400">
				{used(data.apps_using_rate_limit, data.app_count)}.
			</p>
			<div class="flex flex-wrap items-center gap-2">
				<label class="sr-only" for="def-rate-average">
					Requests per second
				</label>
				<input
					id="def-rate-average"
					type="number"
					min="1"
					bind:value={rateAverage}
					disabled={rateOff}
					aria-invalid={fields.rate_limit ? 'true' : undefined}
					aria-describedby={fields.rate_limit ? 'def-rate-err' : undefined}
					class="w-24 {input} disabled:opacity-50"
				/>
				<span>per second, burst</span>
				<label class="sr-only" for="def-rate-burst">Burst</label>
				<input
					id="def-rate-burst"
					type="number"
					min="1"
					bind:value={rateBurst}
					disabled={rateOff}
					class="w-24 {input} disabled:opacity-50"
				/>
				<label class="flex items-center gap-2 sm:ml-4">
					<input type="checkbox" bind:checked={rateOff} class="size-4" />
					Off
				</label>
			</div>
			{@render fieldError('def-rate-err', fields.rate_limit)}
		</fieldset>

		{#if err}
			<p
				role="alert"
				class="rounded-md border border-red-200 bg-red-50 p-3 text-red-800 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300"
			>
				{err}
			</p>
		{:else if msg && !busy}
			<p role="status" class="text-emerald-800 dark:text-emerald-300">{msg}</p>
		{/if}
	</form>
{/if}
