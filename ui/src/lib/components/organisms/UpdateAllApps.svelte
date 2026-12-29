<script lang="ts">
	import { redeploy } from '#lib/api.js'
	import { projectWorkspace } from '#lib/project.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { AppSummary } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import ConfirmDialog from '../molecules/ConfirmDialog.svelte'

	let { projectName, apps }: { projectName: string; apps: AppSummary[] } =
		$props()

	const workspace = projectWorkspace()
	let databases = $derived(workspace.detail.databases.length)

	let open = $state(false)
	let working = $state(false)
	let error = $state<string | null>(null)
	// Apps whose new version did start stay out of a second try.
	let started = $state<string[]>([])

	const list = new Intl.ListFormat('en-GB', { type: 'conjunction' })
	let names = $derived(list.format(apps.map((a) => a.name)))

	async function updateAll() {
		working = true
		error = null
		const failed: string[] = []
		for (const app of apps.filter((a) => !started.includes(a.id))) {
			try {
				const res = await redeploy(app.id)
				if (!res.ok) throw new Error(res.error)
				started = [...started, app.id]
			} catch (err) {
				failed.push(
					`${app.name}: ${err instanceof Error ? err.message : 'no answer from the server'}`
				)
			}
		}
		working = false
		if (started.length > 0) workspace.refresh()
		if (failed.length > 0) {
			error = `Not started. ${failed.join('. ')}. What was online stays online.`
			return
		}
		open = false
		pushToast(`Updating ${names}`, 'ok')
	}
</script>

<Button
	variant="secondary"
	onclick={() => {
		started = []
		error = null
		open = true
	}}
>
	Update all apps
</Button>

<ConfirmDialog
	bind:open
	title={`Update all apps in ${projectName}?`}
	description={`${names} ${apps.length === 1 ? 'gets' : 'get'} a new version with the new values.${databases > 0 ? ` The ${databases === 1 ? 'database is' : 'databases are'} not touched.` : ''}`}
	confirmLabel="Update all"
	loading={working}
	{error}
	onConfirm={updateAll}
/>
