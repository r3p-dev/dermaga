<script lang="ts">
	import { getContext } from 'svelte'
	import {
		attachAppVolume,
		createVolume,
		deleteVolume,
		detachAppVolume,
		listAppVolumes,
		listVolumes,
		volumeDownloadURL
	} from '#lib/api.js'
	import type {
		AppDetailResponse,
		AppVolumeInfo,
		VolumeInfo
	} from '#lib/types/api.js'
	import {
		Download,
		HardDrive,
		Plus,
		Trash2,
		Unlink,
		Upload
	} from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import UploadPanel from '#lib/components/organisms/UploadPanel.svelte'

	const ctx = getContext<{
		readonly app: AppDetailResponse | null
		refresh: () => Promise<void>
	}>('appWorkspace')

	let app = $derived(ctx.app)

	let appVolumes = $state<AppVolumeInfo[]>([])
	let allVolumes = $state<VolumeInfo[]>([])
	let attachable = $derived(allVolumes.filter((v) => !v.database_name))
	let loading = $state(true)
	let loadError = $state<string | null>(null)

	let attachMode = $state<'new' | 'existing'>('new')
	let newVolName = $state('')
	let selectedVolId = $state('')
	let mountPath = $state('')
	let readOnly = $state(false)
	let uploadOpenVolId = $state<string | null>(null)
	let attaching = $state(false)
	let attachError = $state<string | null>(null)
	let actionMsg = $state<string | null>(null)

	let createOnlyName = $state('')
	let creatingVol = $state(false)
	let createVolError = $state<string | null>(null)

	let deleteTarget = $state<VolumeInfo | null>(null)
	let deleteOpen = $state(false)
	let deleting = $state(false)
	let deleteError = $state<string | null>(null)

	function formatBytes(bytes: number): string {
		if (!bytes || bytes <= 0) return '0 B'
		if (bytes < 1024) return `${bytes} B`
		if (bytes < 1048576) return `${(bytes / 1024).toFixed(1)} KiB`
		if (bytes < 1073741824) return `${(bytes / 1048576).toFixed(1)} MiB`
		return `${(bytes / 1073741824).toFixed(2)} GiB`
	}

	async function refreshVolumes() {
		if (!app) return
		loading = true
		loadError = null
		try {
			const [avRes, allRes] = await Promise.all([
				listAppVolumes(app.id),
				listVolumes()
			])
			appVolumes = avRes.volumes || []
			allVolumes = allRes.volumes || []
			if (!selectedVolId && attachable.length > 0) {
				const detached = attachable.find((v) => !v.app_id)
				selectedVolId = (detached ?? attachable[0]).id
			}
		} catch (err) {
			loadError = err instanceof Error ? err.message : 'Failed to load volumes'
		} finally {
			loading = false
		}
	}

	$effect(() => {
		if (app?.id) {
			refreshVolumes()
		}
	})

	async function handleAttach(e: SubmitEvent) {
		e.preventDefault()
		if (!app) return
		attaching = true
		attachError = null
		actionMsg = null
		try {
			const payload =
				attachMode === 'new'
					? {
							name: newVolName.trim(),
							mount_path: mountPath.trim(),
							read_only: readOnly
						}
					: {
							volume_id: selectedVolId,
							mount_path: mountPath.trim(),
							read_only: readOnly
						}
			await attachAppVolume(app.id, payload)
			newVolName = ''
			mountPath = ''
			readOnly = false
			actionMsg =
				'Volume attached. Redeploy this app for the mount to take effect.'
			await Promise.all([refreshVolumes(), ctx.refresh()])
		} catch (err) {
			attachError =
				err instanceof Error ? err.message : 'Failed to attach volume'
		} finally {
			attaching = false
		}
	}

	async function handleDetach(volId: string, volName: string) {
		if (!app) return
		attachError = null
		actionMsg = null
		try {
			await detachAppVolume(app.id, volId)
			actionMsg = `Detached ${volName}. Its data stays on disk. Redeploy to apply.`
			await Promise.all([refreshVolumes(), ctx.refresh()])
		} catch (err) {
			attachError =
				err instanceof Error ? err.message : 'Failed to detach volume'
		}
	}

	async function handleCreateOnly(e: SubmitEvent) {
		e.preventDefault()
		if (!createOnlyName.trim()) return
		creatingVol = true
		createVolError = null
		try {
			await createVolume({ name: createOnlyName.trim() })
			createOnlyName = ''
			await refreshVolumes()
		} catch (err) {
			createVolError =
				err instanceof Error ? err.message : 'Failed to create volume'
		} finally {
			creatingVol = false
		}
	}

	async function handleDeleteVolume() {
		if (!deleteTarget) return
		deleting = true
		deleteError = null
		try {
			await deleteVolume(deleteTarget.id, { confirm_name: deleteTarget.name })
			deleteOpen = false
			deleteTarget = null
			await refreshVolumes()
		} catch (err) {
			deleteError =
				err instanceof Error ? err.message : 'Failed to delete volume'
		} finally {
			deleting = false
		}
	}
