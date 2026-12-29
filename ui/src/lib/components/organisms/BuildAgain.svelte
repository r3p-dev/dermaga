<script lang="ts">
	import { goto } from '$app/navigation'
	import { redeploy } from '#lib/api.js'
	import type { AppDetailResponse } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'

	let { app }: { app: AppDetailResponse } = $props()

	let image = $derived(app.source_type === 'image')
	let away = $derived(
		app.volume_count > 0
			? `${app.name} is away for a few seconds, because of its kept files.`
			: ''
	)
	let commit = $state('')
	let busy = $state(false)
	let error = $state<string | undefined>()

	async function start(e: SubmitEvent) {
		e.preventDefault()
		busy = true
		error = undefined
		const res = await redeploy(app.id, commit.trim() || undefined)
		busy = false
		if (!res.ok || !res.data) {
			error = res.fields?.commit ?? res.error ?? 'Nothing was started.'
			return
		}
		goto(`/deployments/${encodeURIComponent(res.data.id)}`)
	}
</script>

<form onsubmit={start} class="flex max-w-xl flex-wrap items-end gap-3">
	{#if image}
		<p class="min-w-0 flex-1 basis-60 text-fg2">
			Download {app.image_ref} again. It becomes a new version. {away}
			{#if error}<span role="alert" class="block text-err">{error}</span>{/if}
		</p>
	{:else}
		<div class="min-w-0 flex-1 basis-60">
			<FormField
				label="Build a change again"
				forId="build-commit"
				hint={`A commit ID from GitHub, such as a3f9c21. Empty means the newest code on ${app.branch}. ${away}`}
				{error}
			>
				<Input
					id="build-commit"
					bind:value={commit}
					aria-invalid={error ? 'true' : undefined}
					class="font-mono text-xs"
					autocomplete="off"
					autocapitalize="off"
					spellcheck={false}
				/>
			</FormField>
		</div>
	{/if}
	<Button type="submit" variant="secondary" disabled={busy}>
		{busy ? 'Starting…' : image ? 'Download again' : 'Build'}
	</Button>
</form>
