<script lang="ts">
	import { checkDomainsAgain, getDomains, updateDomains } from '#lib/api.js'
	import type {
		DomainInput,
		DomainView,
		DomainsResponse
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Globe, Plus, RefreshCw } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import DomainRow from '../molecules/DomainRow.svelte'
	import EmptyState from '../atoms/EmptyState.svelte'

	let {
		appId
	}: {
		appId: string
	} = $props()

	let data = $state<DomainsResponse | null>(null)
	let loading = $state(true)
	let saving = $state(false)
	let checking = $state(false)
	let error = $state<string | null>(null)
	let newDomain = $state('')
	let newRole = $state<'primary' | 'alias' | 'redirect'>('alias')

	let panelDomainRefusal = $derived.by(() => {
		const pd = (data?.panel_domain || '')
			.trim()
			.replace(/\.$/, '')
			.toLowerCase()
		const host = newDomain.trim().replace(/\.$/, '').toLowerCase()
		if (pd && host && pd === host) {
			return `${pd} is the panel domain; it serves the dermaga panel and cannot serve an app.`
		}
		return null
	})

	async function load() {
		loading = true
		error = null
		try {
			data = await getDomains(appId)
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load domains'
		} finally {
			loading = false
		}
	}

	onMount(load)

	async function saveDomainsList(nextList: DomainInput[]) {
		if (!data) return
		saving = true
		error = null
		const res = await updateDomains(appId, {
			domains: nextList,
			path_prefix: data.path_prefix || '',
			strip_prefix: Boolean(data.strip_prefix)
		})
		saving = false
		if (!res.ok) {
			error = (res.fields && Object.values(res.fields)[0]) || res.error
			return
		}
		data = res.data
	}

	async function handleAdd(e: SubmitEvent) {
		e.preventDefault()
		const host = newDomain.trim().toLowerCase()
		if (!host || !data) return
		const existing: DomainInput[] = (data.domains || []).map((d) => ({
			domain: d.domain,
			role: newRole === 'primary' && d.role === 'primary' ? 'alias' : d.role
		}))
		const role = existing.length === 0 ? 'primary' : newRole
		await saveDomainsList([...existing, { domain: host, role }])
		if (!error) newDomain = ''
	}

	async function handleRemove(host: string) {
		if (!data) return
		const remaining: DomainInput[] = (data.domains || [])
			.filter((d) => d.domain !== host)
			.map((d) => ({ domain: d.domain, role: d.role }))
		await saveDomainsList(remaining)
	}

	async function handleCheckAgain() {
		checking = true
		error = null
		const res = await checkDomainsAgain(appId)
		checking = false
		if (!res.ok) {
			error = (res.fields && Object.values(res.fields)[0]) || res.error
			return
		}
		data = res.data
	}

	function dnsState(d: DomainView): string {
		return d.dns_verified ? 'verified' : 'pending'
	}

	function tlsState(d: DomainView): string {
		return d.certificate?.status || 'pending'
	}
</script>

<div class="space-y-4">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div>
			<h2 class="text-sm font-semibold tracking-tight text-foreground">
				Domains
			</h2>
			<p class="mt-0.5 text-[13px] text-muted-foreground">
				{#if data?.server_ip}
					Point A/AAAA records to <span class="font-mono text-foreground">
						{data.server_ip}
					</span> for automatic Let's Encrypt TLS.
				{:else}
					Custom hostnames and automatic TLS certificates via Traefik.
				{/if}
			</p>
		</div>

		<Button
			variant="outline"
			size="sm"
			onclick={handleCheckAgain}
			disabled={checking || loading}
			class="gap-1.5 text-xs"
		>
			<RefreshCw class="size-3.5 {checking ? 'animate-spin' : ''}" />
			<span>Check DNS &amp; TLS</span>
		</Button>
	</div>

	{#if error}
		<div
			role="alert"
			class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
		>
			{error}
		</div>
	{/if}

	<form
		onsubmit={handleAdd}
		class="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-card p-3 shadow-(--shadow-panel)"
	>
		<Input
			id="add-domain-input"
			bind:value={newDomain}
			placeholder="app.example.com"
			class="h-8 min-w-[220px] flex-1 font-mono text-xs"
		/>
		<select
			aria-label="Domain role"
			bind:value={newRole}
			class="h-8 rounded-md border border-input bg-card px-2.5 text-xs text-foreground"
		>
			<option value="primary">Primary</option>
			<option value="alias">Alias</option>
			<option value="redirect">Redirect to primary</option>
		</select>
		<Button
			type="submit"
			size="sm"
			class="h-8 gap-1.5 text-xs"
			disabled={saving || !newDomain.trim() || Boolean(panelDomainRefusal)}
		>
			<Plus class="size-3.5" />
			<span>Add domain</span>
		</Button>
	</form>

	{#if panelDomainRefusal}
		<div
			role="alert"
			class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
		>
			{panelDomainRefusal}
		</div>
	{/if}

	{#if loading}
		<div
			class="rounded-xl border border-border bg-card p-8 text-center text-[13px] text-muted-foreground"
		>
			Loading domains…
		</div>
	{:else if !data?.domains?.length}
		<EmptyState
			title="No domains attached"
			description="Add a domain above to route public HTTPS traffic to this service."
		>
			{#snippet icon()}
				<Globe class="size-5" />
			{/snippet}
		</EmptyState>
	{:else}
		<div
			class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)"
		>
			{#each data.domains as d (d.domain)}
				<DomainRow
					hostname={d.domain}
					primary={d.role === 'primary'}
					dnsStatus={dnsState(d)}
					tlsStatus={tlsState(d)}
					{checking}
					onCheck={handleCheckAgain}
					onRemove={() => handleRemove(d.domain)}
				/>
			{/each}
		</div>
	{/if}
</div>
