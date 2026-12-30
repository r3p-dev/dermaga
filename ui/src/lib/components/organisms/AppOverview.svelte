<script lang="ts">
	import {
		getDomains,
		getProject,
		listAppDatabases,
		listAppVolumes,
		listDatabases,
		listDeployments,
		restartApp,
		updateAppSettings
	} from '#lib/api.js'
	import {
		appWorkspace,
		asSummary,
		memoryUse,
		processorUse,
		settingsOf
	} from '#lib/app.js'
	import { getDatabaseBackups } from '#lib/backups.js'
	import { homeProblems, imageName } from '#lib/home.js'
	import type { IconName } from '#lib/icons.js'
	import { isDeploymentInProgress } from '#lib/status.js'
	import { dayAndTime, dayOnly } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import { changeName } from '#lib/versions.js'
	import { onMount } from 'svelte'
	import type { GlobalDeploymentItem } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import CheckRow from '#lib/components/molecules/CheckRow.svelte'
	import Meter from '#lib/components/molecules/Meter.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import TechnicalDetails from '#lib/components/molecules/TechnicalDetails.svelte'
	import GoBackDialog from '#lib/components/organisms/GoBackDialog.svelte'
	import NewerImage from '#lib/components/organisms/NewerImage.svelte'
	import UpdateProgress from '#lib/components/organisms/UpdateProgress.svelte'

	interface Check {
		tone: 'ok' | 'warn' | 'err'
		icon: IconName
		title: string
		text: string
		phone?: string
		action?: [label: string, href: string]
	}

	const workspace = appWorkspace()
	let app = $derived(workspace.app)
	let base = $derived(workspace.base)
	let image = $derived(app.source_type === 'image')

	let checks = $state<Check[] | null>(null)
	let checkError = $state<string | null>(null)
	let skipped = $state<GlobalDeploymentItem | null>(null)
	let folders = $state('')
	let backOpen = $state(false)
	let saving = $state(false)
	let restarting = $state(false)

	const shortDigest = (d: string) =>
		d.replace(/^(sha256:.{4}).+(.{4})$/, '$1…$2')
	const failed = (err: unknown) =>
		err instanceof Error ? err.message : 'The server did not answer.'
	const sentence = (text: string) => (/[.!?]$/.test(text) ? text : `${text}.`)
	const lower = (text: string) => text.charAt(0).toLowerCase() + text.slice(1)

	async function websiteChecks(): Promise<Check[]> {
		const res = await getDomains(app.id)
		const main = res.domains.find((d) => d.role === 'primary')
		const href = `${base}/domains`
		if (!main)
			return [
				{
					tone: 'warn',
					icon: 'globe',
					title: 'It has no address yet',
					text: 'Visitors cannot open it.',
					action: ['Add one', href]
				}
			]
		const cert = main.certificate
		const until = cert.expires_at ? dayOnly(cert.expires_at) : ''
		const secure: Check =
			cert.status === 'active' && !cert.expiring_soon
				? {
						tone: 'ok',
						icon: 'lock',
						title: 'The connection is secure',
						text: until
							? `Renews by itself before ${until}`
							: 'Renews by itself',
						phone: until && `Until ${until}`
					}
				: cert.status === 'active'
					? {
							tone: 'warn',
							icon: 'lock',
							title: 'The secure connection ends soon',
							text: `It ends on ${until} and did not renew yet. Check the address.`,
							action: ['Look', href]
						}
					: cert.status === 'failed'
						? {
								tone: 'err',
								icon: 'lock',
								title: 'There is no secure connection',
								text: [cert.reason, cert.fix]
									.filter(Boolean)
									.map((t) => sentence(t!))
									.join(' '),
								action: ['Look', href]
							}
						: {
								tone: 'warn',
								icon: 'lock',
								title: 'The secure connection is not ready',
								text: main.dns_verified
									? 'It is being made. This takes about a minute.'
									: 'It is made when the address points here.'
							}
		return [
			main.dns_verified
				? {
						tone: 'ok',
						icon: 'globe',
						title: 'The address works',
						text: main.domain,
						action: ['Change', href]
					}
				: {
						tone: 'warn',
						icon: 'globe',
						title: 'The address does not point here',
						text: `Let ${main.domain} point to ${res.server_ip}.`,
						action: ['Fix', href]
					},
			secure
		]
	}

	async function databaseChecks(): Promise<Check[]> {
		const { databases } = await listAppDatabases(app.id)
		if (databases.length === 0) return []
		const all = (await listDatabases()).databases
		return Promise.all(
			databases.map(async (link): Promise<Check> => {
				const name = link.database_name
				const href = `/databases/${link.database_id}`
				const state = all.find((d) => d.id === link.database_id)
				if (state?.runtime && state.runtime.state !== 'running')
					return {
						tone: 'err',
						icon: 'database',
						title: 'The database is not running',
						text: `Open ${name} and start it.`,
						action: ['Open', href]
					}
				const last = (await getDatabaseBackups(link.database_id)).runs.find(
					(r) => r.status === 'succeeded'
				)
				const when =
					last && lower(dayAndTime(last.finished_at ?? last.started_at))
				const backup = when?.replace(/^(today|yesterday), /, '$1 at ')
				return {
					tone: last ? 'ok' : 'warn',
					icon: 'database',
					title: 'The database is connected',
					text: backup
						? `${name}, last backup ${backup}`
						: `${name} has no backup yet. Set one up.`,
					phone: backup && `Last backup ${backup}`,
					action: ['Open', href]
				}
			})
		)
	}

	async function privateChecks(): Promise<Check[]> {
		const project = await getProject(app.project_id)
		const users = project.links.filter(
			(l) => l.to_kind === 'app' && l.to_id === app.id
		)
		return [
			{
				tone: 'ok',
				icon: 'lock',
				title: 'Visitors cannot',
				text: 'It is not on the internet.',
				action: ['Change', `${base}/advanced`]
			},
			...users.map((l): Check => {
				const name =
					project.apps.find((a) => a.id === l.from_app_id)?.name ?? 'An app'
				return {
					tone: 'ok',
					icon: 'globe',
					title: `${name} uses it`,
					text: `Through the variable ${l.variable}.`,
					action: [`Open ${name}`, `/apps/${l.from_app_id}`]
				}
			})
		]
	}

	async function load() {
		checkError = null
		try {
			const [own, data] = await Promise.all([
				app.internal_only ? privateChecks() : websiteChecks(),
				databaseChecks()
			])
			checks = [...own, ...data]
		} catch (err) {
			checkError = failed(err)
		}
	}

	onMount(() => {
		load()
		if (app.auto_deploy && !image)
			listDeployments(25, 0, { project: app.project_id, result: 'skipped' })
				.then((res) => {
					skipped = res.deployments.find((d) => d.app_id === app.id) ?? null
				})
				.catch(() => {}) // the sentence about the last push is left out
		if (app.volume_count > 0)
			listAppVolumes(app.id)
				.then((res) => {
					folders = res.volumes
						.map((v) => `${v.volume_name} → ${v.mount_path}`)
						.join(', ')
				})
				.catch(() => {})
	})

	let live = $derived(
		app.deployments.find((d) => d.id === app.active_release_id)
	)
	let previous = $derived(
		app.deployments.find(
			(d) => d.rollback_eligible && d.id !== app.active_release_id
		)
	)
	let onlineUntil = $derived(live?.finished_at ?? live?.started_at)
	let updating = $derived(
		app.deployments.some((d) => isDeploymentInProgress(d.status))
	)
	let problem = $derived(homeProblems([asSummary(app)])[0])
	let newestPush = $derived(
		app.deployments.find((d) => d.trigger === 'push')?.started_at ?? ''
	)
	let lastPush = $derived.by(() => {
		if (!skipped || new Date(skipped.started_at) < new Date(newestPush || 0))
			return ''
		return skipped.branch && skipped.branch !== app.branch
			? ` The last push went to ${skipped.branch}, so nothing changed.`
			: ' The last push was skipped, so nothing changed.'
	})

	let cpu = $derived(processorUse(app.runtime?.cpu_percent, app.cpu_limit))
	let memory = $derived(memoryUse(app.runtime?.memory_usage))
	let cpuText = $derived(
		cpu === null
			? 'Not known yet'
			: `${cpu < 1 ? cpu.toFixed(1) : Math.round(cpu)}%${app.internal_only ? '' : ' of what it may use'}`
	)
	let restarts = $derived(app.runtime?.restart_count ?? 0)

	let details = $derived([
		...(image
			? ([
					['Image', app.image_ref ?? ''],
					['Build', shortDigest(app.image_digest ?? 'Not known yet')]
				] as const)
			: ([
					['Code', `${app.repo_full_name} · ${app.branch}`],
					['Online now', live?.commit_hash.slice(0, 7) ?? ''],
					['Build file', app.containerfile_path]
				] as const)),
		['Port', String(app.port)] as const,
		...(folders ? [['Kept folder', folders] as const] : []),
		[
			app.health_type === 'http' ? 'Page to check' : 'Test',
			app.health_type === 'http'
				? `GET ${app.health_path}`
				: app.health_type === 'cmd'
					? app.health_cmd
					: 'It keeps running'
		] as const,
		...(app.command ? [['Start command', app.command] as const] : []),
		[
			'Way of updating',
			app.volume_count > 0
				? 'One after the other, away for a few seconds'
				: 'Side by side, no downtime'
		] as const,
		...(app.internal_only
			? []
			: [['Restarts since this version started', String(restarts)] as const])
	])

	async function setAutomatic(on: boolean) {
		saving = true
		try {
			await updateAppSettings(app.id, { ...settingsOf(app), auto_deploy: on })
			await workspace.refresh()
			pushToast(
				on
					? 'New code goes online by itself'
					: 'New code waits until you put it online',
				'ok'
			)
		} catch (err) {
			pushToast(`Not saved: ${failed(err)}`, 'err')
			await workspace.refresh()
		} finally {
			saving = false
		}
	}

	async function startAgain() {
		restarting = true
		const res = await restartApp(app.id)
		restarting = false
		pushToast(
			res.ok ? `${app.name} is starting` : (res.error ?? 'It did not start.'),
			res.ok ? 'ok' : 'err'
		)
		workspace.refresh()
	}
