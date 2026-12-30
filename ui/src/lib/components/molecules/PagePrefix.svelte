<script lang="ts">
	import { untrack } from 'svelte'
	import type { DomainView } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import SelectMenu from '#lib/components/molecules/SelectMenu.svelte'

	// Which pages of an address go to this app. Each address has its own part (APP-2).
	let {
		addresses,
		onSave
	}: {
		addresses: DomainView[]
		onSave: (
			host: string,
			prefix: string,
			strip: boolean
		) => Promise<string | null>
	} = $props()

	let picked = $state('')
	let address = $derived(
		addresses.find((a) => a.domain === picked) ?? addresses[0]
	)
	let host = $derived(address?.domain ?? '')
	let prefix = $state('/')
	let strip = $state(false)
	let busy = $state(false)
	let error = $state<string | undefined>()

	// Only for another address: the page behind it refreshes, and that must not clear what was typed.
	$effect(() => {
		void host
		untrack(() => {
			prefix = address?.path_prefix || '/'
			strip = address?.strip_prefix ?? false
			error = undefined
		})
	})

	async function save(e: SubmitEvent) {
		e.preventDefault()
		busy = true
		const p = prefix.trim()
		error = (await onSave(host, p === '/' ? '' : p, strip)) ?? undefined
		busy = false
	}
</script>

{#if address}
	<form onsubmit={save} class="grid max-w-xl gap-4.5">
		{#if addresses.length > 1}
			<FormField label="Address" forId="domains-address">
				<SelectMenu
					id="domains-address"
					label="Address"
					bind:value={() => host, (v) => (picked = v)}
					items={addresses.map((a) => [a.domain, a.domain] as const)}
				/>
			</FormField>
		{/if}
		<FormField
			label="Only for pages under"
			forId="domains-prefix"
			hint={`For example /api. Leave / for the whole website. It counts for ${host} only.`}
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
{/if}
