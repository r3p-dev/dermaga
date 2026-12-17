<script lang="ts">
	import { page } from '$app/state'
	import { goto } from '$app/navigation'
	import { deleteProject, getProject, updateProject } from '#lib/api.js'
	import type {
		AppSummary,
		DatabaseSummary,
		ProjectDetailResponse,
		ProjectSummary
	} from '#lib/types/api.js'
	import { databaseStatus } from '#lib/database.js'
	import CreateDatabaseDialog from '#lib/components/organisms/CreateDatabaseDialog.svelte'
	import {
		ArrowRight,
		Database,
		FolderKanban,
		Pencil,
		Plus,
		Trash2
	} from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import ServiceIcon from '#lib/components/atoms/ServiceIcon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'

	let projectId = $derived(page.params.id ?? '')

	let detail = $state<ProjectDetailResponse | null>(null)
	let project = $derived<ProjectSummary | null>(detail?.project ?? null)
	let apps = $derived<AppSummary[]>(detail?.apps ?? [])
	let databases = $derived<DatabaseSummary[]>(detail?.databases ?? [])
	let serviceCount = $derived(apps.length + databases.length)
	let createDatabaseOpen = $state(false)
	let loading = $state(true)
	let error = $state<string | null>(null)

	let renameOpen = $state(false)
	let editName = $state('')
	let editDesc = $state('')
	let saving = $state(false)
	let renameError = $state<string | null>(null)

	let deleteOpen = $state(false)
	let deleting = $state(false)
	let deleteError = $state<string | null>(null)

	async function loadProject(id: string) {
		if (!id) return
		loading = true
		error = null
		try {
			detail = await getProject(id)
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load project'
		} finally {
			loading = false
		}
	}

	$effect(() => {
		if (projectId) {
			loadProject(projectId)
		}
	})

	function appStatus(
		app: AppSummary
	): 'running' | 'deploying' | 'failed' | 'stopped' {
		const st = (
			app.runtime?.state ||
			app.last_deployment?.status ||
			''
		).toLowerCase()
		if (st === 'running' || st === 'live' || st === 'succeeded')
			return 'running'
		if (st === 'failed' || st === 'error' || st === 'crash_loop')
			return 'failed'
		if (st === 'stopped' || st === 'inactive' || st === 'cancelled')
			return 'stopped'
		return 'deploying'
	}

	function statusLabel(
		s: 'running' | 'deploying' | 'failed' | 'stopped'
	): string {
		if (s === 'deploying') return 'Deploying'
		if (s === 'failed') return 'Failed'
		if (s === 'stopped') return 'Stopped'
		return 'Running'
	}

	function openRename() {
		if (!project) return
		editName = project.name
		editDesc = project.description || ''
		renameError = null
		renameOpen = true
	}

	async function handleRename(e: SubmitEvent) {
		e.preventDefault()
		if (!project || !editName.trim() || saving) return
		saving = true
		renameError = null
		try {
			await updateProject(project.id, {
				name: editName.trim(),
				description: editDesc.trim()
			})
			renameOpen = false
			await loadProject(project.id)
		} catch (err) {
			renameError =
				err instanceof Error ? err.message : 'Failed to rename project'
		} finally {
			saving = false
		}
	}

	async function handleDelete() {
		if (!project || deleting) return
		deleting = true
		deleteError = null
		try {
			await deleteProject(project.id, { confirm_name: project.name })
			deleteOpen = false
			goto('/')
		} catch (err) {
			deleteError =
				err instanceof Error ? err.message : 'Failed to delete project'
		} finally {
			deleting = false
		}
	}
</script>

