<script lang="ts">
	import { onMount } from 'svelte'
	import { checkDomainsAgain, getDomains, updateDomains } from '#lib/api.js'
	import { appWorkspace } from '#lib/app.js'
	import { pollVisible } from '#lib/poll.js'
	import { dayOnly } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		DomainInput,
		DomainView,
		DomainsResponse
	} from '#lib/types/api.js'
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import AddressProblem from '#lib/components/molecules/AddressProblem.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import PagePrefix from '#lib/components/molecules/PagePrefix.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import AddAddressDialog, {
		type Saved
	} from '#lib/components/organisms/AddAddressDialog.svelte'

	const workspace = appWorkspace()
	let app = $derived(workspace.app)

	let data = $state<DomainsResponse | null>(null)
	let error = $state<string | null>(null)
	let checking = $state(false)
	let addOpen = $state(false)
	let removing = $state('')
	let removeOpen = $state(false)
	let busy = $state(false)
	let removeError = $state<string | null>(null)

	const RANK: Record<string, number> = { primary: 0, redirect: 1, alias: 2 }
	let list = $derived(
		(data?.domains ?? []).toSorted(
			(a, b) => (RANK[a.role] ?? 3) - (RANK[b.role] ?? 3)
		)
	)
	let main = $derived(list.find((d) => d.role === 'primary')?.domain ?? '')

	async function load() {
		try {
			data = await getDomains(app.id)
			error = null
		} catch (err) {
			error = err instanceof Error ? err.message : 'The addresses did not load.'
		}
	}
	const works = (d: DomainView) =>
		d.dns_verified && d.certificate.status === 'active'
	let troubled = $derived(
		data?.live
			? list.filter(
					(d) =>
						!works(d) &&
						(!d.dns_verified ||
							['waiting_dns', 'failed'].includes(d.certificate.status))
				)
			: []
	)
	let settled = $derived(!data?.live || list.every(works))
	onMount(load)
	// An address that does not point here yet is really checked, one request at a time (DEC-38).
	let waiting = $derived(
		Boolean(data?.live) && list.some((d) => !d.dns_verified)
	)
	async function look() {
		const res = await checkDomainsAgain(app.id, true).catch(() => null)
		if (res?.ok) data = res.data
	}
	$effect(() => {
		if (waiting) return pollVisible(look, 30_000)
		if (!settled) return pollVisible(load, 10_000)
	})

	function badge(d: DomainView): {
		label: string
		tone: 'ok' | 'warn' | 'err' | 'muted'
		pulse?: boolean
	} {
		if (!data?.live) return { label: 'From the first version', tone: 'muted' }
		if (works(d)) return { label: 'Works, secure', tone: 'ok' }
		if (!d.dns_verified || d.certificate.status === 'waiting_dns')
			return {
				label: 'Waiting for your domain provider',
				tone: 'warn',
				pulse: true
			}
		if (d.certificate.status === 'failed')
			return { label: 'No secure connection', tone: 'err' }
		return { label: 'Getting a secure connection', tone: 'warn', pulse: true }
	}
	function role(d: DomainView): string {
		const under = d.path_prefix ? `, only pages under ${d.path_prefix}` : ''
		if (d.role === 'primary') return `Main address${under}`
		if (d.role === 'redirect') return `Sends visitors to ${main}`
		return `Also opens the app${under}`
	}

	async function save(domains: DomainInput[]): Promise<Saved> {
		const res = await updateDomains(app.id, { domains })
		if (!res.ok)
			return {
				error: res.error || 'Nothing was saved.',
				fields: res.fields
			}
		data = res.data
		workspace.refresh()
		return { error: null }
	}
	const plain = () =>
		(data?.domains ?? []).map(
			({ domain, role, path_prefix, strip_prefix }): DomainInput => ({
				domain,
				role,
				path_prefix,
				strip_prefix
			})
		)

	async function makeMain(host: string) {
		const res = await save(
			plain().map((d) => ({
				...d,
				role:
					d.domain === host
						? 'primary'
						: d.role === 'primary'
							? 'alias'
							: d.role
			}))
		)
		pushToast(
			res.error
				? `Not changed: ${res.error}`
				: `${host} is the main address now`,
			res.error ? 'err' : 'ok'
		)
	}

	async function check() {
		checking = true
		const res = await checkDomainsAgain(app.id)
		checking = false
		if (!res.ok) {
			pushToast(`Not checked: ${res.error}`, 'err')
			return
		}
		data = res.data
		pushToast(
			res.data.domains.every(works)
				? 'Every address works'
				: 'Checked. Not every address works yet',
			'ok'
		)
	}

	async function remove() {
		busy = true
		const res = await save(plain().filter((d) => d.domain !== removing))
		busy = false
		removeError = res.fields ? Object.values(res.fields)[0] : res.error
		if (!res.error) removeOpen = false
	}
