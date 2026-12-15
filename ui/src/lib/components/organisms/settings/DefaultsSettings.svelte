<script lang="ts">
	import { getDefaults, updateDefaults } from '#lib/api.js'
	import type { HeaderRow } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Plus, Trash2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import FormField from '../../molecules/FormField.svelte'

	let loading = $state(true)
	let saving = $state(false)
	let error = $state<string | null>(null)
	let savedMsg = $state<string | null>(null)

	let memoryLimit = $state('512m')
	let cpuLimit = $state('1.0')
	let pidsLimit = $state(256)
	let rateLimitOff = $state(false)
	let rateAverage = $state(100)
	let rateBurst = $state(200)
	let headers = $state<HeaderRow[]>([])
	let appCount = $state(0)
	let appsUsingHeaders = $state(0)
	let appsUsingRateLimit = $state(0)
	let memError = $state<string | null>(null)

	onMount(async () => {
		try {
			const res = await getDefaults()
			const d = res.defaults
			appCount = res.app_count ?? 0
			appsUsingHeaders = res.apps_using_headers ?? 0
			appsUsingRateLimit = res.apps_using_rate_limit ?? 0
			memoryLimit = d.memory_limit || '512m'
			cpuLimit = d.cpu_limit || '1.0'
			pidsLimit = d.pids_limit || 256
			rateLimitOff = Boolean(d.rate_limit_off)
			rateAverage = d.rate_limit_average || 100
			rateBurst = d.rate_limit_burst || 200
			headers = d.headers ? [...d.headers] : []
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load defaults'
		} finally {
			loading = false
		}
	})

	async function handleSave(e: SubmitEvent) {
		e.preventDefault()
		saving = true
		error = null
		memError = null
		savedMsg = null
		const res = await updateDefaults({
			memory_limit: memoryLimit.trim(),
			cpu_limit: cpuLimit.trim(),
			pids_limit: Number(pidsLimit) || 256,
			rate_limit_off: rateLimitOff,
			rate_limit_average: Number(rateAverage) || 100,
			rate_limit_burst: Number(rateBurst) || 200,
			headers: headers.filter((h) => h.name.trim().length > 0)
		})
		saving = false
		if (!res.ok) {
			memError = res.fields?.memory_limit ?? null
			error = (res.fields && Object.values(res.fields)[0]) || res.error
			return
		}
		savedMsg = 'Server defaults updated.'
	}
</script>

{#if loading}
	<div
		class="rounded-xl border border-border bg-card p-8 text-center text-[13px] text-muted-foreground"
	>
		Loading defaults…
	</div>
{:else}
	<form onsubmit={handleSave} class="max-w-2xl space-y-6">
		{#if error}
			<div
				role="alert"
				class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
			>
				{error}
			</div>
		{/if}
		{#if savedMsg}
			<div
				class="rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok"
			>
				{savedMsg}
			</div>
		{/if}

		<section
			class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<h2 class="text-sm font-semibold text-foreground">New apps start with</h2>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
				<FormField label="Memory limit" forId="def-mem">
					<Input
						id="def-mem"
						bind:value={memoryLimit}
						aria-invalid={memError ? 'true' : undefined}
						class="font-mono text-[13px]"
					/>
				</FormField>
				<FormField label="CPU limit" forId="def-cpu">
					<Input
						id="def-cpu"
						bind:value={cpuLimit}
						class="font-mono text-[13px]"
					/>
				</FormField>
				<FormField label="PIDs limit" forId="def-pids">
					<Input
						id="def-pids"
						type="number"
						bind:value={pidsLimit}
						class="font-mono text-[13px]"
					/>
				</FormField>
			</div>
		</section>

		<section
			class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<div class="flex items-center justify-between">
				<div>
					<h2 class="text-sm font-semibold text-foreground">Rate limit</h2>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Default Traefik rate limiting applied to new apps. Used by {appsUsingRateLimit}
						of {appCount} apps.
					</p>
				</div>
				<div class="flex items-center gap-2 text-xs text-fg2">
					<Switch
						bind:checked={rateLimitOff}
						aria-label="Turn off default rate limit"
					/>
					<span>Disable default</span>
				</div>
			</div>
			{#if !rateLimitOff}
				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<FormField label="Requests / sec" forId="def-avg">
						<Input
							id="def-avg"
							type="number"
							bind:value={rateAverage}
							class="font-mono text-[13px]"
						/>
					</FormField>
					<FormField label="Burst" forId="def-burst">
						<Input
							id="def-burst"
							type="number"
							bind:value={rateBurst}
							class="font-mono text-[13px]"
						/>
					</FormField>
				</div>
			{/if}
		</section>

		<section
			class="space-y-3 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<div>
				<h2 class="text-sm font-semibold text-foreground">Security headers</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					Used by {appsUsingHeaders} of {appCount} apps. Apps with their own headers
					do not change.
				</p>
			</div>
			<div class="space-y-2">
				{#each headers as row, idx (idx)}
					<div class="flex items-center gap-2">
						<Input
							bind:value={row.name}
							aria-label={`Header name ${idx + 1}`}
							placeholder="Header-Name"
							class="h-8 flex-1 font-mono text-xs"
						/>
						<Input
							bind:value={row.value}
							aria-label={`Value of header ${idx + 1}`}
							placeholder="Value"
							class="h-8 flex-1 font-mono text-xs"
						/>
						<Button
							variant="ghost"
							size="icon-sm"
							onclick={() => (headers = headers.filter((_, i) => i !== idx))}
							aria-label="Remove header"
							class="text-muted-foreground hover:text-err"
						>
							<Trash2 class="size-3.5" />
						</Button>
					</div>
				{/each}
				<Button
					type="button"
					variant="outline"
					size="sm"
					onclick={() => (headers = [...headers, { name: '', value: '' }])}
					class="gap-1.5 text-xs"
				>
					<Plus class="size-3.5" />
					<span>Add header</span>
				</Button>
			</div>
		</section>

		<div class="flex justify-end">
			<Button type="submit" size="sm" disabled={saving}>
				{saving ? 'Saving…' : 'Save defaults'}
			</Button>
		</div>
	</form>
{/if}
