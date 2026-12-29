<script lang="ts">
	import { completeGitHubCallback, getSession } from '#lib/api.js'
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

			const params = new URLSearchParams(window.location.search)
			const code = params.get('code') || ''
			const state = params.get('state') || ''
			if (!code || !state) {
				error = 'Missing code or state from GitHub callback.'
				return
			}

			const res = await completeGitHubCallback({ code, state })
			if (!res.success) {
				error = res.error || 'Failed to complete GitHub App registration.'
				return
			}

			if (res.install_url) {
				window.location.href = res.install_url
			} else {
				window.location.href = '/settings/github'
			}
		} catch (err) {
			error =
				err instanceof Error
					? err.message
					: 'Network error completing GitHub callback.'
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
	<p role="status" class="mt-6.5 text-fg2">Connecting GitHub…</p>
{/if}
