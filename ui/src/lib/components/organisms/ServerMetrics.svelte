<script lang="ts">
	import { getHealthChecks, getSystemInfo, runSystemCleanup } from '#lib/api.js'
	import type {
		DiskCleanupResponse,
		HealthChecksResponse,
		SystemInfoResponse
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { RefreshCw, Trash2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import StatMetric from '../molecules/StatMetric.svelte'
	import KeyValueRow from '../molecules/KeyValueRow.svelte'
	import StatusBadge from '../atoms/StatusBadge.svelte'

	let sys = $state<SystemInfoResponse | null>(null)
	let health = $state<HealthChecksResponse | null>(null)
	let loading = $state(true)
	let cleaning = $state(false)
	let cleanupResult = $state<DiskCleanupResponse | null>(null)
	let error = $state<string | null>(null)

	async function loadAll() {
		loading = true
		error = null
		try {
			const [s, h] = await Promise.all([getSystemInfo(), getHealthChecks()])
			sys = s
			health = h
		} catch (err) {
			error =
				err instanceof Error ? err.message : 'Failed to load server metrics'
		} finally {
			loading = false
		}
	}

	onMount(loadAll)

	async function handleCleanup() {
		cleaning = true
		error = null
		try {
			cleanupResult = await runSystemCleanup()
			await loadAll()
		} catch (err) {
			error = err instanceof Error ? err.message : 'Cleanup failed'
		} finally {
			cleaning = false
		}
	}

	function formatBytes(bytes?: number): string {
		if (!bytes) return '0 B'
		const gb = bytes / (1024 * 1024 * 1024)
		if (gb >= 1) return `${gb.toFixed(1)} GB`
		return `${Math.round(bytes / (1024 * 1024))} MB`
	}

	let memUsed = $derived(
		sys ? Math.max(0, sys.mem_total_bytes - sys.mem_available_bytes) : 0
	)
	let memPct = $derived(
		sys && sys.mem_total_bytes > 0
			? Math.round((memUsed / sys.mem_total_bytes) * 100)
			: 0
	)
	let diskPct = $derived(
		sys?.disk && sys.disk.total_bytes > 0
			? Math.round((sys.disk.used_bytes / sys.disk.total_bytes) * 100)
			: 0
	)
</script>

{#if error}
	<div
		class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] text-err"
	>
		{error}
	</div>
{/if}

{#if loading && !sys}
	<div
		class="rounded-xl border border-border bg-card p-8 text-center text-[13px] text-muted-foreground"
	>
		Loading server metrics…
	</div>
{:else if sys}
	<div class="space-y-6">
		<!-- Top metrics -->
		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
			<StatMetric
				label="CPU load (1m)"
				value={sys.load_1m}
				detail={`${sys.cpu_cores} vCPU`}
				percent={Math.min(
					100,
					Math.round((Number(sys.load_1m) / Math.max(1, sys.cpu_cores)) * 100)
				)}
			/>
			<StatMetric
				label="Memory"
				value={formatBytes(memUsed)}
				detail={`of ${formatBytes(sys.mem_total_bytes)}`}
				percent={memPct}
				tone={memPct > 85 ? 'warn' : 'ok'}
			/>
			<StatMetric
				label="Disk"
				value={formatBytes(sys.disk?.used_bytes)}
				detail={`of ${formatBytes(sys.disk?.total_bytes)}`}
				percent={diskPct}
				tone={diskPct > 85 ? 'warn' : 'default'}
			/>
			<StatMetric
				label="Security updates"
				value={String(sys.pending_security_updates)}
				detail={sys.reboot_required ? 'Reboot required' : 'Up to date'}
				tone={sys.reboot_required ? 'warn' : 'ok'}
			/>
		</div>

		<!-- Disk usage & cleanup -->
		<section
			class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
		>
			<div class="flex flex-wrap items-center justify-between gap-3">
				<div>
					<h2 class="text-sm font-semibold text-foreground">Disk usage</h2>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Container images, build cache, logs, and databases on the host.
					</p>
				</div>
				<div class="flex items-center gap-2">
					<Button
						variant="outline"
						size="sm"
						onclick={loadAll}
						class="gap-1.5 text-xs"
					>
						<RefreshCw class="size-3.5" />
						<span>Refresh</span>
					</Button>
					<Button
						variant="outline"
						size="sm"
						onclick={handleCleanup}
						disabled={cleaning}
						class="gap-1.5 text-xs"
					>
						<Trash2 class="size-3.5" />
						<span>{cleaning ? 'Cleaning…' : 'Clean up unused'}</span>
					</Button>
				</div>
			</div>

			{#if cleanupResult}
				<div
					class="mt-3 rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok"
				>
					Reclaimed {formatBytes(cleanupResult.freed_bytes)}.
				</div>
			{/if}

			{#if sys.disk?.categories?.length}
				<div class="mt-4 divide-y divide-border">
					{#each sys.disk.categories as cat (cat.key)}
						<KeyValueRow
							label={cat.label || cat.key}
							value={formatBytes(cat.size_bytes)}
							mono
						/>
					{/each}
				</div>
			{/if}
		</section>

		<div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
			<!-- Doctor health checks -->
			<section
				class="min-w-0 rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
			>
				<div class="mb-3 flex items-center justify-between">
					<h2 class="text-sm font-semibold text-foreground">Health checks</h2>
					{#if health}
						<StatusBadge
							label={health.has_failed ? 'Attention needed' : 'All passing'}
							tone={health.has_failed ? 'warn' : 'ok'}
						/>
					{/if}
				</div>
				<div class="divide-y divide-border">
					{#each health?.checks ?? [] as chk (chk.name)}
						<div
							class="flex items-start justify-between gap-3 py-2.5 text-[13px]"
						>
							<div class="min-w-0">
								<div class="font-medium text-foreground">{chk.name}</div>
								<div class="text-xs wrap-anywhere text-muted-foreground">
									{chk.detail}
								</div>
							</div>
							<StatusBadge label={chk.status} />
						</div>
					{/each}
				</div>
			</section>

			<!-- Versions -->
			<section
				class="min-w-0 rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
			>
				<h2 class="mb-2 text-sm font-semibold text-foreground">Versions</h2>
				<KeyValueRow
					label="dermaga"
					value={`v${sys.version} (${sys.commit?.slice(0, 7)})`}
					mono
				/>
				<KeyValueRow label="Podman" value={sys.podman_version || '—'} mono />
				<KeyValueRow label="Traefik" value={sys.traefik_status || '—'} mono />
				<KeyValueRow
					label="Schema version"
					value={String(sys.schema_version)}
					mono
				/>
			</section>
		</div>
	</div>
{/if}
