<script lang="ts">
	import { onMount } from 'svelte'
	import { getSessions, revokeOtherSessions, revokeSession } from '#lib/api.js'
	import { deviceOf } from '#lib/release.js'
	import { dayOnly, fullDate } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { ActiveSessionEntry } from '#lib/types/api.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'

	const LIMIT = 10
	let sessions = $state<ActiveSessionEntry[] | null>(null)
	let failed = $state<string | null>(null)
	let offset = $state(0)
	let leaving = $state<ActiveSessionEntry | null>(null)
	let oneOpen = $state(false)
	let othersOpen = $state(false)
	let working = $state(false)
	let error = $state<string | null>(null)

	async function load() {
		failed = null
		try {
			const { sessions: all } = await getSessions()
			sessions = all.toSorted((a, b) => Number(b.current) - Number(a.current))
			if (offset >= all.length) offset = 0
		} catch (err) {
			failed = err instanceof Error ? err.message : 'The devices did not load.'
		}
	}
	onMount(() => void load())

	async function signOut(
		ask: () => ReturnType<typeof revokeSession>,
		said: string
	) {
		working = true
		error = null
		try {
			const res = await ask()
			if (!res.success) throw new Error(res.error || 'It did not work.')
			oneOpen = othersOpen = false
			pushToast(said, 'ok')
			await load()
		} catch (err) {
			error = err instanceof Error ? err.message : 'It did not work.'
		} finally {
			working = false
		}
	}

	const about = (s: ActiveSessionEntry) => {
		const { name, browser } = deviceOf(s.user_agent)
		return s.current
			? `${browser || 'Browser'} on ${name.replace(' computer', '')}`
			: `${browser || 'Browser'}, signed in ${dayOnly(s.created_at)}`
	}
	const lastUsed = (s: ActiveSessionEntry) =>
		s.current ? 'Now' : fullDate(new Date(s.last_seen_at))
</script>

{#snippet signOutButton(s: ActiveSessionEntry)}
	{#if !s.current}
		<Button
			variant="secondary"
			size="sm"
			aria-label={`Sign out ${deviceOf(s.user_agent).name}, last used ${lastUsed(s)}`}
			onclick={() => {
				error = null
				leaving = s
				oneOpen = true
			}}
		>
			Sign out
		</Button>
	{/if}
{/snippet}

{#if failed}
	<div class="mt-6.5"><Failure text={failed} onRetry={load} /></div>
{:else if !sessions}
	<div role="status" class="mt-6.5">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else}
	<SectionHead
		title="Who is signed in?"
		text="A device is signed out by itself after 12 hours without use, and always after 7 days. See one you do not know? Sign it out and change your password."
		class="mt-7.5"
	>
		{#if sessions.length > 1}
			<Button
				variant="secondary"
				size="sm"
				onclick={() => {
					error = null
					othersOpen = true
				}}
			>
				Sign out all others
			</Button>
		{/if}
	</SectionHead>
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head class="sm:w-[40.4%]">Device</Table.Head>
				<Table.Head class="w-[23.3%] max-sm:hidden">IP address</Table.Head>
				<Table.Head class="w-[23.6%] max-sm:hidden">Last used</Table.Head>
				<Table.Head><span class="sr-only">Action</span></Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each sessions.slice(offset, offset + LIMIT) as s (s.id)}
				{@const device = deviceOf(s.user_agent)}
				<Table.Row>
					<Table.Cell>
						<div class="flex items-center gap-3">
							<span
								class="grid size-10 shrink-0 place-items-center rounded-[10px] bg-accent-soft text-accent-text"
							>
								<Icon
									name={device.phone ? 'phone' : 'computer'}
									class="size-5"
								/>
							</span>
							<span class="min-w-0">
								<b class="block font-semibold text-foreground">
									{s.current ? 'This device' : device.name}
								</b>
								<span class="block text-sm text-muted-foreground">
									{about(s)}
								</span>
								<span class="block text-sm text-muted-foreground sm:hidden">
									{s.ip || 'IP address not known'} &middot; {lastUsed(s)}
								</span>
							</span>
						</div>
					</Table.Cell>
					<Table.Cell class="wrap-anywhere max-sm:hidden">
						{s.ip || 'Not known'}
					</Table.Cell>
					<Table.Cell class="whitespace-nowrap max-sm:hidden">
						{#if s.current}
							<StatusBadge label="Now" tone="ok" />
						{:else}
							{lastUsed(s)}
						{/if}
					</Table.Cell>
					<Table.Cell>{@render signOutButton(s)}</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
	<TablePagination
		total={sessions.length}
		limit={LIMIT}
		{offset}
		noun={['device', 'devices']}
		onPageChange={(next) => (offset = next)}
	/>

	<ConfirmDialog
		bind:open={othersOpen}
		title="Sign out all other devices?"
		description="Every device except this one has to sign in again."
		confirmLabel="Sign out others"
		loading={working}
		{error}
		onConfirm={() =>
			signOut(revokeOtherSessions, 'All other devices are signed out')}
	/>
	<ConfirmDialog
		bind:open={oneOpen}
		title="Sign out this device?"
		description="It has to sign in again to open the panel."
		confirmLabel="Sign out"
		loading={working}
		{error}
		onConfirm={() =>
			signOut(() => revokeSession(leaving!.id), 'The device is signed out')}
	/>
{/if}
