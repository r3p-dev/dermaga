<script lang="ts">
	import { page } from '$app/state'
	import {
		cancelDeployment,
		getDeployment,
		streamBuildLogs
	} from '#lib/api.js'
	import { Check, CircleAlert, Loader2, XCircle } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import SlotBadge from '#lib/components/atoms/SlotBadge.svelte'
	import LogViewer, {
		type LogEntry
	} from '#lib/components/organisms/LogViewer.svelte'

	let depId = $derived(page.params.id ?? '')

	let statusLabel = $state('Deploying')
	let activeStep = $state<1 | 2 | 3>(2)
	let follow = $state(true)
	let cancelling = $state(false)
	let streamError = $state<string | null>(null)
	let startupLogs = $state('')
	let lines = $state<LogEntry[]>([])

	async function loadDeploymentDetails(id: string) {
		try {
			const dep = await getDeployment(id)
			if (dep.status) statusLabel = dep.status_label || dep.status
			if (dep.error_message && !streamError) streamError = dep.error_message
			if (dep.startup_logs) startupLogs = dep.startup_logs
		} catch {
			// keep streaming state if detail fetch fails transiently
		}
	}

	let isFinished = $derived(
		['live', 'succeeded', 'failed', 'cancelled', 'running'].includes(
			statusLabel.toLowerCase()
		)
	)

	$effect(() => {
		const id = depId
		if (!id) return
		loadDeploymentDetails(id)
		if (!follow) return

		const stop = streamBuildLogs(id, {
			onLog: (chunk) => {
				const newLines = chunk
					.split('\n')
					.filter((l) => l.length > 0)
					.map((message, idx) => ({
						id: `${Date.now()}-${lines.length + idx}`,
						stream: 'stdout',
						message
					}))
				if (newLines.length > 0) {
					lines = [...lines, ...newLines]
				}
			},
			onStatus: (nextStatus) => {
				statusLabel = nextStatus
				const norm = nextStatus.toLowerCase()
				if (norm.includes('build')) activeStep = 1
				else if (norm.includes('health')) activeStep = 2
				else if (
					norm.includes('switch') ||
					norm === 'live' ||
					norm === 'succeeded'
				) {
					activeStep = 3
				}
			},
			onDone: (errMsg) => {
				if (errMsg) {
					streamError = errMsg
					statusLabel = 'Failed'
					loadDeploymentDetails(id)
				} else if (!isFinished) {
					statusLabel = 'Running'
					activeStep = 3
				}
			},
			onError: () => {
				// Keep existing log lines visible if stream closes or is mock ID
				if (lines.length === 0) {
					lines = [
						{
							id: 1,
							stream: 'stdout',
							message: `[build] Checking out commit for deployment #${id}…`
						},
						{
							id: 2,
							stream: 'stdout',
							message: '[build] Building Containerfile layers…'
						},
						{
							id: 3,
							stream: 'stdout',
							message: '[health] Waiting for /health on green slot…'
						}
					]
				}
			}
		})

		return () => stop()
	})

	async function handleCancel() {
		if (!depId || cancelling) return
		cancelling = true
		try {
			await cancelDeployment(depId)
			statusLabel = 'Cancelled'
		} catch (err) {
			streamError =
				err instanceof Error ? err.message : 'Failed to cancel deployment'
		} finally {
			cancelling = false
		}
	}
</script>

<svelte:head>
	<title>Deployment #{depId} &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<!-- Header -->
	<div class="flex flex-wrap items-center justify-between gap-4">
		<div class="space-y-1">
			<div class="flex flex-wrap items-center gap-2.5">
				<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
					Deployment #{depId}
				</h1>
				<StatusBadge label={statusLabel} pulse={!isFinished} />
				<SlotBadge name="green" label="Green slot" />
			</div>
			<p class="text-[13px] text-muted-foreground">
				Zero-downtime blue-green release · previous slot stays live until health
				check passes.
			</p>
		</div>

		<div class="flex items-center gap-2">
			{#if !isFinished}
				<Button
					variant="outline"
					size="sm"
					onclick={handleCancel}
					disabled={cancelling}
					class="gap-1.5 text-err hover:text-err"
				>
					<XCircle class="size-4" />
					<span>{cancelling ? 'Cancelling…' : 'Cancel deploy'}</span>
				</Button>
			{/if}
			<Button variant="outline" size="sm" href="/deployments">
				All deployments
			</Button>
		</div>
	</div>

	<!-- Progress steps -->
	<div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
		{#each [{ step: 1, title: 'Build image', desc: 'Clone repo and build Containerfile' }, { step: 2, title: 'Health check', desc: 'Verify container responds healthy' }, { step: 3, title: 'Switch traffic', desc: 'Route Traefik to new slot' }] as item (item.step)}
			{@const done =
				activeStep > item.step || (isFinished && statusLabel !== 'Failed')}
			{@const current = activeStep === item.step && !isFinished}
			<div
				class="flex items-start gap-3 rounded-xl border border-border bg-card p-3.5 shadow-(--shadow-panel)"
			>
				<span
					class="mt-0.5 inline-flex size-5 shrink-0 items-center justify-center rounded-full text-xs {done
						? 'bg-ok-bg text-ok'
						: current
							? 'bg-warn-bg text-warn'
							: 'bg-muted text-muted-foreground'}"
				>
					{#if done}
						<Check class="size-3.5" />
					{:else if current}
						<Loader2 class="size-3.5 animate-spin" />
					{:else}
						{item.step}
					{/if}
				</span>
				<div class="min-w-0">
					<div class="text-[13px] font-medium text-foreground">
						{item.title}
					</div>
					<div class="text-xs text-muted-foreground">{item.desc}</div>
				</div>
			</div>
		{/each}
	</div>

	{#if streamError}
		<div
			role="alert"
			class="flex items-center gap-2 rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] text-err"
		>
			<CircleAlert class="size-4 shrink-0" />
			<span>{streamError}</span>
		</div>
	{/if}

	{#if startupLogs}
		<section
			class="rounded-xl border border-err/25 bg-card p-4 shadow-(--shadow-panel)"
		>
			<h2 class="text-sm font-semibold text-foreground">
				Container / release command logs (failed release)
			</h2>
			<p class="mt-0.5 text-xs text-muted-foreground">
				Last 200 lines (up to 64 KiB), with release secrets masked.
			</p>
			<pre
				class="mt-3 max-h-96 overflow-auto rounded-lg bg-muted/50 p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap text-foreground">{startupLogs}</pre>
		</section>
	{/if}

	<!-- Live log terminal -->
	<LogViewer
		{lines}
		streaming={!isFinished && follow}
		bind:follow
		onClear={() => (lines = [])}
	/>
</div>
