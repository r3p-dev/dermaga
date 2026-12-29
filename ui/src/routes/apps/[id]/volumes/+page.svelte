<script lang="ts">
	import { onMount } from 'svelte'
	import {
		getSystemInfo,
		listAppVolumes,
		listVolumes,
		volumeDownloadURL
	} from '#lib/api.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import { appWorkspace, bytes } from '#lib/app.js'
	import type { AppVolumeInfo, VolumeInfo } from '#lib/types/api.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import AddFilesDialog from '#lib/components/organisms/AddFilesDialog.svelte'
	import ManageFolders from '#lib/components/organisms/ManageFolders.svelte'

	const workspace = appWorkspace()
	let app = $derived(workspace.app)

	let folders = $state<AppVolumeInfo[] | null>(null)
	let all = $state<VolumeInfo[]>([])
	let disk = $state<{ total_bytes: number; avail_bytes: number } | null>(null)
	let error = $state<string | null>(null)
	let chosen = $state<AppVolumeInfo | null>(null)
	let addOpen = $state(false)
	let sending = $state(false)
	let downloadOpen = $state(false)
	let download = $state<HTMLFormElement | null>(null)

	async function load() {
		try {
			const [mine, every] = await Promise.all([
				listAppVolumes(app.id),
				listVolumes()
			])
			folders = mine.volumes ?? []
			all = every.volumes ?? []
			error = null
		} catch (err) {
			error = err instanceof Error ? err.message : 'The folders did not load.'
		}
		getSystemInfo()
			.then((s) => (disk = s.disk))
			.catch(() => {})
	}
	onMount(load)

	const changed = async () => {
		await Promise.all([load(), workspace.refresh()])
	}
</script>

<SectionHead
	title="Kept folders"
	text="What is in these folders stays when a new version goes online."
>
	{#if disk}
		<span class="text-sm text-muted-foreground">
			{bytes(disk.avail_bytes)} free
		</span>
	{/if}
</SectionHead>

{#if error}
	<Failure text={error} onRetry={load} />
{:else if !folders}
	<div role="status">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-52 rounded-xl" />
	</div>
{:else}
	{#if folders.length === 0}
		<EmptyState
			title="No kept folders"
			description={`Everything ${app.name} writes is gone when a new version goes online. Keep a folder when visitors send files, under More options.`}
		/>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Folder</Table.Head>
					<Table.Head class="max-sm:hidden">Size</Table.Head>
					<Table.Head class="pr-0">
						<span class="sr-only">Actions</span>
					</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each folders as f (f.id)}
					<Table.Row>
						<Table.Cell class="max-sm:pr-3">
							<b class="font-semibold wrap-anywhere">{f.volume_name}</b>
							<div>
								<span class="text-sm wrap-anywhere text-muted-foreground">
									{#if f.description}{f.description}.{/if}
									{f.read_only
										? 'The app only reads here:'
										: 'The app reads and writes here:'}
									<span class="font-mono text-xs">{f.mount_path}</span>
								</span>
							</div>
							<span class="text-sm text-muted-foreground sm:hidden">
								{bytes(f.size_bytes)}
							</span>
							{#if f.ready_error}
								<p class="text-sm wrap-anywhere text-err">{f.ready_error}</p>
							{/if}
						</Table.Cell>
						<Table.Cell class="whitespace-nowrap max-sm:hidden">
							{bytes(f.size_bytes)}
						</Table.Cell>
						<Table.Cell class="pr-0">
							<div class="flex items-center justify-end gap-3 max-sm:flex-col">
								<Button
									variant="secondary"
									size="sm"
									aria-label={`Add files to ${f.volume_name}`}
									onclick={() => {
										if (sending && chosen?.volume_id !== f.volume_id) {
											pushToast(
												`Wait until the files are in ${chosen?.volume_name}`,
												'warn'
											)
											return
										}
										chosen = f
										addOpen = true
									}}
								>
									<Icon name="add-files" />
									Add files
								</Button>
								<Button
									variant="secondary"
									size="sm"
									aria-label={`Download ${f.volume_name}`}
									onclick={() => {
										chosen = f
										downloadOpen = true
									}}
								>
									<Icon name="download" />
									Download
								</Button>
							</div>
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		<TablePagination
			total={folders.length}
			limit={folders.length}
			offset={0}
			noun={['folder', 'folders']}
			onPageChange={() => {}}
		/>
		<Notice
			tone="warn"
			icon="clock"
			title="Updates take the app away for up to 10 seconds."
			text="Two versions cannot use the same folder at once, so the old one stops first."
			class="mt-6"
		/>
	{/if}
	<MoreOptions>
		<ManageFolders {app} {folders} {all} onChange={changed} />
	</MoreOptions>
{/if}

{#if chosen}
	<AddFilesDialog
		bind:open={addOpen}
		bind:busy={sending}
		{app}
		folder={chosen}
		{disk}
		onDone={changed}
	/>
	<ConfirmDialog
		bind:open={downloadOpen}
		title={`Download the folder ${chosen.volume_name}?`}
		description={`You get one file, ${chosen.volume_name}.tar.gz, of ${bytes(chosen.size_bytes)} or less. Your app keeps working. Files added during the download may be missing.`}
		confirmLabel="Download"
		onConfirm={() => {
			download?.submit()
			downloadOpen = false
		}}
	/>
	<!-- A form in a hidden frame: the browser saves the file and this page stays. -->
	<form
		bind:this={download}
		method="POST"
		action={volumeDownloadURL(app.id, chosen.volume_id)}
		target="folder-download"
		hidden
	></form>
	<iframe name="folder-download" title="Download" class="hidden"></iframe>
{/if}
