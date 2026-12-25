<script lang="ts">
	import { page } from '$app/state'
	import { goto } from '$app/navigation'
	import { setContext } from 'svelte'
	import { databaseAction, getDatabase } from '#lib/api.js'
	import {
		DATABASE_WORKSPACE,
		databaseStatus,
		type DatabaseWorkspace
	} from '#lib/database.js'
	import type { DatabaseDetailResponse } from '#lib/types/api.js'
	import { Play, RotateCw, Square } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import ServiceIcon from '#lib/components/atoms/ServiceIcon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import TabNav, { type TabItem } from '#lib/components/molecules/TabNav.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'

	let { children } = $props()

	let id = $derived(page.params.id ?? '')
	let detail = $state<DatabaseDetailResponse | null>(null)
	let loadError = $state<string | null>(null)
	let actionError = $state<string | null>(null)
	let acting = $state(false)
	let stopOpen = $state(false)

	let db = $derived(detail?.database)
	let status = $derived(db ? databaseStatus(db) : null)
	let linkedNames = $derived(
		(detail?.linked_apps ?? []).map((a) => a.name).join(', ')
	)

	async function refresh() {
		const requested = id
		try {
			const next = await getDatabase(requested)
			if (requested !== id) return
			detail = next
			loadError = null
		} catch (err) {
			if (requested !== id) return
			const message =
				err instanceof Error ? err.message : 'Failed to load database'
			if (message === 'database not found' && db?.operation === 'deleting') {
				goto(`/projects/${db.project_id}`)
			} else if (message === 'database not found' || !detail) {
				loadError = message // a short network error keeps the last state on screen
			}
		}
	}

	$effect(() => {
		if (!id) return
		detail = null
		refresh()
		const timer = setInterval(refresh, 2000)
		return () => clearInterval(timer)
	})

	setContext<DatabaseWorkspace>(DATABASE_WORKSPACE, {
		get detail() {
			return detail
		},
		refresh
	})

	let tabs = $derived<TabItem[]>([
		{ label: 'Overview', href: `/databases/${id}` },
		{ label: 'Variables', href: `/databases/${id}/variables` },
		{ label: 'Volumes', href: `/databases/${id}/volumes` },
		{ label: 'Backups', href: `/databases/${id}/backups` },
		{ label: 'Logs', href: `/databases/${id}/logs` },
		{ label: 'Advanced', href: `/databases/${id}/advanced` }
	])
	let activeTab = $derived(page.url.pathname.replace(/\/$/, ''))

	async function act(action: 'start' | 'stop' | 'restart') {
		acting = true
		actionError = null
		try {
			await databaseAction(id, action)
		} catch (err) {
			actionError =
				err instanceof Error ? err.message : `Failed to ${action} database`
		} finally {
			stopOpen = false
			acting = false
			await refresh()
		}
	}
</script>

<svelte:head>
	<title>{db?.name ?? 'Database'} &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<div class="space-y-4">
		<div class="flex flex-wrap items-center justify-between gap-4">
			<div class="flex min-w-0 items-center gap-3">
				<ServiceIcon kind="database" />
				<div class="min-w-0">
					<div class="flex flex-wrap items-center gap-2.5">
						<h1
							class="text-2xl font-semibold tracking-[-0.02em] text-foreground"
						>
							{db?.name ?? 'Database'}
						</h1>
						{#if status}
							<StatusBadge {...status} />
						{/if}
					</div>
					{#if db}
						<div class="mt-0.5 text-xs text-muted-foreground">
							PostgreSQL {db.version} ·
							<span class="font-mono break-all">{db.image_ref}</span>
						</div>
					{/if}
				</div>
			</div>

			{#if db}
				<div class="flex items-center gap-2">
					{#if db.desired_state === 'stopped'}
						<Button
							size="sm"
							class="h-[34px] gap-1.5 text-[13px]"
							disabled={acting}
							onclick={() => act('start')}
						>
							<Play class="size-3.5" />
							<span>Start</span>
						</Button>
					{:else}
						<Button
							variant="outline"
							size="sm"
							class="h-[34px] gap-1.5 text-[13px]"
							disabled={acting}
							onclick={() => act('restart')}
						>
							<RotateCw class="size-3.5" />
							<span>Restart</span>
						</Button>
						<Button
							variant="outline"
							size="sm"
							class="h-[34px] gap-1.5 text-[13px]"
							disabled={acting}
							onclick={() => (linkedNames ? (stopOpen = true) : act('stop'))}
						>
							<Square class="size-3.5" />
							<span>Stop</span>
						</Button>
					{/if}
				</div>
			{/if}
		</div>

		<TabNav
			items={tabs}
			activeValue={activeTab}
			ariaLabel="Database sections"
		/>
	</div>

	{#if actionError}
		<div
			role="alert"
			class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] wrap-anywhere text-err"
		>
			{actionError}
		</div>
	{/if}
	{#if db?.operation === 'dumping'}
		<div
			role="status"
			class="rounded-xl border border-warn/30 bg-warn-bg px-4 py-3 text-[13px] text-warn"
		>
			A dump is being downloaded. Stop, restart, update and delete are refused
			until it ends; cancel the download in your browser to end it now.
		</div>
	{:else if db?.operation === 'creating'}
		<div
			role="status"
			class="rounded-xl border border-border bg-muted/40 px-4 py-3 text-[13px] text-fg2"
		>
			Downloading the image and starting PostgreSQL. On a slow connection this
			can take several minutes; you can leave this page.
		</div>
	{/if}
	{#if db?.last_error && !db.operation}
		<div
			role="alert"
			class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] wrap-anywhere text-err"
		>
			<strong>The last change failed:</strong>
			{db.last_error}
		</div>
	{/if}

	{#if loadError}
		<div
			role="alert"
			class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] wrap-anywhere text-err"
		>
			{loadError}
		</div>
	{:else if !detail}
		<div
			class="rounded-xl border border-border bg-card p-8 text-center text-[13px] text-muted-foreground"
		>
			Loading database…
		</div>
	{:else}
		{@render children()}
	{/if}
</div>

<ConfirmDialog
	bind:open={stopOpen}
	title={`Stop ${db?.name ?? ''}?`}
	description={`These linked apps lose their database until it is started again: ${linkedNames}.`}
	confirmLabel="Stop database"
	destructive
	loading={acting}
	onConfirm={() => act('stop')}
/>