</script>

{#if app}
	<div class="space-y-8">
		{#if loadError}
			<div
				role="alert"
				class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] text-err"
			>
				{loadError}
			</div>
		{/if}

		{#if actionMsg}
			<div
				class="rounded-xl border border-ok/25 bg-ok-bg px-4 py-3 text-[13px] text-ok"
			>
				{actionMsg}
			</div>
		{/if}

		<!-- Attached volumes -->
		<section
			class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<div class="flex flex-wrap items-center justify-between gap-2">
				<div>
					<h2 class="text-sm font-semibold text-foreground">
						Attached volumes
					</h2>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Apps with attached volumes deploy with the recreate strategy.
						Volumes are never pruned by disk cleanup.
					</p>
				</div>
				{#if appVolumes.length > 0}
					<StatusBadge label="Recreate strategy" tone="warn" />
				{/if}
			</div>

			{#if loading && appVolumes.length === 0}
				<p class="text-[13px] text-muted-foreground">Loading volumes…</p>
			{:else if appVolumes.length === 0}
				<p class="text-[13px] text-muted-foreground">
					No volumes attached to this app. Attach a named volume below to
					persist data across deploys.
				</p>
			{:else}
				<div class="rounded-lg border border-border">
					{#each appVolumes as av, i (av.id)}
						<div
							class="space-y-4 px-4 py-3 text-[13px] {i > 0
								? 'border-t border-border'
								: ''}"
						>
							<div class="flex flex-wrap items-center justify-between gap-3">
								<div class="flex min-w-0 items-center gap-3">
									<HardDrive class="size-4 shrink-0 text-muted-foreground" />
									<div class="min-w-0">
										<div class="flex flex-wrap items-center gap-2">
											<span class="font-mono font-medium text-foreground">
												{av.volume_name}
											</span>
											{#if av.read_only}
												<StatusBadge label="Read-only" />
											{/if}
										</div>
										<div class="font-mono text-xs text-muted-foreground">
											Mount: {av.mount_path} · {formatBytes(av.size_bytes)}
										</div>
										{#if !av.ready}
											<div class="mt-0.5 text-xs text-warn">
												Volume will be created on first deploy
											</div>
										{/if}
									</div>
								</div>
								<div class="flex flex-wrap items-center gap-2">
									<Button
										type="button"
										variant="outline"
										size="sm"
										class="gap-1.5"
										onclick={() =>
											(uploadOpenVolId =
												uploadOpenVolId === av.volume_id ? null : av.volume_id)}
									>
										<Upload class="size-3.5" />
										<span>Upload</span>
									</Button>
									<form
										method="POST"
										action={volumeDownloadURL(app.id, av.volume_id)}
										target={`vol-dl-${av.volume_id}`}
									>
										<Button
											type="submit"
											variant="outline"
											size="sm"
											class="gap-1.5"
										>
											<Download class="size-3.5" />
											<span>Download</span>
										</Button>
									</form>
									<iframe
										name={`vol-dl-${av.volume_id}`}
										title={`Download ${av.volume_name}`}
										class="hidden"
									></iframe>
									<Button
										type="button"
										variant="outline"
										size="sm"
										class="gap-1.5"
										onclick={() => handleDetach(av.volume_id, av.volume_name)}
									>
										<Unlink class="size-3.5" />
										<span>Detach</span>
									</Button>
								</div>
							</div>
							{#if uploadOpenVolId === av.volume_id}
								<div class="border-t border-border pt-4">
									<UploadPanel
										targetKind="volume"
										targetId={av.volume_id}
										targetName={av.volume_name}
										appId={app.id}
										hasLiveRelease={Boolean(app.active_release_id)}
										onDone={() => {
											refreshVolumes()
											ctx.refresh()
										}}
									/>
								</div>
							{/if}
						</div>
					{/each}
				</div>
			{/if}

			<form
				onsubmit={handleAttach}
				class="space-y-4 border-t border-border pt-4"
			>
				<div class="flex items-center gap-2">
					<Button
						type="button"
						variant={attachMode === 'new' ? 'default' : 'outline'}
						size="sm"
						onclick={() => (attachMode = 'new')}
					>
						New volume
					</Button>
					<Button
						type="button"
						variant={attachMode === 'existing' ? 'default' : 'outline'}
						size="sm"
						disabled={attachable.length === 0}
						onclick={() => (attachMode = 'existing')}
					>
						Existing volume
					</Button>
				</div>

				{#if attachError}
					<div
						role="alert"
						class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
					>
						{attachError}
					</div>
				{/if}

				<div class="grid grid-cols-1 gap-4 md:grid-cols-2">
					{#if attachMode === 'new'}
						<FormField
							label="Volume name"
							forId="vol-attach-name"
							hint="Lowercase letters, digits, and dashes."
							required
						>
							<Input
								id="vol-attach-name"
								bind:value={newVolName}
								placeholder="uploads"
								class="font-mono text-[13px]"
								required
							/>
						</FormField>
					{:else}
						<FormField label="Volume" forId="vol-attach-select" required>
							<select
								id="vol-attach-select"
								bind:value={selectedVolId}
								class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
							>
								{#each attachable as v (v.id)}
									<option value={v.id}>
										{v.name}{v.app_name ? ` (attached to ${v.app_name})` : ''}
									</option>
								{/each}
							</select>
						</FormField>
					{/if}

					<FormField
						label="Container mount path"
						forId="vol-mount-path"
						hint="Absolute path inside the container (e.g. /data)."
						required
					>
						<Input
							id="vol-mount-path"
							bind:value={mountPath}
							placeholder="/data"
							class="font-mono text-[13px]"
							required
						/>
					</FormField>
				</div>

				<div class="flex flex-wrap items-center justify-between gap-4">
					<label class="flex items-center gap-2 text-xs text-foreground">
						<input
							type="checkbox"
							bind:checked={readOnly}
							class="size-4 accent-accent"
						/>
						<span>Read-only mount (files can still be uploaded here)</span>
					</label>
					<Button type="submit" size="sm" disabled={attaching} class="gap-1.5">
						<Plus class="size-3.5" />
						<span>{attaching ? 'Attaching…' : 'Attach volume'}</span>
					</Button>
				</div>
			</form>
		</section>

		<!-- All server volumes -->
		<section
			class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<div>
				<h2 class="text-sm font-semibold text-foreground">
					All server volumes
				</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					A volume can be deleted only when no app or database uses it.
				</p>
			</div>

			{#if deleteError}
				<div
					role="alert"
					class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
				>
					{deleteError}
				</div>
			{/if}

			{#if allVolumes.length === 0}
				<p class="text-[13px] text-muted-foreground">
					No named volumes exist on this server yet.
				</p>
			{:else}
				<div class="rounded-lg border border-border">
					{#each allVolumes as v, i (v.id)}
						<div
							class="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-[13px] {i >
							0
								? 'border-t border-border'
								: ''}"
						>
							<div class="min-w-0">
								<div class="flex items-center gap-2">
									<span class="font-mono font-medium text-foreground">
										{v.name}
									</span>
									{#if v.app_name}
										<StatusBadge label={`${v.app_name}:${v.mount_path}`} />
									{:else if v.database_name}
										<StatusBadge label={`Database ${v.database_name}`} />
									{:else}
										<StatusBadge label="Detached" />
									{/if}
								</div>
								<div class="text-xs text-muted-foreground">
									Size: {formatBytes(v.size_bytes)}
								</div>
							</div>
							<Button
								type="button"
								variant="outline"
								size="sm"
								disabled={Boolean(v.app_id || v.database_name)}
								title={v.app_name
									? `Detach from ${v.app_name} before deleting`
									: v.database_name
										? `Delete database ${v.database_name} first`
										: 'Delete volume'}
								class="gap-1.5 text-err hover:bg-err-bg hover:text-err"
								onclick={() => {
									deleteError = null
									deleteTarget = v
									deleteOpen = true
								}}
							>
								<Trash2 class="size-3.5" />
								<span>Delete</span>
							</Button>
						</div>
					{/each}
				</div>
			{/if}

			<form
				onsubmit={handleCreateOnly}
				class="flex flex-wrap items-end gap-3 border-t border-border pt-4"
			>
				<FormField
					label="Create standalone volume"
					forId="vol-create-only"
					class="min-w-56 flex-1"
				>
					<Input
						id="vol-create-only"
						bind:value={createOnlyName}
						placeholder="pg-data"
						class="font-mono text-[13px]"
					/>
				</FormField>
				<Button
					type="submit"
					variant="outline"
					size="sm"
					disabled={creatingVol || !createOnlyName.trim()}
				>
					{creatingVol ? 'Creating…' : 'Create volume'}
				</Button>
			</form>
			{#if createVolError}
				<p class="text-xs text-err">{createVolError}</p>
			{/if}
		</section>
	</div>

	<ConfirmDialog
		bind:open={deleteOpen}
		title={`Delete volume ${deleteTarget?.name ?? ''}?`}
		description="This permanently deletes the Podman volume and all data inside it."
		confirmLabel="Delete volume"
		confirmText={deleteTarget?.name}
		destructive
		loading={deleting}
		onConfirm={handleDeleteVolume}
	/>
{/if}
