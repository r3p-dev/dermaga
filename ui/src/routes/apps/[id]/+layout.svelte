<script lang="ts">
	import { untrack } from 'svelte'
	import { page } from '$app/state'
	import { getApp, restartApp, startApp } from '#lib/api.js'
	import { asSummary, setAppWorkspace } from '#lib/app.js'
	import { appBadge } from '#lib/home.js'
	import { oneAtATime, pollVisible } from '#lib/poll.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { AppDetailResponse } from '#lib/types/api.js'
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import LetterTile from '#lib/components/atoms/LetterTile.svelte'
	import ServiceIcon from '#lib/components/atoms/ServiceIcon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import TabNav from '#lib/components/molecules/TabNav.svelte'
	import FreshCopyDialog from '#lib/components/organisms/FreshCopyDialog.svelte'

	let { children } = $props()

	let appId = $derived(page.params.id ?? '')
	let base = $derived(`/apps/${appId}`)
	let section = $derived(page.url.pathname.split('/')[3] ?? '')

	let app = $state<AppDetailResponse | null>(null)
	let error = $state<string | null>(null)

	let restartOpen = $state(false)
	let copyOpen = $state(false)
	let busy = $state(false)
	let actionError = $state<string | null>(null)

	const refresh = oneAtATime(async () => {
		const id = appId
		try {
			const next = await getApp(id)
			if (id !== appId) return
			const last = next.deployments[0]
			if (app?.id === id && last?.status === 'failed') {
				if (app.name !== next.name)
					pushToast(
						`The copy with the new name did not start, so the app is called ${next.name} again.`,
						'err'
					)
				if (app.project_id !== next.project_id) {
					// The server says which connections the copy did not have (PRJ-5).
					const missing =
						last.error_message?.match(
							/In .+ it had no connection to .+/
						)?.[0] ?? ''
					pushToast(
						`${next.name} did not start in ${app.project_name}, so it is in ${next.project_name} again. ${missing && `${missing}. To connect it first, stop it before you move it.`}`.trim(),
						'err'
					)
				}
			}
			app = next
			error = null
		} catch (err) {
			if (id !== appId) return
			error = err instanceof Error ? err.message : 'The app did not load.'
		}
	})

	$effect(() => {
		const id = appId
		if (untrack(() => app?.id) !== id) app = null
		refresh()
	})

	$effect(() => pollVisible(refresh, 2_000))

	setAppWorkspace({
		get app() {
			return app!
		},
		get base() {
			return base
		},
		refresh
	})

	let badge = $derived(app ? appBadge(asSummary(app), true) : null)
	let deployed = $derived(Boolean(app?.active_release_id))
	let stopped = $derived(app?.desired_state === 'stopped')
	// Only the first page of a website that is online shows its picture.
	let picture = $derived(!section && deployed && !app?.internal_only)

	let tabs = $derived(
		[
			['Overview', ''],
			['Versions', '/deployments'],
			['Logs', '/logs'],
			['Variables', '/variables'],
			...(app?.internal_only ? [] : [['Domains', '/domains']]),
			['Files', '/volumes'],
			['Schedule', '/jobs'],
			['Advanced', '/advanced']
		].map(([label, path]) => ({ label, href: base + path }))
	)

	async function restart() {
		if (!app) return
		busy = true
		actionError = null
		const res = await restartApp(app.id)
		busy = false
		if (!res.ok) {
			actionError = res.error ?? 'It did not restart.'
			return
		}
		restartOpen = false
		pushToast(`${app.name} is restarting`, 'ok')
		refresh()
	}

	async function start() {
		if (!app) return
		busy = true
		try {
			app = await startApp(app.id)
			pushToast(`${app.name} is starting`, 'ok')
		} catch (err) {
			pushToast(err instanceof Error ? err.message : 'It did not start.', 'err')
		} finally {
			busy = false
		}
	}
</script>

<svelte:head>
	<title>{app?.name ?? 'App'} &bull; dermaga</title>
</svelte:head>

