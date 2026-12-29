<script lang="ts">
	import { onMount } from 'svelte'
	import {
		disconnectGitHub,
		dismissGitHubURLNotice,
		getGitHubStatus,
		startGitHubManifest,
		syncGitHub
	} from '#lib/api.js'
	import { timeAgo } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { GitHubStatusResponse } from '#lib/types/api.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import CheckRow from '#lib/components/molecules/CheckRow.svelte'
	import CommandLine from '#lib/components/molecules/CommandLine.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'

	const LIMIT = 10
	let status = $state<GitHubStatusResponse | null>(null)
	let failed = $state<string | null>(null)
	let error = $state<string | null>(null)
	let busy = $state<'' | 'connect' | 'sync' | 'disconnect'>('')
	let offset = $state(0)
	let disconnectOpen = $state(false)
	let disconnectError = $state<string | null>(null)
	let deleteURL = $state('')

	const reason = (err: unknown) =>
		err instanceof Error ? err.message : 'The panel gave no answer. Try again.'

	async function load() {
		failed = null
		try {
			status = await getGitHubStatus()
		} catch (err) {
			failed = reason(err)
		}
	}
	onMount(() => void load())

	let repos = $derived(status?.repositories ?? [])
	let accounts = $derived(
		[...new Set(status?.installations.map((i) => i.account_login))].join(', ')
	)
	let suspended = $derived(status?.installations.some((i) => i.suspended_at))
	let skipped = $derived(status?.last_ignored_push)

	// GitHub makes the app from a form that the browser sends, so this leaves the panel.
	async function connect() {
		busy = 'connect'
		error = null
		try {
			const res = await startGitHubManifest()
			const form = document.createElement('form')
			form.method = 'POST'
			form.action = res.action_url
			const input = document.createElement('input')
			input.type = 'hidden'
			input.name = 'manifest'
			input.value = res.manifest_json
			form.append(input)
			document.body.append(form)
			form.submit()
		} catch (err) {
			error = reason(err)
			busy = ''
		}
	}

	async function refresh() {
		busy = 'sync'
		error = null
		try {
			const res = await syncGitHub()
			if (res.error) throw new Error(res.error)
			status = res
			offset = 0
			pushToast('The list is up to date', 'ok')
		} catch (err) {
			error = reason(err)
		} finally {
			busy = ''
		}
	}

	async function disconnect() {
		busy = 'disconnect'
		disconnectError = null
		try {
			const res = await disconnectGitHub({ confirm: 'DISCONNECT' })
			if (!res.success) throw new Error(res.error || 'It did not work.')
			deleteURL = res.delete_app_url ?? ''
			disconnectOpen = false
			pushToast('GitHub is disconnected', 'ok')
			await load()
		} catch (err) {
			disconnectError = reason(err)
		} finally {
			busy = ''
		}
	}

	async function dismiss() {
		await dismissGitHubURLNotice()
		await load()
	}
</script>

