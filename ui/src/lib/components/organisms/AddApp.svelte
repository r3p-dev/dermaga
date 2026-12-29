<script lang="ts">
	import { onMount } from 'svelte'
	import { goto, pushState } from '$app/navigation'
	import { page } from '$app/state'
	import {
		checkDomainDNS,
		createApp,
		createDatabase,
		getDatabaseOptions,
		getGitHubStatus,
		getRepoEnvExample,
		inspectImage,
		inspectRepo,
		linkDatabase,
		listRepoBranches,
		redeploy
	} from '#lib/api.js'
	import type { EnvFileEntry } from '#lib/envfile.js'
	import { imageName } from '#lib/home.js'
	import {
		loadApps,
		loadDatabases,
		loadProjects,
		shell
	} from '#lib/shell.svelte.js'
	import { timeAgo } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		DatabaseOptionsResponse,
		DomainCheckResponse,
		GitHubRepositoryInfo,
		GitHubStatusResponse,
		InspectImageResponse,
		RepoInspectResponse
	} from '#lib/types/api.js'
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import Icon from '../atoms/Icon.svelte'
	import CheckLine from '../molecules/CheckLine.svelte'
	import ChoiceCards from '../molecules/ChoiceCards.svelte'
	import FormField from '../molecules/FormField.svelte'
	import MoreOptions from '../molecules/MoreOptions.svelte'
	import Segmented from '../molecules/Segmented.svelte'
	import PasteVariables from './PasteVariables.svelte'

	type Source = 'github' | 'image' | 'database'

	const SOURCES = [
		[
			'github',
			'code',
			'My website or app',
			'The code is on GitHub. It updates by itself each time you push.'
		],
		[
			'image',
			'box',
			'A ready-made app',
			'Something others built, such as Umami for visitor statistics.'
		],
		[
			'database',
			'database',
			'A database',
			'A place for your app to store data, such as users and orders.'
		]
	] as const
	// What the app gets from a connected database (deploy.DatabaseLinkVars).
	const FROM_DATABASE = [
		'DATABASE_URL',
		'PGHOST',
		'PGPORT',
		'PGUSER',
		'PGPASSWORD',
		'PGDATABASE'
	]

	// A menu on a phone opens this page with the kind already chosen.
	const asked = SOURCES.find(
		([id]) => id === page.url.searchParams.get('what')
	)?.[0]
	let source = $state<Source>(asked ?? 'github')
	let step = $derived(page.state.step ?? (asked ? 2 : 1))
	let projectId = $state(page.url.searchParams.get('project') ?? 'prj_default')
	let project = $derived(shell.projects.find((p) => p.id === projectId))

	let github = $state<GitHubStatusResponse | null>(null)
	let githubError = $state<string | null>(null)
	let search = $state('')
	let repos = $derived(
		[...(github?.repositories ?? [])]
			.filter((r) => r.full_name.toLowerCase().includes(search.toLowerCase()))
			.sort((a, b) => (b.pushed_at ?? '').localeCompare(a.pushed_at ?? ''))
	)
	let repo = $state('')
	let branches = $state<string[]>([])
	let branch = $state('main')
	let code = $state<RepoInspectResponse | null>(null)
	let reading = $state(false)
	let readError = $state<string | null>(null)
	let buildFile = $state('Containerfile')
	let buildFolder = $state('.')

	let imageRef = $state('')
	let image = $state<InspectImageResponse | null>(null)
	let checkingImage = $state(false)
	let imageError = $state<string | null>(null)

	let name = $state('')
	let access = $state<'public' | 'private'>('public')
	let address = $state('')
	let dns = $state<(DomainCheckResponse & { error?: string }) | null>(null)
	let port = $state('')
	let check = $state<'http' | 'cmd' | 'none'>('http')
	let checkPath = $state('/health')
	let checkCommand = $state('')
	let command = $state('')
	let variables = $state<
		{ key: string; value: string; whileBuilding: boolean }[]
	>([])
	let fromExample = $state(0)
	let databaseId = $state('')
	let online = $state(true)
	let pasteOpen = $state(false)
	let more = $state(false)

	let options = $state<DatabaseOptionsResponse | null>(null)
	let databaseName = $state('app')
	let version = $state('')
	let username = $state('')
	let specialImage = $state('')

	let saving = $state(false)
	let error = $state<string | null>(null)
	let fields = $state<Record<string, string>>({})

	let missing = $derived(variables.filter((v) => !v.value).map((v) => v.key))
	let databases = $derived(
		shell.databases.filter((d) => d.project_id === projectId)
	)
	const taken = (n: string) =>
		shell.apps.some((a) => a.project_id === projectId && a.name === n) ||
		databases.some((d) => d.name === n)
	let nameError = $derived(
		fields.name ??
			(taken(name.trim())
				? `The name ${name.trim()} is already used in this project. Choose another one.`
				: undefined)
	)

	const reason = (err: unknown) =>
		err instanceof Error ? err.message : 'No answer from the server. Try again.'

	function next(to: number) {
		error = null
		fields = {}
		pushState('', { step: to })
		window.scrollTo(0, 0)
	}

	function back() {
		error = null
		fields = {}
		if (page.state.step) history.back()
		else goto(`/apps/new?project=${encodeURIComponent(projectId)}`)
	}

	const safeName = (s: string) =>
		s
			.toLowerCase()
			.replace(/[^a-z0-9-]/g, '-')
			.replace(/^-+|-+$/g, '')
			.slice(0, 32)

	// A free name to start with; the user can change it.
	function suggest(base: string) {
		let n = safeName(base)
		for (let i = 2; taken(n); i++) n = safeName(`${base}-${i}`)
		return n
	}

	function pick(kind: Source) {
		if (kind !== source) {
			name = ''
			fields = {}
		}
		source = kind
		if (kind === 'github') loadGitHub()
		if (kind === 'database') startDatabase()
		next(2)
	}

	async function loadGitHub() {
		githubError = null
		try {
			github = await getGitHubStatus()
		} catch (err) {
			githubError = reason(err)
		}
	}

	async function startDatabase() {
		name ||= taken('db') ? suggest(`${project?.name ?? 'my'}-db`) : 'db'
		const own = (project?.name ?? '').toLowerCase().replace(/[^a-z0-9_]/g, '_')
		if (project && !project.is_default && /^[a-z]/.test(own))
			databaseName = own.slice(0, 63)
		try {
			options ??= await getDatabaseOptions()
			version ||= options.default_version
		} catch (err) {
			error = reason(err)
		}
	}

	async function chooseRepo(r: GitHubRepositoryInfo) {
		if (repo !== r.full_name) {
			repo = r.full_name
			branch = r.default_branch || 'main'
			name = suggest(r.name)
			variables = []
			port = '3000'
			checkPath = '/health'
			branches = []
			listRepoBranches(r.owner, r.name)
				.then((res) => (branches = res.branches ?? []))
				.catch(() => {})
			readCode()
		}
		const own = databases
		databaseId = own.length === 1 ? own[0].id : ''
		next(3)
	}

	// What the code itself says: the build file, the port and the names in its example file.
	async function readCode() {
		const [owner, repoName] = repo.split('/')
		const at = `${repo}@${branch}`
		reading = true
		readError = null
		code = null
		try {
			const found = await inspectRepo(owner, repoName, branch)
			if (at !== `${repo}@${branch}`) return
			code = found
			if (found.has_containerfile) {
				buildFile = found.containerfile
				buildFolder = found.build_context || '.'
				if (found.suggested_port) port = String(found.suggested_port)
			}
			const example = await getRepoEnvExample(
				owner,
				repoName,
				branch,
				buildFolder
			)
			if (at !== `${repo}@${branch}`) return
			const added = example.entries.filter(
				(e) => !variables.some((v) => v.key === e.key)
			)
			variables = [
				...variables,
				...added.map((e) => ({
					key: e.key,
					value: e.value,
					whileBuilding: false
				}))
			]
			fromExample = example.entries.filter((e) => e.value).length
		} catch (err) {
			if (at === `${repo}@${branch}`) readError = reason(err)
		} finally {
			if (at === `${repo}@${branch}`) reading = false
		}
	}

	let imageTimer: ReturnType<typeof setTimeout>
	function imageTyped() {
		image = null
		imageError = null
		clearTimeout(imageTimer)
		if (imageRef.trim()) imageTimer = setTimeout(checkImage, 800)
	}

	async function checkImage(): Promise<boolean> {
		clearTimeout(imageTimer)
		const ref = imageRef.trim()
		if (!ref) {
			imageError =
				'Paste an image name, for example getmeili/meilisearch:v1.15.'
			document.getElementById('svc-image-ref')?.focus()
			return false
		}
		checkingImage = true
		imageError = null
		try {
			const found = await inspectImage(ref)
			if (ref !== imageRef.trim()) return false
			image = found
			name = suggest(ref.split('@')[0].split('/').at(-1)!.split(':')[0])
			port = found.suggested_port ? String(found.suggested_port) : ''
			more = !port
			checkPath = '/'
			return true
		} catch (err) {
			if (ref === imageRef.trim()) imageError = reason(err)
			return false
		} finally {
			checkingImage = false
		}
	}

	async function continueWithImage(e: SubmitEvent) {
		e.preventDefault()
		if (image || (await checkImage())) next(3)
	}

	let dnsTimer: ReturnType<typeof setTimeout>
	function addressTyped() {
		dns = null
		delete fields.domain
		clearTimeout(dnsTimer)
		const host = address.trim()
		if (!/^[^\s/]+\.[^\s/.]{2,}$/.test(host)) return
		dnsTimer = setTimeout(async () => {
			try {
				const res = await checkDomainDNS({ domain: host })
				if (host === address.trim()) dns = res
			} catch {
				// The check is advice. Saving checks the address again.
			}
		}, 600)
	}

	let addressHint = $derived.by(() => {
		if (!dns) return 'For example www.example.com.'
		if (dns.matches) return 'This address already points to your server.'
		if (dns.expected_ip)
			return `Add this address at your domain provider first. Point it to ${dns.expected_ip}.`
		return dns.error || dns.message
	})

	function addVariables(entries: EnvFileEntry[]): null {
		const typed = new Map(entries.map((e) => [e.key, e.value]))
		variables = variables.map((v) =>
			typed.has(v.key) ? { ...v, value: typed.get(v.key)! } : v
		)
		for (const [key, value] of typed)
			if (!variables.some((v) => v.key === key))
				variables.push({ key, value, whileBuilding: false })
		pushToast(
			`${entries.length} ${entries.length === 1 ? 'variable' : 'variables'} added`,
			'ok'
		)
		return null
	}

	const HAS_FIELD = [
		'name',
		'domain',
		'branch',
		'containerfile_path',
		'build_context',
		'port',
		'command',
		'health_path',
		'health_cmd',
		'database_name',
		'username'
	]

	// Shows the server's answer at its field, and opens the part that hides it.
	function refuse(found: Record<string, string> | undefined, text?: string) {
		fields = found ?? {}
		const shown = ['name', 'domain']
		if (Object.keys(fields).some((k) => !shown.includes(k))) more = true
		const rest = Object.entries(fields).filter(
			([k]) => !HAS_FIELD.includes(k) && !(k === 'image_ref' && step === 2)
		)
		error =
			rest.length > 0
				? rest.map(([, v]) => v).join('. ')
				: Object.keys(fields).length > 0
					? null
					: (text ?? 'It was not saved.')
		const first = shown.find((k) => fields[k])
		if (first)
			document
				.getElementById(first === 'name' ? 'svc-name' : 'svc-domain')
				?.focus()
	}

	async function save(e: SubmitEvent) {
		e.preventDefault()
		if (saving) return
		if (!name.trim()) return refuse({ name: 'Give it a name.' })
		if (access === 'public' && !address.trim())
			return refuse({ domain: 'Type the address your visitors will use.' })
		const parsedPort = Number(port)
		if (!Number.isInteger(parsedPort) || parsedPort < 1 || parsedPort > 65535)
			return refuse({ port: 'Type the port the app listens on, 1 to 65535' })
		saving = true
		error = null
		fields = {}
		const own = source === 'github'
		// The database is connected before the first version, so that version can already use it.
		const later = databaseId !== '' && own
		try {
			const res = await createApp({
				name: name.trim(),
				project_id: projectId,
				source_type: own ? 'github' : 'image',
				image_ref: own ? undefined : image?.image_ref,
				image_digest: own ? undefined : image?.digest,
				repo_full_name: own ? repo : '',
				branch: own ? branch.trim() : '',
				containerfile_path: own ? buildFile.trim() : '',
				build_context: own ? buildFolder.trim() : '',
				port: parsedPort,
				health_type: check,
				health_path: check === 'http' ? checkPath.trim() : '',
				health_cmd: check === 'cmd' ? checkCommand.trim() : '',
				health_timeout_sec: 30,
				health_consecutive: 3,
				domain: access === 'public' ? address.trim() : '',
				internal_only: access === 'private',
				command: command.trim(),
				skip_deploy: !online || later,
				env: variables
					.filter((v) => v.value && !(later && FROM_DATABASE.includes(v.key)))
					.map((v) => ({
						key: v.key,
						value: v.value,
						runtime: true,
						build_time: own && v.whileBuilding
					}))
			})
			if (!res.ok || !res.data) {
				refuse(res.fields, res.error)
				return
			}
			const appId = res.data.app.id
			let deployment = res.data.deployment?.id
			if (later) {
				try {
					await linkDatabase(appId, databaseId)
					if (online) {
						const started = await redeploy(appId)
						if (!started.ok) throw new Error(started.error)
						deployment = started.data?.id
					}
				} catch (err) {
					pushToast(
						`${name.trim()} is saved, but not online: ${reason(err)}`,
						'err',
						0
					)
				}
			}
			loadApps().catch(() => {})
			loadProjects().catch(() => {})
			await goto(deployment ? `/deployments/${deployment}` : `/apps/${appId}`)
		} catch (err) {
			error = reason(err)
		} finally {
			saving = false
		}
	}

	async function saveDatabase(e: SubmitEvent) {
		e.preventDefault()
		if (saving) return
		if (!name.trim()) return refuse({ name: 'Give it a name.' })
		saving = true
		error = null
		fields = {}
		try {
			const res = await createDatabase({
				project_id: projectId,
				name: name.trim(),
				...(specialImage.trim()
					? { image_ref: specialImage.trim() }
					: { version }),
				database_name: databaseName.trim(),
				username: username.trim()
			})
			if (!res.ok) {
				refuse(res.fields, res.error)
				return
			}
			loadDatabases().catch(() => {})
			loadProjects().catch(() => {})
			await goto(`/databases/${res.data.id}`)
		} catch (err) {
			error = reason(err)
		} finally {
			saving = false
		}
	}

	onMount(() => {
		loadProjects()
			.then(() => {
				if (!project) projectId = 'prj_default'
			})
			.catch(() => {})
		loadApps().catch(() => {})
		loadDatabases()
			.catch(() => {})
			.then(() => {
				if (source === 'database' && step === 2) startDatabase()
			})
		if (step === 2 && source === 'github') loadGitHub()
		return () => {
			clearTimeout(imageTimer)
			clearTimeout(dnsTimer)
		}
	})
