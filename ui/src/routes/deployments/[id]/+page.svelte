<script lang="ts">
	import { goto } from '$app/navigation'
	import { page } from '$app/state'
	import {
		getApp,
		getDeployment,
		redeploy,
		rollback,
		startFreshCopy,
		streamBuildLogs
	} from '#lib/api.js'
	import { asSummary } from '#lib/app.js'
	import { appHealth } from '#lib/home.js'
	import { lastError, parseLines, type LogLine } from '#lib/logs.js'
	import { shell } from '#lib/shell.svelte.js'
	import { getDeploymentStatus } from '#lib/status.js'
	import { dayAndTime, fullDate } from '#lib/time.js'
	import { changeName, stepViews } from '#lib/versions.js'
	import type { AppDetailResponse, DeploymentInfo } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FindInput from '#lib/components/molecules/FindInput.svelte'
	import FollowSwitch from '#lib/components/molecules/FollowSwitch.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import StepBar from '#lib/components/molecules/StepBar.svelte'
	import GoBackDialog from '#lib/components/organisms/GoBackDialog.svelte'
	import LogBox from '#lib/components/organisms/LogBox.svelte'
	import StopUpdateDialog from '#lib/components/organisms/StopUpdateDialog.svelte'

	let id = $derived(page.params.id ?? '')

	let version = $state<DeploymentInfo | null>(null)
	let app = $state<AppDetailResponse | null>(null)
	let error = $state<string | null>(null)
	let streamed = $state('')
	let logError = $state(false)
	let follow = $state(true)
	let find = $state('')
	let stopOpen = $state(false)
	let backOpen = $state(false)
	let busy = $state(false)
	let actionError = $state<string | null>(null)
	let log = $state<LogBox | null>(null)

	async function load() {
		const wanted = id
		try {
			const next = await getDeployment(wanted)
			const owner = await getApp(next.app_id)
			if (wanted !== id) return
			// A finished version reads from the top; only a running one follows.
			if (!version) follow = getDeploymentStatus(next.status).inProgress
			version = next
			app = owner
			error = null
		} catch (err) {
			if (wanted === id)
				error = err instanceof Error ? err.message : 'The version did not load.'
		}
	}

	// The stream starts with everything so far, so a new connection starts a new text.
	function listen(of: string): () => void {
		streamed = ''
		logError = false
		return streamBuildLogs(of, {
			onLog: (chunk) => {
				streamed += chunk.endsWith('\n') ? chunk : `${chunk}\n`
			},
			onStatus: load,
			onDone: load,
			onError: () => (logError = true)
		})
	}

	let stopListening: (() => void) | undefined
	$effect(() => {
		version = app = null
		follow = true
		find = ''
		actionError = null
		load()
		stopListening = listen(id)
		return () => stopListening?.()
	})
	function listenAgain() {
		stopListening?.()
		stopListening = listen(id)
	}

	let meta = $derived(getDeploymentStatus(version?.status ?? ''))
	let running = $derived(meta.inProgress)
	$effect(() => {
		if (!running) return
		const timer = setInterval(load, 2_000)
		return () => clearInterval(timer)
	})

	let failed = $derived(meta.status === 'failed')
	let title = $derived.by(() => {
		if (!version) return ''
		if (meta.status === 'queued') return 'A new version is waiting'
		if (running)
			return version.trigger === 'rollback'
				? 'Going back to an earlier version'
				: 'A new version is on its way'
		if (failed) return 'This version did not go online'
		if (meta.live) return 'This version is online'
		if (meta.status === 'cancelled') return 'This update was stopped'
		if (meta.status === 'superseded') return 'A newer version came first'
		return 'An earlier version'
	})
	let crumb = $derived(
		running ? 'New version' : failed ? 'Failed version' : 'Version'
	)
	$effect(() => {
		shell.crumbs = app
			? [
					{ label: 'Projects', href: '/projects' },
					{ label: app.project_name, href: `/projects/${app.project_id}` },
					{ label: app.name, href: `/apps/${app.id}` },
					{ label: crumb }
				]
			: []
		return () => {
			shell.crumbs = []
		}
	})

	let sent = $derived.by(() => {
		if (!version) return ''
		const by = version.triggered_by
			? `${version.trigger === 'push' ? 'sent' : 'started'} by ${version.triggered_by} `
			: ''
		const day = dayAndTime(version.started_at)
		const when = day.startsWith('Today, ')
			? `at ${day.slice(7)}`
			: `on ${fullDate(new Date(version.started_at))}`
		return `“${changeName(version)}”, ${by}${when}`
	})

	let away = $derived((app?.volume_count ?? 0) > 0)
	let steps = $derived(version?.steps ?? [])
	// The last step says what stays behind; after a failure there is nothing to tidy.
	let shown = $derived(
		failed
			? steps.filter((s) => s.key !== 'tidy' || s.state === 'stopped')
			: steps
	)
	const views = (short: boolean) =>
		stepViews(short ? shown.filter((s) => s.key !== 'tidy') : shown, {
			fromImage: app?.source_type === 'image',
			away,
			short
		})

	let lines = $derived.by<LogLine[]>(() => [
		...parseLines(streamed || version?.build_logs || ''),
		...parseLines(version?.startup_logs ?? '')
	])
	let quote = $derived(
		failed ? lastError(lines) || (version?.error_message ?? '') : ''
	)

	let online = $derived(Boolean(app?.active_release_id))
	let up = $derived(app ? appHealth(asSummary(app)) === 'up' : false)
	// Title, text, and the one sentence a phone shows.
	let news = $derived(
		!online
			? [
					'This is the first version.',
					'It goes online when it passes the test.',
					'It goes online when it passes the test.'
				]
			: away
				? [
						'Visitors see the current version for now.',
						'The app is away for a few seconds when the new one takes over.',
						'The app is away for a few seconds when this one takes over.'
					]
				: [
						'Visitors notice nothing.',
						'They see the current version until the new one passes the test.',
						'Visitors see the current version until this one works.'
					]
	)
	let stoppedAt = $derived(steps.find((s) => s.state === 'stopped')?.key)
	const WHERE: Record<string, [what: string, todo: string]> = {
		code: [
			'It stopped while getting the code.',
			'Check that GitHub is connected and the branch still exists, then try again.'
		],
		build: [
			'It stopped while building.',
			'Look at the last lines below, fix it in your code and push again.'
		],
		prepare: [
			'The command that runs before going live failed.',
			'Fix it in your code and push again, or change the command.'
		],
		test: [
			'The app started but did not pass the test.',
			'Check the page to test, the port and the variables, then try again.'
		],
		live: [
			'It passed the test, but visitors could not be sent to it.',
			'Try again. If it happens again, look at the Server page.'
		]
	}
	let reason = $derived.by(() => {
		if (stoppedAt === 'code' && app?.source_type === 'image')
			return [
				'It stopped while downloading the image.',
				'Check the image name, then try again.'
			]
		return (
			WHERE[stoppedAt ?? ''] ?? [
				'It stopped before it was online.',
				'Look at the last lines below, then try again.'
			]
		)
	})
	let change = $derived(
		{
			prepare: ['Change the command', '/advanced'],
			test: ['Change the test', '/advanced'],
			code: ['Change the source', '/advanced']
		}[stoppedAt ?? '']
	)

	async function tryAgain() {
		if (!version || !app) return
		busy = true
		actionError = null
		try {
			// The same change again: a failed return goes back once more, a failed copy is copied again.
			let next: string
			if (version.trigger === 'copy') next = (await startFreshCopy(app.id)).id
			else {
				const source =
					version.trigger === 'rollback'
						? app.deployments.find(
								(d) =>
									d.rollback_eligible &&
									d.commit_hash === version!.commit_hash &&
									d.id !== version!.id
							)
						: undefined
				const res = source
					? await rollback(app.id, source.id)
					: await redeploy(
							app.id,
							app.source_type === 'image' ? undefined : version.commit_hash
						)
				if (!res.ok || !res.data)
					throw new Error(res.error ?? 'It was not started.')
				next = res.data.id
			}
			goto(`/deployments/${encodeURIComponent(next)}`)
		} catch (err) {
			actionError = err instanceof Error ? err.message : 'It was not started.'
		} finally {
			busy = false
		}
	}