{#snippet branches(repo: (typeof repos)[number])}
	{[...new Set(repo.used_by.map((u) => u.branch))].join(', ') ||
		repo.default_branch}
{/snippet}

{#snippet usedBy(repo: (typeof repos)[number])}
	{#each repo.used_by as use, i (use.app_id)}
		{i > 0 ? ', ' : ''}<a
			href={`/apps/${use.app_id}`}
			class="touch-area hover:underline"
		>
			{use.app} in {use.project}
		</a>
	{:else}
		<span class="text-sm text-muted-foreground">Not used yet</span>
	{/each}
{/snippet}

{#if failed}
	<div class="mt-6.5"><Failure text={failed} onRetry={load} /></div>
{:else if !status}
	<div role="status" class="mt-6.5">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else if !status.connected}
	{#if deleteURL}
		<Notice
			class="mt-6.5"
			title="The app still exists on GitHub."
			text="Delete it there too, so nothing is left behind."
		>
			<Button variant="plain" href={deleteURL} target="_blank" rel="noreferrer">
				<Icon name="external" />
				Delete it on GitHub
			</Button>
		</Notice>
	{/if}
	<div
		class="mt-8.5 grid grid-cols-1 gap-x-14 gap-y-8 lg:grid-cols-[minmax(0,1fr)_minmax(0,400px)]"
	>
		<div>
			<h2 class="text-[28px]/10.5 font-bold tracking-[-0.02em]">
				Connect GitHub
			</h2>
			<p class="mt-2 mb-6.5 text-lg text-fg2">
				Then your apps update by themselves each time you push new code.
			</p>
			{#if status.panel_domain && !status.on_panel_domain}
				<Button
					size="lg"
					href={`https://${status.panel_domain}/settings/github`}
				>
					<Icon name="external" />
					Open the panel at {status.panel_domain}
				</Button>
				<p class="mt-4 text-muted-foreground">
					Connecting works only there, because GitHub sends you back to that
					address.
				</p>
			{:else}
				<Button
					size="lg"
					disabled={busy === 'connect' || !status.panel_domain}
					onclick={connect}
				>
					<Icon name="github" />
					{busy === 'connect' ? 'Opening GitHub…' : 'Connect GitHub'}
				</Button>
				<p class="mt-4 text-muted-foreground">
					GitHub opens and asks for your permission. You come back here by
					yourself.
				</p>
			{/if}
			{#if error}
				<p role="alert" class="mt-4 wrap-anywhere text-err">{error}</p>
			{/if}
		</div>
		<section class="rounded-xl bg-secondary px-6.5 py-5.5">
			<h3 class="mb-1.5 text-lg font-bold">What dermaga may do</h3>
			<ul>
				<CheckRow
					icon="check"
					title="Read the code you choose"
					text="You pick the projects on GitHub."
				/>
				<CheckRow
					icon="check"
					title="Know when you push new code"
					text="To update your app."
				/>
				<CheckRow
					tone="err"
					icon="close"
					title="Never change your code"
					text="It only has reading access."
				/>
			</ul>
		</section>
	</div>
	<Notice class="mt-8" icon="lock">
		<div class="min-w-0 flex-1 basis-60 wrap-anywhere text-fg2">
			Connecting needs a web address for this panel.
			{#if status.panel_domain}
				Yours is <b class="font-semibold text-foreground">
					{status.panel_domain}
				</b>.
			{:else}
				It has none yet.
			{/if}
		</div>
		<Button variant="plain" href="/settings">
			{status.panel_domain ? 'Change' : 'Add one'}
		</Button>
	</Notice>
{:else}
	<ul>
		<SettingRow
			icon="github"
			tone="ok"
			title="Connected to GitHub"
			text={`${accounts ? `Account ${accounts}. ` : ''}dermaga can read ${repos.length} ${repos.length === 1 ? 'project' : 'projects'}.`}
		>
			<StatusBadge
				label={suspended ? 'Paused on GitHub' : 'Connected'}
				tone={suspended ? 'warn' : 'ok'}
			/>
			<Button
				variant="secondary"
				size="sm"
				disabled={busy !== ''}
				onclick={refresh}
			>
				{busy === 'sync' ? 'Refreshing…' : 'Refresh list'}
			</Button>
			<Button
				variant="destructive"
				size="sm"
				onclick={() => {
					disconnectError = null
					disconnectOpen = true
				}}
			>
				Disconnect
			</Button>
		</SettingRow>
	</ul>
	{#if error}
		<p role="alert" class="rounded-lg bg-err-bg px-4 py-3 text-err">{error}</p>
	{/if}

	{#if status.url_notice}
		<section class="mt-4 grid gap-3 rounded-xl bg-warn-bg px-6.5 py-5.5">
			<div>
				<b class="font-semibold">GitHub still has the old address.</b>
				<p class="text-fg2">
					Only you can change these links there. New code still goes online by
					itself.
				</p>
			</div>
			{#each [['Homepage URL', status.url_notice.homepage_url], ['Callback URL', status.url_notice.callback_url], ['Setup URL', status.url_notice.setup_url]] as [label, url] (label)}
				<div>
					<span class="text-sm font-semibold">{label}</span>
					<CommandLine command={url} what={label} class="mt-1 bg-background" />
				</div>
			{/each}
			<div class="flex flex-wrap gap-2.5">
				<Button
					href={status.url_notice.settings_url}
					target="_blank"
					rel="noreferrer"
				>
					<Icon name="external" />
					Open the app on GitHub
				</Button>
				<Button variant="plain" onclick={dismiss}>I changed it</Button>
			</div>
		</section>
	{/if}

	<SectionHead title="Projects dermaga can read" class="mt-5.5">
		{#if status.app?.install_url}
			<Button
				variant="link"
				size="sm"
				href={status.app.install_url}
				target="_blank"
				rel="noreferrer"
			>
				<Icon name="external" />
				Choose projects on GitHub
			</Button>
		{/if}
	</SectionHead>
	{#if repos.length === 0}
		<EmptyState
			title="No projects yet"
			description="Choose on GitHub which projects dermaga may read. Then refresh the list."
		/>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head class="sm:w-[38.1%]">Project</Table.Head>
					<Table.Head class="w-[35.7%] max-sm:hidden">
						Updates your app from
					</Table.Head>
					<Table.Head class="max-sm:hidden">Used by</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each repos.slice(offset, offset + LIMIT) as repo (repo.id)}
					<Table.Row>
						<Table.Cell>
							<b class="font-semibold wrap-anywhere text-foreground">
								{repo.full_name}
							</b>
							<div class="text-sm sm:hidden">
								<span class="font-mono text-xs">{@render branches(repo)}</span>
								&middot; {@render usedBy(repo)}
							</div>
						</Table.Cell>
						<Table.Cell class="font-mono text-xs max-sm:hidden">
							{@render branches(repo)}
						</Table.Cell>
						<Table.Cell class="max-sm:hidden">
							{@render usedBy(repo)}
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		<TablePagination
			total={repos.length}
			limit={LIMIT}
			{offset}
			noun={['project', 'projects']}
			onPageChange={(next) => (offset = next)}
		/>
	{/if}

	{#if skipped}
		<Notice class="mt-5">
			<div class="min-w-0 flex-1 basis-60 wrap-anywhere text-fg2">
				{#if skipped.repo}
					A push to <b class="font-semibold text-foreground">{skipped.repo}</b>
					changed nothing online {timeAgo(skipped.created_at)}.
					{#if skipped.follows}
						{#if skipped.branch}
							It went to <span class="font-mono text-xs">
								{skipped.branch}
							</span>, and
						{:else}
							It was a tag, and
						{/if}
						your app follows
						<span class="font-mono text-xs">{skipped.follows}</span>.
					{:else}
						The reason: {skipped.reason}.
					{/if}
				{:else}
					{skipped.description}
				{/if}
			</div>
		</Notice>
	{/if}

	<ConfirmDialog
		bind:open={disconnectOpen}
		title="Disconnect GitHub?"
		description="Your apps stay online, but they stop updating when you push new code."
		confirmText="DISCONNECT"
		confirmLabel="Disconnect"
		destructive
		loading={busy === 'disconnect'}
		error={disconnectError}
		onConfirm={disconnect}
	/>
{/if}
