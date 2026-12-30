<script lang="ts">
	import type { EnvExampleEntry, EnvVarInput } from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'

	let {
		open = $bindable(false),
		entries,
		onSave
	}: {
		open: boolean
		entries: EnvExampleEntry[]
		onSave: (changes: EnvVarInput[]) => Promise<string | null>
	} = $props()

	let off = $state<string[]>([])
	let working = $state(false)
	let error = $state<string | null>(null)
	$effect(() => {
		if (!open) return
		off = []
		error = null
	})

	let missing = $derived(entries.filter((e) => !e.already_set))
	let set = $derived(entries.length - missing.length)
	let chosen = $derived(missing.filter((e) => !off.includes(e.key)))

	async function add(e: SubmitEvent) {
		e.preventDefault()
		working = true
		error = await onSave(
			chosen.map(({ key, value }) => ({
				key,
				value,
				runtime: true,
				build_time: false
			}))
		)
		working = false
		if (!error) open = false
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>Fill in from your code</Dialog.Title>
			<Dialog.Description>
				Your code has an example file with {entries.length}
				{entries.length === 1 ? 'name' : 'names'}. {set === 0
					? 'None is set yet.'
					: set === 1
						? '1 is already set and stays as it is.'
						: `${set} are already set and stay as they are.`}
			</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={add} class="grid gap-4.5">
			<div class="-mt-1">
				{#each missing as e (e.key)}
					<div class="py-2.25">
						<CheckLine
							bind:checked={
								() => !off.includes(e.key),
								(on) =>
									(off = on ? off.filter((k) => k !== e.key) : [...off, e.key])
							}
							title={e.key}
							text={e.value || 'No example. Fill it in afterwards'}
						/>
					</div>
				{/each}
			</div>
			{#if error}
				<p
					role="alert"
					class="rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
				>
					{error}
				</p>
			{/if}
			<Dialog.Footer>
				<Button variant="secondary" onclick={() => (open = false)}>
					Cancel
				</Button>
				<Button type="submit" disabled={working || chosen.length === 0}>
					{working
						? 'Saving…'
						: `Add ${chosen.length} ${chosen.length === 1 ? 'variable' : 'variables'}`}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
