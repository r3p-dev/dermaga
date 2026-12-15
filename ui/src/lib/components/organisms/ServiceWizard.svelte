<script lang="ts">
	import { goto } from '$app/navigation'
	import {
		createApp,
		getGitHubStatus,
		inspectRepo,
		listRepoBranches
	} from '#lib/api.js'
	import type {
		GitHubStatusResponse,
		RepoInspectResponse
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Box, Database, GitBranch, Layers, Loader2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import * as Tabs from '#lib/components/ui/tabs/index.js'
	import FormField from '../molecules/FormField.svelte'
	import StatusBadge from '../atoms/StatusBadge.svelte'

	let {
		projectId = 'default',
		initialKind = 'github'
	}: {
		projectId?: string
		initialKind?: 'github' | 'docker' | 'database'
	} = $props()

	let kind = $state<'github' | 'docker' | 'database'>('github')
	let ghStatus = $state<GitHubStatusResponse | null>(null)
	let loadingGh = $state(true)
	let loadError = $state<string | null>(null)

	$effect(() => {
		kind = initialKind
	})

	// GitHub app fields
	let selectedRepo = $state('')
	let appName = $state('')
	let branches = $state<string[]>([])
	let branch = $state('main')
	let loadingBranches = $state(false)
	let inspecting = $state(false)
	let inspection = $state<RepoInspectResponse | null>(null)
	let containerfilePath = $state('Containerfile')
	let buildContext = $state('.')
	let port = $state('3000')
	let healthType = $state<'http' | 'cmd' | 'none'>('http')
	let healthPath = $state('/health')
	let healthCmd = $state('')
	let domain = $state('')

	// Docker image fields
	let dockerImage = $state('')
	let dockerName = $state('')
	let dockerPort = $state('8080')
	let dockerDomain = $state('')

	// Database fields
	let dbEngine = $state('postgres:17')
	let dbName = $state('db')
	let dbStorageGb = $state('10')

	let submitting = $state(false)
	let submitError = $state<string | null>(null)

	function deriveAppName(repoFull: string): string {
		const parts = repoFull.split('/')
		return (parts[1] || parts[0] || '')
			.toLowerCase()
			.replace(/[^a-z0-9-]/g, '-')
			.replace(/^-+|-+$/g, '')
			.slice(0, 32)
	}

	async function selectRepo(fullName: string, defaultBranch = 'main') {
		selectedRepo = fullName
		if (!appName) appName = deriveAppName(fullName)
		branch = defaultBranch
		const [owner, repo] = fullName.split('/')
		if (!owner || !repo) return

		loadingBranches = true
		try {
			const res = await listRepoBranches(owner, repo)
			branches = res.branches || [defaultBranch]
			if (!branches.includes(branch) && branches.length > 0) {
				branch = branches[0]
			}
			await runInspect(owner, repo, branch)
		} catch {
			branches = [defaultBranch]
		} finally {
			loadingBranches = false
		}
	}

	async function runInspect(owner: string, repo: string, targetBranch: string) {
		inspecting = true
		try {
			const res = await inspectRepo(owner, repo, targetBranch)
			inspection = res
			if (res.has_containerfile && res.containerfile) {
				containerfilePath = res.containerfile
				if (res.build_context) buildContext = res.build_context
				if (res.suggested_port) {
					port = String(res.suggested_port)
				}
			}
		} catch {
			inspection = null
		} finally {
			inspecting = false
		}
	}

	onMount(async () => {
		try {
			ghStatus = await getGitHubStatus()
			if (ghStatus.repositories?.length > 0) {
				const first = ghStatus.repositories[0]
				await selectRepo(first.full_name, first.default_branch)
			}
		} catch (err) {
			loadError = err instanceof Error ? err.message : 'Failed to load GitHub status'
		} finally {
			loadingGh = false
		}
	})

	async function handleCreateGitHubApp(e: SubmitEvent) {
		e.preventDefault()
		if (!selectedRepo || !appName.trim()) return
		submitting = true
		submitError = null
		try {
			const res = await createApp({
				name: appName.trim(),
				repo_full_name: selectedRepo,
				branch,
				containerfile_path: containerfilePath.trim() || 'Containerfile',
				build_context: buildContext.trim() || '.',
				port: Number(port) || 3000,
				health_type: healthType,
				health_path: healthType === 'http' ? healthPath.trim() || '/health' : '',
				health_cmd: healthType === 'cmd' ? healthCmd.trim() : '',
				health_timeout_sec: 30,
				health_consecutive: 3,
				domain: domain.trim(),
				env: []
			})
			if (!res.ok || !res.data) {
				submitError = res.error || 'Failed to create service'
				return
			}
			if (res.data.deployment?.id) {
				goto(`/deployments/${encodeURIComponent(res.data.deployment.id)}`)
			} else {
				goto(`/apps/${encodeURIComponent(res.data.app.id)}`)
			}
		} catch (err) {
			submitError = err instanceof Error ? err.message : 'Failed to create service'
		} finally {
			submitting = false
		}
	}

	function handleCreateDocker(e: SubmitEvent) {
		e.preventDefault()
		if (!dockerName.trim() || !dockerImage.trim()) return
		goto(`/projects/${encodeURIComponent(projectId)}`)
	}

	function handleCreateDatabase(e: SubmitEvent) {
		e.preventDefault()
		if (!dbName.trim()) return
		goto(`/databases/${encodeURIComponent(dbName.trim())}`)
	}
</script>

<div class="space-y-6">
	<div>
		<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
			Add a service
		</h1>
		<p class="mt-0.5 text-[13px] text-muted-foreground">
			Deploy from a GitHub repository, pull a Docker image, or provision a database in <span class="font-medium text-foreground">{projectId}</span>.
		</p>
	</div>

	<Tabs.Root bind:value={kind}>
		<Tabs.List class="grid w-full max-w-md grid-cols-3">
			<Tabs.Trigger value="github" class="gap-1.5 text-[13px]">
				<Box class="size-3.5" />
				<span>GitHub</span>
			</Tabs.Trigger>
			<Tabs.Trigger value="docker" class="gap-1.5 text-[13px]">
				<Layers class="size-3.5" />
				<span>Docker image</span>
			</Tabs.Trigger>
			<Tabs.Trigger value="database" class="gap-1.5 text-[13px]">
				<Database class="size-3.5" />
				<span>Database</span>
			</Tabs.Trigger>
		</Tabs.List>

		<!-- GitHub Source -->
		<Tabs.Content value="github" class="mt-5">
			{#if loadingGh}
				<div class="flex items-center gap-2 rounded-xl border border-border bg-card p-6 text-[13px] text-muted-foreground">
					<Loader2 class="size-4 animate-spin" />
					<span>Loading GitHub repositories…</span>
				</div>
			{:else if loadError}
				<div class="rounded-xl border border-err/25 bg-err-bg p-4 text-[13px] text-err">
					{loadError}
				</div>
			{:else if !ghStatus?.connected}
				<div class="rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)">
					<h2 class="text-sm font-semibold text-foreground">Connect GitHub first</h2>
					<p class="mt-1 text-[13px] text-fg2">
						Link your GitHub App in Settings to pick a repository and enable automatic deploys on push.
					</p>
					<div class="mt-4">
						<Button href="/settings/github">Connect GitHub</Button>
					</div>
				</div>
			{:else}
				<form
					onsubmit={handleCreateGitHubApp}
					class="space-y-5 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
				>
					{#if submitError}
						<div class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err">
							{submitError}
						</div>
					{/if}

					<div class="grid grid-cols-1 gap-4 md:grid-cols-2">
						<FormField label="Repository" forId="svc-repo" required>
							<select
								id="svc-repo"
								value={selectedRepo}
								onchange={(e) => selectRepo((e.currentTarget as HTMLSelectElement).value)}
								class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
							>
								{#each ghStatus.repositories as r (r.full_name)}
									<option value={r.full_name}>{r.full_name}</option>
								{/each}
							</select>
						</FormField>

						<FormField label="Branch" forId="svc-branch" required>
							<div class="relative">
								<select
									id="svc-branch"
									bind:value={branch}
									disabled={loadingBranches}
									class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
								>
									{#each branches as b (b)}
										<option value={b}>{b}</option>
									{/each}
								</select>
								<GitBranch class="pointer-events-none absolute top-1/2 right-8 size-3.5 -translate-y-1/2 text-muted-foreground" />
							</div>
						</FormField>

						<FormField
							label="Service name"
							forId="svc-name"
							hint="Lowercase letters, digits, and dashes."
							required
						>
							<Input
								id="svc-name"
								bind:value={appName}
								placeholder="web"
								class="font-mono text-[13px]"
								required
							/>
						</FormField>

						<FormField
							label="Primary domain"
							forId="svc-domain"
							hint="Optional. Leave blank to deploy on internal network only."
						>
							<Input
								id="svc-domain"
								bind:value={domain}
								placeholder="app.example.com"
								class="font-mono text-[13px]"
							/>
						</FormField>

						<FormField label="Containerfile" forId="svc-containerfile">
							<Input
								id="svc-containerfile"
								bind:value={containerfilePath}
								placeholder="Containerfile"
								class="font-mono text-[13px]"
							/>
						</FormField>

						<FormField label="Port" forId="svc-port" required>
							<Input
								id="svc-port"
								type="number"
								bind:value={port}
								placeholder="3000"
								class="font-mono text-[13px]"
								required
							/>
						</FormField>
					</div>

					{#if inspecting}
						<div class="flex items-center gap-2 text-xs text-muted-foreground">
							<Loader2 class="size-3.5 animate-spin" />
							<span>Inspecting repository for Containerfile…</span>
						</div>
					{:else if inspection?.has_containerfile && inspection.containerfile}
						<div class="flex items-center gap-2 text-xs text-fg2">
							<StatusBadge label="Containerfile detected" tone="ok" />
							<span class="font-mono">{inspection.containerfile}</span>
						</div>
					{/if}

					<div class="grid grid-cols-1 gap-4 border-t border-border pt-4 md:grid-cols-2">
						<FormField label="Health check" forId="svc-health-type">
							<select
								id="svc-health-type"
								bind:value={healthType}
								class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
							>
								<option value="http">HTTP GET</option>
								<option value="cmd">Command</option>
								<option value="none">None</option>
							</select>
						</FormField>

						{#if healthType === 'http'}
							<FormField label="Health check path" forId="svc-health-path">
								<Input
									id="svc-health-path"
									bind:value={healthPath}
									placeholder="/health"
									class="font-mono text-[13px]"
								/>
							</FormField>
						{:else if healthType === 'cmd'}
							<FormField label="Health check command" forId="svc-health-cmd">
								<Input
									id="svc-health-cmd"
									bind:value={healthCmd}
									placeholder="curl -f http://localhost:3000/health"
									class="font-mono text-[13px]"
								/>
							</FormField>
						{/if}
					</div>

					<div class="flex items-center justify-end gap-2 border-t border-border pt-4">
						<Button variant="ghost" href={`/projects/${projectId}`}>Cancel</Button>
						<Button type="submit" disabled={submitting || !appName.trim() || !selectedRepo}>
							{submitting ? 'Creating & deploying…' : 'Create & deploy'}
						</Button>
					</div>
				</form>
			{/if}
		</Tabs.Content>

		<!-- Docker Image Source -->
		<Tabs.Content value="docker" class="mt-5">
			<form
				onsubmit={handleCreateDocker}
				class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
			>
				<div class="grid grid-cols-1 gap-4 md:grid-cols-2">
					<FormField
						label="Image reference"
						forId="docker-image"
						hint="Public or GHCR image with tag."
						required
					>
						<Input
							id="docker-image"
							bind:value={dockerImage}
							placeholder="ghcr.io/org/worker:latest"
							class="font-mono text-[13px]"
							required
						/>
					</FormField>
					<FormField label="Service name" forId="docker-name" required>
						<Input
							id="docker-name"
							bind:value={dockerName}
							placeholder="worker"
							class="font-mono text-[13px]"
							required
						/>
					</FormField>
					<FormField label="Port" forId="docker-port">
						<Input
							id="docker-port"
							bind:value={dockerPort}
							placeholder="8080"
							class="font-mono text-[13px]"
						/>
					</FormField>
					<FormField label="Domain (optional)" forId="docker-domain">
						<Input
							id="docker-domain"
							bind:value={dockerDomain}
							placeholder="worker.example.com"
							class="font-mono text-[13px]"
						/>
					</FormField>
				</div>
				<div class="flex items-center justify-end gap-2 border-t border-border pt-4">
					<Button variant="ghost" href={`/projects/${projectId}`}>Cancel</Button>
					<Button type="submit" disabled={!dockerImage.trim() || !dockerName.trim()}>
						Add Docker service
					</Button>
				</div>
			</form>
		</Tabs.Content>

		<!-- Database Source -->
		<Tabs.Content value="database" class="mt-5">
			<form
				onsubmit={handleCreateDatabase}
				class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
			>
				<div class="grid grid-cols-1 gap-4 md:grid-cols-3">
					<FormField label="Engine" forId="db-engine" required>
						<select
							id="db-engine"
							bind:value={dbEngine}
							class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
						>
							<option value="postgres:17">PostgreSQL 17</option>
							<option value="postgis/postgis:17-3.5">PostgreSQL 17 + PostGIS</option>
							<option value="redis:7">Redis 7</option>
							<option value="valkey/valkey:8">Valkey 8</option>
						</select>
					</FormField>
					<FormField label="Service name" forId="db-name" required>
						<Input
							id="db-name"
							bind:value={dbName}
							placeholder="db"
							class="font-mono text-[13px]"
							required
						/>
					</FormField>
					<FormField label="Storage limit (GB)" forId="db-storage">
						<Input
							id="db-storage"
							type="number"
							bind:value={dbStorageGb}
							placeholder="10"
							class="font-mono text-[13px]"
						/>
					</FormField>
				</div>
				<div class="flex items-center justify-end gap-2 border-t border-border pt-4">
					<Button variant="ghost" href={`/projects/${projectId}`}>Cancel</Button>
					<Button type="submit" disabled={!dbName.trim()}>
						Provision database
					</Button>
				</div>
			</form>
		</Tabs.Content>
	</Tabs.Root>
</div>
