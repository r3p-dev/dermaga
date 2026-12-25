<script lang="ts">
	import { page } from '$app/state'
	import { setContext } from 'svelte'
	import { getApp, restartApp } from '#lib/api.js'
	import type { AppDetailResponse } from '#lib/types/api.js'
	import { ExternalLink, RotateCw, Upload } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import ServiceIcon from '#lib/components/atoms/ServiceIcon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import TabNav, { type TabItem } from '#lib/components/molecules/TabNav.svelte'
	import RedeployDialog from '#lib/components/organisms/RedeployDialog.svelte'

	let { children } = $props()

	let appId = $derived(page.params.id ?? '')
	let pathname = $derived(page.url.pathname)

	let app = $state<AppDetailResponse | null>(null)
	let loading = $state(true)
	let error = $state<string | null>(null)
	let restarting = $state(false)
	let redeployOpen = $state(false)

	async function refreshApp() {
		if (!appId) return
		loading = true
		error = null
		try {
			app = await getApp(appId)
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load service'
		} finally {
			loading = false
		}
	}

	$effect(() => {
		if (appId) {
			refreshApp()
			const timer = setInterval(async () => {
				try {
					app = await getApp(appId)
				} catch {
					// keep existing state on transient poll error
				}
			}, 2000)
			return () => clearInterval(timer)
		}
	})

	setContext('appWorkspace', {
		get app() {
			return app
		},
		get loading() {
			return loading
		},
		get error() {
			return error
		},
		refresh: refreshApp
	})

	let statusLabel = $derived.by(() => {
		const st =
			app?.runtime?.state?.toLowerCase() ??
			app?.deployments?.[0]?.status?.toLowerCase() ??
			''
		if (st === 'running' || st === 'live') return 'Running'
		if (st === 'down') return 'Down'
		if (st === 'failed' || st === 'error') return 'Failed'
		if (st === 'stopped' || st === 'inactive') return 'Stopped'
		if (!app) return 'Loading'
		if (!app.active_release_id && (app.deployments?.length ?? 0) === 0) {
			return 'Not deployed yet'
		}
		return 'Deploying'
	})

	let tabs = $derived<TabItem[]>([
		{ label: 'Overview', href: `/apps/${appId}` },
		{ label: 'Deployments', href: `/apps/${appId}/deployments` },
		{ label: 'Logs', href: `/apps/${appId}/logs` },
		{ label: 'Variables', href: `/apps/${appId}/variables` },
		{ label: 'Domains', href: `/apps/${appId}/domains` },
		{ label: 'Volumes', href: `/apps/${appId}/volumes` },
		{ label: 'Scheduled', href: `/apps/${appId}/jobs` },
		{ label: 'Advanced', href: `/apps/${appId}/advanced` }
	])

	let activeTab = $derived.by(() => {
		const sub = pathname.split('/').filter(Boolean)[2]
		if (sub) return `/apps/${appId}/${sub}`
		return `/apps/${appId}`
	})

	async function handleRestart() {
		if (!appId || restarting) return
		restarting = true
		try {
			await restartApp(appId)
			await refreshApp()
		} finally {
			restarting = false
		}
	}
</script>

<svelte:head>
	<title>{app?.name ?? appId} &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<div class="space-y-4">
		<div class="flex flex-wrap items-center justify-between gap-4">
			<div class="flex items-center gap-3">
				<ServiceIcon kind={app?.source_type === 'image' ? 'docker' : 'git'} />
				<div>
					<div class="flex flex-wrap items-center gap-2.5">
						<h1
							class="text-2xl font-semibold tracking-[-0.02em] text-foreground"
						>
							{app?.name ?? appId}
						</h1>
						<StatusBadge
							label={statusLabel}
							tone={statusLabel === 'Down' || statusLabel === 'Failed'
								? 'err'
								: statusLabel === 'Running'
									? 'ok'
									: undefined}
							pulse={statusLabel === 'Deploying'}
						/>
						{#if app?.source_type === 'image'}
							<StatusBadge label="Image" />
						{/if}
						{#if (app?.volume_count ?? 0) > 0}
							<StatusBadge label="Recreate" tone="warn" />
						{/if}
						{#if app?.internal_only}
							<StatusBadge label="Internal only" />
						{/if}
					</div>
					<div
						class="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-muted-foreground"
					>
						{#if app?.primary_domain}
							<a
								href={`https://${app.primary_domain}`}
								target="_blank"
								rel="noopener noreferrer"
								class="inline-flex items-center gap-1 font-mono text-accent-text hover:underline"
							>
								<span>{app.primary_domain}</span>
								<ExternalLink class="size-3" />
							</a>
							<span>·</span>
						{/if}
						{#if app?.source_type === 'image'}
							<span class="font-mono">{app.image_ref ?? ''}</span>
						{:else}
							<span class="font-mono">{app?.repo_full_name ?? ''}</span>
							{#if app?.branch}
								<span>({app.branch})</span>
							{/if}
						{/if}
					</div>
				</div>
			</div>

			<div class="flex items-center gap-2">
				<Button
					variant="outline"
					size="sm"
					onclick={handleRestart}
					disabled={restarting || !app}
					class="h-[34px] gap-1.5 text-[13px]"
				>
					<RotateCw class="size-3.5 {restarting ? 'animate-spin' : ''}" />
					<span>{restarting ? 'Restarting…' : 'Restart'}</span>
				</Button>
				<Button
					size="sm"
					onclick={() => (redeployOpen = true)}
					disabled={!app}
					class="h-[34px] gap-1.5 text-[13px]"
				>
					<Upload class="size-3.5" />
					<span>Redeploy</span>
				</Button>
			</div>
		</div>

		<TabNav items={tabs} activeValue={activeTab} ariaLabel="Service sections" />
	</div>

	{#if error}
		<div
			class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] text-err"
		>
			{error}
		</div>
	{:else if loading && !app}
		<div
			class="rounded-xl border border-border bg-card p-8 text-center text-[13px] text-muted-foreground"
		>
			Loading service…
		</div>
	{:else}
		{@render children()}
	{/if}
</div>

{#if app}
	<RedeployDialog
		bind:open={redeployOpen}
		appId={app.id}
		appName={app.name}
		branch={app.branch}
		sourceType={app.source_type}
		imageRef={app.image_ref}
		imageDigest={app.image_digest}
		volumeCount={app.volume_count}
	/>
{/if}
