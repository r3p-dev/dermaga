<script lang="ts">
	import { getRouting, updateHeaders, updateMiddleware } from '#lib/api.js'
	import type { HeaderRow, RoutingResponse } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Plus, Trash2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import FormField from '../molecules/FormField.svelte'

	let {
		appId
	}: {
		appId: string
	} = $props()

	let routing = $state<RoutingResponse | null>(null)
	let loading = $state(true)
	let error = $state<string | null>(null)
	let savedMsg = $state<string | null>(null)

	// Headers state
	let ownHeaders = $state(false)
	let headers = $state<HeaderRow[]>([])
	let savingHeaders = $state(false)

	// Middleware state
	let compress = $state(true)
	let rateLimit = $state<'default' | 'custom' | 'off'>('default')
	let rateAverage = $state(100)
	let rateBurst = $state(200)
	let maxBodyMb = $state(0)
	let ipAllowlistText = $state('')
	let savingMw = $state(false)

	onMount(async () => {
		try {
			const r = await getRouting(appId)
			routing = r
			ownHeaders = r.own_headers
			headers = r.headers?.length
				? [...r.headers]
				: [...(r.default_headers || [])]
			compress = r.compress
			rateLimit = (r.rate_limit as 'default' | 'custom' | 'off') || 'default'
			rateAverage = r.rate_average || 100
			rateBurst = r.rate_burst || 200
			maxBodyMb = r.max_body_mb || 0
			ipAllowlistText = (r.ip_allowlist || []).join(', ')
		} catch (err) {
			error =
				err instanceof Error ? err.message : 'Failed to load routing settings'
		} finally {
			loading = false
		}
	})

	async function saveHeaders() {
		savingHeaders = true
		error = null
		savedMsg = null
		const res = await updateHeaders(appId, {
			own_headers: ownHeaders,
			headers: headers.filter((h) => h.name.trim().length > 0)
		})
		savingHeaders = false
		if (!res.ok) {
			error = (res.fields && Object.values(res.fields)[0]) || res.error
			return
		}
		routing = res.data
		savedMsg = 'Security headers saved.'
	}

	async function saveMiddleware(e: SubmitEvent) {
		e.preventDefault()
		savingMw = true
		error = null
		savedMsg = null
		const res = await updateMiddleware(appId, {
			compress,
			rate_limit: rateLimit,
			rate_average: Number(rateAverage) || 100,
			rate_burst: Number(rateBurst) || 200,
			basic_auth: (routing?.basic_auth || []).map((u) => ({
				username: u.username,
				password: ''
			})),
			ip_allowlist: ipAllowlistText
				.split(',')
				.map((s) => s.trim())
				.filter(Boolean),
			max_body_mb: Number(maxBodyMb) || 0
		})
		savingMw = false
		if (!res.ok) {
			error = (res.fields && Object.values(res.fields)[0]) || res.error
			return
		}
		routing = res.data
		savedMsg = 'Middleware settings saved.'
	}
</script>

{#if loading}
	<div
		class="rounded-xl border border-border bg-card p-6 text-[13px] text-muted-foreground"
	>
		Loading headers &amp; middleware…
	</div>
{:else}
	<div class="space-y-6">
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

		<!-- Security headers -->
		<section
			class="space-y-4 rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
		>
			<div class="flex items-center justify-between gap-4">
				<div>
					<h3 class="text-sm font-semibold text-foreground">
						Security headers
					</h3>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Override server default response headers for this service.
					</p>
				</div>
				<div class="flex items-center gap-2 text-xs text-fg2">
					<Switch
						bind:checked={ownHeaders}
						aria-label="Use custom response headers"
					/>
					<span>Custom headers</span>
				</div>
			</div>

			{#if ownHeaders}
				<div class="space-y-2">
					{#each headers as row, idx (idx)}
						<div class="flex items-center gap-2">
							<Input
								bind:value={row.name}
								placeholder="Header-Name"
								class="h-8 flex-1 font-mono text-xs"
							/>
							<Input
								bind:value={row.value}
								placeholder="Value (empty removes)"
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
						variant="outline"
						size="sm"
						onclick={() => (headers = [...headers, { name: '', value: '' }])}
						class="gap-1.5 text-xs"
					>
						<Plus class="size-3.5" />
						<span>Add header</span>
					</Button>
				</div>
			{/if}

			<div class="flex justify-end border-t border-border pt-3">
				<Button size="sm" onclick={saveHeaders} disabled={savingHeaders}>
					{savingHeaders ? 'Saving…' : 'Save headers'}
				</Button>
			</div>
		</section>

		<!-- Middleware -->
		<form
			onsubmit={saveMiddleware}
			class="space-y-4 rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
		>
			<div class="flex items-center justify-between gap-4">
				<div>
					<h3 class="text-sm font-semibold text-foreground">Middleware</h3>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Traefik compression, rate limiting, and IP allowlisting.
					</p>
				</div>
				<div class="flex items-center gap-2 text-xs text-fg2">
					<Switch
						bind:checked={compress}
						aria-label="Enable gzip and zstd compression"
					/>
					<span>Gzip / Brotli</span>
				</div>
			</div>

			<div class="grid grid-cols-1 gap-4 md:grid-cols-3">
				<FormField label="Rate limit" forId="mw-rate">
					<select
						id="mw-rate"
						bind:value={rateLimit}
						class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground"
					>
						<option value="default">Use server default</option>
						<option value="custom">Custom</option>
						<option value="off">Off</option>
					</select>
				</FormField>

				{#if rateLimit === 'custom'}
					<FormField label="Requests / sec" forId="mw-avg">
						<Input
							id="mw-avg"
							type="number"
							bind:value={rateAverage}
							class="font-mono text-[13px]"
						/>
					</FormField>
					<FormField label="Burst" forId="mw-burst">
						<Input
							id="mw-burst"
							type="number"
							bind:value={rateBurst}
							class="font-mono text-[13px]"
						/>
					</FormField>
				{/if}

				<FormField label="Max body (MB)" forId="mw-body" hint="0 = unlimited">
					<Input
						id="mw-body"
						type="number"
						bind:value={maxBodyMb}
						class="font-mono text-[13px]"
					/>
				</FormField>
			</div>

			<FormField
				label="IP allowlist"
				forId="mw-ips"
				hint="Comma-separated CIDR blocks (leave empty to allow all)."
			>
				<Input
					id="mw-ips"
					bind:value={ipAllowlistText}
					placeholder="10.0.0.0/8, 192.168.1.0/24"
					class="font-mono text-[13px]"
				/>
			</FormField>

			<div class="flex justify-end border-t border-border pt-3">
				<Button type="submit" size="sm" disabled={savingMw}>
					{savingMw ? 'Saving…' : 'Save middleware'}
				</Button>
			</div>
		</form>
	</div>
{/if}
