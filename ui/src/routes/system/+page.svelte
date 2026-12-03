<script lang="ts">
	import { getSession, getSystemInfo, runSystemCleanup } from '#lib/api.js'
	import PageHeader from '#lib/components/PageHeader.svelte'
	import StatusBadge from '#lib/components/StatusBadge.svelte'
	import type {
		DiskCleanupResponse,
		SystemInfoResponse
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'

	let info = $state<SystemInfoResponse | null>(null)
	let loading = $state(true)
	let error = $state<string | null>(null)
	let cleaning = $state(false)
	let cleanupResult = $state<DiskCleanupResponse | null>(null)
	let cleanupErr = $state<string | null>(null)

	function formatBytes(bytes: number): string {
		if (!bytes || bytes <= 0) return '0 B'
		const units = ['B', 'KB', 'MB', 'GB', 'TB']
		let idx = 0
		let val = bytes
		while (val >= 1024 && idx < units.length - 1) {
			val /= 1024
			idx++
		}
		return `${val >= 10 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`
	}

	function formatUptime(seconds: number): string {
		const days = Math.floor(seconds / 86400)
		const hours = Math.floor((seconds % 86400) / 3600)
		const minutes = Math.floor((seconds % 3600) / 60)
		const parts = []
		if (days > 0) parts.push(`${days}d`)
		if (hours > 0) parts.push(`${hours}h`)
		parts.push(`${minutes}m`)
		return parts.join(' ')
	}

	async function loadSystem() {
		loading = true
		error = null
		try {
			const session = await getSession()
			if (session.setup_required) {
				window.location.href = '/setup'
				return
			}
			if (!session.authenticated) {
				window.location.href = '/login'
				return
			}
			info = await getSystemInfo()
		} catch (err) {
			error =
				err instanceof Error ? err.message : 'Failed to load system information'
		} finally {
			loading = false
		}
	}

	async function handleCleanup() {
		cleaning = true
		cleanupErr = null
		cleanupResult = null
		try {
			cleanupResult = await runSystemCleanup()
			info = await getSystemInfo()
		} catch (err) {
			cleanupErr =
				err instanceof Error ? err.message : 'Failed to run disk cleanup'
		} finally {
			cleaning = false
		}
	}

	onMount(() => {
		loadSystem()
	})
</script>

<svelte:head>
	<title>System &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<PageHeader
		title="System"
		subtitle="Host resources, component versions, and disk usage"
	>
		{#snippet actions()}
			<button
				type="button"
				disabled={loading}
				onclick={loadSystem}
				class="w-fit rounded-lg border border-stone-300 bg-white px-3.5 py-2 text-xs font-medium text-stone-700 shadow-sm transition-colors hover:bg-stone-50 focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50 dark:border-stone-700 dark:bg-stone-900 dark:text-stone-200 dark:hover:bg-stone-800"
			>
				Refresh
			</button>
		{/snippet}
	</PageHeader>

	{#if error}
		<div
			role="alert"
			class="rounded-xl border border-red-200 bg-red-50 p-4 text-sm text-red-800 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300"
		>
			{error}
		</div>
	{:else if loading || !info}
		<div class="grid grid-cols-1 gap-4 md:grid-cols-2">
			{#each [1, 2] as _}
				<div
					class="h-44 animate-pulse rounded-xl bg-stone-100 dark:bg-stone-800/50"
				></div>
			{/each}
		</div>
	{:else}
		<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
			<!-- App & Host Versions -->
			<section
				class="space-y-3 rounded-xl border border-stone-200 bg-white p-5 text-xs shadow-sm dark:border-stone-800 dark:bg-stone-900"
			>
				<h2 class="text-sm font-semibold">Versions &amp; Host</h2>
				<dl class="space-y-2">
					<div class="flex justify-between gap-4">
						<dt class="text-stone-600 dark:text-stone-400">dermaga</dt>
						<dd class="font-mono font-medium">
							{info.version}
							{#if info.commit}
								<span class="text-stone-600 dark:text-stone-400">
									({info.commit})
								</span>
							{/if}
						</dd>
					</div>
					<div class="flex justify-between gap-4">
						<dt class="text-stone-600 dark:text-stone-400">Database schema</dt>
						<dd class="font-mono">v{info.schema_version}</dd>
					</div>
					<div class="flex justify-between gap-4">
						<dt class="text-stone-600 dark:text-stone-400">Podman</dt>
						<dd class="font-mono">{info.podman_version || 'unknown'}</dd>
					</div>
					<div class="flex items-center justify-between gap-4">
						<dt class="text-stone-600 dark:text-stone-400">Traefik</dt>
						<dd>
							<StatusBadge
								label={info.traefik_status === 'active'
									? 'running'
									: info.traefik_status}
							/>
						</dd>
					</div>
					<div class="flex justify-between gap-4">
						<dt class="text-stone-600 dark:text-stone-400">Host uptime</dt>
						<dd class="tabular-nums">{formatUptime(info.host_uptime_sec)}</dd>
					</div>
				</dl>
			</section>

			<!-- CPU, RAM, Swap, Updates -->
			<section
				class="space-y-3 rounded-xl border border-stone-200 bg-white p-5 text-xs shadow-sm dark:border-stone-800 dark:bg-stone-900"
			>
				<h2 class="text-sm font-semibold">CPU, Memory &amp; Updates</h2>
				<dl class="space-y-2">
					<div class="flex justify-between gap-4">
						<dt class="text-stone-600 dark:text-stone-400">CPU</dt>
						<dd class="font-mono tabular-nums">
							{info.cpu_cores} cores &bull; load {info.load_1m}, {info.load_5m}, {info.load_15m}
						</dd>
					</div>
					<div class="flex justify-between gap-4">
						<dt class="text-stone-600 dark:text-stone-400">RAM available</dt>
						<dd class="font-mono tabular-nums">
							{formatBytes(info.mem_available_bytes)} / {formatBytes(
								info.mem_total_bytes
							)}
						</dd>
					</div>
					<div class="flex justify-between gap-4">
						<dt class="text-stone-600 dark:text-stone-400">Swap used</dt>
						<dd class="font-mono tabular-nums">
							{#if info.swap_total_bytes > 0}
								{formatBytes(info.swap_used_bytes)} / {formatBytes(
									info.swap_total_bytes
								)}
							{:else}
								none
							{/if}
						</dd>
					</div>
					<div class="flex justify-between gap-4">
						<dt class="text-stone-600 dark:text-stone-400">
							Pending security updates
						</dt>
						<dd class="font-mono tabular-nums">
							{info.pending_security_updates}
						</dd>
					</div>
					<div class="flex items-center justify-between gap-4">
						<dt class="text-stone-600 dark:text-stone-400">Reboot required</dt>
						<dd>
							{#if info.reboot_required}
								<StatusBadge label="warn" />
							{:else}
								<span>No</span>
							{/if}
						</dd>
					</div>
				</dl>
			</section>
		</div>

		<!-- Disk Usage & Cleanup -->
		<section
			class="space-y-4 rounded-xl border border-stone-200 bg-white p-5 text-xs shadow-sm dark:border-stone-800 dark:bg-stone-900"
		>
			<div class="flex flex-wrap items-center justify-between gap-3">
				<div>
					<h2 class="text-sm font-semibold">Disk Usage</h2>
					<p class="text-stone-600 dark:text-stone-400">
						{formatBytes(info.disk.used_bytes)} used of {formatBytes(
							info.disk.total_bytes
						)} ({info.disk.used_percent}%, {formatBytes(info.disk.avail_bytes)}
						free)
					</p>
				</div>
				<button
					type="button"
					disabled={cleaning}
					onclick={handleCleanup}
					class="rounded-lg bg-brand-primary px-4 py-2 font-medium text-brand-btn-text shadow-sm transition-colors hover:bg-brand-hover focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50"
				>
					{cleaning ? 'Cleaning up...' : 'Clean up'}
				</button>
			</div>

			<div
				class="h-2.5 w-full overflow-hidden rounded-full bg-stone-100 dark:bg-stone-800"
				role="progressbar"
				aria-valuenow={info.disk.used_percent}
				aria-valuemin={0}
				aria-valuemax={100}
				aria-label="Disk usage {info.disk.used_percent}%"
			>
				<div
					class="h-full transition-all {info.disk.used_percent >= 95
						? 'bg-red-600'
						: info.disk.used_percent >= 85
							? 'bg-amber-500'
							: 'bg-emerald-600'}"
					style="width: {Math.min(100, Math.max(0, info.disk.used_percent))}%"
				></div>
			</div>

			{#if info.disk.used_percent >= 95}
				<div
					role="alert"
					class="rounded-lg border border-red-300 bg-red-50 p-3 text-red-900 dark:border-red-800 dark:bg-red-950/40 dark:text-red-200"
				>
					Disk usage is at or above 95%. New builds are refused while running
					apps keep serving. Run Clean up or free space outside dermaga.
				</div>
			{:else if info.disk.used_percent >= 85}
				<div
					role="alert"
					class="rounded-lg border border-amber-300 bg-amber-50 p-3 text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200"
				>
					Disk usage is above 85%. Run Clean up to reclaim unused images, build
					cache, and old build logs.
				</div>
			{/if}

			{#if cleanupErr}
				<div
					role="alert"
					class="rounded-lg border border-red-200 bg-red-50 p-3 text-red-800 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300"
				>
					{cleanupErr}
				</div>
			{/if}

			{#if cleanupResult}
				<div
					role="status"
					class="rounded-lg border border-emerald-200 bg-emerald-50 p-3 text-emerald-800 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-300"
				>
					Cleanup complete: used space went from {formatBytes(
						cleanupResult.before_used_bytes
					)} to {formatBytes(cleanupResult.after_used_bytes)} (freed {formatBytes(
						cleanupResult.freed_bytes
					)}). Live and rollback releases were kept.
				</div>
			{/if}

			<div class="divide-y divide-stone-100 dark:divide-stone-800">
				{#each info.disk.categories as cat}
					<div
						class="flex flex-col justify-between gap-1 py-2.5 sm:flex-row sm:items-center"
					>
						<div>
							<p class="font-medium text-stone-900 dark:text-stone-100">
								{cat.label}
							</p>
							{#if cat.detail}
								<p class="text-stone-600 dark:text-stone-400">{cat.detail}</p>
							{/if}
						</div>
						<div class="flex items-center gap-4 font-mono tabular-nums">
							<span>{formatBytes(cat.size_bytes)}</span>
							{#if cat.reclaimable_bytes > 0}
								<span class="text-emerald-700 dark:text-emerald-400">
									reclaimable {formatBytes(cat.reclaimable_bytes)}
								</span>
							{/if}
						</div>
					</div>
				{/each}
			</div>
		</section>
	{/if}
</div>
