<script lang="ts">
	import { onMount } from 'svelte'
	import { getServerStatus } from '#lib/api.js'
	import { isUpdating } from '#lib/home.js'
	import { loadApps, shell } from '#lib/shell.svelte.js'
	import type { ServerStatus } from '#lib/types/api.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import StatMetric from '../molecules/StatMetric.svelte'
	import StatusBadge from '../atoms/StatusBadge.svelte'

	let status = $state<ServerStatus | null>(null)
	let error = $state<string | null>(null)

	let warnings = $derived(status?.warnings?.length ?? 0)
	let certificates = $derived(status?.certificate_warnings?.length ?? 0)

	function formatBytes(bytes: number): string {
		const gb = bytes / 1024 ** 3
		return gb >= 1
			? `${gb.toFixed(1)} GB`
			: `${(bytes / 1024 ** 2).toFixed(0)} MB`
	}

	onMount(() => {
		loadApps().catch(() => {})
		getServerStatus()
			.then((s) => (status = s))
			.catch((err) => {
				error = err instanceof Error ? err.message : 'The server gave no answer'
			})
	})
</script>

{#if error}
	<div role="alert" class="rounded-xl bg-err-bg px-6 py-4 text-err">
		{error}
	</div>
{:else if !status}
	<Skeleton class="h-26 rounded-xl" />
{:else}
	<section
		aria-label="Server"
		class="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4"
	>
		<StatMetric
			label="Daemon memory"
			value={formatBytes(status.daemon_rss ?? 0)}
			detail={status.version.startsWith('v')
				? status.version
				: `v${status.version}`}
		/>
		<StatMetric
			label="Applications"
			value={String(shell.apps.length)}
			detail={`${shell.apps.filter(isUpdating).length} updating`}
		/>
		<StatMetric
			label="Warnings"
			value={String(warnings)}
			detail={certificates > 0
				? `${certificates} about secure connections`
				: 'All clear'}
		/>
		<div
			class="flex flex-col justify-between gap-2 rounded-xl bg-secondary p-5"
		>
			<div class="flex items-center justify-between gap-2">
				<span class="text-xs font-medium text-muted-foreground">Server</span>
				<StatusBadge
					label={status.database_ok ? 'Healthy' : 'Degraded'}
					tone={status.database_ok ? 'ok' : 'warn'}
				/>
			</div>
			<span
				class="text-sm text-muted-foreground"
				title={`Database schema version ${status.schema_version}`}
			>
				Database: {status.database_ok ? 'healthy' : 'unhealthy'}
			</span>
		</div>
	</section>
{/if}
