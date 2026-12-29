<script lang="ts">
	import { onMount } from 'svelte'
	import { applyUpdate, checkForUpdates, getUpdates } from '#lib/api.js'
	import { newThings, versionWords } from '#lib/release.js'
	import { dayAndTime, timeAgo } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { UpdateResult, UpdateStatusResponse } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import CheckRow from '#lib/components/molecules/CheckRow.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'

	const LOG = 'journalctl --user -u dermaga-update.service -u dermaga.service'
	const SHOWN = 6

	let status = $state<UpdateStatusResponse | null>(null)
	let failed = $state<string | null>(null)
	let error = $state<string | null>(null)
	let checking = $state(false)
	let applying = $state(false)
	let confirmOpen = $state(false)
	let showAll = $state(false)

	async function load() {
		failed = null
		try {
			status = await getUpdates()
		} catch (err) {
			failed = err instanceof Error ? err.message : 'The updates did not load.'
		}
	}
	onMount(() => void load())

	let ready = $derived(status?.available)
	let mine = $derived(status ? versionWords(status.current) : '')
	let theirs = $derived(ready ? versionWords(ready.tag) : '')
	let news = $derived(newThings(ready?.notes ?? ''))
	let moving = $derived(
		status?.state === 'downloading' || status?.state === 'restarting'
	)

	// The panel itself restarts, so a missing answer is part of a good update.
	$effect(() => {
		if (!moving) return
		const timer = setInterval(async () => {
			const next = await getUpdates().catch(() => null)
			if (next) status = next
		}, 1000)
		return () => clearInterval(timer)
	})

	async function check() {
		checking = true
		error = null
		try {
			const res = await checkForUpdates()
			if (!res.ok || !res.data) throw new Error(res.error || 'No answer.')
			status = res.data
			if (!res.data.available && res.data.state !== 'failed')
				pushToast('You have the newest version', 'ok')
		} catch (err) {
			error = err instanceof Error ? err.message : 'It could not be checked.'
		} finally {
			checking = false
		}
	}

	async function update() {
		if (!ready) return
		applying = true
		error = null
		try {
			const res = await applyUpdate(ready.tag)
			if (!res.ok || !res.data) throw new Error(res.error || 'No answer.')
			status = res.data
		} catch (err) {
			error = err instanceof Error ? err.message : 'The update did not start.'
		} finally {
			applying = false
			confirmOpen = false
		}
	}

	const RESULT: Record<string, [good: boolean, text: string]> = {
		updated: [true, 'Went well'],
		rolled_back: [true, 'You went back to the version before'],
		refused: [false, 'Did not start, nothing was changed'],
		restored: [false, 'Did not work, the old version came back'],
		restore_failed: [false, 'Did not work, and the old version did not start']
	}
	const lastText = (r: UpdateResult) =>
		[
			`${dayAndTime(r.finished_at)}. ${RESULT[r.outcome]?.[1] ?? r.outcome}`,
			r.reason && `. ${r.reason.replace(/\.$/, '')}`,
			r.database_restored && '. The panel data came back from the backup'
		]
			.filter(Boolean)
			.join('')

	async function copyLog() {
		try {
			await navigator.clipboard.writeText(LOG)
			pushToast('Command copied. Run it on the server', 'ok')
		} catch {
			pushToast('Not copied. The browser refused.', 'warn')
		}
	}
</script>

