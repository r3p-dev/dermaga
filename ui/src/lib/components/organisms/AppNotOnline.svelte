<script lang="ts">
	import { goto } from '$app/navigation'
	import { onMount } from 'svelte'
	import {
		getAppEnvExample,
		getDomains,
		listAppVolumes,
		redeploy
	} from '#lib/api.js'
	import { appWorkspace } from '#lib/app.js'
	import { imageName } from '#lib/home.js'
	import { isDeploymentInProgress } from '#lib/status.js'
	import type { AppVolumeInfo, DomainsResponse } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import CheckRow from '#lib/components/molecules/CheckRow.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import UpdateProgress from '#lib/components/organisms/UpdateProgress.svelte'

	interface Item {
		ok: boolean
		title: string
		text: string
		action: [label: string, href: string]
	}

	const workspace = appWorkspace()
	let app = $derived(workspace.app)
	let base = $derived(workspace.base)
	let image = $derived(app.source_type === 'image')

	let empty = $state<string[]>([])
	let folders = $state<AppVolumeInfo[]>([])
	let domains = $state<DomainsResponse | null>(null)
	let starting = $state(false)
	let error = $state<string | null>(null)

	let updating = $derived(
		app.deployments.some((d) => isDeploymentInProgress(d.status))
	)
	let failed = $derived(
		!updating && app.deployments[0]?.status === 'failed'
			? app.deployments[0]
			: null
	)

	// Each part is a help, not a condition: what does not load is left out of the text.
	onMount(() => {
		if (!image)
			getAppEnvExample(app.id)
				.then((res) => {
					const have = new Set(app.env.map((v) => v.key))
					empty = res.entries.map((e) => e.key).filter((k) => !have.has(k))
				})
				.catch(() => {})
		listAppVolumes(app.id)
			.then((res) => (folders = res.volumes))
			.catch(() => {})
		if (!app.internal_only)
			getDomains(app.id)
				.then((res) => (domains = res))
				.catch(() => {})
	})

	const and = (names: string[]) =>
		names.length > 4
			? `${names.slice(0, 3).join(', ')} and ${names.length - 3} more`
			: names.length > 1
				? `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`
				: names[0]

	let filled = $derived(app.env.filter((v) => v.source !== 'project').length)
	let items = $derived.by<Item[]>(() => {
		const out: Item[] = [
			image
				? {
						ok: true,
						title: 'Image',
						text: imageName(app.image_ref ?? ''),
						action: ['Change', `${base}/advanced`]
					}
				: {
						ok: true,
						title: 'Code',
						text: `From ${app.repo_full_name} on GitHub`,
						action: ['Change', `${base}/advanced`]
					},
			{
				ok: empty.length === 0,
				title: 'Variables',
				text: [
					filled
						? `${filled} ${filled === 1 ? 'is' : 'are'} filled in.`
						: 'None yet. Add them if your app needs any.',
					empty.length
						? `${and(empty)} ${empty.length === 1 ? 'is' : 'are'} empty.`
						: ''
				]
					.filter(Boolean)
					.join(' '),
				action: [
					empty.length ? 'Fill in' : filled ? 'Change' : 'Add',
					`${base}/variables`
				]
			}
		]
		const bare = folders.filter((f) => f.size_bytes === 0)
		for (const f of bare)
			out.push({
				ok: false,
				title: 'Files',
				text: `The ${f.volume_name} folder is empty. Add files now if your app needs them at the start.`,
				action: ['Add files', `${base}/volumes`]
			})
		if (folders.length > 0 && bare.length === 0)
			out.push({
				ok: true,
				title: 'Files',
				text:
					folders.length === 1
						? `The ${folders[0].volume_name} folder has files in it.`
						: `All ${folders.length} folders have files in them.`,
				action: ['Add files', `${base}/volumes`]
			})
		if (app.release_command)
			out.push({
				ok: true,
				title: 'Run before going live',
				text: app.release_command,
				action: ['Change', `${base}/advanced`]
			})
		const main = domains?.domains.find((d) => d.role === 'primary')
		if (domains)
			out.push({
				ok: Boolean(main?.dns_verified),
				title: 'Address',
				text: !main
					? 'No address yet, so visitors cannot open it.'
					: main.dns_verified
						? `${main.domain} points here. The secure connection is made on the first start.`
						: `${main.domain} does not point here yet. Let it point to ${domains.server_ip}.`,
				action: [main ? 'Change' : 'Add', `${base}/domains`]
			})
		return out
	})
	let open = $derived(items.filter((i) => !i.ok).length)

	async function putOnline() {
		starting = true
		error = null
		const res = await redeploy(app.id)
		starting = false
		if (!res.ok || !res.data) {
			error = res.error ?? 'It was not started.'
			return
		}
		goto(`/deployments/${encodeURIComponent(res.data.id)}`)
	}
</script>

{#if updating}
	<UpdateProgress {app} onStopped={workspace.refresh} />
{:else}
	{#if failed}
		<Notice
			tone="err"
			title="The last try did not go online."
			text="Look at what happened, change it, and try again."
			class="mt-6"
		>
			<Button variant="plain" size="sm" href={`/deployments/${failed.id}`}>
				See what happened
			</Button>
		</Notice>
	{/if}
	<div
		class="mt-7 flex flex-wrap items-center gap-x-6 gap-y-4 rounded-[20px] bg-accent-soft px-7 py-6"
	>
		<div class="min-w-0 flex-1 basis-60">
			<h2 class="text-[22px] font-bold">Ready when you are</h2>
			<p class="text-fg2">
				{open === 0
					? 'Everything below is filled in.'
					: open === 1
						? '1 thing below still needs you. You can also put it online now and fix it later.'
						: `${open} things below still need you. You can also put it online now and fix them later.`}
			</p>
			{#if error}<p role="alert" class="mt-2 text-err">{error}</p>{/if}
		</div>
		<Button size="lg" onclick={putOnline} disabled={starting}>
			{starting ? 'Starting…' : 'Put it online'}
		</Button>
	</div>
{/if}

<ul class="mt-3.5">
	{#each items as item (item.title + item.text)}
		<CheckRow
			tone={item.ok ? 'ok' : 'warn'}
			icon={item.ok ? 'check' : 'clock'}
			title={item.title}
			text={item.text}
		>
			<Button
				variant="secondary"
				size="sm"
				class="max-sm:min-w-11"
				href={item.action[1]}
				aria-label={`${item.action[0]}: ${item.title}`}
			>
				{item.action[0]}
			</Button>
		</CheckRow>
	{/each}
</ul>
