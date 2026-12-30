<script lang="ts">
	import { untrack } from 'svelte'
	import {
		createBackupDestination,
		deleteBackupDestination,
		testBackupDestination,
		type BackupDestinationView
	} from '#lib/backups.js'
	import { placeName, regionOf } from '#lib/database.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'

	let {
		open = $bindable(false),
		folder,
		onAdded
	}: {
		open: boolean
		folder: string
		/** Called once the place answered; `warning` when others can read it. */
		onAdded: (
			place: BackupDestinationView,
			warning: string
		) => Promise<void> | void
	} = $props()

	const empty = () => ({
		address: '',
		bucket: '',
		folder: untrack(() => folder),
		key: '',
		secret: '',
		name: '',
		region: '',
		encrypt: true
	})
	let form = $state(empty())
	let busy = $state(false)
	let error = $state<string | null>(null)

	$effect(() => {
		if (open)
			untrack(() => {
				form = empty()
				error = null
			})
	})

	let ready = $derived(
		[form.address, form.bucket, form.key, form.secret].every((v) => v.trim())
	)

	async function save(e: SubmitEvent) {
		e.preventDefault()
		if (!ready || busy) return
		busy = true
		error = null
		const typed = form.address.trim().replace(/\/+$/, '')
		const endpoint = /^https?:\/\//i.test(typed) ? typed : `https://${typed}`
		try {
			const place = await createBackupDestination({
				name: form.name.trim() || placeName(endpoint),
				endpoint,
				region: form.region.trim() || regionOf(endpoint),
				bucket: form.bucket.trim(),
				prefix: form.folder.trim(),
				access_key: form.key.trim(),
				secret_key: form.secret,
				request_sse: form.encrypt
			})
			let warning = ''
			try {
				const res = await testBackupDestination(place.id)
				if (res.public_warning)
					warning = res.warning_message || 'Other people can read this bucket.'
			} catch (err) {
				// A place that does not work must not stay in the list as if it did.
				await deleteBackupDestination(place.id)
				throw err
			}
			await onAdded(place, warning)
			open = false
		} catch (err) {
			error = err instanceof Error ? err.message : 'It was not saved.'
		} finally {
			busy = false
		}
	}

	const plain = {
		autocomplete: 'off',
		autocapitalize: 'off',
		spellcheck: false,
		class: 'font-mono text-xs'
	} as const
</script>

<Dialog.Root bind:open>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>Add a place for backups</Dialog.Title>
			<Dialog.Description>
				Works with Amazon S3, Cloudflare R2, Backblaze B2 and similar. The keys
				are saved encrypted.
			</Dialog.Description>
		</Dialog.Header>
		<form class="contents" onsubmit={save}>
			<div class="grid gap-3.5">
				<FormField label="Address" forId="place-address">
					<Input
						id="place-address"
						bind:value={form.address}
						placeholder="https://s3.example.com"
						{...plain}
					/>
				</FormField>
				<div class="grid gap-3.5 sm:grid-cols-2">
					<FormField label="Bucket" forId="place-bucket">
						<Input id="place-bucket" bind:value={form.bucket} {...plain} />
					</FormField>
					<FormField label="Folder" forId="place-folder">
						<Input id="place-folder" bind:value={form.folder} {...plain} />
					</FormField>
				</div>
				<div class="grid gap-3.5 sm:grid-cols-2">
					<FormField label="Access key" forId="place-key">
						<Input id="place-key" bind:value={form.key} {...plain} />
					</FormField>
					<FormField label="Secret key" forId="place-secret">
						<Input
							id="place-secret"
							type="password"
							bind:value={form.secret}
							autocomplete="off"
						/>
					</FormField>
				</div>
				<MoreOptions class="mt-1">
					<div class="grid gap-3.5 sm:grid-cols-2">
						<FormField label="Name" forId="place-name">
							<Input
								id="place-name"
								bind:value={form.name}
								placeholder={placeName(form.address) || 'The address'}
								autocomplete="off"
							/>
						</FormField>
						<FormField label="Region" forId="place-region">
							<Input
								id="place-region"
								bind:value={form.region}
								placeholder={regionOf(form.address)}
								{...plain}
							/>
						</FormField>
					</div>
					<CheckLine
						bind:checked={form.encrypt}
						id="place-encrypt"
						title="Ask the place to encrypt the files"
						text="Turn this off when the place does not know it."
					/>
				</MoreOptions>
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
				<Button
					variant="secondary"
					disabled={busy}
					onclick={() => (open = false)}
				>
					Cancel
				</Button>
				<Button type="submit" disabled={!ready || busy}>
					{busy ? 'Testing…' : 'Test and save'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
