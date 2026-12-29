<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { onMount } from 'svelte'
	import {
		getServerStatus,
		listDeployments,
		listDomains,
		restartApp
	} from '#lib/api.js'
	import {
		appBadge,
		appHealth,
		describeChange,
		homeProblems,
		homeTitle,
		isUpdating
	} from '#lib/home.js'
	import { loadApps, loadUpdate, shell } from '#lib/shell.svelte.js'
	import { dayAndTime } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		GlobalDeploymentItem,
		GlobalDomainItem
	} from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import LetterTile from '#lib/components/atoms/LetterTile.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import NewsRow from '#lib/components/molecules/NewsRow.svelte'
	import OfflineNotice from '#lib/components/molecules/OfflineNotice.svelte'
	import Onboarding from '#lib/components/organisms/Onboarding.svelte'

	let deployments = $state<GlobalDeploymentItem[]>([])
	let domains = $state<GlobalDomainItem[]>([])
	let certificateWarnings = $state<string[]>([])
	let loadedAt = $state<number | null>(null)
	let offline = $state(false)

	// App ids that were asked to start again, until they run.
	let restarting = $state<string[]>([])
	let restartErrors = $state<Record<string, string>>({})

	let apps = $derived(shell.apps)
	let problems = $derived(
		homeProblems(apps).filter((p) => !restarting.includes(p.app.id))
	)
	let websites = $derived(apps.filter((a) => !a.internal_only))
	let cards = $derived(websites.length > 0 ? websites : apps)
	let busy = $derived(
		restarting.length > 0 ||
			apps.some((a) => isUpdating(a) || appHealth(a) === 'starting')
	)
	// One row per address, whatever is wrong with it.
	let addressTodos = $derived(
		domains
			.filter(
				(d) =>
					!d.dns_verified ||
					d.certificate.expiring_soon ||
					d.certificate.status === 'failed'
			)
			.map((d) => ({
				key: d.domain,
				domain: d.domain,
				title: d.dns_verified
					? `${d.domain} needs attention`
					: `${d.domain} does not point here`,
				text: d.certificate.expires_at
					? `Its secure connection ends ${daysLeft(d.certificate.expires_at)} if this stays.`
					: d.dns_verified
						? 'It has no secure connection yet, so browsers warn your visitors.'
						: 'Visitors cannot open it until its address points to this server.',
				href: `/apps/${d.app_id}/domains`
			}))
	)
	// The server also watches its own address, which belongs to no app.
	let panelWarnings = $derived(
		certificateWarnings.filter(
			(w) => !domains.some((d) => w.includes(` ${d.domain} `))
		)
	)
	let hasTodo = $derived(
		!shell.session?.totp_enabled ||
			addressTodos.length > 0 ||
			panelWarnings.length > 0 ||
			shell.updateTag !== null
	)

	const CHANGE = {
		busy: { icon: 'upload', tone: 'warn' },
		ok: { icon: 'check', tone: 'ok' },
		failed: { icon: 'alert', tone: 'err' },
		skipped: { icon: 'minus', tone: 'muted' }
	} as const

	async function refresh() {
		try {
			const [, changes] = await Promise.all([
				loadApps(),
				listDeployments(3, 0, { result: 'versions' })
			])
			deployments = changes.deployments
			loadedAt = Date.now()
			offline = false
		} catch {
			offline = true
			return
		}
		for (const id of restarting) {
			const app = apps.find((a) => a.id === id)
			if (app && appHealth(app) === 'starting') continue
			restarting = restarting.filter((r) => r !== id)
			if (app && appHealth(app) === 'up')
				pushToast(
					`${app.display_name} is ${app.internal_only ? 'running' : 'online'} again`,
					'ok'
				)
		}
	}

	// Advice may be missing without harm, so its errors are not shown.
	function loadAdvice() {
		loadUpdate().catch(() => {})
		// shortcut: looks at the first 100 addresses with a problem, page through them when a server has more
		listDomains(100, 0, { status: 'attention' })
			.then((res) => (domains = res.domains.filter((d) => d.role !== 'panel')))
			.catch(() => {})
		getServerStatus()
			.then((s) => (certificateWarnings = s.certificate_warnings ?? []))
			.catch(() => {})
	}

	async function startAgain(id: string) {
		delete restartErrors[id]
		restarting = [...restarting, id]
		try {
			const res = await restartApp(id)
			if (!res.ok) throw new Error(res.error)
		} catch (err) {
			restarting = restarting.filter((r) => r !== id)
			restartErrors[id] =
				`It could not start: ${err instanceof Error ? err.message : 'no answer from the server'}`
			return
		}
		await refresh()
	}

	function daysLeft(iso: string): string {
		const days = Math.max(
			0,
			Math.floor((new Date(iso).getTime() - Date.now()) / 86_400_000)
		)
		return days === 0 ? 'today' : `in ${days} ${days === 1 ? 'day' : 'days'}`
	}

	onMount(() => {
		refresh()
		loadAdvice()
		const onFocus = () => refresh()
		window.addEventListener('focus', onFocus)
		return () => window.removeEventListener('focus', onFocus)
	})

	$effect(() => {
		const timer = setInterval(
			() => document.visibilityState === 'visible' && refresh(),
			busy ? 5_000 : 60_000
		)
		return () => clearInterval(timer)
	})
