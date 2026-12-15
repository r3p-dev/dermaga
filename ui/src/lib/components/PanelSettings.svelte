<script lang="ts">
	// Settings → Panel (INST-13, GHA-9): the panel's domain. Saving checks DNS, proves the route
	// through Traefik and then moves GitHub's webhook there; the server says what happened.
	import {
		getPanelSettings,
		checkPanelDomainDNS,
		savePanelDomain
	} from '#lib/api.js'
	import type {
		HookDomainDNSInfo,
		PanelSettingsResponse
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'

	let data = $state<PanelSettingsResponse | null>(null)
	let domain = $state('')
	let dnsInfo = $state<HookDomainDNSInfo | null>(null)
	let checking = $state(false)
	let saving = $state(false)
	let error = $state<string | null>(null)
	let saved = $state<string | null>(null) // the domain just saved

	onMount(async () => {
		try {
			data = await getPanelSettings()
			domain = data.panel_domain || data.suggested || ''
			dnsInfo = data.dns_check ?? null
		} catch (err) {
			error =
				err instanceof Error ? err.message : 'Failed to load the panel settings'
		}
	})

	async function handleCheckDNS() {
		if (!domain.trim()) return
		checking = true
		error = null
		try {
			const res = await checkPanelDomainDNS({ domain: domain.trim() })
			if (res.error) {
				error = res.error
				dnsInfo = null
			} else {
				dnsInfo = res
			}
		} catch (err) {
			error = err instanceof Error ? err.message : 'DNS check failed'
		} finally {
			checking = false
		}
	}

	async function handleSave(e: SubmitEvent) {
		e.preventDefault()
		if (!domain.trim()) return
		saving = true
		error = null
		saved = null
		try {
			const res = await savePanelDomain({ domain: domain.trim() })
			if (res.error) {
				error = res.error
				data = await getPanelSettings()
			} else {
				data = res
				dnsInfo = res.dns_check ?? null
				saved = res.panel_domain
			}
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to save'
		} finally {
			saving = false
		}
	}
</script>

<div class="space-y-4">
	<p class="text-xs leading-relaxed text-stone-600 dark:text-stone-400">
		The panel answers on this domain over HTTPS, and GitHub sends pushes to
		<code class="rounded bg-stone-100 px-1 py-0.5 font-mono dark:bg-stone-800">
			/hooks/github-app
		</code>
		on it. No app can use it. If it is ever unreachable: on your laptop run
		<code class="rounded bg-stone-100 px-1 py-0.5 font-mono dark:bg-stone-800">
			ssh dermaga
		</code>, then open
		<code class="rounded bg-stone-100 px-1 py-0.5 font-mono dark:bg-stone-800">
			http://localhost:7070
		</code>.
	</p>

	{#if data}
		<dl
			class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 rounded-md border border-stone-200 bg-stone-50 p-3 text-xs dark:border-stone-800 dark:bg-stone-950"
		>
			<dt class="text-stone-600 dark:text-stone-400">Panel</dt>
			<dd class="font-mono break-all">
				{data.panel_domain ? `https://${data.panel_domain}` : 'no domain yet'}
			</dd>
			<dt class="text-stone-600 dark:text-stone-400">GitHub pushes</dt>
			<dd class="font-mono break-all">
				{data.webhook_url || 'no GitHub App connected'}
			</dd>
			{#if data.server_ip}
				<dt class="text-stone-600 dark:text-stone-400">DNS record</dt>
				<dd class="font-mono break-all">
					{domain.trim() || 'panel.example.com'} → A {data.server_ip}
				</dd>
			{/if}
		</dl>
		{#if !data.panel_domain && data.suggested}
			<p class="text-xs text-stone-700 dark:text-stone-300">
				GitHub sends pushes to <span class="font-mono">{data.suggested}</span>
				today. Use it as the panel domain and the webhook stays where it is; with
				another domain dermaga moves the webhook there once the panel answers on it.
			</p>
		{/if}
	{/if}

	{#if error}
		<div
			role="alert"
			class="rounded-md border border-red-200 bg-red-50 p-3 text-xs font-medium text-red-800 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300"
		>
			{error}
		</div>
	{/if}

	{#if saved && data}
		<div
			role="status"
			class="rounded-md border border-emerald-200 bg-emerald-50 p-3 text-xs font-medium text-emerald-800 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-300"
		>
			The panel answers on
			<a class="underline" href="https://{saved}">https://{saved}</a>.
			{#if data.on_panel_domain && location.hostname !== saved}
				This address no longer serves the panel: continue there and log in
				again.
			{/if}
		</div>
	{/if}

	{#if data}
		<form onsubmit={handleSave} class="space-y-4">
			<div>
				<label
					for="panel-domain-input"
					class="mb-1.5 block text-xs font-medium text-stone-700 dark:text-stone-300"
				>
					Panel domain
				</label>
				<div class="flex flex-col gap-2 sm:flex-row">
					<input
						id="panel-domain-input"
						type="text"
						bind:value={domain}
						placeholder="panel.example.com"
						required
						class="flex-1 rounded-md border border-stone-300 bg-white px-3 py-2 font-mono text-sm text-stone-900 transition focus:border-transparent focus:ring-2 focus:ring-brand-ring focus:outline-none dark:border-stone-700 dark:bg-stone-950 dark:text-stone-100"
					/>
					<button
						type="button"
						onclick={handleCheckDNS}
						disabled={checking || !domain.trim()}
						class="rounded-md border border-stone-300 px-3.5 py-2 text-xs font-medium text-stone-700 transition-colors hover:bg-stone-100 disabled:opacity-50 dark:border-stone-700 dark:text-stone-300 dark:hover:bg-stone-800"
					>
						{checking ? 'Checking...' : 'Check DNS'}
					</button>
				</div>
			</div>

			{#if dnsInfo}
				<div
					class="space-y-1.5 rounded-md border p-3 text-xs {dnsInfo.warning
						? 'border-amber-300 bg-amber-50 text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200'
						: 'border-emerald-200 bg-emerald-50 text-emerald-800 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-300'}"
				>
					<div class="font-medium">
						{dnsInfo.warning
							? dnsInfo.warning
							: `DNS matches this server (${dnsInfo.server_ip}).`}
					</div>
					<div class="font-mono text-[11px] opacity-90">
						A: {dnsInfo.a_records?.length
							? dnsInfo.a_records.join(', ')
							: 'none'} &bull; AAAA: {dnsInfo.aaaa_records?.length
							? dnsInfo.aaaa_records.join(', ')
							: 'none'}
					</div>
				</div>
			{/if}

			{#if data.certificate}
				<p class="text-xs text-stone-700 dark:text-stone-300">
					{#if data.certificate.status === 'active'}
						HTTPS certificate active until {new Date(
							data.certificate.expires_at ?? ''
						).toLocaleDateString('en-GB', {
							day: 'numeric',
							month: 'short',
							year: 'numeric'
						})}.
						{#if data.certificate.expiring_soon}
							<span class="text-amber-800 dark:text-amber-300">
								It is close to expiry and has not been renewed.
							</span>
						{/if}
					{:else}
						No HTTPS certificate yet. Traefik requests it now; if that fails,
						dermaga asks again every 15 minutes.
					{/if}
				</p>
			{/if}

			<button
				type="submit"
				disabled={saving || !domain.trim()}
				class="w-full rounded-md bg-brand-primary px-4 py-2 text-sm font-medium text-brand-btn-text shadow-sm transition-colors hover:bg-brand-hover focus:ring-2 focus:ring-brand-ring focus:ring-offset-2 focus:outline-none active:bg-brand-active disabled:opacity-50 sm:w-auto dark:focus:ring-offset-stone-900"
			>
				{saving ? 'Checking the route...' : 'Save panel domain'}
			</button>
		</form>
	{:else if !error}
		<div class="py-6 text-center text-xs text-stone-600 dark:text-stone-400">
			Loading...
		</div>
	{/if}
</div>
