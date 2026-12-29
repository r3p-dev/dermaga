<script lang="ts">
	import type { Snippet } from 'svelte'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Label } from '#lib/components/ui/label/index.js'

	let {
		open = $bindable(false),
		title,
		description,
		confirmLabel = 'Confirm',
		cancelLabel = 'Cancel',
		destructive = false,
		confirmText,
		disabled = false,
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
		disabled?: boolean
		loading?: boolean
		error?: string | null
		onConfirm: () => Promise<void> | void
		children?: Snippet
	} = $props()

	let typed = $state('')

	let canConfirm = $derived(
		!loading && !disabled && (!confirmText || typed.trim() === confirmText)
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
			<div class="not-has-[*]:hidden">{@render children()}</div>
		{/if}

		{#if confirmText}
			<div class="grid gap-2">
				<Label for="confirm-dialog-input">
					<span>
						Type <span class="font-mono text-xs">{confirmText}</span> to confirm
					</span>
				</Label>
				<Input
					id="confirm-dialog-input"
					bind:value={typed}
					autocomplete="off"
					autocapitalize="off"
					spellcheck={false}
					class="font-mono text-xs"
				/>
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
