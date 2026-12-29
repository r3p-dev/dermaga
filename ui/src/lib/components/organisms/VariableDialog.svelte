<script lang="ts">
	import { untrack } from 'svelte'
	import { getReferenceOptions } from '#lib/api.js'
	import type {
		AppDetailResponse,
		EnvVarInput,
		EnvVarMetadata,
		ReferenceTarget
	} from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import Segmented from '#lib/components/molecules/Segmented.svelte'

	// Adds a variable, or gives the one in `editing` a new value. onSave returns why nothing was
	// saved; then everything the user typed stays.
	let {
		open = $bindable(false),
		app,
		editing = null,
		onSave
	}: {
		open: boolean
		app: AppDetailResponse
		editing?: EnvVarMetadata | null
		onSave: (change: EnvVarInput) => Promise<string | null>
	} = $props()

	let key = $state('')
	let value = $state('')
	let how = $state<'type' | 'ref'>('type')
	let building = $state(false)
	let onlyBuilding = $state(false)
	let targets = $state<ReferenceTarget[] | null>(null)
	let chosen = $state('')
	let working = $state(false)
	let error = $state<string | null>(null)

	let fromProject = $derived(editing?.source === 'project')

	function reset() {
		key = editing?.key ?? ''
		value = ''
		how = editing?.reference ? 'ref' : 'type'
		building = editing?.build_time ?? false
		onlyBuilding = editing ? !editing.runtime : false
		error = null
		const r = editing?.reference
		chosen = r ? `${r.target_id} ${r.field}` : ''
		targets = null
		getReferenceOptions(app.id)
			.then((res) => (targets = res.targets))
			.catch((err) => {
				targets = []
				error = err instanceof Error ? err.message : 'The parts did not load.'
			})
	}
	// Only when it opens: the page behind it refreshes, and that must not clear what was typed.
	$effect(() => {
		if (open) untrack(reset)
	})

	const FIELD: Record<string, string> = {
		address: 'Address',
		url: 'Address with password',
		host: 'Host name',
		port: 'Port',
		user: 'User name',
		password: 'Password',
		database: 'Database name'
	}
	// The address and the password come first: those are what an app nearly always needs.
	const ORDER = [
		'url',
		'password',
		'address',
		'host',
		'port',
		'user',
		'database'
	]
	const SAMPLE: Record<string, (name: string, port: number) => string> = {
		address: (n, port) => `http://${n}:${port}`,
		url: (n, port) => `postgres://…@${n}:${port}/…`,
		host: (n) => n,
		password: () => 'Hidden'
	}
	let choices = $derived(
		(targets ?? [])
			.flatMap((t) =>
				t.fields.map((field) => ({
					id: `${t.target_id} ${field}`,
					title: `${FIELD[field] ?? field} of ${t.name}`,
					text: SAMPLE[field]?.(t.name, t.port) ?? '',
					target: t,
					field
				}))
			)
			.sort((a, b) => ORDER.indexOf(a.field) - ORDER.indexOf(b.field))
	)
	let first = $derived(choices[0]?.id ?? '')
	let picked = $derived(choices.find((c) => c.id === (chosen || first)))
	let hasPassword = $derived(
		picked?.target.fields.includes('password') ?? false
	)

	async function save(e: SubmitEvent) {
		e.preventDefault()
		const name = key.trim()
		if (!name) {
			error = 'Write a name first, such as MAIL_FROM.'
			document.getElementById('variable-key')?.focus()
			return
		}
		if (how === 'ref' && !picked) {
			error = 'Choose what to use first.'
			return
		}
		working = true
		error = await onSave(
			how === 'ref'
				? {
						key: name,
						value: '',
						runtime: true,
						build_time: false,
						reference: {
							target_kind: picked!.target.target_kind,
							target_id: picked!.target.target_id,
							field: picked!.field
						}
					}
				: {
						key: name,
						value,
						runtime: !(building && onlyBuilding),
						build_time: building
					}
		)
		working = false
		if (!error) open = false
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>{editing ? 'Change value' : 'Add a variable'}</Dialog.Title>
			<Dialog.Description>
				{#if fromProject}
					The value comes from the project {editing?.source_name}. A new one
					here is used by {app.name} only.
				{:else if editing?.reference}
					The value comes from another part and changes with it. Choose another
					one, or type your own.
				{:else if editing}
					The current value stays hidden. Type a new one to replace it.
				{:else}
					Saved encrypted. Nobody can read it back in the panel.
				{/if}
			</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={save} class="grid gap-4.5">
			{#if editing}
				<p class="sr-only">{editing.key}</p>
			{:else}
				<FormField label="Name" forId="variable-key">
					<Input
						id="variable-key"
						bind:value={key}
						class="font-mono text-xs"
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
					/>
				</FormField>
			{/if}
			{#if !editing || editing.reference}
				<Segmented
					bind:value={how}
					label="Where the value comes from"
					items={[
						['type', 'Type a value'],
						['ref', 'Use one from another part']
					]}
					class="mt-0.5 justify-self-start"
				/>
			{/if}
			{#if how === 'type'}
				<FormField
					label={editing ? 'New value' : 'Value'}
					forId="variable-value"
					hint={value.length > 0 && [...value].length < 4
						? 'Shorter than 4 characters, so it is not hidden in the logs.'
						: undefined}
				>
					<Input
						id="variable-value"
						bind:value
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
					/>
				</FormField>
			{:else if targets === null}
				<p role="status" class="text-muted-foreground">Looking for parts…</p>
			{:else if choices.length === 0}
				<p class="text-muted-foreground">
					{app.project_name} has no other part to use yet.
				</p>
			{:else}
				<fieldset class="-mt-1 max-h-49 overflow-y-auto">
					<legend class="sr-only">What to use</legend>
					{#each choices as c (c.id)}
						<label class="flex min-h-11 items-start gap-3 py-2.25">
							<input
								type="radio"
								name="reference"
								value={c.id}
								checked={picked?.id === c.id}
								onchange={() => (chosen = c.id)}
								class="mt-0.5 size-5 shrink-0 accent-primary"
							/>
							<span class="min-w-0">
								<b class="font-semibold wrap-anywhere">{c.title}</b>
								{#if c.text}
									<span
										class="block text-sm wrap-anywhere text-muted-foreground"
									>
										{c.text}
									</span>
								{/if}
							</span>
						</label>
					{/each}
				</fieldset>
				{#if hasPassword}
					<p class="-mt-4 text-sm text-muted-foreground">
						When the password of {picked?.target.name} changes, {app.name} gets it
						with its next version.
					</p>
				{/if}
			{/if}
			{#if !editing}
				<div class="grid gap-3 pt-0.75 pb-2.25">
					<CheckLine
						bind:checked={
							() => building && how === 'type', (v) => (building = v)
						}
						id="variable-building"
						title="Also needed while building"
						text={how === 'type'
							? 'Only when the build itself reads it.'
							: 'Not possible for a value from another part.'}
						disabled={how === 'ref'}
					/>
					{#if building && how === 'type'}
						<CheckLine
							bind:checked={onlyBuilding}
							id="variable-only-building"
							title="Only while building"
							text={`${app.name} does not get it when it runs.`}
						/>
					{/if}
				</div>
			{/if}
			{#if error}
				<p
					role="alert"
					class="rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
				>
					{error}
				</p>
			{/if}
			<Dialog.Footer>
				<Button
					variant="secondary"
					onclick={() => (open = false)}
					disabled={working}
				>
					Cancel
				</Button>
				<Button type="submit" disabled={working}>
					{working ? 'Saving…' : editing ? 'Save' : 'Add'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
