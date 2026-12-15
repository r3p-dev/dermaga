<script lang="ts">
	import { HardDrive, Plus, Trash2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import EmptyState from '../atoms/EmptyState.svelte'
	import { MOCK_VOLUMES, type VolumeMount } from '#lib/mocks/volumes.js'

	let volumes = $state<VolumeMount[]>(MOCK_VOLUMES)
	let name = $state('')
	let mountPath = $state('')

	function handleAdd(e: SubmitEvent) {
		e.preventDefault()
		if (!name.trim() || !mountPath.trim()) return
		volumes = [
			...volumes,
			{
				id: `vol-${Date.now()}`,
				name: name.trim(),
				mountPath: mountPath.trim(),
				size: '0 MB'
			}
		]
		name = ''
		mountPath = ''
	}
</script>

<div class="space-y-4">
	<div>
		<h2 class="text-sm font-semibold tracking-tight text-foreground">
			Volumes
		</h2>
		<p class="mt-0.5 text-[13px] text-muted-foreground">
			Persistent storage mounted into the container across deploys.
		</p>
	</div>

	<form
		onsubmit={handleAdd}
		class="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-card p-3 shadow-(--shadow-panel)"
	>
		<Input
			bind:value={name}
			placeholder="Volume name (e.g. uploads-data)"
			class="h-8 flex-1 font-mono text-xs sm:max-w-[220px]"
		/>
		<Input
			bind:value={mountPath}
			placeholder="Mount path (e.g. /app/uploads)"
			class="h-8 min-w-[200px] flex-1 font-mono text-xs"
		/>
		<Button type="submit" size="sm" class="h-8 gap-1.5 text-xs" disabled={!name.trim() || !mountPath.trim()}>
			<Plus class="size-3.5" />
			<span>Add volume</span>
		</Button>
	</form>

	{#if volumes.length === 0}
		<EmptyState
			title="No volumes"
			description="Attach a persistent volume so uploaded files or state survive container rebuilds."
		>
			{#snippet icon()}
				<HardDrive class="size-5" />
			{/snippet}
		</EmptyState>
	{:else}
		<div class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)">
			{#each volumes as vol (vol.id)}
				<div class="flex items-center justify-between gap-4 border-b border-border px-4 py-3 text-[13px] last:border-b-0">
					<div class="min-w-0">
						<div class="font-mono text-[13px] font-medium text-foreground">{vol.name}</div>
						<div class="mt-0.5 font-mono text-xs text-muted-foreground">
							Mounted at {vol.mountPath}
						</div>
					</div>
					<div class="flex items-center gap-3">
						<span class="font-mono text-xs text-muted-foreground">{vol.size}</span>
						<Button
							variant="ghost"
							size="icon-sm"
							onclick={() => (volumes = volumes.filter((v) => v.id !== vol.id))}
							aria-label={`Remove ${vol.name}`}
							class="text-muted-foreground hover:text-err"
						>
							<Trash2 class="size-3.5" />
						</Button>
					</div>
				</div>
			{/each}
		</div>
	{/if}
</div>
