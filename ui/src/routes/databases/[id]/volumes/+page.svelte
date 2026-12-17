<script lang="ts">
	import { databaseDumpURL, getDatabase } from '#lib/api.js'
	import { databaseWorkspace, formatBytes } from '#lib/database.js'
	import { Download } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import CopyValue from '#lib/components/atoms/CopyValue.svelte'
	import KeyValueRow from '#lib/components/molecules/KeyValueRow.svelte'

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
	</div>
{/if}