{#snippet actions(a: AppDetailResponse)}
	{#if !deployed}
		<Button
			variant="link"
			size="default"
			class="max-sm:-ml-2"
			href={`${base}/advanced/danger`}
		>
			Stop, rename or delete
		</Button>
	{:else}
		<div class="flex items-center gap-2.5">
			{#if stopped}
				<Button variant="secondary" onclick={start} disabled={busy}>
					{busy ? 'Starting…' : 'Start'}
				</Button>
			{:else}
				<Button
					variant="secondary"
					onclick={() => {
						actionError = null
						restartOpen = true
					}}
				>
					Restart
				</Button>
			{/if}
			<div class={picture ? 'max-sm:hidden' : ''}>
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<Button
								{...props}
								variant="secondary"
								aria-label="More"
								class="w-11 px-0"
							>
								<Icon name="more" stroke={3} class="size-5.5" />
							</Button>
						{/snippet}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" sideOffset={2} class="w-62.5">
						{#if a.primary_domain}
							<DropdownMenu.Item
								onSelect={() =>
									window.open(
										`https://${a.primary_domain}`,
										'_blank',
										'noopener'
									)}
							>
								<Icon name="external" />
								Open website
							</DropdownMenu.Item>
						{/if}
						{#if !stopped}
							<DropdownMenu.Item onSelect={() => (copyOpen = true)}>
								<Icon name="upload" />
								Start a fresh copy
							</DropdownMenu.Item>
						{/if}
						<DropdownMenu.Item>
							{#snippet child({ props })}
								<a {...props} href={`${base}/advanced/danger`}>
									<Icon name="sliders" />
									Stop, rename, move or delete
								</a>
							{/snippet}
						</DropdownMenu.Item>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			</div>
		</div>
	{/if}
{/snippet}

{#snippet title(a: AppDetailResponse)}
	<div class="flex flex-wrap items-center gap-x-3 gap-y-1 sm:gap-x-3.5">
		<h1
			class="text-2xl font-bold tracking-[-0.02em] wrap-anywhere sm:text-4xl sm:tracking-tight"
		>
			{a.name}
		</h1>
		{#if badge}
			<StatusBadge {...badge} tone={deployed ? badge.tone : 'warn'} />
		{/if}
	</div>
{/snippet}

{#snippet address(domain: string)}
	<a
		href={`https://${domain}`}
		target="_blank"
		rel="noopener"
		class={[
			'touch-area wrap-anywhere hover:underline sm:font-semibold sm:text-accent-text',
			!picture && 'max-sm:font-semibold max-sm:text-accent-text'
		]}
	>
		{domain}
	</a>
{/snippet}

{#if app}
	{#if picture}
		<div
			class="grid items-center gap-y-4 lg:grid-cols-[400px_minmax(0,1fr)] lg:gap-x-10"
		>
			<LetterTile
				name={app.project_name}
				color={app.project_color}
				picture={app.picture}
				class={[
					'h-47.5 w-full rounded-[16px] text-[64px] lg:h-56.5 lg:rounded-xl',
					stopped && 'opacity-50 grayscale'
				]
					.filter(Boolean)
					.join(' ')}
			/>
			<div>
				{@render title(app)}
				{#if app.primary_domain}
					<p class="text-fg2 sm:mt-2 sm:text-lg">
						<span class="max-sm:hidden">Visitors open it at</span>
						{@render address(app.primary_domain)}
					</p>
				{/if}
				<div
					class="mt-3.5 flex flex-wrap items-center gap-2.5 sm:mt-5.5 sm:gap-3"
				>
					{#if app.primary_domain}
						<Button
							href={`https://${app.primary_domain}`}
							target="_blank"
							rel="noopener"
							class="max-sm:flex-1"
						>
							<Icon name="external" />
							Open website
						</Button>
					{/if}
					{@render actions(app)}
				</div>
			</div>
		</div>
	{:else}
		<div class="flex flex-wrap items-center gap-x-4.5 gap-y-3">
			<ServiceIcon
				kind={app.internal_only ? 'private' : 'website'}
				class="size-12 rounded-[13px] sm:size-15 sm:rounded-[15px]"
			/>
			<div class="min-w-0 flex-1 basis-60 max-sm:basis-40">
				{@render title(app)}
				<p class="mt-0.5 wrap-anywhere text-fg2">
					{#if app.internal_only}
						{app.description || 'Private app'}. Private, only {app.project_name}
						can reach it
					{:else if app.primary_domain}
						{@render address(app.primary_domain)}
					{:else}
						No address yet
					{/if}
				</p>
			</div>
			{@render actions(app)}
		</div>
	{/if}

	<TabNav
		class={['mt-3 sm:mt-6', !section && 'max-sm:hidden']
			.filter(Boolean)
			.join(' ')}
		ariaLabel="App"
		activeValue={section ? `${base}/${section}` : base}
		items={tabs}
	/>

	{#if error}
		<p role="alert" class="mt-5 rounded-xl bg-warn-bg px-6 py-4 text-warn">
			This page may be old: {error}
		</p>
	{/if}

	{#key app.id}
		{@render children()}
	{/key}

	{#if !section}
		<nav aria-label="Pages of this app" class="mt-6 sm:hidden">
			<ul>
				{#each tabs.slice(1) as tab (tab.href)}
					<li class="border-b border-border last:border-b-0">
						<a
							href={tab.href}
							class="flex min-h-13 items-center justify-between font-semibold"
						>
							{tab.label}
							<Icon name="chevron-right" class="size-5 text-muted-foreground" />
						</a>
					</li>
				{/each}
			</ul>
		</nav>
	{/if}

	<ConfirmDialog
		bind:open={restartOpen}
		title={`Restart ${app.name}?`}
		description="It is away for about 1 to 5 seconds and then comes back with the same version."
		confirmLabel="Restart"
		loading={busy}
		error={actionError}
		onConfirm={restart}
	/>
	<FreshCopyDialog bind:open={copyOpen} {app} />
{:else if error}
	<h1 class="text-2xl font-bold sm:text-4xl">App</h1>
	<div role="alert" class="mt-5 rounded-xl bg-err-bg px-6 py-4.5 text-err">
		{error}
	</div>
	<Button class="mt-4" variant="secondary" onclick={refresh}>Try again</Button>
{:else}
	<div role="status" class="space-y-6">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-15 w-80 max-w-full" />
		<Skeleton class="h-48 rounded-xl" />
	</div>
{/if}
