<script lang="ts">
	import { goto } from '$app/navigation'
	import { getContext } from 'svelte'
	import { redeploy, updateAppSettings } from '#lib/api.js'
	import type { AppDetailResponse } from '#lib/types/api.js'
	import { ArrowRight } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import SlotBadge from '#lib/components/atoms/SlotBadge.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import KeyValueRow from '#lib/components/molecules/KeyValueRow.svelte'

	const ctx = getContext<{
		readonly app: AppDetailResponse | null
		refresh: () => Promise<void>
	}>('appWorkspace')

	let app = $derived(ctx.app)
	let latestDeploy = $derived(app?.deployments?.[0])
	let togglingAutoDeploy = $state(false)
	let deployingFirst = $state(false)
	let deployError = $state<string | null>(null)

	async function handleFirstDeploy() {
		if (!app || deployingFirst) return
		deployingFirst = true
		deployError = null
		try {
			const res = await redeploy(app.id)
			if (!res.ok) {
				deployError = res.error || 'Failed to start the deploy'
				return
			}
			await ctx.refresh()
			if (res.data?.id) {
				goto(`/deployments/${encodeURIComponent(res.data.id)}`)
			}
		} catch (err) {
			deployError =
				err instanceof Error ? err.message : 'Failed to start the deploy'
		} finally {
			deployingFirst = false
		}
	}

	async function handleToggleAutoDeploy(next: boolean) {
		if (!app || togglingAutoDeploy) return
		togglingAutoDeploy = true
		try {
			await updateAppSettings(app.id, {
				branch: app.branch,
				containerfile_path: app.containerfile_path,
				build_context: app.build_context,
				port: app.port,
				health_type: app.health_type,
				health_path: app.health_path,
				health_cmd: app.health_cmd,
				health_timeout_sec: app.health_timeout_sec,
				health_consecutive: app.health_consecutive,
				memory_limit: app.memory_limit,
				cpu_limit: app.cpu_limit,
				pids_limit: app.pids_limit,
				read_only_root: app.read_only_root,
				add_capabilities: app.add_capabilities || [],
				auto_deploy: next
			})
			await ctx.refresh()
		} finally {
			togglingAutoDeploy = false
		}
	}
</script>