</script>

<SectionHead title="Where visitors find it">
	<Button size="sm" disabled={!data} onclick={() => (addOpen = true)}>
		<Icon name="plus" />
		Add address
	</Button>
</SectionHead>

{#if error}
	<Failure text={error} onRetry={load} />
{:else if !data}
	<div role="status">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-64 rounded-xl" />
	</div>
{:else}
	{#if list.length === 0}
		<EmptyState
			title="No address yet"
			description={`Add one so visitors can open ${app.name}.`}
		/>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Address</Table.Head>
					<Table.Head class="max-sm:hidden">Status</Table.Head>
					<Table.Head class="pr-0">
						<span class="sr-only">Actions</span>
					</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each list as d (d.domain)}
					<Table.Row>
						<Table.Cell>
							<a
								href={`https://${d.domain}`}
								target="_blank"
								rel="noopener noreferrer"
								class="touch-area font-semibold wrap-anywhere hover:underline"
							>
								{d.domain}
							</a>
							<div>
								<span class="text-sm wrap-anywhere text-muted-foreground">
									{role(d)}
								</span>
							</div>
							<div class="mt-1.5 sm:hidden">
								<StatusBadge {...badge(d)} />
							</div>
						</Table.Cell>
						<Table.Cell class="max-sm:hidden">
							<StatusBadge {...badge(d)} />
						</Table.Cell>
						<Table.Cell class="pr-0">
							<div class="flex justify-end">
								<DropdownMenu.Root>
									<DropdownMenu.Trigger>
										{#snippet child({ props })}
											<Button
												{...props}
												variant="ghost"
												size="icon"
												aria-label={`More for ${d.domain}`}
											>
												<Icon name="more" stroke={3} class="size-5.5" />
											</Button>
										{/snippet}
									</DropdownMenu.Trigger>
									<DropdownMenu.Content
										align="end"
										sideOffset={6}
										class="w-62.5"
									>
										{#if d.role !== 'primary'}
											<DropdownMenu.Item onSelect={() => makeMain(d.domain)}>
												Make it the main address
											</DropdownMenu.Item>
										{/if}
										<DropdownMenu.Item onSelect={check}>
											Check again
										</DropdownMenu.Item>
										<DropdownMenu.Item
											class="text-err"
											onSelect={() => {
												removing = d.domain
												removeError = null
												removeOpen = true
											}}
										>
											Remove
										</DropdownMenu.Item>
									</DropdownMenu.Content>
								</DropdownMenu.Root>
							</div>
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		<TablePagination
			total={list.length}
			limit={list.length}
			offset={0}
			noun={['address', 'addresses']}
			onPageChange={() => {}}
		/>
	{/if}

	{#each troubled as d (d.domain)}
		<AddressProblem
			address={d}
			ip={data.server_ip}
			{checking}
			onCheck={check}
		/>
	{/each}

	<MoreOptions>
		{#if list.some((d) => d.certificate.expires_at)}
			<div>
				<p class="font-semibold">Secure connections</p>
				<p class="text-sm text-muted-foreground">
					dermaga renews them by itself before they end.
				</p>
				<ul class="mt-1.5 text-fg2">
					{#each list.filter((d) => d.certificate.expires_at) as d (d.domain)}
						<li class="wrap-anywhere">
							{d.domain}, until {dayOnly(d.certificate.expires_at!)}
						</li>
					{/each}
				</ul>
			</div>
		{/if}
		<PagePrefix
			addresses={list.filter((d) => d.role !== 'redirect')}
			onSave={async (host, prefix, strip) => {
				const res = await save(
					plain().map((d) =>
						d.domain === host
							? { ...d, path_prefix: prefix, strip_prefix: strip }
							: d
					)
				)
				if (res.error) return Object.values(res.fields ?? {})[0] ?? res.error
				pushToast('Saved', 'ok')
				return null
			}}
		/>
	</MoreOptions>

	<AddAddressDialog bind:open={addOpen} {data} onSave={save} />
	<ConfirmDialog
		bind:open={removeOpen}
		title="Remove this address?"
		description={`Visitors can no longer open ${app.name} with it. The record at your domain provider stays.`}
		confirmLabel="Remove"
		destructive
		loading={busy}
		error={removeError}
		onConfirm={remove}
	/>
{/if}
