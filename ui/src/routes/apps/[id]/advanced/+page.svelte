<script lang="ts">
	import { tick } from 'svelte'
	import { goto } from '$app/navigation'
	import {
		ApiError,
		redeploy,
		updateAppNetwork,
		updateAppSettings
	} from '#lib/api.js'
	import {
		appWorkspace,
		coreLimit,
		coreWords,
		secondsOf,
		settingsOf,
		sizeLimit,
		sizeWords
	} from '#lib/app.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { UpdateAppSettingsRequest } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import { Textarea } from '#lib/components/ui/textarea/index.js'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import ChoiceCards from '#lib/components/molecules/ChoiceCards.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import Segmented from '#lib/components/molecules/Segmented.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'
	import SettingSection from '#lib/components/molecules/SettingSection.svelte'
	import NewerImage from '#lib/components/organisms/NewerImage.svelte'

	const workspace = appWorkspace()
	let app = $derived(workspace.app)
	// What stands in the form is what the server had when the page opened; a refresh must not
	// replace what somebody is typing.
	const was = workspace.app
	const image = was.source_type === 'image'
	const wasPrivate = was.internal_only
	const seconds = (n: number) => `${n} s`

	let form = $state({
		imageRef: (was.image_ref ?? '').replace(/^docker\.io\/(library\/)?/, ''),
		branch: was.branch,
		file: was.containerfile_path,
		folder: was.build_context === '.' ? '/' : was.build_context,
		port: String(was.port),
		prepare: was.release_command ?? '',
		start: was.command ?? '',
		test: was.health_type as 'http' | 'cmd' | 'none',
		page: was.health_path,
		testCommand: was.health_cmd,
		wait: seconds(was.health_interval_sec || 1),
		giveUp: seconds(was.health_try_timeout_sec || 5),
		tries: String(
			Math.max(
				1,
				Math.floor(was.health_timeout_sec / (was.health_interval_sec || 1))
			)
		),
		inARow: String(was.health_consecutive),
		memory: sizeWords(was.memory_limit),
		processor: coreWords(was.cpu_limit),
		processes: String(was.pids_limit),
		readOnly: was.read_only_root,
		rights: was.add_capabilities ?? [],
		noRights: !was.add_capabilities?.length,
		watch: was.watch_paths ?? '',
		who: (wasPrivate ? 'project' : 'everyone') as 'project' | 'everyone',
		address: ''
	})
	let onlySave = $state(false)
	let errors = $state<Record<string, string>>({})
	let open = $state(false)
	let busy = $state(false)
	let error = $state<string | null>(null)

	let networkChanges = $derived((form.who === 'project') !== wasPrivate)
	let closing = $derived(networkChanges && form.who === 'project')
	// A stopped app and one without a version keep the settings for later.
	let live = $derived(
		Boolean(app.active_release_id) && app.desired_state !== 'stopped'
	)
	let update = $derived(live && !onlySave)
	// Without a second copy next to the old one, the app is away for a moment.
	let away = $derived(app.internal_only || app.volume_count > 0)

	const RIGHTS = [
		['CHOWN', 'Change who owns a file'],
		['SETUID', 'Work as another user'],
		['SETGID', 'Work as another group'],
		['DAC_OVERRIDE', 'Open files of other users'],
		['FOWNER', 'Change rights on files of other users'],
		['FSETID', 'Keep special marks on files'],
		['KILL', 'Stop programs of other users'],
		['NET_BIND_SERVICE', 'Listen on a port below 1024'],
		['NET_RAW', 'Send raw network messages, such as ping'],
		['AUDIT_WRITE', 'Write to the security log'],
		['MKNOD', 'Make device files'],
		['SETFCAP', 'Give rights to files'],
		['SETPCAP', 'Change its own rights'],
		['SYS_CHROOT', 'Work in another root folder']
	] as const

	const whole = (text: string, max: number) =>
		/^[1-9]\d*$/.test(text.trim()) && Number(text) <= max ? Number(text) : null

	function read(): UpdateAppSettingsRequest | null {
		const [port, tries, inARow, processes] = [
			whole(form.port, 65535),
			whole(form.tries, 1000),
			whole(form.inARow, 100),
			whole(form.processes, 100_000)
		]
		const [wait, giveUp] = [secondsOf(form.wait), secondsOf(form.giveUp)]
		const memory = sizeLimit(form.memory)
		const cores = coreLimit(form.processor)
		const wrong: Record<string, string> = {}
		if (!port) wrong.port = 'Write a number from 1 to 65535.'
		if (!wait || wait > 300) wrong.wait = 'Write 1 to 300 seconds.'
		if (!giveUp || giveUp > 300) wrong.giveUp = 'Write 1 to 300 seconds.'
		if (!tries) wrong.tries = 'Write a number, such as 10.'
		if (!inARow || (tries && inARow > tries))
			wrong.inARow = 'Write a number that is not above the tries.'
		if (!memory) wrong.memory = 'Write it as 512 MB or 2 GB.'
		if (!cores) wrong.processor = 'Write it as 1 core or 0.5 core.'
		if (!processes) wrong.processes = 'Write a number, such as 256.'
		if (image && !form.imageRef.trim())
			wrong.imageRef = 'Write the name of the image.'
		if (!image && !form.branch.trim()) wrong.branch = 'Write the branch.'
		if (!image && !form.file.trim())
			wrong.file = 'Write the name of the build file.'
		if (form.test === 'cmd' && !form.testCommand.trim())
			wrong.testCommand = 'Write the command first.'
		if (networkChanges && !closing && !form.address.trim())
			wrong.address = 'Write the address first.'
		errors = wrong
		if (Object.keys(wrong).length) return null
		const folder = form.folder.trim().replace(/^\/+|\/+$/g, '')
		// Only a name that was changed is looked up again; the same name keeps its exact build.
		const newImage =
			form.imageRef.trim() !==
			(was.image_ref ?? '').replace(/^docker\.io\/(library\/)?/, '')
		return {
			...settingsOf(app),
			auto_deploy: app.auto_deploy,
			...(image && newImage && { image_ref: form.imageRef.trim() }),
			...(!image && {
				branch: form.branch.trim(),
				containerfile_path: form.file.trim(),
				build_context: folder || '.',
				watch_paths: form.watch
			}),
			port: port!,
			health_type: form.test,
			health_path: form.page.trim() || '/',
			health_cmd: form.testCommand.trim(),
			health_interval_sec: wait!,
			health_try_timeout_sec: giveUp!,
			health_timeout_sec: wait! * tries!,
			health_consecutive: inARow!,
			memory_limit: memory!,
			cpu_limit: cores!,
			pids_limit: processes!,
			read_only_root: form.readOnly,
			add_capabilities: form.noRights ? [] : form.rights,
			command: form.start.trim(),
			release_command: form.prepare.trim()
		}
	}

	let more = $state(false)
	const HIDDEN = $derived(
		wasPrivate
			? [
					'branch',
					'wait',
					'giveUp',
					'tries',
					'inARow',
					'testCommand',
					'processor',
					'processes'
				]
			: ['branch', 'inARow', 'address']
	)

	async function ask(e: SubmitEvent) {
		e.preventDefault()
		error = null
		if (!read()) {
			if (Object.keys(errors).some((k) => HIDDEN.includes(k))) more = true
			// The first field with a message, after it is on the page.
			// Not later: a timer could take the focus out of the field somebody clicked meanwhile.
			await tick()
			document
				.querySelector<HTMLElement>('#how-it-runs [aria-invalid=true]')
				?.focus()
			return
		}
		if (update || networkChanges) open = true
		else save()
	}

	async function save() {
		const next = read()
		if (!next) {
			open = false
			return
		}
		busy = true
		error = null
		let saved = false
		try {
			await updateAppSettings(app.id, next)
			saved = true
			if (networkChanges)
				await updateAppNetwork(
					app.id,
					closing
						? { internal_only: true, confirm_name: app.name }
						: {
								internal_only: false,
								domains: [{ domain: form.address.trim(), role: 'primary' }]
							}
				)
			if (update) {
				const res = await redeploy(app.id)
				if (!res.ok || !res.data) {
					error = `Saved, but no new version was started: ${res.error ?? 'no answer from the server'}`
					return
				}
				await goto(`/deployments/${encodeURIComponent(res.data.id)}`)
				return
			}
			open = false
			pushToast(
				app.active_release_id
					? 'Saved. It is used from the next version.'
					: 'Saved',
				'ok'
			)
			await workspace.refresh()
		} catch (err) {
			const why =
				Object.values((err as ApiError).fields ?? {})[0] ??
				(err instanceof Error ? err.message : 'no answer from the server')
			error = saved
				? `The settings are saved, but the rest is not: ${why}`
				: why
		} finally {
			busy = false
		}
	}

	const invalid = (key: string) => (errors[key] ? 'true' : undefined)
	const code = {
		class: 'font-mono text-xs',
		autocomplete: 'off',
		autocapitalize: 'off',
		spellcheck: false
	} as const