{#snippet checkButton()}
	<Button variant="secondary" disabled={checking || moving} onclick={check}>
		{checking ? 'Checking…' : 'Check for updates'}
	</Button>
{/snippet}

{#if failed}
	<div class="mt-6.5"><Failure text={failed} onRetry={load} /></div>
{:else if !status}
	<div role="status" class="mt-6.5">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else}
	<section
		data-testid="update-available"
		class={[
			'mt-7 flex flex-wrap items-center gap-6 rounded-[20px] px-7.5 py-6.5 max-sm:px-5',
			ready ? 'bg-accent-soft' : 'bg-secondary'
		]}
	>
		<div class="min-w-0 flex-1 basis-72" aria-live="polite">
			<h2 class="text-[24px]/9 font-bold tracking-[-0.015em] wrap-anywhere">
				{#if moving}
					{status.state === 'downloading'
						? 'Getting the new version…'
						: 'The panel restarts…'}
				{:else if ready}
					dermaga {theirs} is ready
				{:else if status.checked_at}
					You have the newest version
				{:else}
					You have dermaga {mine}
				{/if}
			</h2>
			<p class="text-fg2">
				{#if moving}
					This page follows along. Your websites stay online.
				{:else if ready}
					You have <span data-testid="update-current">{mine}</span>. Your
					websites stay online during the update.{ready.prerelease
						? ' This is a test version.'
						: ''}
				{:else if status.checked_at}
					This is <span data-testid="update-current">{mine}</span>. Checked {timeAgo(
						status.checked_at
					)}.
				{:else}
					Look if there is something newer.
				{/if}
			</p>
		</div>
		{#if ready && !moving}
			<Button
				size="lg"
				disabled={applying}
				onclick={() => (confirmOpen = true)}
			>
				Update now
			</Button>
		{:else if !moving}
			{@render checkButton()}
		{/if}
	</section>

	{#if error || (status.state === 'failed' && status.message)}
		<p
			role="alert"
			class="mt-4 rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
		>
			{error || status.message}
		</p>
	{/if}

	{#if ready}
		{#if ready.upgrade_notes}
			<div data-testid="upgrade-notes" class="mt-4">
				<Notice tone="warn" title="Before you update.">
					<p class="basis-full wrap-anywhere whitespace-pre-line text-fg2">
						{ready.upgrade_notes}
					</p>
				</Notice>
			</div>
		{/if}
		<div class="grid grid-cols-1 gap-x-14 sm:grid-cols-2">
			<section data-testid="release-notes">
				<SectionHead title="What is new" class="mt-9">
					{#if ready.url}
						<Button
							variant="link"
							size="sm"
							class="-my-1"
							href={ready.url}
							target="_blank"
							rel="noreferrer"
						>
							<Icon name="external" />
							Read more
						</Button>
					{/if}
				</SectionHead>
				<ul>
					{#each showAll ? news : news.slice(0, SHOWN) as text, i (i)}
						<li class="flex gap-3 py-2 leading-6.75">
							<Icon
								name="check"
								stroke={2}
								class="size-5 shrink-0 text-accent-text"
							/>
							<span class="min-w-0 leading-6 wrap-anywhere">{text}</span>
						</li>
					{:else}
						<li class="py-2 text-fg2">
							The notes of this version are on GitHub.
						</li>
					{/each}
				</ul>
				{#if news.length > SHOWN}
					<Button
						variant="link"
						size="sm"
						class="-ml-2"
						onclick={() => (showAll = !showAll)}
					>
						{showAll ? 'Show less' : `Show all ${news.length}`}
					</Button>
				{/if}
			</section>
			<section>
				<SectionHead title="What happens" class="mt-9" />
				<ol class="list-decimal pl-5 text-fg2">
					<li class="py-2">It downloads and checks the new version.</li>
					<li class="py-2">dermaga makes a backup of its own data.</li>
					<li class="py-2">The panel restarts in a few seconds.</li>
					<li class="py-2">
						If it does not start, the old version comes back.
					</li>
				</ol>
			</section>
		</div>
	{/if}

	{#if status.last_result}
		{@const last = status.last_result}
		<div data-testid="update-last">
			<SectionHead title="Last update" class="mt-7.5" />
			<ul>
				<CheckRow
					tone={RESULT[last.outcome]?.[0] ? 'ok' : 'err'}
					icon={RESULT[last.outcome]?.[0] ? 'check' : 'alert'}
					title={`${versionWords(last.from)} to ${versionWords(last.to)}`}
					text={lastText(last)}
				>
					<Button variant="link" size="sm" onclick={copyLog}>
						Copy log command
					</Button>
				</CheckRow>
			</ul>
		</div>
	{/if}
	{#if ready && !moving}
		<div class="mt-6">{@render checkButton()}</div>
	{/if}

	{#if ready}
		<ConfirmDialog
			bind:open={confirmOpen}
			title={`Update dermaga to ${theirs}?`}
			description={`The panel is away for a few seconds. Your websites stay online. If something goes wrong, dermaga goes back to ${mine} by itself.`}
			confirmLabel="Update now"
			loading={applying}
			onConfirm={update}
		/>
	{/if}
{/if}
