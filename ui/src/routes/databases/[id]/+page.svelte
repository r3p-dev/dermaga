<script lang="ts">
	import {
		copyDatabaseSecret,
		linkDatabase,
		listApps,
		unlinkDatabase
	} from '#lib/api.js'
	import { bytes } from '#lib/app.js'
	import { databaseWorkspace, safetyNews } from '#lib/database.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { AppSummary, LinkedAppInfo } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import IconTip from '#lib/components/molecules/IconTip.svelte'
	import Meter from '#lib/components/molecules/Meter.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import Segmented from '#lib/components/molecules/Segmented.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'
	import TechnicalDetails from '#lib/components/molecules/TechnicalDetails.svelte'
	import LogBox from '#lib/components/organisms/LogBox.svelte'

	const workspace = databaseWorkspace()
	let d = $derived(workspace.detail)
	let db = $derived(d.database)
	let news = $derived(safetyNews(d.backup))
	let running = $derived(db.runtime?.state === 'running')

	let connectOpen = $state(false)
	let choices = $state<AppSummary[] | null>(null)
	let chosen = $state('')
	let leaving = $state<LinkedAppInfo | null>(null)
	let leaveOpen = $state(false)
	let busy = $state(false)
	let error = $state<string | null>(null)

	const why = (err: unknown) =>
		err instanceof Error ? err.message : 'no answer from the server'

	async function openConnect() {
		error = null
		choices = null
		connectOpen = true
		try {
			const linked = new Set(d.linked_apps.map((a) => a.id))
			choices = (await listApps()).apps.filter(
				(a) => a.project_id === db.project_id && !linked.has(a.id)
			)
			chosen = choices[0]?.id ?? ''
		} catch (err) {
			error = `The apps did not load: ${why(err)}`
		}
	}

	async function change(
		run: () => Promise<unknown>,
		done: string
	): Promise<boolean> {
		busy = true
		error = null
		try {
			await run()
			await workspace.refresh()
			pushToast(done, 'ok')
			return true
		} catch (err) {
			error = why(err)
			return false
		} finally {
			busy = false
		}
	}

	async function copy(label: string, read: () => Promise<string> | string) {
		try {
			await navigator.clipboard.writeText(await read())
			pushToast(`${label} copied`, 'ok')
		} catch (err) {
			pushToast(`Not copied: ${why(err)}`, 'err')
		}
	}

	let byHand = $derived<
		[label: string, shown: string, read: () => Promise<string> | string][]
	>([
		['Address', db.name, () => db.name],
		['Port', String(d.port), () => String(d.port)],
		['Database', d.database_name, () => d.database_name],
		['User', d.username, () => d.username],
		['Password', '••••••••••••', () => copyDatabaseSecret(db.id, 'password')],
		[
			'All in one',
			`postgres://${d.username}:••••@${db.name}:${d.port}/${d.database_name}`,
			() => copyDatabaseSecret(db.id, 'url')
		]
	])
</script>

<section
	class={[
		'mt-6.5 flex flex-wrap items-center gap-x-5 gap-y-3 rounded-[20px] px-6.5 py-5',
		news.ok
			? 'bg-ok-bg'
			: d.backup.state === 'failed'
				? 'bg-err-bg'
				: 'bg-warn-bg'
	]}
>
	<Icon
		name={news.ok ? 'check' : 'alert'}
		class={[
			'mb-1.75 size-8',
			news.ok
				? 'text-ok'
				: d.backup.state === 'failed'
					? 'text-err'
					: 'text-warn'
		].join(' ')}
	/>
	<div class="min-w-0 flex-1 basis-60">
		<h2 class="text-[19px]/7 font-bold">{news.title}</h2>
		<p class="wrap-anywhere text-fg2">{news.text}</p>
	</div>
	<Button variant="plain" href={`/databases/${db.id}/backups`}>
		See backups
	</Button>
</section>