</script>

{#snippet field(
	key: Exclude<keyof typeof form, 'readOnly' | 'rights' | 'noRights'>,
	label: string,
	hint?: string,
	mono = true
)}
	<FormField {label} forId={`set-${key}`} {hint} error={errors[key]}>
		<Input
			id={`set-${key}`}
			bind:value={form[key]}
			aria-invalid={invalid(key)}
			{...code}
			class={mono ? code.class : ''}
		/>
	</FormField>
{/snippet}

{#snippet building()}
	<SettingSection
		title="Building your app"
		text="dermaga found these in your code. Change them only if the build fails."
	>
		<div class="grid items-start gap-5 sm:grid-cols-3">
			{@render field('file', 'Build file')}
			{@render field('folder', 'Folder')}
			{@render field('port', 'Port', 'The app listens here.')}
		</div>
	</SettingSection>
{/snippet}

{#snippet version()}
	<SettingSection title="Version">
		<div class="grid items-start gap-5 sm:grid-cols-2">
			{@render field('imageRef', 'Image')}
			{#if wasPrivate}
				{@render field('memory', 'Memory it may use', undefined, false)}
			{:else}
				{@render field('port', 'Port', 'The app listens here.')}
			{/if}
		</div>
	</SettingSection>
{/snippet}

{#snippet prepare()}
	<SettingSection
		title="Run before going live"
		text="For example to prepare the database for the new version."
	>
		{@render field(
			'prepare',
			'Command',
			'If it fails, the old version stays online.'
		)}
	</SettingSection>
{/snippet}

{#snippet start()}
	<SettingSection
		title="Start command"
		text="Leave empty to use the one that comes with the app."
	>
		{@render field('start', 'Command')}
	</SettingSection>
{/snippet}

{#snippet test()}
	<SettingSection
		title="Test before going live"
		text={wasPrivate
			? 'A new version is used only after this test.'
			: 'Visitors only get a new version after this page opens.'}
	>
		{#if form.test === 'none'}
			<p class="text-fg2">
				There is no test. A new version goes live when it keeps running for 5
				seconds. Change that under “More options”.
			</p>
		{:else}
			<div
				class="grid items-start gap-3.5 max-sm:grid-cols-2 sm:grid-cols-[minmax(0,2fr)_repeat(3,minmax(0,1fr))]"
			>
				<div class="max-sm:col-span-2">
					{#if form.test === 'cmd'}
						{@render field('testCommand', 'Command to run')}
					{:else}
						{@render field('page', 'Page to open')}
					{/if}
				</div>
				{@render field('wait', 'Wait between tries', undefined, false)}
				{@render field('giveUp', 'Give up a try after', undefined, false)}
				{@render field('tries', 'Tries', undefined, false)}
			</div>
		{/if}
	</SettingSection>
{/snippet}

{#snippet limits()}
	<SettingSection
		title="How much it may use"
		text="Keeps one app from slowing down the others."
	>
		<div>
			<div class="grid items-start gap-5 sm:grid-cols-3">
				{#if !(wasPrivate && image)}
					{@render field('memory', 'Memory', undefined, false)}
				{/if}
				{@render field('processor', 'Processor', undefined, false)}
				{@render field('processes', 'Processes', undefined, false)}
			</div>
			<ul>
				<SettingRow
					title="Files in the app cannot be changed"
					text="Except in its kept folders. Safer when someone breaks in."
				>
					<Switch
						bind:checked={form.readOnly}
						aria-label="Files in the app cannot be changed"
					/>
				</SettingRow>
				<SettingRow
					title="Run without special rights"
					text="Turn off only if the app asks for it."
				>
					<Switch
						bind:checked={form.noRights}
						aria-label="Run without special rights"
					/>
				</SettingRow>
			</ul>
			{#if !form.noRights}
				<fieldset class="grid gap-2 sm:grid-cols-2">
					<legend class="mb-2 font-semibold">Rights it gets</legend>
					{#each RIGHTS as [right, words] (right)}
						<CheckLine
							bind:checked={
								() => form.rights.includes(right),
								(on) =>
									(form.rights = on
										? [...form.rights, right]
										: form.rights.filter((r) => r !== right))
							}
							title={words}
							text={right}
						/>
					{/each}
				</fieldset>
			{/if}
		</div>
	</SettingSection>
{/snippet}

{#snippet who()}
	<SettingSection title="Who can open it?">
		<ChoiceCards
			bind:value={form.who}
			label="Who can open it?"
			items={[
				[
					'project',
					'Only this project',
					`Other parts of ${app.project_name} reach it at ${app.name}:${form.port}`
				],
				[
					'everyone',
					'Everyone',
					'It gets a website address and a secure connection'
				]
			]}
		/>
		{#if networkChanges && !closing}
			<Notice
				icon="globe"
				text="Point the address to this server first. You can add more addresses on its Domains page after you save."
			/>
			{@render field('address', 'Address', 'For example search.example.com.')}
		{/if}
		{#if wasPrivate}
			<div class="grid items-start gap-5 sm:grid-cols-2">
				<FormField label="Name inside the project" forId="set-name">
					<Input
						id="set-name"
						value={app.name}
						readonly
						title="Change it under “Stop, move or delete”"
					/>
				</FormField>
				{#if image}
					{@render field('port', 'Port', 'The app listens here.')}
				{/if}
			</div>
		{/if}
	</SettingSection>
{/snippet}

{#snippet testKind()}
	<div>
		<p class="mb-2 font-semibold">How to test a new version</p>
		<Segmented
			bind:value={form.test}
			label="How to test a new version"
			items={[
				['http', 'Open a page'],
				['cmd', 'Run a command'],
				['none', 'Do not test']
			]}
		/>
	</div>
	{#if form.test !== 'none'}
		<div class="max-w-xl">
			{@render field(
				'inARow',
				'Good answers in a row',
				'It goes live after this many good tries.',
				false
			)}
		</div>
	{/if}
{/snippet}

{#snippet source()}
	{#if !image}
		<div class="grid max-w-xl gap-4.5">
			{@render field(
				'branch',
				'Branch',
				'New code on this branch goes online.'
			)}
			<FormField
				label="Update only when these change (optional)"
				forId="set-watch"
				hint="One file or folder on each line, such as web/. Empty means every change."
			>
				<Textarea
					id="set-watch"
					bind:value={form.watch}
					rows={3}
					class="font-mono text-xs"
					spellcheck={false}
				/>
			</FormField>
		</div>
	{/if}
{/snippet}

<form id="how-it-runs" onsubmit={ask} novalidate>
	{#if wasPrivate}
		{@render who()}
		{#if image}{@render version()}{:else}{@render building()}{/if}
		{@render start()}
	{:else}
		{#if image}{@render version()}{:else}{@render building()}{/if}
		{@render prepare()}
		{@render test()}
		{@render limits()}
	{/if}
	<Button type="submit" class="mt-6.5" disabled={busy}>
		{busy && !open ? 'Saving…' : 'Save changes'}
	</Button>
	<MoreOptions bind:open={more} class="mt-7.5">
		{#if image}
			<div class="flex flex-wrap items-center gap-x-4 gap-y-3">
				<p class="min-w-0 flex-1 basis-60 text-fg2">
					It stays on exactly this build until you change it.
					<span class="block font-mono text-xs wrap-anywhere">
						{app.image_digest}
					</span>
				</p>
				<NewerImage />
			</div>
		{/if}
		{@render source()}
		{#if wasPrivate}
			<div>
				{@render prepare()}
				{@render test()}
				{@render limits()}
			</div>
			{@render testKind()}
		{:else}
			{@render testKind()}
			<div class="border-t border-border">
				{@render start()}
				{@render who()}
			</div>
		{/if}
		{#if live}
			<CheckLine
				bind:checked={onlySave}
				title="Only save"
				text="The changes wait for the next version."
			/>
		{/if}
	</MoreOptions>
</form>

<ConfirmDialog
	bind:open
	title={closing
		? `Close ${app.name} for visitors?`
		: !update
			? 'Save the changes?'
			: away
				? `Save and restart ${app.name}?`
				: 'Save and put a new version online?'}
	description={closing
		? `Its addresses are removed, and visitors see an error. Only the other parts of ${app.project_name} still reach it.${update ? ' It restarts with the new settings.' : ''}`
		: !update
			? 'They are used from the next version.'
			: away
				? 'It is away for about 5 seconds and comes back with the new settings.'
				: 'The changes are used from the next version. Visitors keep the current one until it is ready.'}
	confirmLabel={!update
		? 'Save'
		: away || closing
			? 'Save and restart'
			: 'Save and update'}
	confirmText={closing ? app.name : undefined}
	destructive={closing}
	loading={busy}
	{error}
	onConfirm={save}
/>
{#if error && !open}
	<p role="alert" class="mt-4 rounded-lg bg-err-bg px-4 py-3 text-err">
		{error}
	</p>
{/if}