</script>

<svelte:head>
	<title>Home &bull; dermaga</title>
</svelte:head>

{#snippet heading(text: string)}
	<h2 class="text-[19px] font-bold sm:text-xl sm:tracking-[-0.01em]">{text}</h2>
{/snippet}

{#snippet panelRows()}
	{#each panelWarnings as warning (warning)}
		<NewsRow icon="globe" tone="warn" title={warning}>
			{#snippet detail()}
				Without a secure connection, browsers warn before they open it.
			{/snippet}
			{#snippet aside()}
				<Button variant="secondary" size="sm" href="/settings">
					See address
				</Button>
			{/snippet}
		</NewsRow>
	{/each}
{/snippet}

{#if loadedAt === null}
	{#if offline}
		<h1 class="mb-5 text-2xl font-bold tracking-[-0.02em] sm:text-4xl">Home</h1>
		<OfflineNotice since={null} onRetry={refresh} />
	{:else}
		<div role="status">
			<span class="sr-only">Loading…</span>
			<Skeleton class="h-10 w-80 max-w-full" />
			<div class="mt-8 grid gap-7 sm:grid-cols-2 xl:grid-cols-3">
				{#each [1, 2, 3] as n (n)}<Skeleton class="h-60 rounded-lg" />{/each}
			</div>
		</div>
	{/if}
{:else if apps.length === 0}
	{#if offline}
		<div class="mb-6"><OfflineNotice since={loadedAt} onRetry={refresh} /></div>
	{/if}
	<Onboarding />
	{#if panelWarnings.length > 0}
		<section aria-label="Worth doing" class="mt-7.5">
			{@render heading('Worth doing')}
			<ul class="sm:mt-3">{@render panelRows()}</ul>
		</section>
	{/if}
{:else}
	<h1
		class="text-2xl font-bold tracking-[-0.02em] sm:text-4xl sm:tracking-tight"
	>
		{homeTitle(apps)}
	</h1>

	{#if offline}
		<div class="mt-5.5">
			<OfflineNotice since={loadedAt} onRetry={refresh} />
		</div>
	{/if}

	{#each problems as problem, i (problem.app.id)}
		{@const error = restartErrors[problem.app.id]}
		<section
			aria-label={problem.title}
			class="mt-4 flex flex-wrap items-center gap-x-5 gap-y-3 rounded-xl bg-err-bg px-4.5 py-4 sm:mt-5.5 sm:px-6 sm:py-4.5"
		>
			<Icon name="alert" class="size-7.5 shrink-0 text-err max-sm:hidden" />
			<div class="min-w-0 flex-1 basis-72">
				<h2 class="text-[17px] font-bold wrap-anywhere sm:text-lg">
					{problem.title}
				</h2>
				<p class="text-sm wrap-anywhere text-fg2 sm:text-base">
					<span class="sm:hidden">{problem.short}</span>
					<span class="max-sm:hidden">{problem.text}</span>
				</p>
				{#if error}
					<p role="alert" class="mt-1 wrap-anywhere text-err">{error}</p>
				{/if}
			</div>
			<div
				class="flex flex-wrap items-center gap-2 max-sm:flex-row-reverse sm:gap-5"
			>
				<Button variant="link" href={`/apps/${problem.app.id}/logs`}>
					<span class="max-sm:hidden">See what happened</span>
					<span class="sm:hidden">What happened</span>
				</Button>
				<Button
					variant={i === 0 ? 'default' : 'secondary'}
					class={i === 0 ? '' : 'bg-background'}
					onclick={() => startAgain(problem.app.id)}
				>
					Start it again
				</Button>
			</div>
		</section>
	{/each}
	{#each restarting as id (id)}
		<p role="status" class="mt-4 rounded-xl bg-warn-bg px-6 py-4.5 text-warn">
			Starting {apps.find((a) => a.id === id)?.display_name ?? 'the app'} again…
		</p>
	{/each}

	<section aria-label="Websites" class="mt-5.5 sm:mt-7.5">
		{@render heading(websites.length > 0 ? 'Your websites' : 'Your apps')}
		<ul
			class="mt-1 grid grid-cols-1 sm:mt-3 sm:grid-cols-2 sm:gap-7 xl:grid-cols-3"
		>
			{#each cards as app (app.id)}
				{@const badge = appBadge(app, true)}
				{@const dim = badge.label === 'Stopped'}
				<li>
					<a
						href={`/apps/${app.id}`}
						class="group flex items-center gap-3.5 rounded-lg py-2.5 sm:block sm:py-0"
					>
						<LetterTile
							picture={app.picture}
							name={app.project_name}
							color={app.project_color}
							class={[
								'h-16 w-26 rounded-[10px] text-[28px] group-hover:outline-3 group-hover:outline-offset-3 group-hover:outline-primary sm:h-47.5 sm:w-full sm:rounded-lg sm:text-[72px]',
								dim && 'opacity-50 grayscale'
							]
								.filter(Boolean)
								.join(' ')}
						/>
						<span
							class="min-w-0 flex-1 items-center justify-between gap-2 sm:mt-3.5 sm:flex"
						>
							<span
								class="block min-w-0 truncate font-semibold sm:text-lg sm:font-bold"
							>
								{app.primary_domain || app.name}
							</span>
							<StatusBadge {...badge} class="max-sm:mt-1" />
						</span>
						<span class="hidden text-sm text-muted-foreground sm:block">
							{app.name} in {app.project_name}
						</span>
						<Icon
							name="chevron-right"
							class="size-5 shrink-0 text-muted-foreground sm:hidden"
						/>
					</a>
				</li>
			{/each}
		</ul>
	</section>

	{#if deployments.length > 0}
		<section aria-label="Latest changes" class="mt-5 sm:mt-7.5">
			<div class="flex items-end justify-between gap-4 sm:mb-3 sm:min-h-9.5">
				{@render heading('Latest changes')}
				<Button
					variant="link"
					size="sm"
					href="/deployments"
					class="max-sm:hidden"
				>
					See all
				</Button>
			</div>
			<ul>
				{#each deployments as d (d.id)}
					{@const change = describeChange(d, apps)}
					{@const when = dayAndTime(d.finished_at || d.started_at)}
					<NewsRow {...CHANGE[change.kind]} title={change.title}>
						{#snippet detail()}
							<span class="max-sm:hidden">{change.detail}</span>
							<span class="sm:hidden">{when}</span>
							{#if change.href}
								<a
									href={change.href}
									class="rounded-sm font-semibold text-accent-text hover:underline max-sm:hidden"
								>
									See why
								</a>
							{/if}
						{/snippet}
						{#snippet aside()}
							<span class="text-sm text-muted-foreground max-sm:hidden">
								{when}
							</span>
						{/snippet}
					</NewsRow>
				{/each}
			</ul>
		</section>
	{/if}

	{#if hasTodo}
		<section aria-label="Worth doing" class="mt-5 sm:mt-7.5">
			{@render heading('Worth doing')}
			<ul class="sm:mt-3">
				{#if !shell.session?.totp_enabled}
					<NewsRow
						icon="phone"
						tone="accent"
						title="Ask for a code from your phone"
					>
						{#snippet detail()}
							Anyone can open the sign-in page. A second step keeps them out.
						{/snippet}
						{#snippet aside()}
							<Button
								variant="secondary"
								size="sm"
								href="/two-factor"
								aria-label="Set up two-step sign-in"
							>
								Set up
							</Button>
						{/snippet}
					</NewsRow>
				{/if}
				{#each addressTodos as todo (todo.key)}
					<NewsRow icon="globe" tone="warn" title={todo.title}>
						{#snippet detail()}{todo.text}{/snippet}
						{#snippet aside()}
							<Button
								variant="secondary"
								size="sm"
								href={todo.href}
								aria-label={`Fix address ${todo.domain}`}
							>
								Fix address
							</Button>
						{/snippet}
					</NewsRow>
				{/each}
				{@render panelRows()}
				{#if shell.updateTag}
					<NewsRow
						icon="download"
						tone="accent"
						title={`dermaga ${shell.updateTag} is ready`}
					>
						{#snippet detail()}See what is new, then update.{/snippet}
						{#snippet aside()}
							<Button variant="secondary" size="sm" href="/settings/updates">
								See update
							</Button>
						{/snippet}
					</NewsRow>
				{/if}
			</ul>
		</section>
	{/if}
{/if}
