<script lang="ts">
	import { onMount } from 'svelte'
	import {
		getCleanupEstimate,
		getHealthChecks,
		getSystemDetails,
		getSystemInfo,
		restartTraefik,
		runSystemCleanup
	} from '#lib/api.js'
	import { bytes } from '#lib/app.js'
	import { fineOnes, problemsOf, serverText, serverTitle } from '#lib/checks.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		HealthChecksResponse,
		SystemDetailsResponse,
		SystemInfoResponse
	} from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import CheckRow from '#lib/components/molecules/CheckRow.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import PageHeader from '#lib/components/PageHeader.svelte'

	let sys = $state<SystemInfoResponse | null>(null)
	let details = $state<SystemDetailsResponse | null>(null)
	let health = $state<HealthChecksResponse | null>(null)
	let error = $state<string | null>(null)
	let checking = $state(false)
	let showFine = $state(false)

	async function load() {
		// Each part shows when it is there: apt, Podman and the checks can take seconds on a busy server.
		await Promise.all([
			getSystemInfo().then((s) => (sys = s)),
			getSystemDetails().then((d) => (details = d)),
			getHealthChecks().then((h) => (health = h))
		])
		error = null
	}
	const first = () =>
		load().catch(
			(err) =>
				(error =
					err instanceof Error ? err.message : 'The server gave no answer')
		)
	onMount(() => void first())

	let problems = $derived(problemsOf(health?.checks ?? []))
	let fine = $derived(fineOnes(health?.checks ?? []))

	async function again() {
		const before = problems.map((p) => p.title)
		checking = true
		try {
			await load()
			const fresh = problems.filter((p) => !before.includes(p.title)).length
			pushToast(
				fresh
					? `Checked. ${fresh} new ${fresh === 1 ? 'thing needs' : 'things need'} a look`
					: 'Checked. Nothing new',
				fresh ? 'err' : 'ok'
			)
		} catch (err) {
			pushToast(
				`Not checked: ${err instanceof Error ? err.message : 'no answer'}`,
				'err'
			)
		} finally {
			checking = false
		}
	}

	const share = (part: number, all: number) =>
		all > 0 ? Math.min(100, Math.round((part / all) * 100)) : 0
	let tiles = $derived.by(() => {
		if (!sys) return []
		const used = Math.max(0, sys.mem_total_bytes - sys.mem_available_bytes)
		return [
			{
				label: 'Processor',
				value: `${sys.cpu_percent}%`,
				percent: sys.cpu_percent,
				below: `${sys.cpu_cores} ${sys.cpu_cores === 1 ? 'core' : 'cores'}`
			},
			{
				label: 'Memory',
				value: bytes(used),
				percent: share(used, sys.mem_total_bytes),
				below: `of ${bytes(sys.mem_total_bytes)} in use`
			},
			{
				label: 'Space',
				value: bytes(sys.disk.used_bytes),
				percent: share(sys.disk.used_bytes, sys.disk.total_bytes),
				below: `of ${bytes(sys.disk.total_bytes)} in use`
			}
		]
	})

	// The colours of the canvas, in the order of the server's list.
	const PART = ['bg-tile-1', 'bg-part-2', 'bg-part-3', 'bg-part-4', 'bg-part-5']

	let cleanOpen = $state(false)
	let frees = $state<string | null>(null)
	let cleaning = $state(false)
	let cleanError = $state<string | null>(null)
	async function openClean() {
		frees = cleanError = null
		cleanOpen = true
		try {
			frees = `This frees about ${bytes((await getCleanupEstimate()).free_bytes)}.`
		} catch {
			frees = 'How much this frees could not be measured.'
		}
	}
	async function clean() {
		cleaning = true
		cleanError = null
		try {
			const res = await runSystemCleanup()
			cleanOpen = false
			pushToast(`${bytes(res.freed_bytes)} freed`, 'ok')
			await first()
		} catch (err) {
			cleanError = err instanceof Error ? err.message : 'It did not work.'
		} finally {
			cleaning = false
		}
	}

	let restartOpen = $state(false)
	let restarting = $state(false)
	let restartError = $state<string | null>(null)
	async function restart() {
		restarting = true
		restartError = null
		// This page may itself come through Traefik, so an answer that got lost is asked for again.
		const res = await restartTraefik().catch(() => null)
		const works = res
			? res.ok
			: await getSystemInfo().then(
					(s) => s.traefik_status === 'active',
					() => false
				)
		restarting = false
		if (works) {
			restartOpen = false
			pushToast('Restarted. All websites are back', 'ok')
		} else
			restartError =
				res && !res.ok
					? res.error
					: 'It is not known if it worked. Check again.'
	}

	let facts = $derived(
		sys
			? [
					['System', sys.system || 'Not known'],
					['Address', sys.address || 'Not known'],
					['dermaga', sys.version],
					['Panel data version', String(sys.schema_version)],
					['Podman', sys.podman_version || 'Not known'],
					['Traefik', sys.traefik_version],
					[
						'Swap',
						sys.swap_total_bytes
							? `${bytes(sys.swap_used_bytes)} of ${bytes(sys.swap_total_bytes)}`
							: '0'
					],
					['Same as', 'dermaga doctor'],
					['Load', `${sys.load_1m} ${sys.load_5m} ${sys.load_15m}`],
					[
						'Security updates waiting',
						details ? String(details.pending_security_updates) : 'Counting…'
					],
					['Commit', sys.commit]
				]
			: []
	)
</script>

<svelte:head><title>Server &bull; dermaga</title></svelte:head>

