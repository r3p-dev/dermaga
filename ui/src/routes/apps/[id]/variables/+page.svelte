<script lang="ts">
	import { getContext } from 'svelte'
	import type { AppDetailResponse } from '#lib/types/api.js'
	import EnvEditor from '#lib/components/organisms/EnvEditor.svelte'

	const ctx = getContext<{
		readonly app: AppDetailResponse | null
		refresh: () => Promise<void>
	}>('appWorkspace')
</script>

{#if ctx.app}
	<EnvEditor
		appId={ctx.app.id}
		env={ctx.app.env || []}
		onUpdated={() => ctx.refresh()}
	/>
{/if}
