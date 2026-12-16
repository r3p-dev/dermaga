<script lang="ts">
	import { goto } from '$app/navigation'
	import { getContext } from 'svelte'
	import {
		deleteApp,
		listProjects,
		moveApp,
		updateAppSettings
	} from '#lib/api.js'
	import type { AppDetailResponse, ProjectSummary } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import HeaderListEditor from '#lib/components/organisms/HeaderListEditor.svelte'

	const ctx = getContext<{
		readonly app: AppDetailResponse | null
		refresh: () => Promise<void>
	}>('appWorkspace')

	let app = $derived(ctx.app)

	let branch = $state('main')
	let containerfilePath = $state('Containerfile')
	let buildContext = $state('.')
	let port = $state('3000')
	let healthType = $state('http')
	let healthPath = $state('/health')
	let healthCmd = $state('')
	let memoryLimit = $state('')
	let cpuLimit = $state('')
	let watchPaths = $state('')
	let initializedAppId = $state('')

	let saving = $state(false)
	let saveError = $state<string | null>(null)
	let savedMsg = $state<string | null>(null)

	let deleteOpen = $state(false)
	let deleting = $state(false)

	let projects = $state<ProjectSummary[]>([])
	let targetProjectId = $state('')
	let moving = $state(false)
	let moveError = $state<string | null>(null)
	let moveMsg = $state<string | null>(null)

	$effect(() => {
		listProjects()
			.then((res) => {
				projects = res.projects || []
			})
			.catch(() => {})
	})

	$effect(() => {
		if (app && app.id !== initializedAppId) {
			initializedAppId = app.id
			targetProjectId = app.project_id || 'prj_default'
			branch = app.branch
			containerfilePath = app.containerfile_path
			buildContext = app.build_context
			port = String(app.port)
			healthType = app.health_type
			healthPath = app.health_path
			healthCmd = app.health_cmd
			memoryLimit = app.memory_limit || ''
			cpuLimit = app.cpu_limit || ''
			watchPaths = app.watch_paths || ''
		}
	})

	async function handleSaveGeneral(e: SubmitEvent) {
		e.preventDefault()
		if (!app) return
		saving = true
		saveError = null
		savedMsg = null
		try {
			await updateAppSettings(app.id, {
				branch: branch.trim(),
				containerfile_path: containerfilePath.trim(),
				build_context: buildContext.trim(),
				port: Number(port) || app.port,
				health_type: healthType,
				health_path: healthPath.trim(),
				health_cmd: healthCmd.trim(),
				health_timeout_sec: app.health_timeout_sec,
				health_consecutive: app.health_consecutive,
				memory_limit: memoryLimit.trim(),
				cpu_limit: cpuLimit.trim(),
				pids_limit: app.pids_limit,
				read_only_root: app.read_only_root,
				add_capabilities: app.add_capabilities || [],
				auto_deploy: app.auto_deploy,
				watch_paths: watchPaths
			})
			await ctx.refresh()
			savedMsg = 'Settings saved.'
		} catch (err) {
			saveError = err instanceof Error ? err.message : 'Failed to save settings'
		} finally {
			saving = false
		}
	}

	async function handleMoveProject(e: SubmitEvent) {
		e.preventDefault()
		if (
			!app ||
			!targetProjectId ||
			targetProjectId === app.project_id ||
			moving
		)
			return
		moving = true
		moveError = null
		moveMsg = null
		try {
			const res = await moveApp(app.id, { project_id: targetProjectId })
			await ctx.refresh()
			moveMsg = `Moved to ${res.project_name}. No redeploy or domain change occurred.`
		} catch (err) {
			moveError = err instanceof Error ? err.message : 'Failed to move app'
		} finally {
			moving = false
		}
	}

	async function handleDelete() {
		if (!app) return
		deleting = true
		try {
			await deleteApp(app.id, { confirm_name: app.name })
			deleteOpen = false
			goto('/')
		} catch (err) {
			saveError =
				err instanceof Error ? err.message : 'Failed to delete service'
		} finally {
			deleting = false
		}
	}
</script>

