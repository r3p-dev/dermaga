<script lang="ts">
	import { onMount, tick } from 'svelte'
	import {
		DATABASE_RECREATE_ESTIMATE,
		applyDatabaseImage,
		checkDatabaseImage,
		databaseAction,
		deleteDatabase,
		getDatabaseOptions,
		updateDatabase
	} from '#lib/api.js'
	import {
		bytes,
		coreLimit,
		coreWords,
		sizeLimit,
		sizeWords
	} from '#lib/app.js'
	import { databaseWorkspace } from '#lib/database.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		CheckDigestResponse,
		UpdateDatabaseRequest
	} from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'
	import SettingSection from '#lib/components/molecules/SettingSection.svelte'

	const workspace = databaseWorkspace()
	let d = $derived(workspace.detail)
	let db = $derived(d.database)

	// What stands in the form is what the server had when the page opened; a refresh must not
	// replace what somebody is typing.
	const was = workspace.detail
	const short = (ref: string) => ref.replace(/^docker\.io\/(library\/)?/, '')
	const image = was.database.is_custom_image
		? short(was.database.image_ref)
		: ''
	let form = $state({
		image,
		memory: sizeWords(was.memory_limit),
		cache: was.cache_memory ? sizeWords(was.cache_memory) : '',
		connections: was.max_connections ? String(was.max_connections) : '',
		processor: coreWords(was.cpu_limit),
		processes: String(was.pids_limit),
		outside: was.local_port !== 0
	})
	let errors = $state<Record<string, string>>({})
	let more = $state(false)
	let saveOpen = $state(false)
	let deleteOpen = $state(false)
	let keepFiles = $state(false)
	let stopOpen = $state(false)
	let newer = $state<CheckDigestResponse | null>(null)
	let newerOpen = $state(false)
	let looking = $state(false)
	let busy = $state(false)
	let error = $state<string | null>(null)

	let newest = $state('')
	onMount(() => {
		getDatabaseOptions()
			.then((o) => (newest = o.versions[0] ?? ''))
			.catch(() => {})
	})
	let version = $derived(
		`PostgreSQL ${db.version}.${
			Number(newest) > Number(db.version)
				? ` Moving to ${newest} needs a copy of your data in a new database.`
				: ''
		}`
	)
	// This page comes from the same server, so its address in the browser is the right one.
	let tunnel = $derived(
		`ssh -N -L 5432:127.0.0.1:${d.local_port} you@${location.hostname}`
	)
	let stopped = $derived(db.desired_state === 'stopped')

	const why = (err: unknown) =>
		err instanceof Error ? err.message : 'no answer from the server'

	function read(): UpdateDatabaseRequest | null {
		const whole = (text: string) =>
			/^[1-9]\d{0,5}$/.test(text.trim()) ? Number(text) : null
		const memory = sizeLimit(form.memory)
		const cache = form.cache.trim() ? sizeLimit(form.cache) : ''
		const connections = form.connections.trim() ? whole(form.connections) : 0
		const processor = coreLimit(form.processor)
		const processes = whole(form.processes)
		const wrong: Record<string, string> = {}
		if (!memory) wrong.memory = 'Write it as 512 MB or 2 GB.'
		if (cache === null) wrong.cache = 'Write it as 256 MB, or leave it empty.'
		if (connections === null)
			wrong.connections = 'Write a number, or leave it empty.'
		if (!processor) wrong.processor = 'Write it as 1 core or 0.5 core.'
		if (!processes) wrong.processes = 'Write a number, such as 256.'
		errors = wrong
		if (Object.keys(wrong).length) return null
		return {
			memory_limit: memory!,
			cache_memory: cache!,
			max_connections: connections!,
			cpu_limit: processor!,
			pids_limit: processes!,
			local_access: form.outside,
			// Only a name that was changed is looked up again.
			image_ref:
				form.image.trim() === image && was.database.is_custom_image
					? was.database.image_ref
					: form.image.trim()
		}
	}

	async function ask(e: SubmitEvent) {
		e.preventDefault()
		error = null
		if (!read()) {
			if (errors.processor || errors.processes) more = true
			// Not later: a timer could take the focus out of the field somebody clicked meanwhile.
			await tick()
			document
				.querySelector<HTMLElement>('#database-settings [aria-invalid=true]')
				?.focus()
			return
		}
		saveOpen = true
	}

	async function save() {
		const next = read()
		if (!next) {
			saveOpen = false
			return
		}
		busy = true
		error = null
		try {
			const res = await updateDatabase(db.id, next)
			if (!res.ok) {
				error = Object.values(res.fields ?? {})[0] ?? res.error
				return
			}
			saveOpen = false
			pushToast(
				stopped
					? 'Saved'
					: `Saved. ${db.name} starts again with the new settings`,
				'ok'
			)
			await workspace.refresh()
		} catch (err) {
			error = why(err)
		} finally {
			busy = false
		}
	}

	async function run(work: () => Promise<unknown>, done: string) {
		busy = true
		error = null
		try {
			await work()
			pushToast(done, 'ok')
			await workspace.refresh()
			return true
		} catch (err) {
			error = why(err)
			return false
		} finally {
			busy = false
		}
	}

	async function look() {
		looking = true
		try {
			newer = await checkDatabaseImage(db.id)
			error = null
			if (newer.has_update) newerOpen = true
			else pushToast(`${short(db.image_ref)} is up to date`, 'ok')
		} catch (err) {
			pushToast(`Could not check: ${why(err)}`, 'err')
		} finally {
			looking = false
		}
	}

	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text)
			pushToast('Command copied', 'ok')
		} catch {
			pushToast('Not copied: the browser refused', 'err')
		}
	}

	const invalid = (key: string) => (errors[key] ? 'true' : undefined)
	const plain = {
		autocomplete: 'off',
		autocapitalize: 'off',
		spellcheck: false
	} as const
	let builds = $derived(
		[newer?.current_digest, newer?.latest_digest]
			.map((x) => (x ?? '').replace('sha256:', '').slice(0, 12))
			.join(' to ')
	)
	let users = $derived(d.linked_apps.map((a) => a.name).join(', '))
