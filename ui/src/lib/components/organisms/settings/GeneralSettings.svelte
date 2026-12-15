<script lang="ts">
	import {
		checkPanelDomainDNS,
		getAccessSettings,
		getPanelSettings,
		savePanelDomain
	} from '#lib/api.js'
	import type {
		AccessSettingsResponse,
		PanelSettingsResponse
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CopyValue from '../../atoms/CopyValue.svelte'
	import FormField from '../../molecules/FormField.svelte'
	import StatusBadge from '../../atoms/StatusBadge.svelte'

	let panel = $state<PanelSettingsResponse | null>(null)
	let access = $state<AccessSettingsResponse | null>(null)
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
			const [panelRes, accessRes] = await Promise.allSettled([
				getPanelSettings(),
				getAccessSettings()
			])
			if (panelRes.status === 'fulfilled') {
				panel = panelRes.value
				domain = panel.panel_domain || panel.suggested || ''
			} else {
				error =
					panelRes.reason instanceof Error
						? panelRes.reason.message
						: 'Failed to load panel settings'
			}
			if (accessRes.status === 'fulfilled') {
				access = accessRes.value
			}
		} finally {
			loading = false
		}
	})

	function setTheme(pref: 'light' | 'dark' | 'system') {
		themePref = pref
		if (pref === 'system') {
			localStorage.removeItem('theme')
			const prefersDark = window.matchMedia(
				'(prefers-color-scheme: dark)'
			).matches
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
				savedMsg = `The panel answers on https://${res.panel_domain || domain.trim()}`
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

		{#if panel?.certificate?.expires_at}
			<p class="text-xs text-muted-foreground">
				HTTPS certificate active until {new Date(
					panel.certificate.expires_at
				).toLocaleDateString('en-GB', {
					day: 'numeric',
					month: 'short',
					year: 'numeric'
				})}.
			</p>
		{/if}

		{#if error}
			<div
				role="alert"
				class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
			>
				{error}
			</div>
		{/if}
		{#if panel?.suggested && !panel.panel_domain}
			<div
				class="rounded-lg border border-border bg-muted/50 px-3 py-2 text-xs text-fg2"
			>
				Use it as the panel domain and the webhook stays on the same address.
			</div>
		{/if}
		{#if dnsMsg}
			<div
				class="rounded-lg border border-border bg-muted/50 px-3 py-2 text-xs text-fg2"
			>
				{dnsMsg}
			</div>
		{/if}
		{#if savedMsg}
			<div
				role="status"
				class="rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok"
			>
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

		{#if panel?.webhook_url}
			<p class="text-xs text-muted-foreground">
				GitHub webhook URL: <span class="font-mono text-foreground">
					{panel.webhook_url}
				</span>
			</p>
		{/if}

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

	<!-- Recovery tunnel (LAP-3) -->
	<section
		class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
	>
		<div>
			<h2 class="text-sm font-semibold text-foreground">
				Recovery tunnel (SSH)
			</h2>
			<p class="mt-0.5 text-xs text-muted-foreground">
				If the panel domain is unreachable, open a local SSH tunnel and visit
				<code class="font-mono">http://localhost:7070</code>.
			</p>
		</div>

		{#if access}
			<div class="space-y-3 text-xs">
				<div class="flex flex-wrap items-center gap-4 text-muted-foreground">
					<span>
						Server: <span class="font-mono text-foreground">
							{access.address}
						</span>
					</span>
					<span>
						SSH port: <span class="font-mono text-foreground">
							{access.port}
						</span>
					</span>
				</div>

				{#if access.laptop_command}
					<div class="space-y-1">
						<div class="font-medium text-foreground">
							Laptop command (macOS / Linux)
						</div>
						<CopyValue value={access.laptop_command} />
					</div>
				{/if}

				{#if access.direct_ssh}
					<div class="space-y-1">
						<div class="font-medium text-foreground">Direct SSH tunnel</div>
						<CopyValue value={access.direct_ssh} />
					</div>
				{/if}

				{#if access.windows_hint}
					<p class="text-muted-foreground">{access.windows_hint}</p>
				{/if}
			</div>
		{:else if !loading}
			<p class="text-xs text-muted-foreground">
				SSH recovery details are unavailable. Run <code class="font-mono">
					dermaga panel
				</code> on the server.
			</p>
		{/if}
	</section>

	<!-- Appearance -->
	<section
		class="space-y-3 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
	>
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
					class="rounded-md px-3 py-1.5 text-xs font-medium capitalize transition {themePref ===
					opt
						? 'bg-card text-foreground shadow-(--shadow-panel)'
						: 'text-muted-foreground hover:text-foreground'}"
				>
					{opt}
				</button>
			{/each}
		</div>
	</section>

	<!-- Import from vps-setup -->
	<section
		class="space-y-2 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
	>
		<h2 class="text-sm font-semibold text-foreground">Import from vps-setup</h2>
		<p class="text-[13px] text-fg2">
			Migrating existing Podman apps or Caddy/Traefik configs? Run
			<code
				class="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-foreground"
			>
				dermaga migrate
			</code>
			on the server to inspect and import services safely.
		</p>
	</section>
</div>
