<script lang="ts">
	import { untrack } from 'svelte'
	import { page } from '$app/state'
	import { checkDomainDNS, checkDomainsAgain, listDomains } from '#lib/api.js'
	import { addressBadge, addressNews, worstAddress } from '#lib/domains.js'
	import { pollVisible } from '#lib/poll.js'
	import { shell } from '#lib/shell.svelte.js'
	import { dayOnly } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		GlobalDomainItem,
		GlobalDomainsResponse
	} from '#lib/types/api.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FilterMenu from '#lib/components/molecules/FilterMenu.svelte'
	import FindInput from '#lib/components/molecules/FindInput.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import PageHeader from '#lib/components/PageHeader.svelte'

	const LIMIT = 6
	let q = $state('')
	let asked = $state('')
	let project = $state(page.url.searchParams.get('project') ?? '')
	let status = $state<'' | 'works' | 'attention'>('')
	let offset = $state(0)
	let list = $state<GlobalDomainsResponse | null>(null)
	let error = $state<string | null>(null)
	let worst = $state<GlobalDomainItem | undefined>()
	let pointsHere = $state<boolean | null>(null)
	let checking = $state(false)

	let turn = 0
	async function load() {
		const mine = ++turn
		try {
			const next = await listDomains(LIMIT, offset, {
				project,
				status,
				q: asked
			})
			if (mine !== turn) return
			list = next
			error = null
		} catch (err) {
			if (mine === turn)
				error = err instanceof Error ? err.message : 'The list did not load.'
		}
	}

	// The news is about the whole server, whatever the filters say.
	async function loadNews() {
		const res = await listDomains(100, 0, { status: 'attention' }).catch(
			() => null
		)
		if (!res) return
		const next = worstAddress(res.domains)
		pointsHere = next
			? await checkDomainDNS({ domain: next.domain }).then(
					(r) => r.matches,
					() => null
				)
			: null
		worst = next
	}

	// The search waits until the typing stops.
	$effect(() => {
		const next = q.trim()
		if (next === untrack(() => asked)) return
		const timer = setTimeout(() => {
			asked = next
			offset = 0
		}, 300)
		return () => clearTimeout(timer)
	})
	$effect(() => {
		void [asked, project, status, offset]
		untrack(load)
	})
	$effect(() => {
		untrack(loadNews)
		return pollVisible(() => Promise.all([load(), loadNews()]), 30_000)
	})

	const first =
		<T extends string>(set: (v: T) => void) =>
		(v: T) => {
			set(v)
			offset = 0
		}

	let news = $derived(
		worst && list ? addressNews(worst, list.server_ip, pointsHere) : null
	)
	let filtered = $derived(Boolean(asked || project || status))

	async function copy(ip: string) {
		try {
			await navigator.clipboard.writeText(ip)
			pushToast('Address of the server copied', 'ok')
		} catch {
			pushToast('Not copied: the browser refused', 'err')
		}
	}

	async function check(d: GlobalDomainItem) {
		checking = true
		const res = d.app_id
			? await checkDomainsAgain(d.app_id).catch(() => null)
			: { ok: true as const }
		await Promise.all([load(), loadNews()])
		checking = false
		if (!res?.ok)
			pushToast(
				`Not checked: ${res?.error ?? 'the server did not answer'}`,
				'err'
			)
		else
			pushToast(
				worst?.domain === d.domain
					? `Checked. ${d.domain} still needs attention`
					: `${d.domain} works`,
				'ok'
			)
	}
	const secure = (d: GlobalDomainItem) =>
		d.certificate.expires_at ? dayOnly(d.certificate.expires_at) : 'Not yet'
</script>

<svelte:head><title>Domains &bull; dermaga</title></svelte:head>

{#snippet opens(d: GlobalDomainItem)}
	{#if d.role === 'panel'}
		<a
			href="/settings"
			class="touch-area font-semibold text-accent-text hover:underline"
		>
			This panel
		</a>
	{:else}
		<a
			href={`/apps/${d.app_id}/domains`}
			class="touch-area font-semibold wrap-anywhere text-accent-text hover:underline"
		>
			{d.app_name} in {d.project_name}
		</a>
	{/if}
{/snippet}

<PageHeader
	title="Domains"
	subtitle="Every address that opens something on this server."
>
	{#snippet actions()}
		{#if list?.server_ip}
			<div class="sm:text-right">
				<span class="text-sm text-muted-foreground">
					Point your addresses to
				</span>
				<br />
				<b class="font-semibold">{list.server_ip}</b>
				<Button variant="link" size="sm" onclick={() => copy(list!.server_ip)}>
					Copy
				</Button>
			</div>
		{/if}
	{/snippet}
</PageHeader>

{#if worst && news}
	<Notice tone="warn" title={news.title} text={news.text} class="mt-6">
		<Button
			variant="plain"
			size="sm"
			disabled={checking}
			onclick={() => check(worst!)}
		>
			{checking ? 'Checking…' : 'Check now'}
		</Button>
	</Notice>
{/if}

<div class="mt-5.5 mb-2.5 flex flex-wrap items-center gap-3">
	<FindInput bind:value={q} label="Search an address" class="w-full sm:w-70" />
	<FilterMenu
		label="Project"
		bind:value={() => project, first((v) => (project = v))}
		items={[
			['', 'All projects'],
			...shell.projects.map((p) => [p.id, p.name] as const)
		]}
	/>
	<FilterMenu
		label="Status"
		bind:value={() => status, first((v) => (status = v))}
		items={[
			['', 'Any status'],
			['works', 'Works'],
			['attention', 'Needs attention']
		]}
	/>
</div>

{#if error}
	<Failure text={error} onRetry={load} />
{:else if !list}
	<div role="status">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else if list.total === 0}
	<EmptyState
		title={filtered ? 'Nothing matches' : 'No addresses yet'}
		description={filtered
			? 'Try another word, project or status.'
			: 'Add one on the Domains page of an app.'}
	/>
{:else}
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head class="sm:w-[37.2%]">Address</Table.Head>
				<Table.Head class="w-[22.4%] max-sm:hidden">Opens</Table.Head>
				<Table.Head class="w-[20.4%] max-sm:hidden">Secure until</Table.Head>
				<Table.Head class="max-sm:hidden">Status</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each list.domains as d (d.domain)}
				<Table.Row>
					<Table.Cell>
						<b class="font-semibold wrap-anywhere">{d.domain}</b>
						<div class="sm:hidden">
							{@render opens(d)}
							<div class="mt-1.5 flex flex-wrap items-center gap-2">
								<StatusBadge {...addressBadge(d)} />
								{#if d.certificate.expires_at}
									<span class="text-sm text-muted-foreground">
										Secure until {secure(d)}
									</span>
								{/if}
							</div>
						</div>
					</Table.Cell>
					<Table.Cell class="max-sm:hidden">{@render opens(d)}</Table.Cell>
					<Table.Cell class="whitespace-nowrap max-sm:hidden">
						<span
							class={[
								!d.certificate.expires_at && 'text-sm text-muted-foreground'
							]}
						>
							{secure(d)}
						</span>
					</Table.Cell>
					<Table.Cell class="max-sm:hidden">
						<StatusBadge {...addressBadge(d)} />
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
	<TablePagination
		total={list.total}
		limit={LIMIT}
		{offset}
		noun={['address', 'addresses']}
		onPageChange={(o) => (offset = o)}
	/>
{/if}
