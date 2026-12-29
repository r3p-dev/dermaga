<script lang="ts">
	import { cancelUpload, getActiveUpload, getSystemInfo } from '#lib/api.js'
	import type { UploadInfo } from '#lib/types/api.js'
	import { formatBytes, sendFile, waitForUpload } from '#lib/upload.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CopyValue from '#lib/components/atoms/CopyValue.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'

	// The upload of a database dump (DB-10). Files of an app use AddFilesDialog.
	let {
		targetId,
		onDone
	}: { targetId: string; onDone?: (u: UploadInfo) => void } = $props()

	let file = $state<File | null>(null)
	let schema = $state('')
	let clean = $state(false)
	let disk = $state<{ total: number; avail: number } | null>(null)
	let active = $state<UploadInfo | null>(null)
	let sending = $state(false)
	let error = $state<string | null>(null)
	let abort: AbortController | null = null

	let reserve = $derived(Math.floor((disk?.total ?? 0) * 0.05))
	let usable = $derived(Math.max(0, (disk?.avail ?? 0) - reserve))
	let wontFit = $derived(disk !== null && file !== null && file.size > usable)
	let percent = $derived(
		active && active.file_size > 0
			? Math.min(100, Math.round((active.received / active.file_size) * 100))
			: 0
	)

	$effect(() => {
		getSystemInfo()
			.then(({ disk: d }) => {
				disk = { total: d.total_bytes, avail: d.avail_bytes }
			})
			.catch(() => {})
		getActiveUpload('restore', targetId)
			.then(({ upload }) => {
				if (!upload) return
				active = upload
				if (upload.status === 'processing') finish(upload.id)
			})
			.catch(() => {})
	})

	async function finish(id: string) {
		const u = await waitForUpload(id, (now) => (active = now))
		if (u?.status === 'failed') error = u.last_error ?? 'Upload failed'
		else if (u?.status === 'done') onDone?.(u)
	}

	async function start(e: SubmitEvent) {
		e.preventDefault()
		if (!file || sending || wontFit) return
		error = null
		sending = true
		abort = new AbortController()
		try {
			const u = await sendFile(
				file,
				{
					target_kind: 'restore',
					target_id: targetId,
					schema: schema.trim(),
					clean
				},
				abort.signal,
				(now) => (active = now)
			)
			if (!u) return
			active = u
			await finish(u.id)
		} catch (err) {
			error = err instanceof Error ? err.message : 'Upload failed'
		} finally {
			sending = false
			abort = null
		}
	}

	async function cancel() {
		if (!active) return
		abort?.abort()
		try {
			await cancelUpload(active.id)
			active = { ...active, status: 'cancelled' }
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to cancel upload'
		}
	}
</script>

<div class="space-y-4">
	{#if disk}
		<p
			class="rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground"
		>
			Free disk space:
			<strong class="font-mono text-foreground">
				{formatBytes(disk.avail)}
			</strong>
			(5% reserve: <span class="font-mono">{formatBytes(reserve)}</span>,
			usable:
			<span class="font-mono text-foreground">{formatBytes(usable)}</span>)
		</p>
	{/if}

	{#if wontFit && file}
		<p
			role="alert"
			class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
		>
			{file.name} ({formatBytes(file.size)}) does not fit in the available space
			({formatBytes(usable)} after the 5% disk reserve). Free disk space before uploading.
		</p>
	{/if}
	{#if error}
		<p
			role="alert"
			class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs wrap-anywhere text-err"
		>
			{error}
		</p>
	{/if}

	{#if active?.status === 'done'}
		<div
			class="space-y-2 rounded-lg border border-ok/25 bg-ok-bg px-4 py-3 text-xs text-foreground"
		>
			<p class="font-medium text-ok">
				{active.file_name} uploaded ({formatBytes(active.file_size)}).
			</p>
			{#if active.sha256}
				<div class="space-y-1 pt-1">
					<span class="text-muted-foreground">Server SHA-256</span>
					<CopyValue value={active.sha256} />
				</div>
			{/if}
			<Button
				variant="outline"
				size="sm"
				onclick={() => {
					active = file = null
					error = null
				}}
			>
				Upload another file
			</Button>
		</div>
	{:else}
		{#if active && ['receiving', 'processing'].includes(active.status)}
			<div
				class="space-y-3 rounded-lg border border-border bg-muted/30 p-4 text-xs"
			>
				<div class="flex flex-wrap items-center justify-between gap-2">
					<span class="font-medium text-foreground">{active.file_name}</span>
					<span class="font-mono text-muted-foreground">
						{active.status === 'processing'
							? 'Restoring…'
							: `${formatBytes(active.received)} / ${formatBytes(active.file_size)} (${percent}%)`}
					</span>
				</div>
				<div class="h-2 w-full overflow-hidden rounded-full bg-muted">
					<div
						class="h-full bg-accent transition-all"
						style={`width: ${active.status === 'processing' ? 100 : percent}%`}
					></div>
				</div>
				<div class="flex flex-wrap items-center justify-between gap-2">
					<span class="text-muted-foreground">
						{#if active.resumed}
							Resumed from {formatBytes(active.received)}.
						{:else if sending}
							Sending parts with SHA-256 checks…
						{:else}
							Paused at {formatBytes(active.received)}. Choose the same file to
							resume.
						{/if}
					</span>
					<Button variant="outline" size="sm" onclick={cancel}>Cancel</Button>
				</div>
			</div>
		{/if}

		<form class="space-y-4" onsubmit={start}>
			<FormField label="Dump file" forId={`upload-file-${targetId}`}>
				<Input
					id={`upload-file-${targetId}`}
					type="file"
					accept=".dump,.sql,.sql.gz"
					onchange={(e) => {
						file = e.currentTarget.files?.[0] ?? null
						error = null
					}}
					disabled={sending}
				/>
			</FormField>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<FormField
					label="Schema (optional, .dump only)"
					forId={`restore-schema-${targetId}`}
				>
					<Input
						id={`restore-schema-${targetId}`}
						bind:value={schema}
						placeholder="All schemas"
						disabled={sending}
					/>
				</FormField>
				<label class="flex items-end gap-2 pb-2 text-xs text-foreground">
					<input
						type="checkbox"
						bind:checked={clean}
						disabled={sending}
						class="size-4 accent-accent"
					/>
					<span>Clean existing objects before restore</span>
				</label>
			</div>
			<p class="text-xs text-muted-foreground">
				A pre-restore dump is taken and kept on the server before restoring.
			</p>
			<Button type="submit" size="sm" disabled={!file || sending || wontFit}>
				{sending
					? 'Uploading…'
					: active?.status === 'receiving'
						? 'Resume upload'
						: 'Upload and restore'}
			</Button>
		</form>
	{/if}
</div>