</script>

<form id="database-settings" onsubmit={ask} novalidate>
	<SettingSection title="Version" text={version}>
		<FormField
			label="Image"
			forId="database-image"
			hint="A PostgreSQL with extras for maps, for example. Leave empty for the normal one."
		>
			<Input
				id="database-image"
				bind:value={form.image}
				class="font-mono text-xs"
				{...plain}
			/>
		</FormField>
	</SettingSection>
	<SettingSection title="How much it may use">
		<div class="grid grid-cols-1 gap-5 sm:grid-cols-3">
			<FormField label="Memory" forId="database-memory" error={errors.memory}>
				<Input
					id="database-memory"
					bind:value={form.memory}
					aria-invalid={invalid('memory')}
					{...plain}
				/>
			</FormField>
			<FormField
				label="Memory for caching"
				forId="database-cache"
				error={errors.cache}
			>
				<Input
					id="database-cache"
					bind:value={form.cache}
					placeholder="128 MB"
					aria-invalid={invalid('cache')}
					{...plain}
				/>
			</FormField>
			<FormField
				label="Connections at once"
				forId="database-connections"
				error={errors.connections}
			>
				<Input
					id="database-connections"
					bind:value={form.connections}
					placeholder="100"
					inputmode="numeric"
					aria-invalid={invalid('connections')}
					{...plain}
				/>
			</FormField>
		</div>
	</SettingSection>
	<SettingSection
		title="Reach it from outside"
		text="Never open to the internet."
	>
		<div class="flex items-center gap-3">
			<span class="flex-1 text-fg2">
				{form.outside ? 'On.' : 'Off.'} Turn this on to look inside with a desktop
				program, through SSH.
			</span>
			<Switch bind:checked={form.outside} aria-label="Reach it from outside" />
		</div>
		{#if d.local_port !== 0}
			<div>
				<p class="text-fg2">
					Run this on your own computer and keep it open. Then connect your
					program to <span class="font-mono text-xs">localhost</span>, port
					<span class="font-mono text-xs">5432</span>, with the user and
					password of the Overview page.
				</p>
				<div
					class="mt-2.5 flex items-center gap-2 rounded-[12px] bg-secondary py-1.5 pr-1.5 pl-4"
				>
					<code class="min-w-0 flex-1 font-mono text-xs wrap-anywhere">
						{tunnel}
					</code>
					<Button
						variant="ghost"
						size="icon"
						aria-label="Copy the command"
						onclick={() => copy(tunnel)}
					>
						<Icon name="copy" class="size-5" />
					</Button>
				</div>
				<p class="mt-1.5 text-sm text-muted-foreground">
					Write your own user name of the server in place of “you”.
				</p>
			</div>
		{/if}
	</SettingSection>
	<SettingSection title="Delete this database">
		<div class="flex flex-wrap items-center gap-3">
			<span class="min-w-0 flex-1 basis-60 text-fg2">
				{users
					? `First disconnect ${users}. Then you can delete it here.`
					: 'Removes the database and all its data.'}
			</span>
			<Button
				variant="destructive"
				size="sm"
				disabled={users !== ''}
				onclick={() => {
					error = null
					keepFiles = false
					deleteOpen = true
				}}
			>
				Delete database
			</Button>
		</div>
	</SettingSection>

	<div class="mt-6.5"><Button type="submit">Save changes</Button></div>

	<MoreOptions bind:open={more}>
		<div class="grid grid-cols-1 gap-5 sm:grid-cols-3">
			<FormField
				label="Processor"
				forId="database-processor"
				error={errors.processor}
			>
				<Input
					id="database-processor"
					bind:value={form.processor}
					aria-invalid={invalid('processor')}
					{...plain}
				/>
			</FormField>
			<FormField
				label="Processes at once"
				forId="database-processes"
				error={errors.processes}
			>
				<Input
					id="database-processes"
					bind:value={form.processes}
					inputmode="numeric"
					aria-invalid={invalid('processes')}
					{...plain}
				/>
			</FormField>
		</div>
		<ul>
			<SettingRow
				title="A newer build of the same version"
				text={`Small fixes for ${short(db.image_ref)}. Your data stays.`}
			>
				<Button
					variant="secondary"
					size="sm"
					onclick={look}
					disabled={looking || db.operation !== ''}
				>
					{looking ? 'Looking…' : 'Look for a newer one'}
				</Button>
			</SettingRow>
			{#if !stopped}
				<SettingRow
					title={`Stop ${db.name}`}
					text="It stays off, also when the server starts again, until you start it. The data stays."
				>
					<Button
						variant="secondary"
						size="sm"
						disabled={db.operation !== ''}
						onclick={() => {
							error = null
							stopOpen = true
						}}
					>
						Stop
					</Button>
				</SettingRow>
			{/if}
		</ul>
	</MoreOptions>
</form>

<ConfirmDialog
	bind:open={saveOpen}
	title={stopped ? 'Save the settings?' : `Save and restart ${db.name}?`}
	description={stopped
		? `${db.name} uses them when you start it.`
		: `Apps that use it lose the connection for ${DATABASE_RECREATE_ESTIMATE}.`}
	confirmLabel={stopped ? 'Save' : 'Save and restart'}
	loading={busy}
	{error}
	onConfirm={save}
/>
<ConfirmDialog
	bind:open={stopOpen}
	title={`Stop ${db.name}?`}
	description={users
		? `These apps lose their data until you start it again: ${users}.`
		: 'No app uses it now. You can start it again at any time.'}
	confirmLabel="Stop"
	destructive
	loading={busy}
	{error}
	onConfirm={async () => {
		if (
			await run(() => databaseAction(db.id, 'stop'), `${db.name} is stopping`)
		)
			stopOpen = false
	}}
/>
<ConfirmDialog
	bind:open={newerOpen}
	title="A newer build is ready"
	description={`Apps that use ${db.name} lose the connection for ${DATABASE_RECREATE_ESTIMATE}. If the new one does not start, the old one comes back.`}
	confirmLabel="Use it"
	cancelLabel="Later"
	loading={busy}
	{error}
	onConfirm={async () => {
		if (
			newer &&
			(await run(
				() => applyDatabaseImage(db.id, newer!.latest_digest),
				`${db.name} is getting the newer build`
			))
		)
			newerOpen = false
	}}
>
	<p class="text-sm text-muted-foreground">
		From build <span class="font-mono text-xs">{builds}</span>
	</p>
</ConfirmDialog>
<ConfirmDialog
	bind:open={deleteOpen}
	title={`Delete ${db.name}?`}
	description={keepFiles
		? `This deletes the database. Its files, ${bytes(d.size_bytes)}, stay on this server as ${d.volume_name}.`
		: `This deletes the database and all its data, ${bytes(d.size_bytes)}. Download a copy first if you might need it. You cannot undo this.`}
	confirmLabel="Delete database"
	confirmText={db.name}
	destructive
	loading={busy}
	{error}
	onConfirm={async () => {
		if (
			await run(
				() =>
					deleteDatabase(db.id, {
						confirm_name: db.name,
						delete_volume: !keepFiles
					}),
				`${db.name} is being deleted`
			)
		)
			deleteOpen = false
	}}
>
	<CheckLine
		bind:checked={keepFiles}
		id="database-keep-files"
		title="Keep the files on this server"
		text="They use space until you delete them in the server's storage."
	/>
</ConfirmDialog>
