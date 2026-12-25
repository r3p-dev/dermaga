<script lang="ts">
	import { goto } from '$app/navigation'
	import { page } from '$app/state'
	import {
		checkDomainDNS,
		createApp,
		getGitHubStatus,
		inspectImage,
		inspectRepo,
		listProjects,
		listRepoBranches
	} from '#lib/api.js'
	import type {
		DomainCheckResponse,
		GitHubStatusResponse,
		InspectImageResponse,
		ProjectSummary,
		RepoInspectResponse
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { GitBranch, Loader2, Plus, Trash2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '../molecules/FormField.svelte'
	import StatusBadge from '../atoms/StatusBadge.svelte'

	let ghStatus = $state<GitHubStatusResponse | null>(null)
	let loadingGh = $state(true)
	let loadError = $state<string | null>(null)

	// Source selector (IMG-5)
	let sourceType = $state<'github' | 'image'>('github')

	// GitHub app fields
	let projects = $state<ProjectSummary[]>([])
	let projectId = $state('prj_default')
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
	let internalOnly = $state(false)
	let skipDeploy = $state(false)
	let skipDeployTouched = $state(false)
	let checkingDns = $state(false)
	let dnsResult = $state<DomainCheckResponse | null>(null)
	let envVars = $state<
		{ key: string; value: string; runtime: boolean; build_time: boolean }[]
	>([])
	let hasBuildTime = $derived(
		sourceType === 'github' && envVars.some((e) => e.build_time)
	)

	// Image source fields (IMG-1..IMG-5)
	let imageRefInput = $state('')
	let inspectingImage = $state(false)
	let imageInspectError = $state<string | null>(null)
	let imageInspection = $state<InspectImageResponse | null>(null)

	function deriveImageAppName(ref: string): string {
		const base = (ref.split('@')[0] || '').split(':')[0] || ''
		const seg = base.split('/').filter(Boolean).pop() || ''
		return seg
			.toLowerCase()
			.replace(/[^a-z0-9-]/g, '-')
			.replace(/^-+|-+$/g, '')
			.slice(0, 32)
	}

	async function handleInspectImage() {
		const raw = imageRefInput.trim()
		if (!raw) return
		inspectingImage = true
		imageInspectError = null
		imageInspection = null
		try {
			const res = await inspectImage(raw)
			imageInspection = res
			if (!appName.trim()) {
				appName = deriveImageAppName(res.image_ref)
			}
			if (res.suggested_port && res.suggested_port > 0) {
				port = String(res.suggested_port)
			} else {
				port = ''
			}
		} catch (err) {
			imageInspectError =
				err instanceof Error ? err.message : 'Failed to inspect image'
		} finally {
			inspectingImage = false
		}
	}

	async function handleCheckDns() {
		const host = domain.trim()
		if (!host) return
		checkingDns = true
		dnsResult = null
		try {
			dnsResult = await checkDomainDNS({ domain: host })
		} catch {
			dnsResult = null
		} finally {
			checkingDns = false
		}
	}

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
		} catch {
			branches = [defaultBranch]
		} finally {
			loadingBranches = false
		}
		await runInspect(owner, repo, branch)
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
			const [gh, prjRes] = await Promise.all([
				getGitHubStatus(),
				listProjects().catch(() => ({ projects: [] }))
			])
			ghStatus = gh
			projects = prjRes.projects || []
			const qProject = page.url.searchParams.get('project')
			if (qProject && projects.some((p) => p.id === qProject)) {
				projectId = qProject
			} else if (
				projects.length > 0 &&
				!projects.some((p) => p.id === projectId)
			) {
				projectId = projects[0].id
			}
			if (ghStatus.repositories?.length > 0) {
				const first = ghStatus.repositories[0]
				await selectRepo(first.full_name, first.default_branch)
			} else if (!ghStatus.connected) {
				sourceType = 'image'
				port = ''
				if (!skipDeployTouched) skipDeploy = true
			}
		} catch (err) {
			loadError =
				err instanceof Error ? err.message : 'Failed to load GitHub status'
		} finally {
			loadingGh = false
		}
	})

	async function handleCreateGitHubApp(e: SubmitEvent) {
		e.preventDefault()
		if (!appName.trim()) return
		if (sourceType === 'github' && !selectedRepo) return
		if (sourceType === 'image' && !imageRefInput.trim()) return
		submitting = true
		submitError = null
		try {
			let inspected = imageInspection
			if (sourceType === 'image' && !inspected) {
				inspected = await inspectImage(imageRefInput.trim())
				imageInspection = inspected
			}
			const parsedPort = Number(port)
			if (!parsedPort || parsedPort < 1 || parsedPort > 65535) {
				submitError = 'Port is required (1–65535)'
				return
			}
			const res = await createApp({
				name: appName.trim(),
				project_id: projectId,
				source_type: sourceType,
				image_ref: sourceType === 'image' ? inspected?.image_ref : undefined,
				image_digest: sourceType === 'image' ? inspected?.digest : undefined,
				repo_full_name: sourceType === 'github' ? selectedRepo : '',
				branch: sourceType === 'github' ? branch : '',
				containerfile_path:
					sourceType === 'github'
						? containerfilePath.trim() || 'Containerfile'
						: '',
				build_context:
					sourceType === 'github' ? buildContext.trim() || '.' : '',
				port: parsedPort,
				health_type: healthType,
				health_path:
					healthType === 'http' ? healthPath.trim() || '/health' : '',
				health_cmd: healthType === 'cmd' ? healthCmd.trim() : '',
				health_timeout_sec: 30,
				health_consecutive: 3,
				domain: internalOnly ? '' : domain.trim(),
				internal_only: internalOnly,
				skip_deploy: skipDeploy,
				env: envVars
					.filter((ev) => ev.key.trim().length > 0)
					.map((ev) => ({
						key: ev.key.trim(),
						value: ev.value,
						runtime: ev.runtime,
						build_time: sourceType === 'github' ? ev.build_time : false
					}))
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
			submitError =
				err instanceof Error ? err.message : 'Failed to create service'
		} finally {
			submitting = false
		}
	}
</script>

<div class="space-y-6">
	<div>
		<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
			New app
		</h1>
		<p class="mt-0.5 text-[13px] text-muted-foreground">
			Deploy a web app from a GitHub repository with automatic builds and HTTPS.
		</p>
	</div>

	<div class="mt-5">
		{#if loadingGh}
			<div
				class="flex items-center gap-2 rounded-xl border border-border bg-card p-6 text-[13px] text-muted-foreground"
			>
				<Loader2 class="size-4 animate-spin" />
				<span>Loading GitHub repositories…</span>
			</div>
		{:else if loadError}
			<div
				class="rounded-xl border border-err/25 bg-err-bg p-4 text-[13px] text-err"
			>
				{loadError}
			</div>
		{:else}
			<div class="mb-4 flex gap-2" role="tablist" aria-label="App source">
				<Button
					type="button"
					role="tab"
					aria-selected={sourceType === 'github'}
					variant={sourceType === 'github' ? 'default' : 'outline'}
					size="sm"
					onclick={() => {
						sourceType = 'github'
						if (!port) port = '3000'
						if (!skipDeployTouched) skipDeploy = false
					}}
				>
					GitHub repository
				</Button>
				<Button
					type="button"
					role="tab"
					aria-selected={sourceType === 'image'}
					variant={sourceType === 'image' ? 'default' : 'outline'}
					size="sm"
					onclick={() => {
						sourceType = 'image'
						if (!imageInspection?.suggested_port) port = ''
						if (!skipDeployTouched) skipDeploy = true
					}}
				>
					Public container image
				</Button>
			</div>

			{#if sourceType === 'github' && !ghStatus?.connected}
				<div
					class="rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
				>
					<h2 class="text-sm font-semibold text-foreground">
						Connect GitHub first
					</h2>
					<p class="mt-1 text-[13px] text-fg2">
						Link your GitHub App in Settings to pick a repository and enable
						automatic deploys on push, or switch to Public container image
						above.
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
					{#if projects.length > 0}
						<FormField label="Project" forId="wiz-project">
							<select
								id="wiz-project"
								bind:value={projectId}
								class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
							>
								{#each projects as p (p.id)}
									<option value={p.id}>{p.name}</option>
								{/each}
							</select>
						</FormField>
					{/if}
					{#if submitError}
						<div
							class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
						>
							{submitError}
						</div>
					{/if}

					{#if sourceType === 'github'}
						{#if inspection && !inspection.has_containerfile}
							<div
								class="rounded-lg border border-warn/25 bg-warn-bg px-3 py-2 text-xs text-warn"
							>
								No Containerfile or Dockerfile found in this repository. Add one
								or specify its path below before deploying.
							</div>
						{/if}
						{#if inspection?.has_submodules}
							<div
								class="rounded-lg border border-warn/25 bg-warn-bg px-3 py-2 text-xs text-warn"
							>
								Git submodules (.gitmodules) are not cloned during builds.
							</div>
						{/if}
					{/if}

					<div class="grid grid-cols-1 gap-4 md:grid-cols-2">
						{#if sourceType === 'github'}
							<FormField label="Repository" forId="svc-repo" required>
								<select
									id="svc-repo"
									value={selectedRepo}
									onchange={(e) =>
										selectRepo((e.currentTarget as HTMLSelectElement).value)}
									class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
								>
									{#each ghStatus?.repositories ?? [] as r (r.full_name)}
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
									<GitBranch
										class="pointer-events-none absolute top-1/2 right-8 size-3.5 -translate-y-1/2 text-muted-foreground"
									/>
								</div>
							</FormField>
						{:else}
							<div class="md:col-span-2">
								<FormField
									label="Public container image"
									forId="svc-image-ref"
									hint="e.g. caddy:2.9.1-alpine or registry.example.com/org/app:v1"
									required
								>
									<div class="flex items-center gap-2">
										<Input
											id="svc-image-ref"
											bind:value={imageRefInput}
											oninput={() => {
												imageInspection = null
												imageInspectError = null
											}}
											placeholder="nginx:1.27-alpine"
											class="flex-1 font-mono text-[13px]"
											required
										/>
										<Button
											type="button"
											variant="outline"
											size="sm"
											disabled={inspectingImage || !imageRefInput.trim()}
											onclick={handleInspectImage}
										>
											{inspectingImage ? 'Inspecting…' : 'Inspect'}
										</Button>
									</div>
								</FormField>
								{#if imageInspectError}
									<p class="mt-1.5 text-xs text-err">{imageInspectError}</p>
								{:else if imageInspection}
									<div
										class="mt-2 rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs"
									>
										<div class="flex flex-wrap items-center gap-2">
											<StatusBadge label="Digest pinned" tone="ok" />
											<span class="font-mono text-foreground">
												{imageInspection.image_ref}
											</span>
										</div>
										<div
											class="mt-1 font-mono text-[11px] text-muted-foreground"
										>
											{imageInspection.digest}
										</div>
									</div>
								{/if}
							</div>
						{/if}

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
							hint={internalOnly
								? 'Internal only: reachable on the server network, no public domain or HTTPS route.'
								: 'Required unless Internal only is checked.'}
							required={!internalOnly}
						>
							<div class="flex items-center gap-2">
								<Input
									id="svc-domain"
									bind:value={domain}
									disabled={internalOnly}
									placeholder={internalOnly
										? 'Internal only'
										: 'app.example.com'}
									class="flex-1 font-mono text-[13px]"
								/>
								<Button
									type="button"
									variant="outline"
									size="sm"
									onclick={handleCheckDns}
									disabled={internalOnly || checkingDns || !domain.trim()}
								>
									{checkingDns ? 'Checking…' : 'Check DNS'}
								</Button>
							</div>
							<label class="mt-2 flex items-center gap-2 text-xs text-fg2">
								<input
									id="svc-internal-only"
									type="checkbox"
									bind:checked={internalOnly}
									onchange={() => {
										if (internalOnly) {
											domain = ''
											dnsResult = null
										}
									}}
									class="size-3.5 rounded border-input accent-primary"
								/>
								<span>Internal only (no domain or public route)</span>
							</label>
							{#if !internalOnly && dnsResult}
								<p class="mt-1 text-xs text-fg2">
									{#if dnsResult.matches}
										DNS matches this server.
									{:else}
										DNS does not point to this server yet.
									{/if}
								</p>
							{/if}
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

					{#if sourceType === 'github'}
						{#if inspecting}
							<div
								class="flex items-center gap-2 text-xs text-muted-foreground"
							>
								<Loader2 class="size-3.5 animate-spin" />
								<span>Inspecting repository for Containerfile…</span>
							</div>
						{:else if inspection?.has_containerfile && inspection.containerfile}
							<div class="flex items-center gap-2 text-xs text-fg2">
								<StatusBadge label="Containerfile detected" tone="ok" />
								<span class="font-mono">{inspection.containerfile}</span>
							</div>
						{/if}
					{/if}

					<div
						class="grid grid-cols-1 gap-4 border-t border-border pt-4 md:grid-cols-2"
					>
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

					<div class="space-y-3 border-t border-border pt-4">
						<div class="flex items-center justify-between">
							<div>
								<div class="text-xs font-medium text-foreground">
									Environment variables
								</div>
								<p class="text-[11px] text-muted-foreground">
									Optional key/value pairs passed to the container.
								</p>
							</div>
							<Button
								type="button"
								variant="outline"
								size="sm"
								onclick={() =>
									(envVars = [
										...envVars,
										{ key: '', value: '', runtime: true, build_time: false }
									])}
								class="gap-1.5 text-xs"
							>
								<Plus class="size-3.5" />
								<span>Add variable</span>
							</Button>
						</div>
						{#if hasBuildTime}
							<div
								role="note"
								class="rounded-lg border border-warn/25 bg-warn-bg px-3 py-2 text-xs text-warn"
							>
								Build-time variables warning: build-time values are baked into
								image layers and are not masked in build args.
							</div>
						{/if}
						{#each envVars as row, idx (idx)}
							<div class="flex flex-wrap items-center gap-2">
								<Input
									id={`env-key-${idx}`}
									bind:value={row.key}
									placeholder="KEY"
									class="h-8 flex-1 font-mono text-xs"
								/>
								<Input
									id={`env-val-${idx}`}
									bind:value={row.value}
									placeholder="value"
									class="h-8 flex-1 font-mono text-xs"
								/>
								{#if sourceType === 'github'}
									<label class="flex items-center gap-1.5 text-xs text-fg2">
										<input
											type="checkbox"
											bind:checked={row.build_time}
											class="size-3.5 rounded border-input accent-primary"
										/>
										<span>Build time</span>
									</label>
								{/if}
								<Button
									type="button"
									variant="ghost"
									size="icon-sm"
									onclick={() =>
										(envVars = envVars.filter((_, i) => i !== idx))}
									aria-label="Remove variable"
									class="text-muted-foreground hover:text-err"
								>
									<Trash2 class="size-3.5" />
								</Button>
							</div>
						{/each}
					</div>

					<div
						class="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4"
					>
						<label class="flex items-center gap-2 text-xs text-fg2">
							<input
								id="svc-skip-deploy"
								type="checkbox"
								bind:checked={skipDeploy}
								onchange={() => (skipDeployTouched = true)}
								class="size-3.5 rounded border-input accent-primary"
							/>
							<span>
								Create without deploying (configure volumes, command, or
								references first)
							</span>
						</label>
						<div class="flex items-center gap-2">
							<Button variant="ghost" href="/">Cancel</Button>
							<Button
								type="submit"
								disabled={submitting ||
									!appName.trim() ||
									(sourceType === 'github'
										? !selectedRepo
										: !imageRefInput.trim())}
							>
								{#if submitting}
									{skipDeploy ? 'Creating…' : 'Creating & deploying…'}
								{:else}
									{skipDeploy ? 'Create app' : 'Create & deploy'}
								{/if}
							</Button>
						</div>
					</div>
				</form>
			{/if}
		{/if}
	</div>
</div>
