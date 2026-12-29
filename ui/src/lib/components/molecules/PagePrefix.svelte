<script lang="ts">
	import type { DomainsResponse } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'

	// Only some pages of the addresses go to this app; another app can take the rest.
	let {
		data,
		onSave
	}: {
		data: DomainsResponse
		onSave: (prefix: string, strip: boolean) => Promise<string | null>
	} = $props()

	// svelte-ignore state_referenced_locally
	let prefix = $state(data.path_prefix || '/')
	// svelte-ignore state_referenced_locally
	let strip = $state(data.strip_prefix)
	let busy = $state(false)
	let error = $state<string | undefined>()

	async function save(e: SubmitEvent) {
		e.preventDefault()
		busy = true
		const p = prefix.trim()
		error = (await onSave(p === '/' ? '' : p, strip)) ?? undefined
		busy = false
	}
</script>

<form onsubmit={save} class="grid max-w-xl gap-4.5">
	<FormField
		label="Only for pages under"
		forId="domains-prefix"
		hint="For example /api. Leave / for the whole website. It counts for every address of this app."
		{error}
	>
		<Input
			id="domains-prefix"
			bind:value={prefix}
			aria-invalid={error ? 'true' : undefined}
			class="font-mono text-xs"
			autocomplete="off"
			autocapitalize="off"
			spellcheck={false}
		/>
	</FormField>
	<CheckLine
		bind:checked={strip}
		id="domains-strip"
		title="Hide this part from the app"
		text="With /api, a visitor of /api/cart then opens /cart in the app."
	/>
	<Button
		type="submit"
		variant="secondary"
		class="justify-self-start"
		disabled={busy}
	>
		{busy ? 'Saving…' : 'Save'}
	</Button>
</form>
