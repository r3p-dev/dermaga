<script lang="ts">
	import { onDestroy, onMount } from 'svelte'
	import { cancelUpload, getActiveUpload } from '#lib/api.js'
	import { bytes } from '#lib/app.js'
	import { sendFile, waitForUpload } from '#lib/upload.js'
	import type { UploadInfo } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import TechnicalDetails from '#lib/components/molecules/TechnicalDetails.svelte'

	// Sends a dump and restores it (DB-10). Files of an app use AddFilesDialog.
	let {
		targetId,
		room,
		tables,
		disabled = false,
		onDone
	}: {
		targetId: string
		/** What may still be written on the server, in bytes. */
		room: number
		/** The tables in the database now, null when it does not answer. */
		tables: number | null
		disabled?: boolean
		onDone: () => void
	} = $props()

	let picker = $state<HTMLInputElement | null>(null)
	let file = $state<File | null>(null)
	let replace = $state(true)
	let schema = $state('')
	let active = $state<UploadInfo | null>(null)
	let sending = $state(false)
	let error = $state<string | null>(null)
	let over = $state(false)
	let abort: AbortController | null = null

	const KINDS = /\.(?:dump|sql|sql\.gz)$/i
	let isDump = $derived(/\.dump$/i.test(file?.name ?? ''))
	let tooBig = $derived(
		file !== null && room > 0 && file.size > room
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
				? 'working'
				: sending
					? 'sending'
					: active?.status === 'receiving'
						? 'paused'
						: file
							? 'chosen'
							: 'idle'
	)

	// An upload that stopped halfway, also in another browser, goes on from where it was.
	onMount(() => {
		getActiveUpload('restore', targetId)
			.then(({ upload }) => {
				if (!upload || file) return
				active = upload
				if (upload.status === 'processing') finish(upload.id)
			})
			.catch(() => {})
	})
	// The browser sends the file, so leaving the page is a pause.
	onDestroy(() => abort?.abort())

	function choose(picked: File | null | undefined) {
		if (!picked) return
		error = null
		if (!KINDS.test(picked.name)) {
			error = 'Choose a file that ends in .dump, .sql or .sql.gz.'
			return
		}
		if (
			view === 'paused' &&
			active &&
			(picked.name !== active.file_name ||
				picked.size !== active.file_size ||
				picked.lastModified !== Date.parse(active.file_mtime))
		) {
			error = `This is not the same file as ${active.file_name} before. Choose that one, or cancel first.`
			return
		}
		const goOn = view === 'paused'
		file = picked
		if (goOn) send()
	}

	async function finish(id: string) {
		const u = await waitForUpload(id, (now) => (active = now))
		if (u?.status === 'failed') {
			error = `${(u.last_error || 'It did not work').replace(/\.$/, '')}. Nothing was changed.`
			active = null
		} else if (u?.status === 'cancelled') active = file = null
		onDone()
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
					target_kind: 'restore',
					target_id: targetId,
					schema: isDump ? schema.trim() : '',
					clean: isDump && replace
				},
				abort.signal,
				(now) => (active = now)
			)
			if (!u) return
			active = u
			sending = false
			await finish(u.id)
		} catch (err) {
			error = err instanceof Error ? err.message : 'The file was not sent.'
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
			if (view === 'paused') active = file = null
		} catch (err) {
			error = err instanceof Error ? err.message : 'It was not cancelled.'
		}
	}
</script>