{#if app}
	{#if app.runtime?.state === 'down'}
		<div
			role="alert"
			class="rounded-xl border border-err/30 bg-err-bg px-4 py-3 text-[13px] text-err"
		>
			<strong>Service is down:</strong>
			{app.runtime.down_reason ||
				'The container failed to start and self-heal could not restore the previous release.'}
		</div>
	{/if}
	<div class="grid grid-cols-1 gap-6 lg:grid-cols-3">
		<!-- Left 2 cols -->
		<div class="space-y-6 lg:col-span-2">
			<!-- Live release -->
			<section
				class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
			>
				<div class="flex flex-wrap items-center justify-between gap-3">
					<h2 class="text-sm font-semibold text-foreground">Live release</h2>
					{#if latestDeploy}
						<SlotBadge
							name={latestDeploy.release_number % 2 === 0 ? 'green' : 'blue'}
							label={latestDeploy.release_number % 2 === 0
								? 'Green slot'
								: 'Blue slot'}
						/>
					{/if}
				</div>

				{#if latestDeploy}
					<div class="mt-3 space-y-2 text-[13px]">
						<div class="flex flex-wrap items-center gap-2">
							<a
								href={`/deployments/${latestDeploy.id}`}
								class="font-mono font-medium text-accent-text hover:underline"
							>
								Release #{latestDeploy.release_number}
							</a>
							<span class="text-muted-foreground">·</span>
							<span class="font-mono text-xs text-foreground">
								{latestDeploy.commit_hash?.slice(0, 7) || 'HEAD'}
							</span>
							<span class="truncate text-fg2">
								{latestDeploy.commit_message || ''}
							</span>
						</div>
						<div class="text-xs text-muted-foreground">
							Started {new Date(latestDeploy.started_at).toLocaleString()} · trigger:
							{latestDeploy.trigger}
						</div>
					</div>
				{:else}
					<div class="mt-2 space-y-3">
						<div class="flex flex-wrap items-center justify-between gap-3">
							<div>
								<p class="text-[13px] font-medium text-foreground">
									Not deployed yet
								</p>
								<p class="mt-0.5 text-xs text-muted-foreground">
									Finish configuring volumes, variables, or start command, then
									deploy the first release.
								</p>
							</div>
							<Button
								size="sm"
								disabled={deployingFirst}
								onclick={handleFirstDeploy}
							>
								{deployingFirst ? 'Deploying…' : 'Deploy'}
							</Button>
						</div>
						{#if deployError}
							<p class="text-xs text-err" role="alert">{deployError}</p>
						{/if}
					</div>
				{/if}
			</section>

			<!-- Recent deployments -->
			<section
				class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
			>
				<div class="mb-3 flex items-center justify-between">
					<h2 class="text-sm font-semibold text-foreground">Deployments</h2>
					<a
						href={`/apps/${app.id}/deployments`}
						class="inline-flex items-center gap-1 text-xs font-medium text-accent-text hover:underline"
					>
						<span>All deployments</span>
						<ArrowRight class="size-3.5" />
					</a>
				</div>

				<div class="divide-y divide-border">
					{#each (app.deployments || []).slice(0, 4) as dep (dep.id)}
						<div
							class="flex items-center justify-between gap-3 py-2.5 text-[13px]"
						>
							<div class="flex min-w-0 items-center gap-2.5">
								<a
									href={`/deployments/${dep.id}`}
									class="font-mono text-xs font-medium text-accent-text hover:underline"
								>
									#{dep.release_number}
								</a>
								<span class="font-mono text-xs text-foreground">
									{dep.commit_hash?.slice(0, 7) || 'HEAD'}
								</span>
								<span class="truncate text-xs text-muted-foreground">
									{dep.commit_message || dep.trigger}
								</span>
							</div>
							<StatusBadge label={dep.status_label || dep.status} />
						</div>
					{:else}
						<p class="py-4 text-center text-xs text-muted-foreground">
							No deployment history yet.
						</p>
					{/each}
				</div>
			</section>
		</div>

		<!-- Right col -->
		<div class="space-y-6">
			<section
				class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
			>
				<div class="flex items-center justify-between gap-3">
					<div>
						<h2 class="text-sm font-semibold text-foreground">
							Deploy on push
						</h2>
						<p class="mt-0.5 text-xs text-muted-foreground">
							Auto-deploy pushes to <span class="font-mono">{app.branch}</span>.
						</p>
					</div>
					<Switch
						checked={app.auto_deploy}
						onCheckedChange={handleToggleAutoDeploy}
						disabled={togglingAutoDeploy}
						aria-label="Deploy on push"
					/>
				</div>
			</section>

			<section
				class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
			>
				<h2 class="mb-2 text-sm font-semibold text-foreground">Resources</h2>
				<KeyValueRow
					label="CPU usage"
					value={app.runtime?.cpu_percent || '—'}
					mono
				/>
				<KeyValueRow
					label="Memory"
					value={app.runtime?.memory_usage || app.memory_limit || 'Default'}
					mono
				/>
				<KeyValueRow
					label="Restarts"
					value={String(app.runtime?.restart_count ?? 0)}
					mono
				/>
			</section>

			<section
				class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
			>
				<h2 class="mb-2 text-sm font-semibold text-foreground">Details</h2>
				<KeyValueRow label="Port" value={String(app.port)} mono />
				<KeyValueRow
					label="Containerfile"
					value={app.containerfile_path}
					mono
				/>
				<KeyValueRow
					label="Health check"
					value={app.health_type === 'http' ? app.health_path : app.health_type}
					mono
				/>
			</section>
		</div>
	</div>
{/if}
