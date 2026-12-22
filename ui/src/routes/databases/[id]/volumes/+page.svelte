<script lang="ts">
	import {
		databaseDumpURL,
		getDatabase,
		listRestores,
		preRestoreDumpURL
	} from '#lib/api.js'
	import type { RestoresResponse } from '#lib/types/api.js'
	import { databaseWorkspace, formatBytes } from '#lib/database.js'
	import { Download } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import CopyValue from '#lib/components/atoms/CopyValue.svelte'
	import KeyValueRow from '#lib/components/molecules/KeyValueRow.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import UploadPanel from '#lib/components/organisms/UploadPanel.svelte'

	const ctx = databaseWorkspace()
	let d = $derived(ctx.detail)
	let running = $derived(d?.database.runtime?.state === 'running')

	// The container knows its own user and database name; the local socket needs no password.
	let restoreCommand = $derived(
		`podman exec -i ${d?.host} sh -c 'pg_restore --no-owner --no-acl -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < file.dump`
	)

	let form = $state<HTMLFormElement | null>(null)
	let started = $state(false)
	let message = $state<string | null>(null)
	let restores = $state<RestoresResponse | null>(null)

	async function refreshRestores() {
		if (!d) return
		try {
			restores = await listRestores(d.database.id)
		} catch {
			// keep last state on transient error
		}
	}

	$effect(() => {
		if (d?.database.id) {
			refreshRestores()
		}
	})

	// A form post lets the browser write the file to disk as it arrives; fetch would hold the whole
	// dump in memory. A download leaves the hidden frame alone, so a page loaded there means a refusal.
	async function download() {
		if (!d || !form) return
		message = null
		try {
			const now = (await getDatabase(d.database.id)).database
			if (now.operation) {
				message = `The database is busy (${now.operation}). Try again when that has finished.`
				return
			}
		} catch (err) {
			message = err instanceof Error ? err.message : 'Failed to start the dump'
			return
		}
		started = true
		form.submit()
		setTimeout(ctx.refresh, 500)
	}

	function frameLoaded() {
		if (!started) return // the empty frame itself
		started = false
		message =
			'The dump could not start. The Logs tab shows what PostgreSQL reported.'
	}
</script>

{#if d}
	<div class="space-y-6">
		<section
			class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
		>
			<h2 class="mb-2 text-sm font-semibold text-foreground">Data volume</h2>
			<KeyValueRow label="Name" value={d.volume_name} mono />
			<KeyValueRow label="Mount path" value={d.mount_path} mono />
			<KeyValueRow label="Size" value={formatBytes(d.size_bytes)} mono />
			<p class="mt-2 text-xs text-muted-foreground">
				Only this database can use the volume. Disk cleanup never removes it.
			</p>
		</section>

		<section
			class="space-y-4 rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
		>
			<div class="flex flex-wrap items-start justify-between gap-3">
				<div class="min-w-60 flex-1">
					<h2 class="text-sm font-semibold text-foreground">Download dump</h2>
					<p class="mt-0.5 text-[13px] text-muted-foreground">
						A copy of the data in PostgreSQL's custom format, sent straight to
						your browser. It stops after 15 minutes, and until it ends the
						database cannot be stopped, updated or deleted.
					</p>
				</div>
				<form
					bind:this={form}
					method="POST"
					action={databaseDumpURL(d.database.id)}
					target="database-dump"
					onsubmit={(e) => {
						e.preventDefault()
						download()
					}}
				>
					<Button
						type="submit"
						size="sm"
						class="gap-1.5"
						disabled={!running || d.database.operation !== ''}
					>
						<Download class="size-3.5" />
						<span>
							{d.database.operation === 'dumping'
								? 'Dumping…'
								: 'Download dump'}
						</span>
					</Button>
				</form>
				<iframe
					name="database-dump"
					title="Dump download"
					class="hidden"
					onload={frameLoaded}
				></iframe>
			</div>
			{#if !running && !d.database.operation}
				<p class="text-xs text-muted-foreground">
					Start the database to download a dump.
				</p>
			{/if}
			{#if message}
				<div
					role="alert"
					class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs wrap-anywhere text-err"
				>
					{message}
				</div>
			{/if}
			<div class="space-y-1.5 border-t border-border pt-4">
				<p class="text-xs text-muted-foreground">
					To restore a dump into this database, copy the file to the server and
					run there:
				</p>
				<CopyValue value={restoreCommand} />
				<p class="text-xs text-muted-foreground">
					Restore into a new, empty database. A PostGIS image creates the
					schemas tiger and topology itself, so pg_restore reports that these
					two already exist; you can ignore those two messages.
				</p>
			</div>
		</section>

		<section
			class="space-y-4 rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
		>
			<div>
				<h2 class="text-sm font-semibold text-foreground">Restore dump</h2>
				<p class="mt-0.5 text-[13px] text-muted-foreground">
					Upload a PostgreSQL <code class="font-mono">.dump</code>,
					<code class="font-mono">.sql</code> or
					<code class="font-mono">.sql.gz</code> file. Dermaga takes and keeps the
					last pre-restore dump on the server before restoring.
				</p>
			</div>

			<UploadPanel
				targetKind="restore"
				targetId={d.database.id}
				targetName={d.database.name}
				onDone={() => {
					refreshRestores()
					ctx.refresh()
				}}
			/>

			{#if restores?.pre_restore_dump}
				<div
					class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-muted/30 px-4 py-3 text-xs"
				>
					<div>
						<span class="font-medium text-foreground">
							Last pre-restore dump
						</span>
						<span class="ml-2 font-mono text-muted-foreground">
							{formatBytes(restores.pre_restore_dump.bytes)} ·
							{restores.pre_restore_dump.created_at}
						</span>
					</div>
					<a
						href={preRestoreDumpURL(d.database.id)}
						class="inline-flex items-center gap-1.5 font-medium text-accent-text hover:underline"
					>
						<Download class="size-3.5" />
						<span>Download pre-restore dump</span>
					</a>
				</div>
			{/if}

			{#if restores?.restores && restores.restores.length > 0}
				<div class="space-y-2 border-t border-border pt-4">
					<h3 class="text-xs font-semibold text-muted-foreground">
						Restore history
					</h3>
					<div class="rounded-lg border border-border">
						{#each restores.restores as r, i (r.id)}
							<div
								class="space-y-1 p-3 text-xs {i > 0
									? 'border-t border-border'
									: ''}"
							>
								<div class="flex flex-wrap items-center justify-between gap-2">
									<div class="flex flex-wrap items-center gap-2">
										<span class="font-mono font-medium text-foreground">
											{r.file_name}
										</span>
										<StatusBadge
											label={r.status}
											tone={r.status === 'succeeded'
												? 'ok'
												: r.status === 'failed'
													? 'err'
													: undefined}
										/>
									</div>
									<span class="font-mono text-muted-foreground">
										{formatBytes(r.file_size)} · {r.started_at}
									</span>
								</div>
								{#if r.output}
									<pre
										class="overflow-x-auto rounded bg-muted/40 p-2 font-mono text-xs text-foreground">{r.output}</pre>
								{/if}
							</div>
						{/each}
					</div>
				</div>
			{/if}
		</section>
	</div>
{/if}
