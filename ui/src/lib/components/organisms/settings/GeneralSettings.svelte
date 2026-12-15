<script lang="ts">
	import {
		checkPanelDomainDNS,
		getPanelSettings,
		savePanelDomain
	} from '#lib/api.js'
	import type { PanelSettingsResponse } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '../../molecules/FormField.svelte'
	import StatusBadge from '../../atoms/StatusBadge.svelte'

	let panel = $state<PanelSettingsResponse | null>(null)
	let domain = $state('')
	let loading = $state(true)
	let checking = $state(false)
	let saving = $state(false)
	let error = $state<string | null>(null)
	let dnsMsg = $state<string | null>(null)
	let savedMsg = $state<string | null>(null)
	let themePref = $state<'light' | 'dark' | 'system'>('system')

	onMount(async () => {
		const stored = localStorage.getItem('theme')
		themePref = stored === 'light' || stored === 'dark' ? stored : 'system'

		try {
			panel = await getPanelSettings()
			domain = panel.panel_domain || ''
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load panel settings'
		} finally {
			loading = false
		}
	})

	function setTheme(pref: 'light' | 'dark' | 'system') {
		themePref = pref
		if (pref === 'system') {
			localStorage.removeItem('theme')
			const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches
			document.documentElement.classList.toggle('dark', prefersDark)
		} else {
			localStorage.setItem('theme', pref)
			document.documentElement.classList.toggle('dark', pref === 'dark')
		}
	}

	async function handleCheckDNS() {
		if (!domain.trim()) return
		checking = true
		error = null
		dnsMsg = null
		try {
			const res = await checkPanelDomainDNS({ domain: domain.trim() })
			if (res.error) {
				error = res.error
			} else {
				dnsMsg = res.a_matches
					? `DNS resolves to ${res.server_ip}`
					: res.warning || `Point A record to ${res.server_ip}`
			}
		} catch (err) {
			error = err instanceof Error ? err.message : 'DNS check failed'
		} finally {
			checking = false
		}
	}

	async function handleSaveDomain(e: SubmitEvent) {
		e.preventDefault()
		saving = true
		error = null
		savedMsg = null
		try {
			const res = await savePanelDomain({ domain: domain.trim() })
			if (res.error) {
				error = res.error
			} else {
				panel = res
				savedMsg = 'Panel domain updated.'
			}
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to save panel domain'
		} finally {
			saving = false
		}
	}
</script>

<div class="max-w-2xl space-y-6">
	<!-- Panel domain -->
	<form
		onsubmit={handleSaveDomain}
		class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
	>
		<div class="flex items-center justify-between gap-3">
			<div>
				<h2 class="text-sm font-semibold text-foreground">Panel domain</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					Reach the dermaga control room over HTTPS with automatic TLS.
				</p>
			</div>
			{#if panel?.panel_domain}
				<StatusBadge label="HTTPS active" tone="ok" />
			{/if}
		</div>

		{#if error}
			<div class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err">
				{error}
			</div>
		{/if}
		{#if dnsMsg}
			<div class="rounded-lg border border-border bg-muted/50 px-3 py-2 text-xs text-fg2">
				{dnsMsg}
			</div>
		{/if}
		{#if savedMsg}
			<div class="rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok">
				{savedMsg}
			</div>
		{/if}

		<FormField
			label="Hostname"
			forId="panel-domain"
			hint={panel?.server_ip ? `Server IP: ${panel.server_ip}` : undefined}
		>
			<Input
				id="panel-domain"
				bind:value={domain}
				placeholder="panel.example.com"
				disabled={loading}
				class="font-mono text-[13px]"
			/>
		</FormField>

		<div class="flex items-center justify-end gap-2 pt-2">
			<Button
				type="button"
				variant="outline"
				size="sm"
				onclick={handleCheckDNS}
				disabled={checking || !domain.trim()}
			>
				{checking ? 'Checking…' : 'Check DNS'}
			</Button>
			<Button type="submit" size="sm" disabled={saving || loading}>
				{saving ? 'Saving…' : 'Save domain'}
			</Button>
		</div>
	</form>

	<!-- Appearance -->
	<section class="space-y-3 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)">
		<div>
			<h2 class="text-sm font-semibold text-foreground">Appearance</h2>
			<p class="mt-0.5 text-xs text-muted-foreground">
				Choose light, dark, or match your system preference.
			</p>
		</div>
		<div class="inline-flex rounded-lg border border-border bg-muted/40 p-1">
			{#each ['light', 'dark', 'system'] as opt (opt)}
				<button
					type="button"
					onclick={() => setTheme(opt as typeof themePref)}
					class="rounded-md px-3 py-1.5 text-xs font-medium capitalize transition {themePref === opt
						? 'bg-card text-foreground shadow-(--shadow-panel)'
						: 'text-muted-foreground hover:text-foreground'}"
				>
					{opt}
				</button>
			{/each}
		</div>
	</section>

	<!-- Import from vps-setup -->
	<section class="space-y-2 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)">
		<h2 class="text-sm font-semibold text-foreground">Import from vps-setup</h2>
		<p class="text-[13px] text-fg2">
			Migrating existing Podman apps or Caddy/Traefik configs? Run
			<code class="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-foreground">
				dermaga migrate
			</code>
			on the server to inspect and import services safely.
		</p>
	</section>
</div>
