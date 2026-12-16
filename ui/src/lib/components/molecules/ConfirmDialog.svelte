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
	<Dialog.Content class="rounded-2xl border-border bg-card sm:max-w-[440px]">
		<Dialog.Header>
			<Dialog.Title class="text-base font-semibold text-foreground">
				{title}
			</Dialog.Title>
			<Dialog.Description class="text-[13px] leading-relaxed text-fg2">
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
						class="font-mono text-[13px]"
					/>
				</FormField>
			</div>
		{/if}

		<Dialog.Footer class="gap-2">
			<Button variant="ghost" onclick={() => (open = false)} disabled={loading}>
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