<svelte:head>
	<title>{project?.name ?? 'Project'} &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	{#if loading}
		<Skeleton class="h-16 rounded-xl" />
		<Skeleton class="h-48 rounded-xl" />
	{:else if error || !project}
		<div
			role="alert"
			class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] text-err"
		>
			{error ?? 'Project not found'}
		</div>
	{:else}
		<div class="flex flex-wrap items-start justify-between gap-4">
			<div class="min-w-0">
				<div class="flex flex-wrap items-center gap-2.5">
					<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
						{project.name}
					</h1>
					{#if project.is_default}
						<span
							class="rounded-full border border-border bg-muted px-2.5 py-0.5 text-xs font-medium text-muted-foreground"
						>
							Default
						</span>
					{/if}
				</div>
				<p class="mt-1 text-[13px] text-muted-foreground">
					{#if project.description}
						{project.description} ·
					{/if}
					{serviceCount}
					{serviceCount === 1 ? 'service' : 'services'}
				</p>
			</div>

			<div class="flex flex-wrap items-center gap-2">
				<Button
					variant="outline"
					size="sm"
					class="gap-1.5"
					onclick={openRename}
				>
					<Pencil class="size-3.5" />
					<span>Rename</span>
				</Button>
				{#if !project.is_default}
					<Button
						variant="outline"
						size="sm"
						class="gap-1.5 text-err hover:bg-err-bg hover:text-err"
						disabled={serviceCount > 0}
						title={serviceCount > 0
							? 'Move or remove all apps and delete all databases before deleting this project'
							: 'Delete this project'}
						onclick={() => {
							deleteError = null
							deleteOpen = true
						}}
					>
						<Trash2 class="size-3.5" />
						<span>Delete</span>
					</Button>
				{/if}
				<Button
					variant="outline"
					size="sm"
					class="gap-1.5"
					onclick={() => (createDatabaseOpen = true)}
				>
					<Database class="size-3.5" />
					<span>New database</span>
				</Button>
				<Button
					href={`/apps/new?project=${encodeURIComponent(project.id)}`}
					size="sm"
					class="gap-1.5"
				>
					<Plus class="size-4" />
					<span>New app</span>
				</Button>
			</div>
		</div>

		{#if deleteError}
			<div
				role="alert"
				class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] text-err"
			>
				{deleteError}
			</div>
		{/if}

		{#if serviceCount === 0}
			<EmptyState
				title="No services in this project yet"
				description="Deploy a web service into this project or move an existing app here from its Advanced tab."
			>
				{#snippet icon()}
					<FolderKanban class="size-5" />
				{/snippet}
				{#snippet actions()}
					<Button href={`/apps/new?project=${encodeURIComponent(project.id)}`}>
						<Plus class="size-4" />
						<span>New app</span>
					</Button>
				{/snippet}
			</EmptyState>
		{:else}
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
				{#each apps as app (app.id)}
					{@const st = appStatus(app)}
					<a
						href={`/apps/${app.id}`}
						class="group flex flex-col justify-between rounded-xl border border-border bg-card p-4 shadow-(--shadow-panel) transition hover:border-foreground/25 hover:bg-hover"
					>
						<div class="flex items-start justify-between gap-3">
							<div class="flex min-w-0 items-start gap-3">
								<ServiceIcon
									kind={app.source_type === 'image' ? 'docker' : 'git'}
									size="sm"
									class="mt-0.5"
								/>
								<div class="min-w-0">
									<div class="flex flex-wrap items-center gap-1.5">
										<span
											class="truncate font-medium text-foreground group-hover:text-accent-text"
										>
											{app.name}
										</span>
										{#if app.source_type === 'image'}
											<StatusBadge label="Image" />
										{/if}
										{#if app.volume_count > 0}
											<StatusBadge label="Recreate" tone="warn" />
										{/if}
									</div>
									<div class="truncate text-xs text-muted-foreground">
										{#if app.source_type === 'image'}
											{app.image_ref || 'Container image'}
										{:else}
											{app.repo_full_name} · {app.branch}
										{/if}
									</div>
								</div>
							</div>
							<StatusBadge
								label={statusLabel(st)}
								tone={st === 'running'
									? 'ok'
									: st === 'failed'
										? 'err'
										: st === 'deploying'
											? 'warn'
											: 'muted'}
							/>
						</div>

						<div
							class="mt-4 flex items-center justify-between gap-2 border-t border-border pt-3 text-xs text-muted-foreground"
						>
							<span class="truncate font-mono">
								{app.primary_domain || 'No domain'}
							</span>
							<ArrowRight class="size-3.5 shrink-0" />
						</div>
					</a>
				{/each}
				{#each databases as db (db.id)}
					<a
						href={`/databases/${db.id}`}
						class="group flex flex-col justify-between rounded-xl border border-border bg-card p-4 shadow-(--shadow-panel) transition hover:border-foreground/25 hover:bg-hover"
					>
						<div class="flex items-start justify-between gap-3">
							<div class="flex min-w-0 items-start gap-3">
								<ServiceIcon kind="database" size="sm" class="mt-0.5" />
								<div class="min-w-0">
									<span
										class="block truncate font-medium text-foreground group-hover:text-accent-text"
									>
										{db.name}
									</span>
									<div class="truncate text-xs text-muted-foreground">
										PostgreSQL {db.version}
									</div>
								</div>
							</div>
							<StatusBadge {...databaseStatus(db)} />
						</div>
						<div
							class="mt-4 flex items-center justify-between gap-2 border-t border-border pt-3 text-xs text-muted-foreground"
						>
							<span class="truncate font-mono">{db.image_ref}</span>
							<ArrowRight class="size-3.5 shrink-0" />
						</div>
					</a>
				{/each}
			</div>
		{/if}
	{/if}
</div>

<Dialog.Root bind:open={renameOpen}>
	<Dialog.Content class="rounded-2xl border-border bg-card sm:max-w-[440px]">
		<Dialog.Header>
			<Dialog.Title class="text-base font-semibold text-foreground">
				Rename project
			</Dialog.Title>
			<Dialog.Description class="text-[13px] text-fg2">
				Update the project name or description.
			</Dialog.Description>
		</Dialog.Header>

		<form onsubmit={handleRename} class="space-y-4">
			<FormField
				label="Project name"
				forId="rename-project-name"
				error={renameError ?? undefined}
			>
				<Input id="rename-project-name" bind:value={editName} required />
			</FormField>

			<FormField label="Description (optional)" forId="rename-project-desc">
				<Input id="rename-project-desc" bind:value={editDesc} />
			</FormField>

			<Dialog.Footer class="gap-2">
				<Button
					type="button"
					variant="ghost"
					onclick={() => (renameOpen = false)}
					disabled={saving}
				>
					Cancel
				</Button>
				<Button type="submit" disabled={saving || !editName.trim()}>
					{saving ? 'Saving…' : 'Save'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>

{#if project}
	<CreateDatabaseDialog bind:open={createDatabaseOpen} projectId={project.id} />
{/if}

{#if project && !project.is_default}
	<ConfirmDialog
		bind:open={deleteOpen}
		title={`Delete ${project.name}?`}
		description="This permanently deletes the empty project. Type the project name to confirm."
		confirmLabel="Delete project"
		destructive={true}
		confirmText={project.name}
		loading={deleting}
		onConfirm={handleDelete}
	/>
{/if}