{#if app}
	<div class="space-y-8">
		<!-- General -->
		<form
			onsubmit={handleSaveGeneral}
			class="space-y-5 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<div>
				<h2 class="text-sm font-semibold text-foreground">Build &amp; run</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					Source branch, Containerfile, health check, and resource limits.
				</p>
			</div>

			{#if saveError}
				<div
					class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
				>
					{saveError}
				</div>
			{/if}
			{#if savedMsg}
				<div
					class="rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok"
				>
					{savedMsg}
				</div>
			{/if}

			<div class="grid grid-cols-1 gap-4 md:grid-cols-2">
				<FormField label="Branch" forId="adv-branch">
					<Input
						id="adv-branch"
						bind:value={branch}
						class="font-mono text-[13px]"
					/>
				</FormField>
				<FormField label="Port" forId="adv-port">
					<Input
						id="adv-port"
						type="number"
						bind:value={port}
						class="font-mono text-[13px]"
					/>
				</FormField>
				<FormField label="Containerfile path" forId="adv-cf">
					<Input
						id="adv-cf"
						bind:value={containerfilePath}
						class="font-mono text-[13px]"
					/>
				</FormField>
				<FormField label="Build context" forId="adv-ctx">
					<Input
						id="adv-ctx"
						bind:value={buildContext}
						class="font-mono text-[13px]"
					/>
				</FormField>
				<FormField label="Health check type" forId="adv-ht">
					<select
						id="adv-ht"
						bind:value={healthType}
						class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground"
					>
						<option value="http">HTTP GET</option>
						<option value="cmd">Command</option>
						<option value="none">None</option>
					</select>
				</FormField>
				{#if healthType === 'http'}
					<FormField label="Health path" forId="adv-hp">
						<Input
							id="adv-hp"
							bind:value={healthPath}
							class="font-mono text-[13px]"
						/>
					</FormField>
				{:else if healthType === 'cmd'}
					<FormField label="Health command" forId="adv-hc">
						<Input
							id="adv-hc"
							bind:value={healthCmd}
							class="font-mono text-[13px]"
						/>
					</FormField>
				{/if}
				<FormField
					label="Memory limit"
					forId="adv-mem"
					hint="e.g. 512m, 2g (empty = default)"
				>
					<Input
						id="adv-mem"
						bind:value={memoryLimit}
						placeholder="512m"
						class="font-mono text-[13px]"
					/>
				</FormField>
				<FormField
					label="CPU limit"
					forId="adv-cpu"
					hint="e.g. 1.0, 0.5 (empty = default)"
				>
					<Input
						id="adv-cpu"
						bind:value={cpuLimit}
						placeholder="1.0"
						class="font-mono text-[13px]"
					/>
				</FormField>
			</div>

			<div class="space-y-1.5">
				<label
					for="set-watch"
					class="block text-xs font-medium text-foreground"
				>
					Watch paths
				</label>
				<textarea
					id="set-watch"
					bind:value={watchPaths}
					rows={3}
					aria-describedby="set-watch-help"
					placeholder="web/&#10;Containerfile"
					class="w-full rounded-md border border-input bg-card px-3 py-2 font-mono text-xs text-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
				></textarea>
				<p id="set-watch-help" class="text-xs text-muted-foreground">
					One pattern per line. A trailing / means the whole folder.
				</p>
			</div>

			<div class="flex justify-end border-t border-border pt-4">
				<Button type="submit" size="sm" disabled={saving}>
					{saving ? 'Saving…' : 'Save settings'}
				</Button>
			</div>
		</form>

		<!-- Headers & middleware -->
		<HeaderListEditor appId={app.id} />

		<!-- Project -->
		<form
			onsubmit={handleMoveProject}
			class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
		>
			<div>
				<h2 class="text-sm font-semibold text-foreground">Project</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					Moving an app changes only its project grouping. No redeploy,
					container restart, or domain/route change happens.
				</p>
			</div>

			{#if moveError}
				<div
					role="alert"
					class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-[13px] text-err"
				>
					{moveError}
				</div>
			{/if}
			{#if moveMsg}
				<div
					class="rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-[13px] text-ok"
				>
					{moveMsg}
				</div>
			{/if}

			<div class="flex flex-wrap items-end gap-3">
				<FormField
					label="Project"
					forId="move-app-project"
					class="min-w-56 flex-1"
				>
					<select
						id="move-app-project"
						bind:value={targetProjectId}
						class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
					>
						{#each projects as p (p.id)}
							<option value={p.id}>{p.name}</option>
						{/each}
					</select>
				</FormField>
				<Button
					type="submit"
					size="sm"
					variant="outline"
					disabled={moving ||
						!targetProjectId ||
						targetProjectId === app.project_id}
				>
					{moving ? 'Moving…' : 'Move app'}
				</Button>
			</div>
		</form>

		<!-- Danger zone -->
		<section
			class="rounded-xl border border-err/30 bg-card p-6 shadow-(--shadow-panel)"
		>
			<h2 class="text-sm font-semibold text-err">Danger zone</h2>
			<p class="mt-1 text-[13px] text-fg2">
				Permanently delete <span class="font-mono font-medium text-foreground">
					{app.name}
				</span>, its containers, and its routing rules.
			</p>
			<div class="mt-4">
				<Button
					variant="destructive"
					size="sm"
					onclick={() => (deleteOpen = true)}
				>
					Delete service
				</Button>
			</div>
		</section>
	</div>

	<ConfirmDialog
		bind:open={deleteOpen}
		title={`Delete service ${app.name}?`}
		description="This stops the running container and removes all deployment history for this service."
		confirmLabel="Delete service"
		confirmText={app.name}
		destructive
		loading={deleting}
		onConfirm={handleDelete}
	/>
{/if}