{#if error && !sys}
	<PageHeader title="Server" />
	<div class="mt-6.5"><Failure text={error} onRetry={first} /></div>
{:else if !sys}
	<PageHeader title="Server" />
	<div role="status" class="mt-6.5">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else}
	<PageHeader
		title={health ? serverTitle(health.checks) : 'Server'}
		subtitle={health
			? serverText(sys.host_uptime_sec, health.checks)
			: undefined}
	>
		{#snippet actions()}
			<Button
				variant="secondary"
				disabled={checking || !health || !details}
				onclick={again}
			>
				{checking ? 'Checking…' : 'Check again'}
			</Button>
		{/snippet}
	</PageHeader>

	<div class="mt-7.5 grid grid-cols-1 gap-x-11 gap-y-6 sm:grid-cols-3">
		{#each tiles as t (t.label)}
			<div>
				<span class="text-muted-foreground">{t.label}</span>
				<b class="block text-[30px]/9 font-bold tracking-[-0.02em]">
					{t.value}
				</b>
				<div class="mt-3 mb-2 h-2 overflow-hidden rounded-full bg-muted-bg">
					<!-- The width is data, so it cannot be a class. -->
					<div
						class="h-2 rounded-full bg-primary"
						style:width={`${t.percent}%`}
					></div>
				</div>
				<span class="text-sm text-muted-foreground">{t.below}</span>
			</div>
		{/each}
	</div>

	{#if error && (!health || !details)}
		<div class="mt-7"><Failure text={error} onRetry={first} /></div>
	{:else if !health}
		<div role="status" class="mt-7">
			<span class="sr-only">Checking your server…</span>
			<Skeleton class="h-11 rounded-xl" />
		</div>
	{/if}

	{#if problems.length > 0}
		<SectionHead title="Needs a look" class="mt-8.5" />
		<ul>
			{#each problems as p (p.name)}
				<CheckRow tone="warn" icon={p.icon} title={p.title} text={p.text}>
					{#if p.action}
						<Button variant="secondary" size="sm" href={p.action[1]}>
							{p.action[0]}
						</Button>
					{/if}
				</CheckRow>
			{/each}
		</ul>
	{/if}

	{#if fine.length > 0}
		<Button
			variant="link"
			size="sm"
			class={['-ml-2', problems.length === 0 && 'mt-7']}
			aria-expanded={showFine}
			onclick={() => (showFine = !showFine)}
		>
			{showFine ? 'Hide' : 'Show'} the {fine.length} fine {fine.length === 1
				? 'check'
				: 'checks'}
			<Icon
				name="chevron-down"
				class={`size-4.5 ${showFine ? 'rotate-180' : ''}`}
			/>
		</Button>
		{#if showFine}
			<ul class="mt-1.5 grid grid-cols-1 gap-x-12 sm:grid-cols-2">
				{#each fine as text (text)}
					<li class="flex gap-2.5 py-2 leading-6.75">
						<Icon name="check" stroke={2} class="size-5 shrink-0 text-ok" />
						{text}
					</li>
				{/each}
			</ul>
		{/if}
	{/if}

	<SectionHead title="What takes up space" class="mt-8.5">
		<Button variant="secondary" size="sm" onclick={openClean}>
			Clean up old versions
		</Button>
	</SectionHead>
	{#if details}
		<div
			class="flex h-5.5 gap-1 overflow-hidden rounded-[8px]"
			aria-hidden="true"
		>
			{#each details.categories as c, i (c.key)}
				{#if c.size_bytes > 0}
					<!-- The width is data, so it cannot be a class. -->
					<span class={PART[i % PART.length]} style:flex-grow={c.size_bytes}
					></span>
				{/if}
			{/each}
		</div>
		<ul class="mt-3 flex flex-wrap gap-x-8 gap-y-2">
			{#each details.categories as c, i (c.key)}
				<li class="flex items-center gap-2">
					<span class={['size-3 rounded-[4px]', PART[i % PART.length]]}></span>
					{c.label}
					<span class="text-sm text-muted-foreground">
						{bytes(c.size_bytes)}
					</span>
				</li>
			{/each}
		</ul>
	{:else if !error}
		<div role="status">
			<span class="sr-only">Measuring…</span>
			<Skeleton class="h-14.5 rounded-xl" />
		</div>
	{/if}

	<details class="group mt-8.5 border-t border-border pt-4">
		<summary
			class="touch-area cursor-pointer font-semibold text-accent-text marker:content-[initial]"
		>
			Technical details
		</summary>
		<dl class="mt-3.5 mb-4.5 grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-4">
			{#each facts as [label, value] (label)}
				<div class="min-w-0">
					<dt class="text-sm text-muted-foreground">{label}</dt>
					<dd class="font-mono text-xs wrap-anywhere">{value}</dd>
				</div>
			{/each}
		</dl>
		<Button
			variant="secondary"
			size="sm"
			onclick={() => {
				restartError = null
				restartOpen = true
			}}
		>
			Restart Traefik
		</Button>
	</details>

	<ConfirmDialog
		bind:open={cleanOpen}
		title="Clean up old versions?"
		description={`Removes old app versions that nothing uses any more. ${frees ?? 'Measuring how much this frees…'} Your apps are not touched.`}
		confirmLabel="Clean up"
		loading={cleaning}
		error={cleanError}
		onConfirm={clean}
	/>
	<ConfirmDialog
		bind:open={restartOpen}
		title="Restart the web entrance?"
		description="All websites on this server are away for a moment. This program, Traefik, sends each visitor to the right app."
		confirmLabel="Restart"
		destructive
		loading={restarting}
		error={restartError}
		onConfirm={restart}
	/>
{/if}
