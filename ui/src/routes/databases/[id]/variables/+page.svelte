<script lang="ts">
	import {
		changeDatabasePassword,
		copyDatabaseEnv,
		copyDatabaseSecret,
		updateDatabaseEnv
	} from '#lib/api.js'
	import { databaseWorkspace } from '#lib/database.js'
	import type { IconName } from '#lib/icons.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import IconTip from '#lib/components/molecules/IconTip.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'

	const workspace = databaseWorkspace()
	let d = $derived(workspace.detail)
	let db = $derived(d.database)

	const PASSWORD = 'POSTGRES_PASSWORD'
	const LIMIT = 6

	interface Variable {
		key: string
		own: boolean
	}
	// The name of the database and of its user are fixed when it is made.
	let list = $derived<Variable[]>([
		...['POSTGRES_DB', 'POSTGRES_USER', PASSWORD].map((key) => ({
			key,
			own: false
		})),
		...d.env_keys.map((key) => ({ key, own: true }))
	])
	let offset = $state(0)
	let start = $derived(offset < list.length ? offset : 0)

	let editOpen = $state(false)
	let deleteOpen = $state(false)
	let chosen = $state<Variable | null>(null)
	let key = $state('')
	let value = $state('')
	let busy = $state(false)
	let error = $state<string | null>(null)

	function open(what: Variable | null, dialog: 'edit' | 'delete') {
		chosen = what
		key = what?.key ?? ''
		value = ''
		error = null
		if (dialog === 'edit') editOpen = true
		else deleteOpen = true
	}

	const why = (err: unknown) =>
		err instanceof Error ? err.message : 'no answer from the server'

	async function copy(v: Variable) {
		try {
			const text = v.own
				? await copyDatabaseEnv(db.id, v.key)
				: v.key === PASSWORD
					? await copyDatabaseSecret(db.id, 'password')
					: v.key === 'POSTGRES_DB'
						? d.database_name
						: d.username
			await navigator.clipboard.writeText(text)
			pushToast('Value copied', 'ok')
		} catch (err) {
			pushToast(`Not copied: ${why(err)}`, 'err')
		}
	}

	// The whole list goes to the server, which keeps the values that this page never sees.
	const kept = (without: string) =>
		d.env_keys
			.filter((k) => k !== without)
			.map((k) => ({ key: k, value: '', keep_value: true }))

	async function save() {
		const name = key.trim()
		if (!name) {
			error = 'Write a name first, such as TZ.'
			return
		}
		if (!chosen && list.some((v) => v.key === name)) {
			error = `${name} is in the list already. Change its value there.`
			return
		}
		busy = true
		error = null
		try {
			const password = chosen?.key === PASSWORD
			const res = password
				? await changeDatabasePassword(db.id, value)
				: await updateDatabaseEnv(db.id, [...kept(name), { key: name, value }])
			if (!res.ok) {
				error = Object.values(res.fields ?? {})[0] ?? res.error
				return
			}
			editOpen = false
			pushToast(
				password
					? 'The password is being changed'
					: `Saved. ${db.name} uses it after a restart`,
				'ok'
			)
			await workspace.refresh()
		} catch (err) {
			error = why(err)
		} finally {
			busy = false
		}
	}

	async function remove() {
		if (!chosen) return
		busy = true
		error = null
		try {
			const res = await updateDatabaseEnv(db.id, kept(chosen.key))
			if (!res.ok) {
				error = res.error
				return
			}
			deleteOpen = false
			pushToast('Variable deleted', 'ok')
			await workspace.refresh()
		} catch (err) {
			error = why(err)
		} finally {
			busy = false
		}
	}
</script>