<div class="max-w-205">
	<input
		bind:this={picker}
		type="file"
		class="sr-only"
		tabindex="-1"
		aria-label="File to bring in"
		accept=".dump,.sql,.sql.gz,.gz"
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
				'mt-3.5 rounded-xl border-2 border-dashed p-7.5 text-center',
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
				if (!disabled) choose(e.dataTransfer?.files[0])
			}}
		>
			<Icon
				name="add-files"
				class="mb-1.75 inline-block size-8.5 text-accent-text"
			/>
			<b class="block font-semibold">Drop your file here</b>
			<p class="mt-0.5 mb-4 text-sm text-muted-foreground">
				.dump, .sql or .sql.gz{room > 0 ? `, up to ${bytes(room)}` : ''}
			</p>
			<Button size="sm" onclick={() => picker?.click()} {disabled}>
				Choose file
			</Button>
		</div>
		{#if disabled}
			<p class="mt-2 text-sm text-muted-foreground">
				Start the database first.
			</p>
		{/if}
	{:else if view === 'chosen' && file}
		<form
			class="mt-3.5"
			onsubmit={(e) => {
				e.preventDefault()
				send()
			}}
		>
			<div class="flex items-center gap-3">
				<Icon name="file" class="size-6.5" />
				<div class="min-w-0 flex-1">
					<b class="font-semibold wrap-anywhere">{file.name}</b>
					<p class="text-sm text-muted-foreground">{bytes(file.size)}</p>
				</div>
				<Button variant="link" size="sm" onclick={() => picker?.click()}>
					Change
				</Button>
			</div>
			<div class="mt-3 grid gap-4.5 pt-2.75 pb-2.5">
				<CheckLine
					checked
					disabled
					id="bring-copy"
					title="Make a copy of the current data first"
					text="So you can go back. dermaga always does this."
				/>
				{#if isDump}
					<CheckLine
						bind:checked={replace}
						id="bring-replace"
						title="Replace what is already there"
						text="Tables with the same name are replaced."
					/>
				{/if}
			</div>
			{#if isDump}
				<MoreOptions class="mt-3">
					<FormField
						label="Only this part of the file"
						forId="bring-schema"
						hint="Name of a schema. Leave empty for everything."
					>
						<Input
							id="bring-schema"
							bind:value={schema}
							class="font-mono text-xs"
							autocomplete="off"
							autocapitalize="off"
							spellcheck={false}
						/>
					</FormField>
				</MoreOptions>
			{:else}
				<p class="mt-2 text-sm text-muted-foreground">
					An .sql file does what is written in it. When it makes a table that is
					there already, nothing is changed.
				</p>
			{/if}
			<Notice
				tone="warn"
				title="This changes the data your apps use."
				text="Pages that need it may fail until it is done."
				class="mt-5"
			/>
			{#if tooBig || error}
				<p
					role="alert"
					class="mt-3 rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
				>
					{tooBig ?? error}
				</p>
			{/if}
			<Button type="submit" class="mt-5" disabled={Boolean(tooBig) || disabled}>
				Bring data in
			</Button>
		</form>
	{:else if view === 'done' && active}
		<Notice
			tone="ok"
			icon="check"
			title="Done."
			text={`${
				tables === null
					? ''
					: `The database has ${tables} ${tables === 1 ? 'table' : 'tables'} now. `
			}A copy of the old data is in the list below.`}
			class="mt-5"
		>
			<Button variant="plain" size="sm" onclick={() => (active = file = null)}>
				Another file
			</Button>
		</Notice>
		{#if active.sha256}
			<TechnicalDetails items={[['SHA-256 on the server', active.sha256]]} />
		{/if}
	{:else}
		<div class="mt-3.5 rounded-[16px] bg-secondary px-5.5 py-5">
			<div class="flex items-center gap-3">
				<b class="min-w-0 flex-1 font-semibold wrap-anywhere">
					{view === 'paused'
						? 'Paused'
						: `${view === 'sending' ? 'Sending' : 'Bringing in'} ${active?.file_name ?? file?.name}`}
				</b>
				<b class="font-semibold">
					{view === 'working' ? 'Working…' : `${percent}%`}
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
					style:width={`${percent}%`}
				></div>
			</div>
			<div class="flex flex-wrap items-center gap-3">
				<p class="min-w-0 flex-1 basis-40 text-sm text-muted-foreground">
					{#if view === 'paused' && !file}
						What was sent of {active?.file_name} is safe. Choose the file again to
						go on.
					{:else if view === 'paused'}
						What was sent is safe. It goes on from here, also after your
						connection drops.
					{:else if view === 'sending'}
						Keep this page open until the file is sent.
					{:else}
						You can leave this page. It goes on.
					{/if}
				</p>
				{#if view === 'sending'}
					<Button variant="plain" size="sm" onclick={() => abort?.abort()}>
						Pause
					</Button>
				{:else if view === 'working'}
					<Button variant="plain" size="sm" onclick={cancel}>Cancel</Button>
				{:else}
					<div class="flex items-center gap-3">
						<Button variant="link" size="sm" onclick={cancel}>Cancel</Button>
						<Button size="sm" onclick={() => (file ? send() : picker?.click())}>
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
			class="mt-3 rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
		>
			{error}
		</p>
	{/if}
</div>
