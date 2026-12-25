<script lang="ts">
	import {
		cancelUpload,
		completeUpload,
		createUpload,
		getActiveUpload,
		getSystemInfo,
		getUpload,
		putUploadPart
	} from '#lib/api.js'
	import type { UploadInfo } from '#lib/types/api.js'
	import {
		DEFAULT_PART_BYTES,
		formatBytes,
		isPartialUnpackError,
		isPreCheckUnpackError,
		nextAdaptivePartSize,
		sha256Hex
	} from '#lib/upload.js'
	import { AlertTriangle, CheckCircle2, Upload, X } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CopyValue from '#lib/components/atoms/CopyValue.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'

	let {
		targetKind,
		targetId,
		targetName,
		appId = '',
		hasLiveRelease = true,
		onDone
	}: {
		targetKind: 'volume' | 'restore'
		targetId: string
		targetName: string
		appId?: string
		hasLiveRelease?: boolean
		onDone?: (u: UploadInfo) => void
	} = $props()

	let file = $state<File | null>(null)
	let format = $state<'tar.gz' | 'tar' | 'file'>('tar.gz')
	let folder = $state('')
	let keep = $state(false)
	let restart = $state(true)
	let schema = $state('')
	let clean = $state(false)

	let diskTotal = $state(0)
	let diskAvail = $state(0)
	let diskLoaded = $state(false)

	let active = $state<UploadInfo | null>(null)
	let partSize = $state(DEFAULT_PART_BYTES)
	let sending = $state(false)
	let error = $state<string | null>(null)
	let abortCtrl = $state<AbortController | null>(null)

	let reserveBytes = $derived(Math.floor(diskTotal * 0.05))
	let usableBytes = $derived(Math.max(0, diskAvail - reserveBytes))
	let wontFit = $derived(diskLoaded && file !== null && file.size > usableBytes)

	let isVolumeProcessing = $derived(
		targetKind === 'volume' && active?.status === 'processing'
	)
	let progressPct = $derived(
		active && active.file_size > 0
			? Math.min(100, Math.round((active.received / active.file_size) * 100))
			: 0
	)

	$effect(() => {
		if (!targetId) return
		getSystemInfo()
			.then((sys) => {
				diskTotal = sys.disk.total_bytes
				diskAvail = sys.disk.avail_bytes
				diskLoaded = true
			})
			.catch(() => {})
		getActiveUpload(targetKind, targetId)
			.then((res) => {
				if (res.upload) {
					active = res.upload
					if (res.upload.status === 'processing') {
						pollUntilDone(res.upload.id)
					}
				}
			})
			.catch(() => {})
	})

	function onFileChange(e: Event) {
		const input = e.currentTarget as HTMLInputElement
		const picked = input.files?.[0] ?? null
		file = picked
		error = null
		if (picked && targetKind === 'volume') {
			const lower = picked.name.toLowerCase()
			if (lower.endsWith('.tar.gz') || lower.endsWith('.tgz')) {
				format = 'tar.gz'
			} else if (lower.endsWith('.tar')) {
				format = 'tar'
			} else {
				format = 'file'
			}
		}
	}

	async function pollUntilDone(id: string) {
		for (let i = 0; i < 300; i++) {
			try {
				const u = await getUpload(id)
				active = u
				if (
					u.status === 'done' ||
					u.status === 'failed' ||
					u.status === 'cancelled'
				) {
					if (u.status === 'failed') {
						error = formatFailure(u.last_error ?? 'Upload failed')
					} else if (u.status === 'done') {
						onDone?.(u)
					}
					return
				}
			} catch {
				// transient poll error
			}
			await new Promise((r) => setTimeout(r, 1000))
		}
	}

	function formatFailure(raw: string): string {
		if (targetKind === 'volume' && isPreCheckUnpackError(raw)) {
			return `${raw} — Nothing was written to ${targetName}.`
		}
		if (targetKind === 'volume' && isPartialUnpackError(raw)) {
			return `${raw} — Files may be partly written in ${targetName}; check the volume before retrying.`
		}
		return raw
	}

	async function startOrResume(e: SubmitEvent) {
		e.preventDefault()
		if (!file || sending || wontFit) return
		error = null
		sending = true
		const ctrl = new AbortController()
		abortCtrl = ctrl

		try {
			const mtime = new Date(file.lastModified).toISOString()
			let u = await createUpload({
				target_kind: targetKind,
				target_id: targetId,
				app_id: targetKind === 'volume' ? appId : undefined,
				file_name: file.name,
				file_size: file.size,
				file_mtime: mtime,
				format: targetKind === 'volume' ? format : undefined,
				folder: targetKind === 'volume' ? folder.trim() : undefined,
				keep: targetKind === 'volume' ? keep : undefined,
				restart:
					targetKind === 'volume' ? hasLiveRelease && restart : undefined,
				schema: targetKind === 'restore' ? schema.trim() : undefined,
				clean: targetKind === 'restore' ? clean : undefined
			})
			active = u
			let curPart = Math.min(partSize, u.part_max_bytes || DEFAULT_PART_BYTES)
			let offset = u.received

			while (offset < file.size) {
				if (ctrl.signal.aborted) break
				const end = Math.min(offset + curPart, file.size)
				const bytes = new Uint8Array(
					await file.slice(offset, end).arrayBuffer()
				)
				const sum = await sha256Hex(bytes)
				const t0 = performance.now()
				try {
					const pr = await putUploadPart(u.id, offset, bytes, sum, ctrl.signal)
					const elapsed = performance.now() - t0
					curPart = nextAdaptivePartSize(curPart, elapsed, false)
					partSize = curPart
					offset = pr.received
					active = { ...u, received: offset }
				} catch (err) {
					if (ctrl.signal.aborted) throw err
					const eObj = err as Error & { status?: number; received?: number }
					if (eObj.status === 409 && typeof eObj.received === 'number') {
						offset = eObj.received
						active = { ...u, received: offset }
						continue
					}
					if (
						eObj.status === 400 ||
						eObj.status === 401 ||
						eObj.status === 403 ||
						eObj.status === 404 ||
						eObj.status === 413 ||
						eObj.status === 507
					) {
						throw err
					}
					const elapsed = performance.now() - t0
					const nextSize = nextAdaptivePartSize(curPart, elapsed, true)
					if (nextSize < curPart) {
						curPart = nextSize
						partSize = curPart
						continue
					}
					throw err
				}
			}

			if (ctrl.signal.aborted) return
			u = await completeUpload(u.id)
			active = u
			await pollUntilDone(u.id)
		} catch (err) {
			if (!ctrl.signal.aborted) {
				const msg = err instanceof Error ? err.message : 'Upload failed'
				error = formatFailure(msg)
			}
		} finally {
			sending = false
			abortCtrl = null
		}
	}

	async function handleCancel() {
		if (!active || isVolumeProcessing) return
		abortCtrl?.abort()
		try {
			await cancelUpload(active.id)
			active = { ...active, status: 'cancelled' }
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to cancel upload'
		}
	}

	function resetDone() {
		active = null
		file = null
		error = null
	}