</script>

<svelte:head>
	<title
		>{app ? `${app.name}, ${crumb.toLowerCase()}` : 'Version'} &bull; dermaga</title
	>
</svelte:head>

{#if version && app}
	<div class="flex flex-wrap items-center gap-x-3 gap-y-3">
		<div class="min-w-0 flex-1 basis-72">
			<h1
				class="text-2xl font-bold tracking-[-0.02em] wrap-anywhere sm:text-4xl sm:tracking-tight"
			>
				{title}
			</h1>
			<p class="mt-1 wrap-anywhere text-fg2 sm:mt-2 sm:text-lg">
				<span class="max-sm:hidden">{sent}</span>
				<span class="sm:hidden">“{changeName(version)}”</span>
			</p>
		</div>
		{#if running}
			<Button
				variant="secondary"
				class="max-sm:hidden"
				onclick={() => (stopOpen = true)}
			>
				Stop update
			</Button>
		{:else if failed || meta.status === 'cancelled'}
			<Button onclick={tryAgain} disabled={busy}>
				{busy ? 'Starting…' : 'Try again'}
			</Button>
		{:else if version.rollback_eligible && !meta.live}
			<Button variant="secondary" onclick={() => (backOpen = true)}>
				<Icon name="back" />
				Go back to this
			</Button>
		{/if}
	</div>
	{#if actionError}
		<p role="alert" class="mt-4 rounded-lg bg-err-bg px-4 py-3 text-err">
			{actionError}
		</p>
	{/if}

	{#if shown.length > 0}
		<StepBar steps={views(false)} class="mt-7 max-sm:hidden" />
		<StepBar steps={views(true)} class="mt-3.5 sm:hidden" />
	{/if}

	{#if running}
		<Notice
			tone="ok"
			icon={online && !away ? 'check' : 'clock'}
			title={news[0]}
			text={news[1]}
			phoneText={news[2]}
			class="mt-3 sm:mt-6.5"
		/>
	{:else if failed}
		<section
			class="mt-5 flex flex-wrap items-start gap-x-4.5 gap-y-3 rounded-xl bg-err-bg px-5 py-5 sm:mt-6.5 sm:px-6.5 sm:py-5.5"
		>
			<Icon name="alert" class="size-7 text-err" />
			<div class="min-w-0 flex-1 basis-60">
				<h2 class="text-lg font-bold">
					{#if !online}
						Your app is not online yet
					{:else if up}
						{app.internal_only ? 'Your app' : 'Your website'} is still online with
						the old version
					{:else}
						{app.internal_only ? 'Your app' : 'Your website'} is not online
					{/if}
				</h2>
				<p class="text-fg2">{reason[0]} {reason[1]}</p>
				{#if quote}
					<p class="text-fg2">
						The last error was
						<q class="font-mono text-xs wrap-anywhere text-foreground">
							{quote.replace(/^\[release\] /, '')}
						</q>
					</p>
				{/if}
			</div>
			{#if change}
				<Button variant="plain" href={`/apps/${app.id}${change[1]}`}>
					{change[0]}
				</Button>
			{/if}
		</section>
	{/if}

	<SectionHead
		title={running ? 'What the server is doing' : 'What happened'}
		class="mt-4.5 max-sm:mb-2.5 sm:mt-9"
	>
		<div class="flex flex-wrap items-center gap-3.5 max-sm:hidden">
			<FindInput bind:value={find} />
			<FollowSwitch bind:follow />
			<Button
				variant="secondary"
				size="sm"
				onclick={() =>
					log?.download(`${app!.name}-${version!.release_number}.txt`)}
			>
				<Icon name="download" />
				Download
			</Button>
		</div>
	</SectionHead>
	{#if logError && lines.length === 0}
		<Failure
			text="The log did not load. The update itself goes on."
			onRetry={listenAgain}
		/>
	{:else}
		<LogBox
			bind:this={log}
			bind:follow
			{lines}
			{find}
			emptyText={running
				? 'Waiting for the first line…'
				: 'This log is not kept any more.'}
			class={failed ? 'h-50 sm:h-72.5' : 'h-50 sm:h-77.5'}
		/>
	{/if}
	<div class="mt-3.5 flex gap-2.5 sm:hidden">
		{#if running}
			<Button
				variant="secondary"
				class="flex-1"
				onclick={() => (stopOpen = true)}
			>
				Stop update
			</Button>
		{/if}
		<Button
			variant="secondary"
			class="flex-1"
			onclick={() =>
				log?.download(`${app!.name}-${version!.release_number}.txt`)}
		>
			<Icon name="download" />
			Download
		</Button>
	</div>
	<div class="mt-3.5 flex flex-wrap items-center gap-3 sm:hidden">
		<FindInput bind:value={find} class="flex-1" />
		<FollowSwitch bind:follow />
	</div>

	<StopUpdateDialog
		bind:open={stopOpen}
		id={version.id}
		{online}
		onStopped={load}
	/>
	<GoBackDialog bind:open={backOpen} {app} {version} />
{:else if error}
	<h1 class="mb-5 text-2xl font-bold sm:text-4xl">Version</h1>
	<Failure text={error} onRetry={load} />
{:else}
	<div role="status" class="space-y-6">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-15 w-80 max-w-full" />
		<Skeleton class="h-24 rounded-xl" />
		<Skeleton class="h-77.5 rounded-xl" />
	</div>
{/if}
