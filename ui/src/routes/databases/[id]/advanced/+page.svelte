<script lang="ts">
	import {
		DATABASE_RECREATE_ESTIMATE,
		applyDatabaseImage,
		checkDatabaseImage,
		deleteDatabase,
		updateDatabase
	} from '#lib/api.js'
	import { databaseWorkspace } from '#lib/database.js'
	import type { CheckDigestResponse } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'

	const ctx = databaseWorkspace()
	let d = $derived(ctx.detail)
	let linkedNames = $derived(
		(d?.linked_apps ?? []).map((a) => a.name).join(', ')
	)

	let checking = $state(false)
	let check = $state<CheckDigestResponse | null>(null)
	let imageError = $state<string | null>(null)
	let applyOpen = $state(false)
	let applying = $state(false)

	let limits = $state({ memory: '', cpu: '', pids: '' })
	let limitsFor = $state('')
	let saving = $state(false)
	let saveError = $state<string | null>(null)
	let saved = $state(false)

	let deleteOpen = $state(false)
	let deleteVolume = $state(false)
	let deleting = $state(false)
	let deleteError = $state<string | null>(null)

	$effect(() => {
		if (d && limitsFor !== d.database.id) {
			limitsFor = d.database.id
			limits = {
				memory: d.memory_limit,
				cpu: d.cpu_limit,
				pids: String(d.pids_limit)
			}
		}
	})

	const text = (err: unknown, fallback: string) =>
		err instanceof Error ? err.message : fallback

	async function checkDigest() {
		if (!d) return
		checking = true
		check = null
		imageError = null
		try {
			check = await checkDatabaseImage(d.database.id)
		} catch (err) {
			imageError = text(err, 'Failed to check for a new digest')
		} finally {
			checking = false
		}
	}

	async function applyDigest() {
		if (!d || !check) return
		applying = true
		imageError = null
		try {
			await applyDatabaseImage(d.database.id, check.latest_digest)
			check = null
		} catch (err) {
			imageError = text(err, 'Failed to apply the new digest')
		} finally {
			applyOpen = false
			applying = false
			await ctx.refresh()
		}
	}

	async function saveLimits(e: SubmitEvent) {
		e.preventDefault()
		if (!d) return
		saving = true
		saveError = null
		saved = false
		try {
			await updateDatabase(d.database.id, {
				memory_limit: limits.memory.trim(),
				cpu_limit: limits.cpu.trim(),
				pids_limit: Number(limits.pids)
			})
			saved = true
			await ctx.refresh()
		} catch (err) {
			saveError = text(err, 'Failed to save the limits')
		} finally {
			saving = false
		}
	}

	// The page leaves by itself once the background work has removed the database (+layout.svelte).
	async function remove() {
		if (!d) return
		deleting = true
		deleteError = null
		try {
			await deleteDatabase(d.database.id, {
				confirm_name: d.database.name,
				delete_volume: deleteVolume
			})
			deleteOpen = false
			await ctx.refresh()
		} catch (err) {
			deleteError = text(err, 'Failed to delete database')
		} finally {
			deleting = false
		}
	}
</script>

