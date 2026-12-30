<script lang="ts">
	import { getSession, syncGitHub } from '#lib/api.js'
	import { onMount } from 'svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'

	let error = $state<string | null>(null)

	onMount(async () => {
		try {
			const session = await getSession()
			if (!session.authenticated) {
				window.location.href = '/login'
				return
			}

			const res = await syncGitHub()
			if (res.error) {
				error = res.error
				return
			}
			window.location.href = '/settings/github'
		} catch (err) {
			error =
				err instanceof Error
					? err.message
					: 'Failed to sync GitHub installations.'
		}
	})
</script>

{#if error}
	<div class="mt-6.5">
		<Failure
			text={error}
			onRetry={() => (window.location.href = '/settings/github')}
		/>
	</div>
{:else}
	<p role="status" class="mt-6.5 text-fg2">
		Reading the list of your projects…
	</p>
{/if}