{#if !running && db.runtime?.log_tail?.length}
	<SectionHead title="The last lines it wrote" />
	<LogBox
		lines={db.runtime.log_tail.map((text) => ({
			time: '',
			text,
			level: 'plain'
		}))}
		class="max-h-60"
	/>
{/if}

<div class="grid grid-cols-1 gap-x-14 lg:grid-cols-2">
	<section>
		<SectionHead title="Apps that use it" class="mt-7.5">
			<Button variant="secondary" size="sm" onclick={openConnect}>
				<Icon name="plus" />
				Connect an app
			</Button>
		</SectionHead>
		{#if d.linked_apps.length === 0}
			<p class="text-fg2">No app uses it yet.</p>
		{:else}
			<ul>
				{#each d.linked_apps as app (app.id)}
					<SettingRow
						icon="globe"
						title={app.name}
						text={app.connected
							? 'Got the address and password by itself.'
							: 'Gets the address and password with its next version.'}
					>
						<Button
							variant="link"
							size="sm"
							aria-label={`Disconnect ${app.name}`}
							onclick={() => {
								error = null
								leaving = app
								leaveOpen = true
							}}
						>
							Disconnect
						</Button>
					</SettingRow>
				{/each}
			</ul>
		{/if}
		<SectionHead title="Space" class="mt-6" />
		<Meter
			label="Used by your data"
			value={`${bytes(d.size_bytes)}, ${bytes(d.free_bytes)} free`}
			percent={(100 * d.size_bytes) / (d.size_bytes + d.free_bytes || 1)}
		/>
	</section>
	<section>
		<SectionHead
			title="Connect by hand"
			text="Only for apps in this project that dermaga cannot connect for you."
			class="mt-7.5"
		/>
		{#if d.alias_problem}
			<p class="rounded-lg bg-warn-bg px-4 py-3 text-warn">
				Apps cannot use the name {db.name}: {d.alias_problem}
			</p>
		{/if}
		<dl>
			{#each byHand as [label, shown, read] (label)}
				<div class="flex items-center border-b border-border py-2.25">
					<dt class="w-32.5 shrink-0 text-muted-foreground max-sm:w-24">
						{label}
					</dt>
					<dd class="flex min-w-0 flex-1 items-center">
						<span class="min-w-0 flex-1 font-mono text-xs wrap-anywhere">
							{shown}
						</span>
						<IconTip label={`Copy ${label.toLowerCase()}`}>
							{#snippet children({ props })}
								<Button
									{...props}
									variant="ghost"
									size="icon"
									aria-label={`Copy ${label.toLowerCase()}`}
									onclick={() => copy(label, read)}
								>
									<Icon name="copy" class="size-5" />
								</Button>
							{/snippet}
						</IconTip>
					</dd>
				</div>
			{/each}
		</dl>
	</section>
</div>

<TechnicalDetails
	items={[
		['Image', db.image_ref],
		['Image version', db.image_digest],
		['Container', d.host],
		['Rights of the user', `${d.username} is a superuser of this database`],
		['Data', `${d.volume_name} at ${d.mount_path}`],
		[
			'In use now',
			running
				? `${db.runtime?.cpu_percent ?? '?'} processor, ${db.runtime?.memory_usage ?? '?'}`
				: 'Not running'
		],
		['Restarts', String(db.runtime?.restart_count ?? 0)]
	]}
/>

<ConfirmDialog
	bind:open={connectOpen}
	title="Connect an app"
	description="The app gets the address and password by itself, from its next version."
	confirmLabel="Connect"
	disabled={!chosen || !choices?.length}
	loading={busy}
	{error}
	onConfirm={async () => {
		const app = choices?.find((a) => a.id === chosen)
		if (
			app &&
			(await change(
				() => linkDatabase(app.id, db.id),
				`${app.name} is connected from its next version`
			))
		)
			connectOpen = false
	}}
>
	{#if choices === null && !error}
		<p role="status" class="text-muted-foreground">Looking for apps…</p>
	{:else if choices?.length === 0}
		<p class="text-muted-foreground">
			{db.project_name} has no other app. Only apps of the same project can use it.
		</p>
	{:else if choices}
		<Segmented
			bind:value={chosen}
			label="App"
			items={choices.map((a) => [a.id, a.name])}
		/>
	{/if}
</ConfirmDialog>
<ConfirmDialog
	bind:open={leaveOpen}
	title={`Disconnect ${leaving?.name}?`}
	description={`${leaving?.name} can no longer reach its data after its next version. The data in ${db.name} stays.`}
	confirmLabel="Disconnect"
	destructive
	loading={busy}
	{error}
	onConfirm={async () => {
		const app = leaving
		if (
			app &&
			(await change(
				() => unlinkDatabase(app.id, db.id),
				`${app.name} is disconnected from its next version`
			))
		)
			leaveOpen = false
	}}
/>
