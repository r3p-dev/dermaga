<script lang="ts">
	// Settings → Updates, owner-approved mockup B: status and actions on the left, the release notes
	// of the version found on the right (stacked on narrow screens). Nothing is fetched from the
	// release page until "Check for updates" is clicked.
	import { applyUpdate, checkForUpdates, getUpdates } from '#lib/api.js'
	import { timeAgo } from '#lib/time.js'
	import type { UpdateStatusResponse } from '#lib/types/api.js'
	import { onMount } from 'svelte'

	let status = $state<UpdateStatusResponse | null>(null)
	let loading = $state(true)
	let loadErr = $state<string | null>(null)
	let actionErr = $state<string | null>(null)
	let checking = $state(false)
	let checked = $state(false)
	let startedAt = $state<number | null>(null) // set while an update this page started is running
	let reconnecting = $state(false)
	let dialog: HTMLDialogElement
	let confirmBusy = $state(false)

	let available = $derived(status?.available ?? null)
	let working = $derived(
		status?.state === 'checking' ||
			status?.state === 'downloading' ||
			status?.state === 'restarting' ||
			startedAt !== null
	)
	let last = $derived(status?.last_result ?? null)

	async function load() {
		try {
			status = await getUpdates()
			loadErr = null
			reconnecting = false
			if (
				startedAt !== null &&
				status.state !== 'downloading' &&
				status.state !== 'restarting'
			) {
				const finished = status.last_result
					? Date.parse(status.last_result.finished_at)
					: 0
				if (status.state === 'failed' || finished >= startedAt) startedAt = null
			}
		} catch (err) {
			if (startedAt !== null) {
				reconnecting = true // dermaga is restarting; keep asking
			} else {
				loadErr =
					err instanceof Error ? err.message : 'Failed to load update status'
			}
		} finally {
			loading = false
		}
	}

	onMount(() => {
		load()
	})

	$effect(() => {
		if (!working) return
		const id = setInterval(load, 2000)
		return () => clearInterval(id)
	})

	async function check() {
		checking = true
		actionErr = null
		const res = await checkForUpdates()
		checking = false
		checked = true
		if (res.ok && res.data) {
			status = res.data
		} else {
			actionErr = res.error ?? 'Failed to check for updates'
			await load()
		}
	}

	async function confirmUpdate() {
		if (!available) return
		confirmBusy = true
		actionErr = null
		const res = await applyUpdate(available.tag)
		confirmBusy = false
		dialog.close()
		if (!res.ok || !res.data) {
			actionErr = res.error ?? 'Failed to start the update'
			return
		}
		startedAt = Date.now() - 1000
		checked = false // a check found this release for the old version, not the new one
		status = res.data
	}

	function formatDate(iso: string): string {
		return new Date(iso).toLocaleString('en-GB', {
			dateStyle: 'medium',
			timeStyle: 'short'
		})
	}

	const outcomeText: Record<string, string> = {
		updated: 'Updated',
		rolled_back: 'Rolled back',
		restored: 'Did not start; previous version restored',
		restore_failed: 'Did not start, and restoring failed',
		refused: 'Refused; nothing was changed'
	}

	const btnPrimary =
		'rounded-lg bg-brand-primary px-4 py-2 text-xs font-medium text-brand-btn-text shadow-sm transition-colors hover:bg-brand-hover focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50'
	const card =
		'space-y-4 rounded-xl border border-stone-200 bg-white p-6 shadow-sm dark:border-stone-800 dark:bg-stone-900'
</script>

