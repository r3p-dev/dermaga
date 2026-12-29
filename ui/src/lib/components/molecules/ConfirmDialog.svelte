<script lang="ts">
	import type { Snippet } from 'svelte'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from './FormField.svelte'

	let {
		open = $bindable(false),
		title,
		description,
		confirmLabel = 'Confirm',
		cancelLabel = 'Cancel',
		destructive = false,
		confirmText,
		loading = false,
		error = null,
		onConfirm,
		children
	}: {
		open: boolean
		title: string
		description: string
		confirmLabel?: string
		cancelLabel?: string
		destructive?: boolean
		confirmText?: string
		loading?: boolean
		error?: string | null
		onConfirm: () => Promise<void> | void
		children?: Snippet
	} = $props()

	let typed = $state('')

	let canConfirm = $derived(
		!loading && (!confirmText || typed.trim() === confirmText)
	)

	$effect(() => {
		if (!open) {
			typed = ''
		}
	})

	async function handleConfirm() {
		if (!canConfirm) return
		await onConfirm()
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>
				{title}
			</Dialog.Title>
			<Dialog.Description>
				{description}
			</Dialog.Description>
		</Dialog.Header>

		{#if children}
			<div class="py-1">
				{@render children()}
			</div>
		{/if}

		{#if confirmText}
			<div class="py-2">
				<FormField
					label={`Type "${confirmText}" to confirm`}
					forId="confirm-dialog-input"
				>
					<Input
						id="confirm-dialog-input"
						bind:value={typed}
						placeholder={confirmText}
						class="font-mono"
					/>
				</FormField>
			</div>
		{/if}

		{#if error}
			<p role="alert" class="rounded-lg bg-err-bg px-4 py-3 text-err">
				{error}
			</p>
		{/if}

		<Dialog.Footer>
			<Button
				variant="secondary"
				onclick={() => (open = false)}
				disabled={loading}
			>
				{cancelLabel}
			</Button>
			<Button
				variant={destructive ? 'destructive' : 'default'}
				onclick={handleConfirm}
				disabled={!canConfirm}
			>
				{loading ? 'Working…' : confirmLabel}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
