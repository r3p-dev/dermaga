<script lang="ts">
	import {
		disconnectGitHub,
		getGitHubStatus,
		startGitHubManifest,
		syncGitHub
	} from '#lib/api.js'
	import type { GitHubStatusResponse } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { RefreshCw } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import StatusBadge from '../../atoms/StatusBadge.svelte'
	import ConfirmDialog from '../../molecules/ConfirmDialog.svelte'

	let status = $state<GitHubStatusResponse | null>(null)
	let loading = $state(true)
	let syncing = $state(false)
	let connecting = $state(false)
	let disconnectOpen = $state(false)
	let error = $state<string | null>(null)

	async function load() {
		loading = true
		error = null
		try {
			status = await getGitHubStatus()
		} catch (err) {
			error =
				err instanceof Error ? err.message : 'Failed to load GitHub status'
		} finally {
			loading = false
		}
	}

	onMount(load)

	async function handleConnect() {
		connecting = true
		error = null
		try {
			const res = await startGitHubManifest()
			const form = document.createElement('form')
			form.method = 'POST'
			form.action = res.action_url
			const input = document.createElement('input')
			input.type = 'hidden'
			input.name = 'manifest'
			input.value = res.manifest_json
			form.appendChild(input)
			document.body.appendChild(form)
			form.submit()
		} catch (err) {
			error =
				err instanceof Error ? err.message : 'Failed to start GitHub connection'
			connecting = false
		}
	}

	async function handleSync() {
		syncing = true
		error = null
		try {
			const res = await syncGitHub()
			if (res.error) error = res.error
			else status = res
		} catch (err) {
			error = err instanceof Error ? err.message : 'Sync failed'
		} finally {
			syncing = false
		}
	}

	async function handleDisconnect() {
		try {
			await disconnectGitHub({ confirm: 'DISCONNECT' })
			disconnectOpen = false
			await load()
		} catch (err) {
			error = err instanceof Error ? err.message : 'Disconnect failed'
		}
	}
</script>

<div class="max-w-3xl space-y-6">
	{#if error}
		<div
			class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
		>
			{error}
		</div>
	{/if}

	{#if loading}
		<div
			class="rounded-xl border border-border bg-card p-8 text-center text-[13px] text-muted-foreground"
		>
			Loading GitHub App status…
		</div>
	{:else if !status?.connected}
		<section
			class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<h2 class="text-sm font-semibold text-foreground">Connect GitHub</h2>
			{#if status && !status.panel_domain}
				<div
					role="alert"
					class="rounded-lg border border-warn/25 bg-warn-bg px-3 py-2 text-xs text-warn"
				>
					Panel domain required first. Set it in
					<a href="/settings" class="font-medium underline">
						Settings → General
					</a>
					before connecting GitHub.
				</div>
			{:else if status && !status.on_panel_domain}
				<div
					role="alert"
					class="rounded-lg border border-warn/25 bg-warn-bg px-3 py-2 text-xs text-warn"
				>
					Open Settings → GitHub on the panel domain to connect:
					<a
						href={`https://${status.panel_domain}/settings/github`}
						class="font-mono font-medium underline"
					>
						https://{status.panel_domain}/settings/github
					</a>
				</div>
			{/if}
			<p class="text-[13px] leading-relaxed text-fg2">
				Create a private GitHub App owned by your account. Dermaga uses it to
				list repositories, pull source code, and deploy automatically on push.
			</p>
			{#if !status || status.on_panel_domain || !status.panel_domain}
				{#if status?.panel_domain && status?.on_panel_domain}
					<div
						class="space-y-1 rounded-lg border border-border bg-muted/40 p-3 text-xs text-fg2"
					>
						<div class="font-medium text-foreground">
							What happens next on GitHub:
						</div>
						<div>
							Webhook URL:
							<span class="font-mono text-foreground">
								https://{status.panel_domain}/hooks/github-app
							</span>
						</div>
					</div>
				{/if}
				<Button
					onclick={handleConnect}
					disabled={connecting || (status ? !status.panel_domain : false)}
				>
					{connecting ? 'Redirecting to GitHub…' : 'Connect GitHub'}
				</Button>
			{/if}
		</section>
	{:else}
		<section
			class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<div class="flex flex-wrap items-center justify-between gap-3">
				<div>
					<div class="flex items-center gap-2.5">
						<h2 class="text-sm font-semibold text-foreground">GitHub App</h2>
						<StatusBadge label="Connected" tone="ok" />
					</div>
					<p class="mt-0.5 text-xs text-muted-foreground">
						{status.app?.name || 'dermaga'} · {status.repositories?.length ?? 0} repositories
						accessible
					</p>
				</div>
				<div class="flex items-center gap-2">
					<Button
						variant="outline"
						size="sm"
						onclick={handleSync}
						disabled={syncing}
						class="gap-1.5 text-xs"
					>
						<RefreshCw class="size-3.5 {syncing ? 'animate-spin' : ''}" />
						<span>Sync repos</span>
					</Button>
					<Button
						variant="destructive"
						size="sm"
						onclick={() => (disconnectOpen = true)}
						class="text-xs"
					>
						Disconnect
					</Button>
				</div>
			</div>

			{#if status.last_ignored_push}
				<div
					class="rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs text-fg2"
				>
					<span class="font-medium text-foreground">Last ignored push:</span>
					{status.last_ignored_push.description}
				</div>
			{/if}
		</section>

		<section class="space-y-2.5">
			<h3 class="text-sm font-semibold text-foreground">Repositories</h3>
			<div
				class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)"
			>
				{#each status.repositories || [] as repo (repo.full_name)}
					<div
						class="flex items-center justify-between gap-3 border-b border-border px-4 py-2.5 text-[13px] last:border-b-0"
					>
						<span class="font-mono text-foreground">{repo.full_name}</span>
						<span class="font-mono text-xs text-muted-foreground">
							{repo.default_branch}
						</span>
					</div>
				{:else}
					<div class="px-4 py-6 text-center text-xs text-muted-foreground">
						No repositories synced yet.
					</div>
				{/each}
			</div>
		</section>
	{/if}
</div>

<ConfirmDialog
	bind:open={disconnectOpen}
	title="Disconnect GitHub?"
	description="Automatic deploys on push will stop until you reconnect."
	confirmLabel="Disconnect"
	confirmText="DISCONNECT"
	destructive
	onConfirm={handleDisconnect}
/>
