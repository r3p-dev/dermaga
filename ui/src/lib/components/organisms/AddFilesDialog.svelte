<script lang="ts">
	import { untrack } from 'svelte'
	import { cancelUpload, getActiveUpload } from '#lib/api.js'
	import { bytes } from '#lib/app.js'
	import {
		isPartialUnpackError,
		isPreCheckUnpackError,
		sendFile,
		waitForUpload
	} from '#lib/upload.js'
	import type {
		AppDetailResponse,
		AppVolumeInfo,
		UploadInfo
	} from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import TechnicalDetails from '#lib/components/molecules/TechnicalDetails.svelte'

	let {
		open = $bindable(false),
		busy = $bindable(false),
		app,
		folder,
		disk,
		onDone
	}: {
		open: boolean
		busy?: boolean
		app: AppDetailResponse
		folder: AppVolumeInfo
		disk: { total_bytes: number; avail_bytes: number } | null
		onDone: () => void
	} = $props()

	let picker = $state<HTMLInputElement | null>(null)
	let file = $state<File | null>(null)
	let into = $state('/')
	let exists = $state<'replace' | 'keep'>('replace')
	let unpack = $state(true)
	let restart = $state(true)
	let active = $state<UploadInfo | null>(null)
	let sending = $state(false)
	let error = $state<string | null>(null)
	let over = $state(false)
	let abort: AbortController | null = null

	let archive = $derived(
		/\.(tar\.gz|tgz)$/i.test(file?.name ?? '')
			? 'tar.gz'
			: /\.tar$/i.test(file?.name ?? '')
				? 'tar'
				: null
	)
	let live = $derived(Boolean(app.active_release_id))
	// The server keeps 5 % of the disk free for itself.
	let room = $derived(
		disk ? Math.max(0, disk.avail_bytes - disk.total_bytes * 0.05) : null
	)
	let tooBig = $derived(
		file !== null && room !== null && file.size > room
			? `${file.name} is ${bytes(file.size)}, but only ${bytes(room)} can be used. Free some space on the server first.`
			: null
	)
	let percent = $derived(
		active && active.file_size > 0
			? Math.min(100, Math.round((100 * active.received) / active.file_size))
			: 0
	)
	let view = $derived(
		active?.status === 'done'
			? 'done'
			: active?.status === 'processing'
				? 'unpacking'
				: sending
					? 'sending'
					: active?.status === 'receiving'
						? 'paused'
						: file
							? 'chosen'
							: 'idle'
	)

	$effect(() => {
		busy = view === 'sending' || view === 'unpacking'
	})
	function reset() {
		// Closing the dialog does not stop an upload, and its end must not clear the answer.
		if (sending || active?.status === 'processing') return
		file = active = null
		error = null
		into = '/'
		exists = 'replace'
		unpack = restart = true
		// An upload that stopped halfway, also in another browser, goes on from where it was.
		getActiveUpload('volume', folder.volume_id)
			.then(({ upload }) => {
				if (!upload || file) return
				active = upload
				if (upload.status === 'processing') finish(upload.id)
			})
			.catch(() => {})
	}
	// Only when it opens: the page behind it refreshes, and that must not clear what was typed.
	$effect(() => {
		if (open) untrack(reset)
	})

	function choose(picked: File | null | undefined) {
		if (!picked) return
		error = null
		if (view === 'paused') {
			if (
				active &&
				(picked.name !== active.file_name || picked.size !== active.file_size)
			) {
				error = `Choose ${active.file_name} again to go on, or cancel this upload first.`
				return
			}
			file = picked
			send()
			return
		}
		file = picked
	}

	function explain(raw: string): string {
		if (isPreCheckUnpackError(raw))
			return `${raw}. Nothing was changed in ${folder.volume_name}.`
		if (isPartialUnpackError(raw))
			return `${raw}. Some files may already be in ${folder.volume_name}. Check the folder before you try again.`
		return raw
	}

	async function finish(id: string) {
		const u = await waitForUpload(id, (now) => (active = now))
		if (u?.status === 'failed') {
			error = explain(u.last_error || 'The upload failed.')
			active = null
		} else if (u?.status === 'done') onDone()
	}

	async function send() {
		if (!file || sending || tooBig) return
		error = null
		sending = true
		abort = new AbortController()
		try {
			const u = await sendFile(
				file,
				{
					target_kind: 'volume',
					target_id: folder.volume_id,
					app_id: app.id,
					format: archive && unpack ? archive : 'file',
					folder: into.trim().replace(/^\/+/, ''),
					keep: exists === 'keep',
					restart: live && restart
				},
				abort.signal,
				(now) => (active = now)
			)
			if (!u) return
			active = u
			await finish(u.id)
		} catch (err) {
			error = explain(err instanceof Error ? err.message : 'The upload failed.')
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
			active = file = null
		} catch (err) {
			error = err instanceof Error ? err.message : 'It was not cancelled.'
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>Add files to {folder.volume_name}</Dialog.Title>
			<Dialog.Description class="sr-only">
				They go into {folder.mount_path} of {app.name}.
			</Dialog.Description>
		</Dialog.Header>

		<input
			bind:this={picker}
			type="file"
			class="sr-only"
			tabindex="-1"
			aria-label="File to add"
			onchange={(e) => {
				choose(e.currentTarget.files?.[0])
				e.currentTarget.value = ''
			}}
		/>

		{#if view === 'idle'}
			<!-- Dropping is an extra way; the button does the same with a keyboard. -->
			<div
				role="presentation"
				class={[
					'mt-0.5 rounded-xl border-2 border-dashed p-7.5 text-center',
					over ? 'border-primary bg-accent-soft' : 'border-muted-foreground'
				]}
				ondragover={(e) => {
					e.preventDefault()
					over = true
				}}
				ondragleave={() => (over = false)}
				ondrop={(e) => {
					e.preventDefault()
					over = false
					choose(e.dataTransfer?.files[0])
				}}
			>
				<Icon name="add-files" class="inline-block size-8.5 text-accent-text" />
				<b class="block font-semibold">Drop files here</b>
				<p class="mt-0.5 mb-4 text-sm text-muted-foreground">
					One file, or a .tar archive that dermaga unpacks.
					{disk ? `${bytes(disk.avail_bytes)} free.` : ''}
				</p>
				<Button size="sm" onclick={() => picker?.click()}>Choose file</Button>
			</div>
		{:else if view === 'chosen' && file}
			<form
				class="mt-0.5"
				onsubmit={(e) => {
					e.preventDefault()
					send()
				}}
			>
				<div class="flex items-center gap-3">
					<Icon name="file" class="size-6" />
					<div class="min-w-0 flex-1">
						<b class="font-semibold wrap-anywhere">{file.name}</b>
						<p class="text-sm text-muted-foreground">{bytes(file.size)}</p>
					</div>
					<Button variant="link" size="sm" onclick={() => picker?.click()}>
						Change
					</Button>
				</div>
				<FormField label="Put it in folder" forId="files-folder" class="mt-4.5">
					<Input
						id="files-folder"
						bind:value={into}
						class="font-mono text-xs"
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
					/>
				</FormField>
				<fieldset>
					<legend class="mt-4.5 mb-1 font-semibold">
						If a file with this name exists
					</legend>
					{#each [['replace', 'Replace it'], ['keep', 'Keep the old file']] as const as [value, text] (value)}
						<label class="flex min-h-11 items-start gap-3 py-2.25">
							<input
								type="radio"
								name="exists"
								{value}
								bind:group={exists}
								class="mt-0.5 size-5 shrink-0 accent-primary"
							/>
							<b class="font-semibold">{text}</b>
						</label>
					{/each}
				</fieldset>
				{#if tooBig || error}
					<p
						role="alert"
						class="mt-3 rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
					>
						{tooBig ?? error}
					</p>
				{/if}
				<Button type="submit" class="mt-3.5" disabled={Boolean(tooBig)}>
					Start upload
				</Button>
				{#if archive || live}
					<MoreOptions>
						{#if archive}
							<CheckLine
								bind:checked={unpack}
								id="files-unpack"
								title="Unpack the archive"
								text="Turn off to keep it as one file."
							/>
						{/if}
						{#if live}
							<CheckLine
								bind:checked={restart}
								id="files-restart"
								title={`Restart ${app.name} afterwards`}
								text="It is away for a few seconds. Turn off if it finds new files by itself."
							/>
						{/if}
					</MoreOptions>
				{/if}
			</form>
		{:else if view === 'done' && active}
			<Notice
				tone="ok"
				icon="check"
				title="Upload finished."
				text={`${active.file_name} is in ${folder.volume_name}.${live ? '' : ` Put ${app.name} online to use it.`}`}
				class="mt-1.5"
			>
				<Button
					variant="plain"
					size="sm"
					onclick={() => (active = file = null)}
				>
					Add more
				</Button>
			</Notice>
			{#if active.sha256}
				<TechnicalDetails items={[['SHA-256 on the server', active.sha256]]} />
			{/if}
		{:else if active || sending}
			<div class="mt-0.5 rounded-[16px] bg-secondary px-5.5 py-5">
				<div class="flex items-center gap-3">
					<b class="min-w-0 flex-1 font-semibold wrap-anywhere">
						{view === 'paused'
							? 'Paused'
							: view === 'unpacking'
								? 'Almost ready'
								: file?.name}
					</b>
					<b class="font-semibold">
						{view === 'unpacking' ? 'Unpacking…' : `${percent}%`}
					</b>
				</div>
				<div
					role="progressbar"
					aria-label="Upload"
					aria-valuemin={0}
					aria-valuemax={100}
					aria-valuenow={percent}
					class="my-3 h-2.5 overflow-hidden rounded-full bg-muted-bg"
				>
					<div
						class="h-full rounded-full bg-primary"
						style={`width:${percent}%`}
					></div>
				</div>
				<div class="flex flex-wrap items-center gap-3">
					<p class="min-w-0 flex-1 basis-40 text-sm text-muted-foreground">
						{#if view === 'paused' && !file}
							What was sent of {active?.file_name} is safe. Choose the file again
							to go on.
						{:else if view === 'paused'}
							What was sent is safe. It goes on from here, also after your
							connection drops.
						{:else if view === 'unpacking'}
							This part cannot be stopped.{live
								? ''
								: ` Put ${app.name} online to use the files.`}
						{:else}
							Your app keeps working meanwhile.
						{/if}
					</p>
					{#if view === 'sending'}
						<Button variant="plain" size="sm" onclick={() => abort?.abort()}>
							Pause
						</Button>
					{:else if view === 'paused'}
						<div class="flex items-center gap-3">
							<Button variant="link" size="sm" onclick={cancel}>Cancel</Button>
							<Button
								size="sm"
								onclick={() => (file ? send() : picker?.click())}
							>
								Continue
							</Button>
						</div>
					{/if}
				</div>
			</div>
		{/if}
		{#if error && view !== 'chosen'}
			<p
				role="alert"
				class="rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
			>
				{error}
			</p>
		{/if}

		<Dialog.Footer>
			<Button variant="secondary" onclick={() => (open = false)}>Close</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
