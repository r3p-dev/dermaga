<script lang="ts">
	import { cancelDeployment } from '#lib/api.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'

	let {
		open = $bindable(false),
		id,
		online = true,
		onStopped
	}: {
		open: boolean
		id: string
		online?: boolean // an older version keeps running
		onStopped: () => void
	} = $props()

	let busy = $state(false)
	let error = $state<string | null>(null)

	async function stop() {
		busy = true
		error = null
		try {
			await cancelDeployment(id)
			open = false
			pushToast(
				online ? 'Update stopped. The old version stays online' : 'Stopped',
				'ok'
			)
			onStopped()
		} catch (err) {
			error = err instanceof Error ? err.message : 'It was not stopped.'
		} finally {
			busy = false
		}
	}
</script>

<ConfirmDialog
	bind:open
	title="Stop this update?"
	description={online
		? 'Visitors keep seeing the version that is online now.'
		: 'The app is not online yet. You can put it online later.'}
	confirmLabel="Stop update"
	cancelLabel="Keep going"
	destructive
	loading={busy}
	{error}
	onConfirm={stop}
/>