</script>

<div class="space-y-4">
	{#if diskLoaded}
		<div
			class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground"
		>
			<span>
				Free disk space:
				<strong class="font-mono text-foreground">
					{formatBytes(diskAvail)}
				</strong>
				(5% reserve:
				<span class="font-mono">{formatBytes(reserveBytes)}</span>, usable:
				<span class="font-mono text-foreground">
					{formatBytes(usableBytes)}
				</span>)
			</span>
		</div>
	{/if}

	{#if wontFit && file}
		<div
			role="alert"
			class="flex items-start gap-2 rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
		>
			<AlertTriangle class="mt-0.5 size-4 shrink-0" />
			<span>
				{file.name} ({formatBytes(file.size)}) does not fit in the available
				space ({formatBytes(usableBytes)} after the 5% disk reserve). Free disk space
				before uploading.
			</span>
		</div>
	{/if}

	{#if error}
		<div
			role="alert"
			class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs wrap-anywhere text-err"
		>
			{error}
		</div>
	{/if}

	{#if active && active.status === 'done'}
		<div
			class="space-y-2 rounded-lg border border-ok/25 bg-ok-bg px-4 py-3 text-xs text-foreground"
		>
			<div class="flex items-center gap-2 font-medium text-ok">
				<CheckCircle2 class="size-4 shrink-0" />
				<span>
					{active.file_name} uploaded ({formatBytes(active.file_size)}).
				</span>
			</div>
			{#if targetKind === 'volume' && !hasLiveRelease}
				<p class="text-xs font-medium text-warn">
					Deploy the app to use these files.
				</p>
			{/if}
			{#if active.sha256}
				<div class="space-y-1 pt-1">
					<span class="text-muted-foreground">Server SHA-256</span>
					<CopyValue value={active.sha256} />
				</div>
			{/if}
			<Button type="button" variant="outline" size="sm" onclick={resetDone}>
				Upload another file
			</Button>
		</div>
	{:else if active && (active.status === 'receiving' || active.status === 'processing')}
		<div
			class="space-y-3 rounded-lg border border-border bg-muted/30 p-4 text-xs"
		>
			<div class="flex flex-wrap items-center justify-between gap-2">
				<span class="font-medium text-foreground">{active.file_name}</span>
				<span class="font-mono text-muted-foreground">
					{#if active.status === 'processing'}
						{targetKind === 'volume' ? 'Unpacking…' : 'Restoring…'}
					{:else}
						{formatBytes(active.received)} / {formatBytes(active.file_size)}
						({progressPct}%) · part {formatBytes(partSize)}
					{/if}
				</span>
			</div>
			<div class="h-2 w-full overflow-hidden rounded-full bg-muted">
				<div
					class="h-full bg-accent transition-all"
					style={`width: ${active.status === 'processing' ? 100 : progressPct}%`}
				></div>
			</div>
			<div class="flex flex-wrap items-center justify-between gap-2">
				{#if isVolumeProcessing}
					<span class="text-muted-foreground">
						Unpacking, can't be cancelled
					</span>
					<Button type="button" variant="outline" size="sm" disabled>
						Unpacking, can't be cancelled
					</Button>
				{:else}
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
					<Button
						type="button"
						variant="outline"
						size="sm"
						class="gap-1.5"
						onclick={handleCancel}
					>
						<X class="size-3.5" />
						<span>Cancel</span>
					</Button>
				{/if}
			</div>
		</div>
	{/if}

	{#if !active || active.status !== 'done'}
		<form class="space-y-4" onsubmit={startOrResume}>
			<FormField
				label={targetKind === 'volume' ? 'File or archive' : 'Dump file'}
				forId={`upload-file-${targetId}`}
			>
				<Input
					id={`upload-file-${targetId}`}
					type="file"
					accept={targetKind === 'restore'
						? '.dump,.sql,.sql.gz'
						: '.tar,.tar.gz,.tgz,*/*'}
					onchange={onFileChange}
					disabled={sending || isVolumeProcessing}
				/>
			</FormField>

			{#if targetKind === 'volume'}
				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<FormField label="Format" forId={`upload-fmt-${targetId}`}>
						<select
							id={`upload-fmt-${targetId}`}
							bind:value={format}
							disabled={sending || isVolumeProcessing}
							class="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm text-foreground"
						>
							<option value="tar.gz">.tar.gz archive</option>
							<option value="tar">.tar archive</option>
							<option value="file">Single file</option>
						</select>
					</FormField>
					<FormField
						label="Target folder (optional)"
						forId={`upload-folder-${targetId}`}
					>
						<Input
							id={`upload-folder-${targetId}`}
							bind:value={folder}
							placeholder="Root of volume"
							disabled={sending || isVolumeProcessing}
						/>
					</FormField>
				</div>
				<div class="flex flex-wrap items-center gap-6 text-xs text-foreground">
					<label class="flex items-center gap-2">
						<input
							type="checkbox"
							bind:checked={keep}
							disabled={sending || isVolumeProcessing}
							class="size-4 accent-accent"
						/>
						<span>Keep existing files</span>
					</label>
					{#if hasLiveRelease}
						<label class="flex items-center gap-2">
							<input
								type="checkbox"
								bind:checked={restart}
								disabled={sending || isVolumeProcessing}
								class="size-4 accent-accent"
							/>
							<span>Restart after upload</span>
						</label>
					{:else}
						<span class="font-medium text-warn">
							Deploy the app to use these files.
						</span>
					{/if}
				</div>
			{:else}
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
					<div class="flex items-end pb-2">
						<label class="flex items-center gap-2 text-xs text-foreground">
							<input
								type="checkbox"
								bind:checked={clean}
								disabled={sending}
								class="size-4 accent-accent"
							/>
							<span>Clean existing objects before restore</span>
						</label>
					</div>
				</div>
				<p class="text-xs text-muted-foreground">
					A pre-restore dump is taken and kept on the server before restoring.
				</p>
			{/if}

			<div class="flex items-center gap-3">
				<Button
					type="submit"
					size="sm"
					class="gap-1.5"
					disabled={!file || sending || wontFit || isVolumeProcessing}
				>
					<Upload class="size-3.5" />
					<span>
						{sending
							? 'Uploading…'
							: active?.status === 'receiving'
								? 'Resume upload'
								: targetKind === 'restore'
									? 'Upload and restore'
									: 'Start upload'}
					</span>
				</Button>
			</div>
		</form>
	{/if}
</div>
