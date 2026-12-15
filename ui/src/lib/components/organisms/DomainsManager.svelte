<script lang="ts">
	import {
		checkDomainDNS,
		checkDomainsAgain,
		getDomains,
		updateDomains
	} from '#lib/api.js'
	import type {
		DomainCheckResponse,
		DomainInput,
		DomainView,
		DomainsResponse
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Globe, Plus, RefreshCw } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import DomainRow from '../molecules/DomainRow.svelte'
	import EmptyState from '../atoms/EmptyState.svelte'
	import FormField from '../molecules/FormField.svelte'

	let {
		appId
	}: {
		appId: string
	} = $props()

	let data = $state<DomainsResponse | null>(null)
	let loading = $state(true)
	let saving = $state(false)
	let checking = $state(false)
	let checkingNewDns = $state(false)
	let newDnsResult = $state<DomainCheckResponse | null>(null)
	let error = $state<string | null>(null)
	let statusMsg = $state<string | null>(null)
	let prefixError = $state<string | null>(null)
	let newDomain = $state('')
	let newRole = $state<'primary' | 'alias' | 'redirect'>('alias')
	let alsoWww = $state(false)
	let pathPrefix = $state('')
	let stripPrefix = $state(false)

	let cleanNewHost = $derived(newDomain.trim().replace(/\.$/, '').toLowerCase())
	let showWwwOption = $derived(
		Boolean(cleanNewHost) && !cleanNewHost.startsWith('www.')
	)

	let panelDomainRefusal = $derived.by(() => {
		const pd = (data?.panel_domain || '')
			.trim()
			.replace(/\.$/, '')
			.toLowerCase()
		if (!pd || !cleanNewHost) return null
		if (pd === cleanNewHost || (alsoWww && pd === `www.${cleanNewHost}`)) {
			return `${pd} is the panel domain; it serves the dermaga panel and cannot serve an app.`
		}
		return null
	})

	async function load() {
		loading = true
		error = null
		try {
			const res = await getDomains(appId)
			data = res
			pathPrefix = res.path_prefix || ''
			stripPrefix = Boolean(res.strip_prefix)
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load domains'
		} finally {
			loading = false
		}
	}

	onMount(load)

	async function saveDomainsList(
		nextList: DomainInput[],
		nextPrefix = pathPrefix,
		nextStrip = stripPrefix
	): Promise<boolean> {
		if (!data) return false
		saving = true
		error = null
		prefixError = null
		statusMsg = null
		const res = await updateDomains(appId, {
			domains: nextList,
			path_prefix: nextPrefix,
			strip_prefix: nextStrip
		})
		saving = false
		if (!res.ok) {
			prefixError = res.fields?.path_prefix ?? null
			error = (res.fields && Object.values(res.fields)[0]) || res.error
			return false
		}
		data = res.data
		pathPrefix = res.data.path_prefix || ''
		stripPrefix = Boolean(res.data.strip_prefix)
		return true
	}

	async function handleAdd(e: SubmitEvent) {
		e.preventDefault()
		const host = cleanNewHost
		if (!host || !data) return
		const existing: DomainInput[] = (data.domains || []).map((d) => ({
			domain: d.domain,
			role: newRole === 'primary' && d.role === 'primary' ? 'alias' : d.role
		}))
		const role = existing.length === 0 ? 'primary' : newRole
		const toAdd: DomainInput[] = [{ domain: host, role }]
		if (alsoWww && showWwwOption) {
			toAdd.push({ domain: `www.${host}`, role: 'redirect' })
		}
		const ok = await saveDomainsList([...existing, ...toAdd])
		if (ok) {
			newDomain = ''
			alsoWww = false
			newDnsResult = null
			statusMsg = `${host} was added.`
		}
	}

	async function handleMakePrimary(host: string) {
		if (!data) return
		const nextList: DomainInput[] = (data.domains || []).map((d) => ({
			domain: d.domain,
			role:
				d.domain === host ? 'primary' : d.role === 'primary' ? 'alias' : d.role
		}))
		const ok = await saveDomainsList(nextList)
		if (ok) {
			statusMsg = `${host} is now the primary domain.`
		}
	}

	async function handleRemove(host: string) {
		if (!data) return
		const remaining: DomainInput[] = (data.domains || [])
			.filter((d) => d.domain !== host)
			.map((d) => ({ domain: d.domain, role: d.role }))
		await saveDomainsList(remaining)
	}

	async function handleSavePrefix(e: SubmitEvent) {
		e.preventDefault()
		if (!data) return
		const current: DomainInput[] = (data.domains || []).map((d) => ({
			domain: d.domain,
			role: d.role
		}))
		const ok = await saveDomainsList(current, pathPrefix.trim(), stripPrefix)
		if (ok) statusMsg = 'Path prefix saved.'
	}

	async function handleCheckNewDns() {
		if (!cleanNewHost) return
		checkingNewDns = true
		newDnsResult = null
		try {
			newDnsResult = await checkDomainDNS({ domain: cleanNewHost })
		} catch (err) {
			error = err instanceof Error ? err.message : 'DNS check failed'
		} finally {
			checkingNewDns = false
		}
	}

	async function handleCheckAgain() {
		checking = true
		error = null
		statusMsg = null
		const res = await checkDomainsAgain(appId)
		checking = false
		if (!res.ok) {
			error = (res.fields && Object.values(res.fields)[0]) || res.error
			return
		}
		data = res.data
		statusMsg = 'Checked again.'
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
	{#if statusMsg}
		<div
			role="status"
			class="rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok"
		>
			{statusMsg}
		</div>
	{/if}

	<form
		onsubmit={handleAdd}
		class="space-y-3 rounded-xl border border-border bg-card p-3 shadow-(--shadow-panel)"
	>
		<div class="flex flex-wrap items-center gap-2">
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
				type="button"
				variant="outline"
				size="sm"
				class="h-8 text-xs"
				onclick={handleCheckNewDns}
				disabled={checkingNewDns || !cleanNewHost}
			>
				{checkingNewDns ? 'Checking…' : 'Check DNS'}
			</Button>
			<Button
				type="submit"
				size="sm"
				class="h-8 gap-1.5 text-xs"
				disabled={saving || !newDomain.trim() || Boolean(panelDomainRefusal)}
			>
				<Plus class="size-3.5" />
				<span>Add domain</span>
			</Button>
		</div>
		{#if showWwwOption}
			<label class="flex items-center gap-2 text-xs text-fg2">
				<input
					type="checkbox"
					bind:checked={alsoWww}
					class="size-3.5 rounded border-input accent-primary"
				/>
				<span>Also add www.{cleanNewHost}</span>
			</label>
		{/if}
		{#if newDnsResult}
			<div class="text-xs text-fg2">
				{#if newDnsResult.matches}
					DNS matches this server{data?.server_ip
						? ` (${data.server_ip})`
						: ''}.
				{:else}
					DNS does not point to this server yet. The certificate is requested
					once the record is right.
				{/if}
			</div>
		{/if}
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
					domainView={d}
					serverIp={data.server_ip}
					{checking}
					onCheck={handleCheckAgain}
					onMakePrimary={d.role !== 'primary'
						? () => handleMakePrimary(d.domain)
						: undefined}
					onRemove={() => handleRemove(d.domain)}
				/>
			{/each}
		</div>
	{/if}

	{#if data}
		<form
			onsubmit={handleSavePrefix}
			class="space-y-3 rounded-xl border border-border bg-card p-4 shadow-(--shadow-panel)"
		>
			<div class="flex flex-wrap items-end gap-3">
				<FormField
					label="Prefix"
					forId="domains-prefix"
					class="min-w-[200px] flex-1"
				>
					<Input
						id="domains-prefix"
						bind:value={pathPrefix}
						aria-invalid={prefixError ? 'true' : undefined}
						placeholder="/api"
						class="h-8 font-mono text-xs"
					/>
				</FormField>
				<div class="flex items-center gap-2 pb-1.5 text-xs text-fg2">
					<Switch bind:checked={stripPrefix} aria-label="Strip prefix" />
					<span>Strip prefix</span>
				</div>
				<Button type="submit" size="sm" class="h-8 text-xs" disabled={saving}>
					Save prefix
				</Button>
			</div>
		</form>
	{/if}
</div>