{#if d}
	{@const db = d.database}
	<div class="space-y-8">
		<section
			class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<div class="flex flex-wrap items-center justify-between gap-3">
				<div class="min-w-0">
					<h2 class="text-sm font-semibold text-foreground">Image</h2>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Pinned by digest. A new digest of the same tag brings fixes; another
						major version needs a new database and a restored dump.
					</p>
				</div>
				<Button
					variant="outline"
					size="sm"
					disabled={checking}
					onclick={checkDigest}
				>
					{checking ? 'Checking…' : 'Check for new digest'}
				</Button>
			</div>
			<div
				class="rounded-lg border border-border bg-muted/30 p-3 font-mono text-xs"
			>
				<div class="break-all text-foreground">{db.image_ref}</div>
				<div class="mt-1 text-[11px] break-all text-muted-foreground">
					{db.image_digest}
				</div>
			</div>
			{#if imageError}
				<div
					role="alert"
					class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs wrap-anywhere text-err"
				>
					{imageError}
				</div>
			{:else if check && !check.has_update}
				<div
					role="status"
					class="rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs text-fg2"
				>
					The pinned digest is up to date.
				</div>
			{:else if check}
				<div
					role="status"
					class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok"
				>
					<span class="min-w-0 font-mono break-all">
						New digest: {check.latest_digest}
					</span>
					<Button size="sm" onclick={() => (applyOpen = true)}>
						Use new digest
					</Button>
				</div>
			{/if}
		</section>

		<form
			onsubmit={saveLimits}
			class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<div>
				<h2 class="text-sm font-semibold text-foreground">Limits</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					Used from the next start or restart.
				</p>
			</div>
			{#if saveError}
				<div
					role="alert"
					class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs wrap-anywhere text-err"
				>
					{saveError}
				</div>
			{:else if saved}
				<div
					role="status"
					class="rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok"
				>
					Saved. Restart the database to use the new limits.
				</div>
			{/if}
			<div class="grid grid-cols-1 gap-4 md:grid-cols-3">
				<FormField label="Memory" forId="db-mem" hint="For example 512m or 2g">
					<Input
						id="db-mem"
						bind:value={limits.memory}
						required
						class="font-mono text-[13px]"
					/>
				</FormField>
				<FormField label="CPU" forId="db-cpu" hint="For example 1.0 or 0.5">
					<Input
						id="db-cpu"
						bind:value={limits.cpu}
						required
						class="font-mono text-[13px]"
					/>
				</FormField>
				<FormField
					label="Processes"
					forId="db-pids"
					hint="PostgreSQL uses one per connection"
				>
					<Input
						id="db-pids"
						bind:value={limits.pids}
						inputmode="numeric"
						required
						class="font-mono text-[13px]"
					/>
				</FormField>
			</div>
			<div class="flex justify-end border-t border-border pt-4">
				<Button type="submit" size="sm" disabled={saving}>
					{saving ? 'Saving…' : 'Save limits'}
				</Button>
			</div>
		</form>

		<section
			class="rounded-xl border border-err/30 bg-card p-6 shadow-(--shadow-panel)"
		>
			<h2 class="text-sm font-semibold text-err">Danger zone</h2>
			<p class="mt-1 text-[13px] text-fg2">
				{#if linkedNames}
					Linked to {linkedNames}. Unlink it on each app's Variables tab before
					you delete it.
				{:else}
					Delete this database. Its data volume is kept unless you choose
					otherwise.
				{/if}
			</p>
			<Button
				variant="destructive"
				size="sm"
				class="mt-4"
				disabled={linkedNames !== ''}
				onclick={() => {
					deleteVolume = false
					deleteError = null
					deleteOpen = true
				}}
			>
				Delete database
			</Button>
		</section>
	</div>

	<ConfirmDialog
		bind:open={applyOpen}
		title={`Move ${db.name} to the new digest?`}
		description={`The container is recreated on the same data. Connections drop for ${DATABASE_RECREATE_ESTIMATE}, longer for a large or busy database. If the new image does not become healthy, dermaga starts the current one again.`}
		confirmLabel="Use new digest"
		loading={applying}
		onConfirm={applyDigest}
	/>

	<ConfirmDialog
		bind:open={deleteOpen}
		title={`Delete database ${db.name}?`}
		description="This stops and removes the container and deletes its credentials."
		confirmLabel="Delete database"
		confirmText={db.name}
		destructive
		loading={deleting}
		onConfirm={remove}
	>
		<div class="space-y-3">
			{#if deleteError}
				<div
					role="alert"
					class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs wrap-anywhere text-err"
				>
					{deleteError}
				</div>
			{/if}
			<label
				class="flex items-start gap-2 rounded-lg border border-border bg-muted/40 p-3 text-xs text-foreground"
			>
				<input
					type="checkbox"
					bind:checked={deleteVolume}
					class="mt-0.5 size-3.5 rounded border-input accent-destructive"
				/>
				<span>
					<strong>Also delete data volume</strong>
					({d.volume_name}). Leave unchecked to keep the data on disk.
				</span>
			</label>
		</div>
	</ConfirmDialog>
{/if}