<div class="grid gap-4 lg:grid-cols-2">
	<section class={card} aria-labelledby="updates-title">
		<h2 id="updates-title" class="text-base font-semibold">Updates</h2>

		{#if loading}
			<div class="space-y-2">
				{#each [1, 2, 3] as _}
					<div
						class="h-6 animate-pulse rounded bg-stone-100 dark:bg-stone-800/50"
					></div>
				{/each}
			</div>
		{:else if loadErr && !status}
			<div
				role="alert"
				class="rounded-lg border border-red-200 bg-red-50 p-3 text-xs text-red-800 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300"
			>
				{loadErr}
			</div>
		{:else if status}
			<dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-xs">
				<dt class="text-stone-600 dark:text-stone-400">Running</dt>
				<dd class="font-mono" data-testid="update-current">{status.current}</dd>
				<dt class="text-stone-600 dark:text-stone-400">Available</dt>
				<dd data-testid="update-available">
					{#if available}
						<span class="font-mono">{available.tag}</span>
						{#if available.prerelease}
							<span
								class="ml-1 rounded bg-amber-100 px-1.5 py-0.5 text-amber-900 dark:bg-amber-950/60 dark:text-amber-200"
							>
								pre-release
							</span>
						{/if}
					{:else if status.checked_at && status.state !== 'failed'}
						Up to date
					{:else}
						<span class="text-stone-600 dark:text-stone-400">
							Not checked yet
						</span>
					{/if}
				</dd>
				<dt class="text-stone-600 dark:text-stone-400">Checked</dt>
				<dd>
					{status.checked_at
						? timeAgo(status.checked_at)
						: 'never since dermaga started'}
				</dd>
			</dl>

			<div class="flex justify-end">
				<button
					type="button"
					onclick={check}
					disabled={working || checking}
					class="rounded-md border border-stone-300 px-3 py-1.5 text-xs transition-colors hover:bg-stone-100 focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50 dark:border-stone-700 dark:hover:bg-stone-800"
				>
					{checking ? 'Checking...' : 'Check for updates'}
				</button>
			</div>

			{#if status.state === 'failed' && status.message}
				<p
					role="alert"
					class="rounded-md border border-red-200 bg-red-50 p-3 text-xs wrap-anywhere text-red-800 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300"
				>
					{status.message}
				</p>
			{:else if actionErr}
				<p
					role="alert"
					class="text-xs wrap-anywhere text-red-700 dark:text-red-400"
				>
					{actionErr}
				</p>
			{/if}

			{#if status.state === 'downloading' || status.state === 'restarting' || startedAt !== null}
				<p
					role="status"
					class="rounded-md border border-stone-200 bg-stone-50 p-3 text-xs dark:border-stone-800 dark:bg-stone-950"
				>
					{#if status.state === 'downloading'}
						Downloading {available?.tag} and checking its SHA-256...
					{:else if reconnecting}
						dermaga is restarting. This page reconnects by itself.
					{:else}
						Restarting dermaga and waiting for the new version to answer...
					{/if}
				</p>
			{:else if available}
				<div
					class="space-y-2 border-t border-stone-100 pt-4 dark:border-stone-800"
				>
					<h3 class="text-xs font-semibold">What will happen</h3>
					<ol
						class="list-decimal space-y-1 pl-5 text-xs text-stone-700 dark:text-stone-300"
					>
						<li>
							Download dermaga-linux-{status.arch} and check its SHA-256 against the
							release's checksums.txt. A mismatch stops here.
						</li>
						<li>
							Back up the database if the new version changes it, replace
							dermaga and restart it.
						</li>
						<li>
							If {available.tag} does not answer within 60 s, or stops within 15 s,
							{status.current} comes back by itself.
						</li>
					</ol>
					<p class="text-xs text-stone-700 dark:text-stone-300">
						Apps keep serving while dermaga restarts.
					</p>
					<div class="text-xs">
						<p class="font-medium">From the release notes:</p>
						{#if available.upgrade_notes}
							<p
								class="mt-1 rounded-md bg-stone-50 px-3 py-2 whitespace-pre-wrap text-stone-700 dark:bg-stone-950 dark:text-stone-300"
								data-testid="upgrade-notes"
							>
								{available.upgrade_notes}
							</p>
						{:else}
							<p class="mt-1 text-stone-600 dark:text-stone-400">
								The release notes do not say whether Traefik restarts.
							</p>
						{/if}
					</div>
					<div class="flex justify-end pt-1">
						<button
							type="button"
							class={btnPrimary}
							onclick={() => dialog.showModal()}
						>
							Update to {available.tag}
						</button>
					</div>
				</div>
			{:else if checked && status.state === 'idle'}
				<p class="text-xs text-stone-600 dark:text-stone-400">
					dermaga {status.current} is the newest version.
				</p>
			{/if}

			<div
				class="space-y-1 border-t border-stone-100 pt-4 text-xs dark:border-stone-800"
			>
				<h3 class="font-semibold">Last update</h3>
				{#if last}
					<p data-testid="update-last">
						<span
							class={last.outcome === 'updated' ||
							last.outcome === 'rolled_back'
								? 'text-green-800 dark:text-green-300'
								: 'text-red-700 dark:text-red-400'}
						>
							{outcomeText[last.outcome] ?? last.outcome}:
						</span>
						<span class="font-mono">{last.from} → {last.to}</span>
						<span class="text-stone-600 dark:text-stone-400">
							&middot; {formatDate(last.finished_at)}
						</span>
					</p>
					{#if last.reason}
						<p class="wrap-anywhere text-stone-700 dark:text-stone-300">
							Reason: {last.reason}
						</p>
					{/if}
					{#if last.database_restored}
						<p class="text-stone-700 dark:text-stone-300">
							The database was restored from the backup taken before the update;
							changes made in between are gone.
						</p>
					{/if}
					{#if last.outcome === 'restore_failed'}
						<p class="text-stone-700 dark:text-stone-300">
							On the server, run <code class="font-mono">
								dermaga update rollback
							</code>, or read
							<code class="font-mono">journalctl --user -u dermaga</code>.
						</p>
					{/if}
					<a
						href="/audit-logs"
						class="inline-block text-brand-primary underline-offset-2 hover:underline focus:ring-2 focus:ring-brand-ring focus:outline-none"
					>
						View in the audit log
					</a>
				{:else}
					<p class="text-stone-600 dark:text-stone-400">
						No update has run from this panel yet.
					</p>
				{/if}
			</div>
		{/if}
	</section>

	<section class={card} aria-labelledby="notes-title">
		<div class="flex flex-wrap items-baseline justify-between gap-2">
			<h2 id="notes-title" class="text-base font-semibold">
				Release notes{available ? ` · ${available.tag}` : ''}
			</h2>
			{#if available?.url}
				<a
					href={available.url}
					target="_blank"
					rel="noopener noreferrer"
					class="text-xs text-brand-primary underline-offset-2 hover:underline focus:ring-2 focus:ring-brand-ring focus:outline-none"
				>
					View on GitHub <span aria-hidden="true">↗</span>
				</a>
			{/if}
		</div>
		{#if available}
			<p class="text-xs text-stone-600 dark:text-stone-400">
				Published {formatDate(available.published_at)}
			</p>
			<pre
				class="max-h-96 overflow-auto rounded-md bg-stone-50 p-3 font-sans text-xs whitespace-pre-wrap text-stone-800 dark:bg-stone-950 dark:text-stone-200"
				data-testid="release-notes">{available.notes ||
					'This release has no notes.'}</pre>
		{:else}
			<p class="text-xs text-stone-600 dark:text-stone-400">
				Check for updates to see the notes of a newer version here.
			</p>
		{/if}
	</section>
</div>

<dialog
	bind:this={dialog}
	aria-labelledby="update-confirm-title"
	class="m-auto w-[calc(100%-2rem)] max-w-lg rounded-xl border border-stone-200 bg-white p-0 text-stone-900 shadow-xl backdrop:bg-stone-950/60 dark:border-stone-800 dark:bg-stone-900 dark:text-stone-100"
>
	{#if available && status}
		<div class="space-y-4 p-5 text-sm">
			<h2 id="update-confirm-title" class="text-base font-semibold">
				Update dermaga to {available.tag}?
			</h2>
			<ul
				class="list-disc space-y-1 pl-5 text-xs text-stone-700 dark:text-stone-300"
			>
				<li>dermaga restarts; this page reconnects by itself.</li>
				<li>Apps keep serving.</li>
				<li>
					If {available.tag} does not start, {status.current} comes back by itself.
				</li>
			</ul>
			<div class="flex justify-end gap-2 pt-1 text-xs">
				<button
					type="button"
					onclick={() => dialog.close()}
					class="rounded-md border border-stone-300 px-3 py-1.5 transition hover:bg-stone-100 focus:ring-2 focus:ring-brand-ring focus:outline-none dark:border-stone-700 dark:hover:bg-stone-800"
				>
					Cancel
				</button>
				<button
					type="button"
					onclick={confirmUpdate}
					disabled={confirmBusy}
					class={btnPrimary}
				>
					{confirmBusy ? 'Starting...' : `Update to ${available.tag}`}
				</button>
			</div>
		</div>
	{/if}
</dialog>