</script>

{#snippet checkList()}
	{#if checkError}
		<Notice
			tone="warn"
			alert
			title="This could not be checked."
			text={checkError}
		>
			<Button variant="plain" size="sm" onclick={load}>Try again</Button>
		</Notice>
	{:else if !checks}
		<div role="status">
			<span class="sr-only">Checking…</span>
			<Skeleton class="h-52 rounded-xl" />
		</div>
	{:else}
		<ul>
			{#each checks as c (c.title + c.text)}
				<CheckRow
					tone={c.tone}
					icon={c.icon}
					title={c.title}
					text={c.text}
					phoneText={c.phone || c.text}
				>
					{#if c.action}
						<Button
							variant="link"
							size="sm"
							class={[
								'touch-area h-auto max-w-2/5 wrap-anywhere whitespace-normal',
								c.tone === 'ok' && !app.internal_only && 'max-sm:hidden'
							]}
							href={c.action[1]}
							aria-label={`${c.action[0]}: ${c.title}`}
						>
							{c.action[0]}
						</Button>
					{/if}
				</CheckRow>
			{/each}
		</ul>
	{/if}
{/snippet}

{#snippet busyMeters()}
	<Meter label="Processor" value={cpuText} percent={cpu} />
	<Meter
		label="Memory"
		value={memory?.text ?? 'Not known yet'}
		percent={memory?.percent ?? null}
	/>
{/snippet}

{#if problem}
	<Notice
		tone="err"
		alert
		title={`${app.name} stopped working.`}
		text={problem.text}
		class="mt-6"
	>
		<div class="flex gap-2">
			<Button variant="plain" size="sm" href={`${base}/logs`}>
				See what happened
			</Button>
			<Button
				variant="plain"
				size="sm"
				onclick={startAgain}
				disabled={restarting}
			>
				Start it again
			</Button>
		</div>
	</Notice>
{:else if app.desired_state === 'stopped'}
	<Notice
		title="You stopped this app."
		text={app.internal_only
			? 'Apps that use it cannot reach it. Press Start to bring back the same version.'
			: 'Visitors see an error page. Press Start to bring back the same version.'}
		class="mt-6"
	/>
{/if}

{#if updating}
	<UpdateProgress {app} onStopped={workspace.refresh} />
{/if}

{#if app.internal_only}
	<section
		class="mt-7 flex flex-wrap items-center gap-6 rounded-[20px] bg-accent-soft px-7 py-6"
	>
		<div class="min-w-0 flex-1 basis-60">
			<h2 class="text-[20px] font-bold">Its address inside the project</h2>
			<p class="text-fg2">
				Use this in other parts of {app.project_name}. It stays the same in
				every version.
			</p>
			<p class="mt-2.5 font-mono text-[20px] wrap-anywhere">
				{app.internal_address || 'No address'}
			</p>
			{#if app.alias_problem}
				<p class="mt-1 text-warn">{app.alias_problem}</p>
			{/if}
		</div>
		{#if app.internal_address}
			<Button
				onclick={async () => {
					try {
						await navigator.clipboard.writeText(app.internal_address)
						pushToast('Address copied', 'ok')
					} catch {
						pushToast('Not copied: the browser refused', 'err')
					}
				}}
			>
				<Icon name="copy" />
				Copy address
			</Button>
		{/if}
	</section>

	<div class="grid gap-x-14 lg:grid-cols-2">
		<section class="min-w-0">
			<SectionHead title="Who can reach it?" class="mt-7.5" />
			{@render checkList()}
		</section>
		<section class="min-w-0">
			<SectionHead title="How busy is it?" class="mt-7.5">
				<span class="text-sm text-muted-foreground">Right now</span>
			</SectionHead>
			<div class="grid gap-5">{@render busyMeters()}</div>
			<p class="mt-4 text-muted-foreground">
				{restarts === 0
					? 'No restarts since this version started.'
					: `${restarts} ${restarts === 1 ? 'restart' : 'restarts'} since this version started.`}
			</p>
		</section>
	</div>
{:else}
	<div class="grid gap-x-14 lg:grid-cols-2">
		<section class="min-w-0">
			<SectionHead title="Is everything OK?" class="mt-5 max-sm:mb-0 sm:mt-7" />
			{@render checkList()}
		</section>
		<section class="min-w-0">
			{#if previous}
				<Button
					variant="secondary"
					class="mt-2.5 w-full sm:hidden"
					onclick={() => (backOpen = true)}
				>
					<Icon name="back" />
					Go back to the previous version
				</Button>
			{/if}
			<SectionHead
				title="Something wrong after an update?"
				text={previous
					? 'Go back to the version before this one. It takes a few seconds.'
					: 'After the next update you can go back to this version here.'}
				class="mt-7 max-sm:hidden"
			/>
			{#if previous}
				<div
					class="flex items-center gap-4 rounded-[16px] bg-secondary px-4.5 py-4 max-sm:hidden"
				>
					<span class="min-w-0 flex-1">
						<b class="block font-semibold wrap-anywhere">
							{changeName(previous)}
						</b>
						{#if onlineUntil}
							<span class="text-sm text-muted-foreground">
								Online until {lower(dayAndTime(onlineUntil))}
							</span>
						{/if}
					</span>
					<Button variant="plain" onclick={() => (backOpen = true)}>
						<Icon name="back" />
						Go back
					</Button>
				</div>
			{/if}
			{#if !image}
				<div class="mt-5.5 flex items-center gap-4">
					<span class="min-w-0 flex-1">
						<b class="block font-semibold">Update by itself</b>
						<span class="text-sm wrap-anywhere text-muted-foreground">
							New code on {app.branch} goes online after a test.{lastPush}
						</span>
					</span>
					<Switch
						checked={app.auto_deploy}
						onCheckedChange={setAutomatic}
						disabled={saving}
						aria-label="Update by itself"
					/>
				</div>
			{/if}
		</section>
	</div>

	<SectionHead title="How busy is it?" class="mt-7.5">
		<span class="text-sm text-muted-foreground">Right now</span>
	</SectionHead>
	<div class="grid gap-x-14 gap-y-5 lg:grid-cols-2">
		{@render busyMeters()}
	</div>
{/if}

{#if image}
	<SectionHead
		title="Its version"
		text={`${imageName(app.image_ref ?? '')}. It stays on exactly this build until you change it. ${
			app.volume_count > 0
				? 'An update takes it away for about 5 to 10 seconds.'
				: 'An update does not take it away.'
		}`}
		class="mt-7.5"
	>
		<NewerImage />
	</SectionHead>
{/if}

<TechnicalDetails
	items={details}
	class={app.internal_only ? '' : 'mt-7 border-t border-border pt-2'}
/>

<GoBackDialog
	bind:open={backOpen}
	{app}
	version={previous ?? null}
	title="Go back to the previous version?"
/>