</script>

{#snippet heading(title: string, text = '')}
	{#if step > 1}
		<Button variant="link" class="mb-2 -ml-2" onclick={back}>
			<Icon name="chevron-left" />
			Back
		</Button>
	{/if}
	<h1
		class="text-2xl font-bold tracking-[-0.02em] sm:text-4xl sm:tracking-tight"
	>
		{title}
	</h1>
	{#if text}<p class="mt-2 text-fg2 sm:text-lg">{text}</p>{/if}
{/snippet}

{#snippet takesCare(list: string[])}
	<aside class="self-start rounded-xl bg-secondary px-6.5 py-6">
		<h2 class="text-lg font-bold">dermaga takes care of this</h2>
		<ul class="mt-2.5">
			{#each list as text (text)}
				<li class="flex min-h-10.75 gap-3 py-2">
					<Icon name="check" stroke={2} class="size-5 text-ok" />
					{text}
				</li>
			{/each}
		</ul>
	</aside>
{/snippet}

{#snippet problem()}
	{#if error}
		<p
			role="alert"
			class="mt-5 rounded-[16px] bg-err-bg px-5 py-4 wrap-anywhere text-err"
		>
			{error}
		</p>
	{/if}
{/snippet}

{#snippet note(text: string)}
	<p class="mt-5 rounded-[16px] bg-warn-bg px-5 py-4 wrap-anywhere text-warn">
		{text}
	</p>
{/snippet}

<div class="mx-auto max-w-265">
	<div class="mb-8.5 flex flex-wrap items-center gap-4">
		<div
			role="progressbar"
			aria-label="Progress"
			aria-valuemin="1"
			aria-valuemax="3"
			aria-valuenow={step}
			class="h-1.5 flex-1 rounded-[3px] bg-muted-bg"
		>
			<div
				class={[
					'h-1.5 rounded-[3px] bg-primary',
					step === 1
						? 'w-1/3'
						: step === 3 || source === 'database'
							? 'w-full'
							: 'w-[66%]'
				]}
			></div>
		</div>
		<div class="flex max-w-full items-center gap-2">
			<span class="shrink-0 text-sm text-muted-foreground">In project</span>
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="secondary"
							size="sm"
							class="min-w-0 shrink gap-2"
							aria-label={`In project ${project?.name ?? 'Default'}`}
						>
							<span class="truncate">{project?.name ?? 'Default'}</span>
							<Icon name="chevron-down" class="size-4" />
						</Button>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="start">
					<DropdownMenu.RadioGroup bind:value={projectId}>
						{#each shell.projects as p (p.id)}
							<DropdownMenu.RadioItem value={p.id}>
								{p.name}
							</DropdownMenu.RadioItem>
						{/each}
					</DropdownMenu.RadioGroup>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		</div>
	</div>

	{#if step === 1}
		{@render heading(
			'What do you want to put online?',
			'Pick one. dermaga does the setup for you.'
		)}
		<div class="mt-7 grid gap-5 lg:grid-cols-3">
			{#each SOURCES as [id, icon, title, text] (id)}
				<button
					type="button"
					onclick={() => pick(id)}
					class="flex flex-col items-start gap-2.5 rounded-xl border-2 border-transparent bg-secondary p-6 text-left hover:border-primary lg:min-h-52.5"
				>
					<span
						class="grid size-13 place-items-center rounded-lg bg-primary text-primary-foreground"
					>
						<Icon name={icon} class="size-6.5" />
					</span>
					<b class="mt-1.5 text-[19px]/normal font-bold">{title}</b>
					<span class="text-fg2">{text}</span>
				</button>
			{/each}
		</div>
		<p class="mt-6.5 text-muted-foreground">
			Not sure? Start with “My website or app”. You can add the others later.
		</p>
	{:else if step === 2 && source === 'github'}
		{@render heading(
			'Which project on GitHub?',
			'You see the ones you allowed dermaga to read.'
		)}
		{#if githubError}
			<div role="alert" class="mt-6 rounded-xl bg-err-bg px-6 py-5 text-err">
				The list did not load. {githubError}
				<Button variant="secondary" class="mt-3 flex" onclick={loadGitHub}>
					Try again
				</Button>
			</div>
		{:else if !github}
			<div role="status" class="mt-6">
				<span class="sr-only">Loading…</span>
				<Skeleton class="h-60 rounded-xl" />
			</div>
		{:else if !github.connected}
			<div class="mt-6 rounded-xl bg-secondary p-6">
				<h2 class="text-lg font-bold">Connect GitHub first</h2>
				<p class="mt-1 mb-4 text-fg2">
					Then dermaga can read the code you choose and update your app each
					time you push.
				</p>
				<Button href="/settings/github">
					<Icon name="github" />
					Connect GitHub
				</Button>
			</div>
		{:else if github.repositories.length === 0}
			<div class="mt-6 rounded-xl bg-secondary p-6">
				<h2 class="text-lg font-bold">dermaga cannot read any project yet</h2>
				<p class="mt-1 mb-4 text-fg2">
					Choose on GitHub which projects it may read, then come back here.
				</p>
				<Button href="/settings/github">Choose projects</Button>
			</div>
		{:else}
			{#if github.repositories.length > 8}
				<Input
					bind:value={search}
					type="search"
					aria-label="Find a project"
					placeholder="Find a project"
					class="mt-6 max-w-150"
				/>
			{/if}
			<ul class="mt-6 overflow-hidden rounded-xl border border-border">
				{#each repos as r (r.full_name)}
					<li class="border-b border-border last:border-b-0">
						<button
							type="button"
							onclick={() => chooseRepo(r)}
							class="flex w-full items-center gap-4 px-5 py-4 text-left hover:bg-hover focus-visible:-outline-offset-3"
						>
							<Icon
								name="github"
								class="size-5.5 shrink-0 text-muted-foreground"
							/>
							<span class="min-w-0 flex-1">
								<b class="block font-semibold wrap-anywhere">{r.full_name}</b>
								{#if r.pushed_at}
									<span class="block text-sm/6 text-muted-foreground">
										Updated {timeAgo(r.pushed_at)}
									</span>
								{/if}
							</span>
							<Icon
								name="chevron-right"
								class="size-5 shrink-0 text-muted-foreground"
							/>
						</button>
					</li>
				{:else}
					<li class="px-5 py-4 text-muted-foreground">
						Nothing has that name. Try a shorter word.
					</li>
				{/each}
			</ul>
			<Button variant="link" href="/settings/github" class="mt-3.5 -ml-2">
				My project is not in the list
			</Button>
		{/if}
	{:else if step === 2 && source === 'image'}
		{@render heading(
			'Which ready-made app?',
			'Paste its image name. You find it on the app’s install page.'
		)}
		<form novalidate onsubmit={continueWithImage} class="mt-6 max-w-150">
			<FormField
				label="Image name"
				forId="svc-image-ref"
				hint="Works with Docker Hub, GitHub and Quay."
			>
				<Input
					id="svc-image-ref"
					bind:value={imageRef}
					oninput={imageTyped}
					autocomplete="off"
					autocapitalize="off"
					spellcheck={false}
					aria-invalid={imageError ? 'true' : undefined}
					class="font-mono text-xs"
				/>
			</FormField>
			<div aria-live="polite">
				{#if checkingImage}
					<p class="mt-5 text-muted-foreground">Looking for it…</p>
				{:else if imageError}
					<p
						role="alert"
						class="mt-5 rounded-[16px] bg-err-bg px-5 py-4 wrap-anywhere text-err"
					>
						{imageError}
					</p>
				{:else if image}
					<div
						class="mt-5 flex items-center gap-4 rounded-[16px] bg-ok-bg px-5 py-4 text-fg2"
					>
						<Icon name="check" class="size-6 shrink-0 text-ok" />
						<p class="min-w-0 wrap-anywhere">
							<b class="font-semibold text-foreground">Found it.</b>
							{imageName(image.image_ref)} fits this server.
						</p>
					</div>
				{/if}
			</div>
			<Button type="submit" size="lg" class="mt-6" disabled={checkingImage}>
				Continue
			</Button>
		</form>
	{:else if step === 2}
		{@render heading('Set up your database')}
		<div
			class="grid gap-x-14 gap-y-6 pt-5.5 lg:grid-cols-[minmax(0,1fr)_minmax(0,380px)]"
		>
			<form novalidate onsubmit={saveDatabase}>
				<FormField
					label="Name"
					forId="svc-name"
					hint="Other parts of the project use this name to reach it."
					error={nameError}
				>
					<Input
						id="svc-name"
						bind:value={name}
						oninput={() => delete fields.name}
						maxlength={options?.max_name_length}
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
						aria-invalid={nameError ? 'true' : undefined}
					/>
				</FormField>
				<MoreOptions bind:open={more}>
					<FormField
						label="Database name"
						forId="db-database"
						error={fields.database_name}
					>
						<Input
							id="db-database"
							bind:value={databaseName}
							autocomplete="off"
						/>
					</FormField>
					<div>
						<p class="mb-2 font-semibold" id="db-version">Version</p>
						<Segmented
							bind:value={version}
							items={(options?.versions ?? []).map((v) => [v, v] as const)}
							label="Version"
						/>
					</div>
					<FormField
						label="Special image (optional)"
						forId="db-image"
						hint="For example postgis/postgis:18-3.7 for maps. Leave empty for normal PostgreSQL."
						error={fields.image_ref}
					>
						<Input
							id="db-image"
							bind:value={specialImage}
							autocomplete="off"
							spellcheck={false}
							class="font-mono text-xs"
						/>
					</FormField>
					<FormField
						label="User name (optional)"
						forId="db-username"
						hint="Leave empty to use dermaga."
						error={fields.username}
					>
						<Input id="db-username" bind:value={username} autocomplete="off" />
					</FormField>
				</MoreOptions>
				{@render problem()}
				<Button
					type="submit"
					size="lg"
					class="mt-6.5"
					disabled={saving || (!options && !specialImage)}
				>
					{saving ? 'Checking the image…' : 'Create database'}
				</Button>
			</form>
			<div>
				{@render takesCare([
					'Makes a strong password',
					'Keeps it private: visitors cannot reach it',
					'Starts it again after a restart of the server'
				])}
				<p
					class="mt-5 flex items-center gap-4 rounded-[16px] bg-secondary px-5 py-4 text-fg2"
				>
					<Icon name="clock" class="mb-1.75 size-6 shrink-0 text-accent-text" />
					Turn on daily backups afterwards on its Backups page.
				</p>
			</div>
		</div>
	{:else}
		{@render heading('Almost done')}
		<div
			class="grid gap-x-14 gap-y-6 pt-5.5 lg:grid-cols-[minmax(0,1fr)_minmax(0,380px)]"
		>
			<form novalidate onsubmit={save}>
				<FormField
					label="Name"
					forId="svc-name"
					hint={source === 'github'
						? 'Other parts of the project use this name.'
						: undefined}
					error={nameError}
				>
					<Input
						id="svc-name"
						bind:value={name}
						oninput={() => delete fields.name}
						maxlength={32}
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
						aria-invalid={nameError ? 'true' : undefined}
					/>
				</FormField>

				{#snippet whoCanOpen()}
					<div>
						<p class="mb-2 font-semibold">Who can open it?</p>
						<ChoiceCards
							bind:value={access}
							label="Who can open it?"
							items={[
								['public', 'Everyone', 'It gets a website address'],
								[
									'private',
									'Only this project',
									'No address, not on the internet'
								]
							]}
						/>
					</div>
				{/snippet}

				{#if source === 'image'}
					<div class="mt-4.5">{@render whoCanOpen()}</div>
				{/if}

				{#if access === 'public'}
					<FormField
						label="Website address"
						forId="svc-domain"
						class="mt-4.5"
						hint={addressHint}
						error={fields.domain}
					>
						<Input
							id="svc-domain"
							bind:value={address}
							oninput={addressTyped}
							inputmode="url"
							autocomplete="off"
							autocapitalize="off"
							spellcheck={false}
							aria-invalid={fields.domain ? 'true' : undefined}
						/>
					</FormField>
				{/if}

				{#if source === 'github'}
					{#if readError}
						{@render note(
							code
								? `dermaga could not read the example file with variables. ${readError}`
								: `dermaga could not read the code. ${readError}`
						)}
					{/if}
					{#if code && !code.has_containerfile}
						{@render note(
							'There is no Containerfile or Dockerfile in this code, and dermaga needs one to build it. Add one, or say where it is under More options.'
						)}
					{/if}
					{#if code?.has_submodules}
						{@render note(
							'This code uses Git submodules. dermaga does not get those.'
						)}
					{/if}
					<div
						class="mt-5 flex items-center gap-4 rounded-[16px] bg-secondary px-5 py-4 text-fg2 max-sm:flex-wrap"
					>
						<Icon
							name="file"
							class="mb-1.75 size-6 shrink-0 text-accent-text"
						/>
						<p class="min-w-0 flex-1 wrap-anywhere">
							{#if reading}
								Reading your code…
							{:else if variables.length === 0}
								<b class="font-semibold text-foreground">No variables yet.</b>
								Add them when your app needs settings or passwords.
							{:else}
								<b class="font-semibold text-foreground">
									{#if fromExample > 0}
										{fromExample}
										{fromExample === 1
											? 'variable was filled in'
											: 'variables were filled in'}
									{:else}
										{variables.length}
										{variables.length === 1 ? 'variable' : 'variables'}
									{/if}
								</b>
								{#if fromExample > 0}from the example file in your code.{/if}
								{#if missing.length > 0}
									{#each missing as key, i (key)}{i === 0
											? ''
											: i === missing.length - 1
												? ' and '
												: ', '}<span class="font-mono text-xs">
											{key}
										</span>{/each}
									still {missing.length === 1 ? 'needs' : 'need'} a value.
								{/if}
							{/if}
						</p>
						<Button
							variant="link"
							size="sm"
							disabled={reading}
							onclick={() => (pasteOpen = true)}
						>
							Add variables
						</Button>
					</div>
					{#if databases.length > 0}
						<div class="mt-5.25 grid gap-3 pb-2.25">
							{#each databases as db (db.id)}
								<CheckLine
									title={`Connect to the database ${db.name}`}
									text="The app gets the password by itself."
									bind:checked={
										() => databaseId === db.id,
										(on) => (databaseId = on ? db.id : '')
									}
								/>
							{/each}
						</div>
					{/if}
				{/if}

				<MoreOptions bind:open={more}>
					{#if source === 'github'}
						<FormField
							label="Branch"
							forId="svc-branch"
							hint="New code on this branch goes online by itself."
							error={fields.branch}
						>
							<Input
								id="svc-branch"
								bind:value={branch}
								onchange={readCode}
								list="svc-branches"
								autocomplete="off"
								class="font-mono text-xs"
							/>
							<datalist id="svc-branches">
								{#each branches as b (b)}<option value={b}></option>{/each}
							</datalist>
						</FormField>
						<FormField
							label="Build file"
							forId="svc-containerfile"
							hint={code?.has_containerfile
								? `Found in your code.${code.suggested_port ? ` The app listens on port ${code.suggested_port}.` : ''}`
								: 'The Containerfile or Dockerfile in your code.'}
							error={fields.containerfile_path}
						>
							<Input
								id="svc-containerfile"
								bind:value={buildFile}
								autocomplete="off"
								class="font-mono text-xs"
							/>
						</FormField>
					{:else}
						<FormField
							label="Port"
							forId="svc-port"
							hint={port ? undefined : 'The app’s install page says which one.'}
							error={fields.port}
						>
							<Input
								id="svc-port"
								bind:value={port}
								inputmode="numeric"
								autocomplete="off"
								class="font-mono text-xs"
							/>
						</FormField>
						<FormField
							label="Start command (optional)"
							forId="svc-command"
							hint="Leave empty to use the one that comes with the app."
							error={fields.command}
						>
							<Input
								id="svc-command"
								bind:value={command}
								autocomplete="off"
								class="font-mono text-xs"
							/>
						</FormField>
					{/if}
					{#if check === 'http'}
						<FormField
							label="Page to check"
							forId="svc-health-path"
							hint="dermaga opens this page before visitors see a new version."
							error={fields.health_path}
						>
							<Input
								id="svc-health-path"
								bind:value={checkPath}
								autocomplete="off"
								class="font-mono text-xs"
							/>
						</FormField>
					{:else if check === 'cmd'}
						<FormField
							label="Command to check"
							forId="svc-health-cmd"
							hint="It runs inside the app. It must end without an error before visitors see a new version."
							error={fields.health_cmd}
						>
							<Input
								id="svc-health-cmd"
								bind:value={checkCommand}
								autocomplete="off"
								class="font-mono text-xs"
							/>
						</FormField>
					{/if}
					<div>
						<p class="mb-2 font-semibold">How to test a new version</p>
						<Segmented
							bind:value={check}
							label="How to test a new version"
							items={[
								['http', 'Open a page'],
								['cmd', 'Run a command'],
								['none', 'Only that it runs']
							]}
						/>
					</div>
					{#if source === 'github'}
						<FormField label="Port" forId="svc-port" error={fields.port}>
							<Input
								id="svc-port"
								bind:value={port}
								inputmode="numeric"
								autocomplete="off"
								class="font-mono text-xs"
							/>
						</FormField>
						<FormField
							label="Folder to build"
							forId="svc-context"
							hint="A dot means the whole project."
							error={fields.build_context}
						>
							<Input
								id="svc-context"
								bind:value={buildFolder}
								autocomplete="off"
								class="font-mono text-xs"
							/>
						</FormField>
						{@render whoCanOpen()}
					{:else if image}
						<div>
							<p class="font-semibold">Exact version</p>
							<p class="mt-1 font-mono text-xs break-all text-muted-foreground">
								{image.image_ref}<br />{image.digest}
							</p>
						</div>
					{/if}
					<div>
						<p class="font-semibold">Variables</p>
						<ul>
							{#each variables as v, i (v.key)}
								<li
									class="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-border py-2"
								>
									<span class="min-w-0 flex-1 font-mono text-xs break-all">
										{v.key}
										{#if !v.value}
											<span class="font-sans text-warn">needs a value</span>
										{/if}
									</span>
									{#if source === 'github'}
										<label class="flex min-h-11 items-center gap-2 text-sm">
											<input
												type="checkbox"
												bind:checked={v.whileBuilding}
												aria-label={`Use ${v.key} while building`}
												class="size-5 accent-primary"
											/>
											While building
										</label>
									{/if}
									<Button
										variant="ghost"
										size="icon"
										aria-label={`Remove ${v.key}`}
										onclick={() =>
											(variables = variables.filter((_, n) => n !== i))}
									>
										<Icon name="trash" />
									</Button>
								</li>
							{/each}
						</ul>
						{#if variables.some((v) => v.whileBuilding)}
							<p class="mt-2 text-sm text-warn">
								A value used while building stays inside the built app. Do not
								use it for passwords.
							</p>
						{/if}
						<Button
							variant="link"
							class="-ml-2"
							onclick={() => (pasteOpen = true)}
						>
							Paste variables
						</Button>
					</div>
				</MoreOptions>

				<div class="mt-6">
					<CheckLine
						id="svc-online"
						title="Put it online right away"
						text="Leave this off to add files or variables first."
						bind:checked={online}
					/>
				</div>
				{@render problem()}
				<Button type="submit" size="lg" class="mt-6" disabled={saving}>
					{saving ? 'Saving…' : online ? 'Put it online' : 'Save for later'}
				</Button>
			</form>
			{@render takesCare([
				'Gets and builds your app',
				'Turns on a secure connection',
				'Checks that it opens before visitors see it',
				'Starts it again if it crashes'
			])}
		</div>
	{/if}
</div>

<PasteVariables
	bind:open={pasteOpen}
	start={missing.map((key) => `${key}=`).join('\n')}
	onAdd={addVariables}
/>