{#snippet action(
	label: string,
	name: string,
	icon: IconName,
	onclick: () => void
)}
	<IconTip {label}>
		{#snippet children({ props })}
			<Button
				{...props}
				variant="ghost"
				size="icon"
				aria-label={`${label} ${name}`}
				{onclick}
			>
				<Icon name={icon} class="size-5" />
			</Button>
		{/snippet}
	</IconTip>
{/snippet}

<SectionHead
	title="Variables"
	text="dermaga made these when it created the database. You rarely need to change them."
>
	<Button size="sm" onclick={() => open(null, 'edit')}>
		<Icon name="plus" />
		Add variable
	</Button>
</SectionHead>

<Table.Root>
	<Table.Header>
		<Table.Row>
			<Table.Head>Name</Table.Head>
			<Table.Head class="max-sm:hidden">Value</Table.Head>
			<Table.Head class="max-sm:hidden">Comes from</Table.Head>
			<Table.Head class="pr-0"><span class="sr-only">Actions</span></Table.Head>
		</Table.Row>
	</Table.Header>
	<Table.Body>
		{#each list.slice(start, start + LIMIT) as v (v.key)}
			<Table.Row>
				<Table.Cell>
					<span class="font-mono text-xs break-all">{v.key}</span>
					<span class="block text-sm text-muted-foreground sm:hidden">
						{v.own ? 'You' : 'dermaga'}
					</span>
				</Table.Cell>
				<Table.Cell class="max-sm:hidden">
					<span aria-hidden="true" class="tracking-[2px] text-muted-foreground">
						••••••••••
					</span>
					<span class="sr-only">Hidden</span>
				</Table.Cell>
				<Table.Cell class="max-sm:hidden">
					{v.own ? 'You' : 'dermaga'}
				</Table.Cell>
				<Table.Cell class="pr-0">
					<div class="flex justify-end">
						{@render action('Copy value of', v.key, 'copy', () => copy(v))}
						{#if v.own || v.key === PASSWORD}
							{@render action('Change value of', v.key, 'pencil', () =>
								open(v, 'edit')
							)}
						{/if}
						{#if v.own}
							{@render action('Delete', v.key, 'trash', () =>
								open(v, 'delete')
							)}
						{/if}
					</div>
				</Table.Cell>
			</Table.Row>
		{/each}
	</Table.Body>
</Table.Root>
<TablePagination
	total={list.length}
	limit={LIMIT}
	offset={start}
	noun={['variable', 'variables']}
	onPageChange={(o) => (offset = o)}
/>

<Notice
	icon="key"
	title="Changing the password?"
	text="Connected apps get the new one by themselves and update right after."
	class="mt-5"
/>

<ConfirmDialog
	bind:open={editOpen}
	title={chosen ? 'Change value' : 'Add a variable'}
	description={!chosen
		? 'Saved encrypted.'
		: `The current value stays hidden. Type a new one to replace it.${
				chosen.key === PASSWORD && d.linked_apps.length > 0
					? ' Connected apps start a fresh copy with the new password, one after the other. Until its copy is ready, an app cannot open new connections.'
					: ''
			}`}
	confirmLabel={chosen ? 'Save' : 'Add'}
	loading={busy}
	{error}
	onConfirm={save}
>
	<form
		class="grid gap-4.5"
		onsubmit={(e) => {
			e.preventDefault()
			save()
		}}
	>
		{#if !chosen}
			<FormField label="Name" forId="database-variable-key">
				<Input
					id="database-variable-key"
					bind:value={key}
					class="font-mono text-xs"
					autocomplete="off"
					autocapitalize="off"
					spellcheck={false}
				/>
			</FormField>
		{/if}
		<FormField
			label={chosen ? 'New value' : 'Value'}
			forId="database-variable-value"
			hint={chosen?.key === PASSWORD
				? '12 characters or more: letters, digits and - . _ ~'
				: undefined}
		>
			<Input
				id="database-variable-value"
				bind:value
				autocomplete="off"
				autocapitalize="off"
				spellcheck={false}
			/>
		</FormField>
		<button type="submit" class="hidden" aria-hidden="true" tabindex="-1"
		></button>
	</form>
</ConfirmDialog>
<ConfirmDialog
	bind:open={deleteOpen}
	title="Delete this variable?"
	description={`${db.name} stops getting ${chosen?.key} after its next restart.`}
	confirmLabel="Delete"
	destructive
	loading={busy}
	{error}
	onConfirm={remove}
/>
