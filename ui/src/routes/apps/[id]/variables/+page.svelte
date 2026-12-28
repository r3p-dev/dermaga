<script lang="ts">
	import { getContext } from 'svelte'
	import type { AppDetailResponse } from '#lib/types/api.js'
	import LinkedDatabases from '#lib/components/organisms/LinkedDatabases.svelte'
	import EnvEditor from '#lib/components/organisms/EnvEditor.svelte'

	const ctx = getContext<{
		readonly app: AppDetailResponse | null
		refresh: () => Promise<void>
	}>('appWorkspace')
</script>

{#if ctx.app}
	<div class="space-y-8">
		<EnvEditor
			appId={ctx.app.id}
			env={ctx.app.env || []}
			envVersion={ctx.app.env_version}
			onUpdated={() => ctx.refresh()}
		/>
		<LinkedDatabases
			appId={ctx.app.id}
			envKeys={(ctx.app.env || []).map((v) => v.key).join()}
		/>
	</div>
{/if}
