<script lang="ts">
	import { goto } from '$app/navigation'
	import { checkAppImageDigest, redeploy } from '#lib/api.js'
	import { appWorkspace } from '#lib/app.js'
	import { imageName } from '#lib/home.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'

	const workspace = appWorkspace()
	let app = $derived(workspace.app)
	let looking = $state(false)
	let open = $state(false)
	let busy = $state(false)
	let error = $state<string | null>(null)
	let builds = $state('')

	async function look() {
		looking = true
		try {
			const res = await checkAppImageDigest(app.id)
			if (res.has_update) {
				builds = [res.current_digest, res.latest_digest]
					.map((d) => d.replace('sha256:', '').slice(0, 12))
					.join(' to ')
				error = null
				open = true
				workspace.refresh()
			} else pushToast(`${imageName(app.image_ref ?? '')} is up to date`, 'ok')
		} catch (err) {
			pushToast(
				`Could not check: ${err instanceof Error ? err.message : 'no answer from the server'}`,
				'err'
			)
		} finally {
			looking = false
		}
	}

	async function update() {
		busy = true
		error = null
		const res = await redeploy(app.id)
		busy = false
		if (!res.ok || !res.data) {
			error = res.error ?? 'It was not started.'
			return
		}
		goto(`/deployments/${encodeURIComponent(res.data.id)}`)
	}
</script>

<Button variant="secondary" size="sm" onclick={look} disabled={looking}>
	{looking ? 'Looking…' : 'Look for a newer one'}
</Button>

<ConfirmDialog
	bind:open
	title="A newer one is ready"
	description={`Someone published ${app.image_ref} again. Put it online now, or it is used with the next version.`}
	confirmLabel="Put it online"
	cancelLabel="Later"
	loading={busy}
	{error}
	onConfirm={update}
>
	<p class="text-sm text-muted-foreground">
		From build <span class="font-mono text-xs">{builds}</span>
	</p>
</ConfirmDialog>
