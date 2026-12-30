<script lang="ts">
	import { parseEnvFile } from '#lib/envfile.js'
	import type { EnvFileEntry } from '#lib/envfile.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Textarea } from '#lib/components/ui/textarea/index.js'

	// onAdd returns the reason when nothing was saved: then the text stays.
	let {
		open = $bindable(false),
		start = '',
		title = 'Paste your variables',
		text: lead = 'One per line, as in a .env file. Values are saved encrypted.',
		note,
		onAdd
	}: {
		open: boolean
		start?: string
		title?: string
		text?: string
		/** Says what adding these would do, below the text field. */
		note?: (entries: EnvFileEntry[]) => string
		onAdd: (entries: EnvFileEntry[]) => Promise<string | null> | string | null
	} = $props()

	let text = $state('')
	let working = $state(false)
	let error = $state<string | null>(null)

	$effect(() => {
		if (open) {
			text = start
			error = null
		}
	})

	let parsed = $derived(parseEnvFile(text))
	let count = $derived(parsed.entries.length)

	async function add(e: SubmitEvent) {
		e.preventDefault()
		if (parsed.invalid.length > 0) {
			error = `Nothing was added. ${parsed.invalid.map((i) => `Line ${i.line}: ${i.reason}`).join('. ')}.`
			return
		}
		if (count === 0) {
			error = 'Write at least one variable, such as NAME=value.'
			return
		}
		working = true
		error = await onAdd(parsed.entries)
		working = false
		if (error) return
		text = ''
		open = false
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>{title}</Dialog.Title>
			<Dialog.Description>
				{lead}
			</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={add} class="-mt-1 grid gap-4.5">
			<Textarea
				bind:value={text}
				aria-label="Variables"
				placeholder="NAME=value"
				autocomplete="off"
				autocapitalize="off"
				spellcheck={false}
				class={`field-sizing-fixed py-3.5 font-mono text-xs/[normal] ${note ? 'h-42.5' : 'mb-1.75 h-37.5'}`}
			/>
			{#if note && count > 0}
				<b class="mt-0.5 font-semibold wrap-anywhere">{note(parsed.entries)}</b>
			{/if}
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
				<Button type="submit" disabled={working}>
					{working
						? 'Saving…'
						: `Add ${count === 1 ? '1 variable' : `${count || ''} variables`.replace('  ', ' ')}`}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
