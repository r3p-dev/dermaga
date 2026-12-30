<script lang="ts">
	import { untrack } from 'svelte'
	import { goto } from '$app/navigation'
	import { getRollbackPreview, rollback } from '#lib/api.js'
	import { bytes } from '#lib/app.js'
	import { changeName } from '#lib/versions.js'
	import type {
		AppDetailResponse,
		DeploymentInfo,
		RollbackPreview
	} from '#lib/types/api.js'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'

	let {
		open = $bindable(false),
		app,
		version,
		title = 'Go back to this version?'
	}: {
		open: boolean
		app: AppDetailResponse
		version: DeploymentInfo | null
		title?: string
	} = $props()

	let preview = $state<RollbackPreview | null>(null)
	let busy = $state(false)
	let error = $state<string | null>(null)

	function reset() {
		if (!version) return
		const id = version.id
		preview = null
		error = null
		getRollbackPreview(app.id, id)
			.then((p) => {
				if (version?.id === id) preview = p
			})
			.catch((err) => {
				error = err instanceof Error ? err.message : 'The version did not load.'
			})
	}
	// Only when it opens: the page behind it refreshes, and that must not clear what was typed.
	$effect(() => {
		if (open) untrack(reset)
	})

	const CHANGE: Record<string, string> = {
		changed: 'gets its old value back',
		added: 'is not used again until the next version',
		removed: 'comes back'
	}

	async function goBack() {
		if (!version) return
		busy = true
		error = null
		const res = await rollback(app.id, version.id)
		busy = false
		if (!res.ok || !res.data) {
			error = res.error ?? 'Nothing was changed.'
			return
		}
		open = false
		goto(`/deployments/${encodeURIComponent(res.data.id)}`)
	}
</script>

{#if version}
	<ConfirmDialog
		bind:open
		{title}
		description={`“${changeName(version)}” comes back ${
			app.volume_count > 0
				? 'with its old variables after a few seconds away. Your data stays'
				: 'online with the variables it had then. Your data stays as it is'
		}${
			app.auto_deploy && app.source_type !== 'image'
				? app.volume_count > 0
					? ', and new pushes still go online.'
					: ', and new code still goes online by itself.'
				: '.'
		}`}
		confirmLabel="Go back"
		loading={busy}
		{error}
		onConfirm={goBack}
	>
		{#if preview?.env_changes?.length}
			<details>
				<summary
					class="cursor-pointer rounded-sm font-semibold text-accent-text max-sm:min-h-11"
				>
					{preview.env_changes.length === 1
						? '1 variable changes'
						: `${preview.env_changes.length} variables change`}
				</summary>
				<ul class="mt-2 grid gap-1.5 text-sm text-fg2">
					{#each preview.env_changes as c (c.name)}
						<li>
							<span class="font-mono text-xs wrap-anywhere text-foreground">
								{c.name}
							</span>
							{CHANGE[c.change] ?? c.change}
						</li>
					{/each}
				</ul>
			</details>
		{/if}
		{#if preview && preview.memory?.ok === false}
			<p role="alert" class="mt-3 rounded-lg bg-warn-bg px-4 py-3 text-warn">
				Not enough free memory: {bytes(preview.memory.available_bytes)} is free and
				it needs {bytes(preview.memory.needed_bytes)}.
			</p>
		{/if}
	</ConfirmDialog>
{/if}
