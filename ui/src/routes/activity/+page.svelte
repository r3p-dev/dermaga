<script lang="ts">
	import { getAuditLogs, getGitHubStatus, listApps } from '#lib/api.js'
	import type {
		AppSummary,
		AuditLogEntry,
		GitHubIgnoredPushInfo
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Activity } from '@lucide/svelte'
	import { Input } from '#lib/components/ui/input/index.js'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'

	let logs = $state<AuditLogEntry[]>([])
	let apps = $state<AppSummary[]>([])
	let ignoredPushes = $state<GitHubIgnoredPushInfo[]>([])
	let loading = $state(true)
	let search = $state('')
	let originFilter = $state('')
	let appFilter = $state('')
	let timeFilter = $state('')

	async function fetchLogs() {
		let since: string | undefined
		if (timeFilter === '1h') {
			since = new Date(Date.now() - 3600_000).toISOString()
		} else if (timeFilter === '24h') {
			since = new Date(Date.now() - 86400_000).toISOString()
		} else if (timeFilter === '7d') {
			since = new Date(Date.now() - 7 * 86400_000).toISOString()
		}
		const aud = await getAuditLogs(
			originFilter || undefined,
			appFilter || undefined,
			since,
			undefined,
			100
		)
		logs = aud.logs || []
	}

	onMount(async () => {
		try {
			const [, gh, appRes] = await Promise.all([
				fetchLogs(),
				getGitHubStatus().catch(() => null),
				listApps().catch(() => ({ apps: [] }))
			])
			ignoredPushes = gh?.last_ignored_push ? [gh.last_ignored_push] : []
			apps = appRes?.apps || []
		} catch {
			logs = []
		} finally {
			loading = false
		}
	})

	let filteredLogs = $derived.by(() => {
		const q = search.trim().toLowerCase()
		if (!q) return logs
		return logs.filter(
			(l) =>
				l.event.toLowerCase().includes(q) ||
				l.description.toLowerCase().includes(q) ||
				l.actor.toLowerCase().includes(q)
		)
	})
</script>

<svelte:head>
	<title>Activity &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<div class="flex flex-wrap items-center justify-between gap-4">
		<div>
			<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
				Activity
			</h1>
			<p class="mt-0.5 text-[13px] text-muted-foreground">
				Who did what across the panel, CLI, and GitHub webhooks.
			</p>
		</div>

		<div class="flex flex-wrap items-center gap-2">
			<select
				id="origin-filter"
				aria-label="Filter by origin"
				bind:value={originFilter}
				onchange={fetchLogs}
				class="h-8 rounded-md border border-input bg-card px-2.5 text-xs text-foreground"
			>
				<option value="">All origins</option>
				<option value="panel">Panel</option>
				<option value="cli">CLI</option>
				<option value="github">GitHub</option>
				<option value="system">System</option>
			</select>
			<select
				id="app-filter"
				aria-label="Filter by app"
				bind:value={appFilter}
				onchange={fetchLogs}
				class="h-8 rounded-md border border-input bg-card px-2.5 text-xs text-foreground"
			>
				<option value="">All apps</option>
				{#each apps as a (a.id)}
					<option value={a.id}>{a.name}</option>
				{/each}
			</select>
			<select
				id="time-filter"
				aria-label="Filter by time"
				bind:value={timeFilter}
				onchange={fetchLogs}
				class="h-8 rounded-md border border-input bg-card px-2.5 text-xs text-foreground"
			>
				<option value="">All time</option>
				<option value="1h">Last hour</option>
				<option value="24h">Last 24 hours</option>
				<option value="7d">Last 7 days</option>
			</select>
			<Input
				bind:value={search}
				placeholder="Filter activity…"
				class="h-8 w-[200px] text-xs"
			/>
		</div>
	</div>

	{#if ignoredPushes.length > 0}
		<section class="space-y-2">
			<h2 class="text-sm font-semibold text-foreground">Ignored pushes</h2>
			<div
				class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)"
			>
				{#each ignoredPushes as push, idx (idx)}
					<div
						class="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-2.5 text-xs last:border-b-0"
					>
						<div>
							<span class="text-fg2">{push.description}</span>
						</div>
						<StatusBadge label="Ignored" tone="muted" dot={false} />
					</div>
				{/each}
			</div>
		</section>
	{/if}

	{#if loading}
		<div
			class="rounded-xl border border-border bg-card p-8 text-center text-[13px] text-muted-foreground"
		>
			Loading activity…
		</div>
	{:else if filteredLogs.length === 0}
		<EmptyState
			title="No activity recorded"
			description="Panel actions, deployments, and CLI commands will appear here."
		>
			{#snippet icon()}
				<Activity class="size-5" />
			{/snippet}
		</EmptyState>
	{:else}
		<div
			class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)"
		>
			{#each filteredLogs as entry (entry.id)}
				<div
					class="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-3 text-[13px] transition last:border-b-0 hover:bg-hover"
				>
					<div class="min-w-0">
						<div class="font-medium text-foreground">
							{entry.description || entry.event}
						</div>
						<div class="mt-0.5 text-xs text-muted-foreground">
							{entry.actor || 'system'} · {entry.origin || 'panel'}
						</div>
					</div>
					<div class="flex items-center gap-2.5">
						<StatusBadge label={entry.event} tone="muted" dot={false} />
						<span class="font-mono text-xs text-muted-foreground">
							{new Date(entry.created_at).toLocaleString()}
						</span>
					</div>
				</div>
			{/each}
		</div>
	{/if}
</div>
