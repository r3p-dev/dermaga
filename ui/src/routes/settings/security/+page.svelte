<script lang="ts">
	import { onMount } from 'svelte'
	import {
		changePassword,
		disableSettingsTOTP,
		getSigninBlocks,
		unblockSignins
	} from '#lib/api.js'
	import { shell } from '#lib/shell.svelte.js'
	import { fullDate } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { SigninProtectionResponse } from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import CheckRow from '#lib/components/molecules/CheckRow.svelte'
	import CommandLine from '#lib/components/molecules/CommandLine.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'

	const MIN = 12
	const reason = (err: unknown) =>
		err instanceof Error ? err.message : 'The panel gave no answer. Try again.'

	let phoneCode = $derived(shell.session?.totp_enabled ?? false)

	let protection = $state<SigninProtectionResponse | null>(null)
	let blockedOpen = $state(false)
	let closeButton = $state<HTMLButtonElement | null>(null)
	let unblocking = $state(false)
	let blockError = $state<string | null>(null)
	async function loadBlocks() {
		blockError = null
		try {
			protection = await getSigninBlocks()
		} catch (err) {
			blockError = reason(err)
		}
	}
	onMount(() => void loadBlocks())

	let byFirewall = $derived(
		protection?.blocked.some((b) => b.by_firewall) ?? false
	)
	let byPanel = $derived(
		protection?.blocked.some((b) => !b.by_firewall) ?? false
	)
	const hours = (minutes: number) =>
		minutes === 60 ? '1 hour' : `${minutes} minutes`

	async function unblock() {
		unblocking = true
		blockError = null
		try {
			const res = await unblockSignins()
			if (!res.ok) throw new Error(res.error)
			protection = res.data
			if (res.data.blocked.length === 0) {
				blockedOpen = false
				pushToast('Nobody is blocked now', 'ok')
			}
		} catch (err) {
			blockError = reason(err)
		} finally {
			unblocking = false
		}
	}

	let current = $state('')
	let next = $state('')
	let code = $state('')
	let saving = $state(false)
	let error = $state<{
		field: 'current' | 'next' | 'code'
		text: string
	} | null>(null)
	async function change(e: SubmitEvent) {
		e.preventDefault()
		error = null
		if (!current) error = { field: 'current', text: 'Enter your password.' }
		else if (next.length < MIN)
			error = { field: 'next', text: `Use at least ${MIN} characters.` }
		else if (phoneCode && code.trim().length !== 6)
			error = { field: 'code', text: 'Type all 6 digits.' }
		if (error) return
		saving = true
		try {
			const res = await changePassword({
				current_password: current,
				new_password: next,
				totp_code: code.trim()
			})
			if (!res.success) {
				const text = res.error || 'It was not saved.'
				const field = /authenticator code/i.test(text)
					? 'code'
					: /^password/i.test(text)
						? 'next'
						: 'current'
				error = { field, text }
				return
			}
			current = next = code = ''
			pushToast('Password changed. Other devices have to sign in again', 'ok')
		} catch (err) {
			error = { field: 'current', text: reason(err) }
		} finally {
			saving = false
		}
	}

	let offOpen = $state(false)
	let offPassword = $state('')
	let offCode = $state('')
	let offError = $state<string | null>(null)
	let turningOff = $state(false)
	async function turnOff() {
		turningOff = true
		offError = null
		try {
			const res = await disableSettingsTOTP({
				current_password: offPassword,
				totp_code: offCode.trim()
			})
			if (!res.success) throw new Error(res.error || 'It did not work.')
			if (shell.session) shell.session.totp_enabled = false
			offOpen = false
			pushToast('Sign-in asks only for your password now', 'ok')
		} catch (err) {
			offError = reason(err)
		} finally {
			turningOff = false
			offPassword = offCode = ''
		}
	}
</script>

<ul>
	<SettingRow
		icon="phone"
		tone={phoneCode ? 'ok' : 'muted'}
		title="Code from your phone"
		text={phoneCode
			? 'Asks for a 6-digit code after your password.'
			: 'Asks for a 6-digit code after your password. Recommended, because anyone can open the sign-in page.'}
	>
		<StatusBadge
			label={phoneCode ? 'On' : 'Off'}
			tone={phoneCode ? 'ok' : 'warn'}
		/>
		{#if phoneCode}
			<Button
				variant="secondary"
				size="sm"
				onclick={() => {
					offError = null
					offOpen = true
				}}
			>
				Turn off
			</Button>
		{:else}
			<Button size="sm" href="/two-factor">Set up</Button>
		{/if}
	</SettingRow>
	<SettingRow
		icon="lock"
		tone="ok"
		title="Protection against guessing"
		text={protection
			? `${protection.tries} wrong passwords in ${protection.window_minutes} minutes block that address for ${hours(protection.block_minutes)}. ${protection.blocked_today} blocked today.`
			: (blockError ?? 'Loading…')}
	>
		<StatusBadge label="On" tone="ok" />
		<Button
			variant="secondary"
			size="sm"
			onclick={() => {
				blockedOpen = true
				void loadBlocks()
			}}
		>
			View blocked
		</Button>
	</SettingRow>
</ul>

<SectionHead
	title="Change your password"
	text="This is the password of the panel, not of the server itself."
	class="mt-9"
/>
<form novalidate onsubmit={change} class="mt-4.5 grid max-w-115 gap-4.5">
	<FormField
		label="Current password"
		forId="sec-cur-pw"
		error={error?.field === 'current' ? error.text : undefined}
	>
		<Input
			id="sec-cur-pw"
			type="password"
			autocomplete="current-password"
			bind:value={current}
			aria-invalid={error?.field === 'current' ? 'true' : undefined}
		/>
	</FormField>
	<FormField
		label="New password"
		forId="sec-new-pw"
		hint={`${next.length >= MIN ? 'Long enough. ' : ''}At least ${MIN} characters.`}
		error={error?.field === 'next' ? error.text : undefined}
	>
		<Input
			id="sec-new-pw"
			type="password"
			autocomplete="new-password"
			bind:value={next}
			aria-invalid={error?.field === 'next' ? 'true' : undefined}
		/>
	</FormField>
	{#if phoneCode}
		<FormField
			label="Code from your phone"
			forId="sec-code"
			error={error?.field === 'code' ? error.text : undefined}
		>
			<Input
				id="sec-code"
				inputmode="numeric"
				autocomplete="one-time-code"
				maxlength={6}
				bind:value={code}
				aria-invalid={error?.field === 'code' ? 'true' : undefined}
			/>
		</FormField>
	{/if}
	<Button type="submit" class="mt-1 justify-self-start" disabled={saving}>
		{saving ? 'Changing…' : 'Change password'}
	</Button>
</form>

<Dialog.Root bind:open={blockedOpen}>
	<!-- Not on the copy button: its tooltip would cover the text. -->
	<Dialog.Content
		onOpenAutoFocus={(e) => {
			e.preventDefault()
			closeButton?.focus()
		}}
	>
		<Dialog.Header>
			<Dialog.Title>Blocked addresses</Dialog.Title>
			<Dialog.Description>
				{#if !protection || protection.blocked.length > 0}
					These tried to sign in too many times.
					{#if protection && !byPanel}
						Each is blocked for {hours(protection.block_minutes)}.
					{/if}
				{:else}
					Nobody is blocked now.
				{/if}
			</Dialog.Description>
		</Dialog.Header>
		{#if protection && protection.blocked.length > 0}
			<ul class="-my-1">
				{#each protection.blocked as b (b.address)}
					<CheckRow
						tone="err"
						icon="alert"
						title={b.address}
						text={`${b.tries} wrong ${b.tries === 1 ? 'try' : 'tries'}. ${b.by_firewall ? 'Blocked' : 'Has to wait'} until ${fullDate(new Date(b.until))}`}
					/>
				{/each}
			</ul>
		{/if}
		{#if protection && byFirewall}
			<div>
				<p>
					The firewall of the server holds {byPanel
						? 'some of these'
						: 'these'}, and only its owner can open it. Run this on the server:
				</p>
				<CommandLine command={protection.unblock_command} class="mt-2" />
				<p class="mt-2 text-muted-foreground">
					After that, the address can stay in this list for up to {hours(
						protection.block_minutes
					)}.
				</p>
			</div>
		{/if}
		{#if blockError}
			<p role="alert" class="rounded-lg bg-err-bg px-4 py-3 text-err">
				{blockError}
			</p>
		{/if}
		<Dialog.Footer>
			<Button
				bind:ref={closeButton}
				variant="secondary"
				onclick={() => (blockedOpen = false)}
			>
				{byPanel ? 'Cancel' : 'Close'}
			</Button>
			{#if byPanel}
				<Button disabled={unblocking} onclick={unblock}>
					{unblocking ? 'Working…' : 'Unblock all'}
				</Button>
			{/if}
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<ConfirmDialog
	bind:open={offOpen}
	title="Turn off the code from your phone?"
	description="After this, your password alone opens the panel."
	confirmLabel="Turn off"
	destructive
	disabled={!offPassword || offCode.trim().length !== 6}
	loading={turningOff}
	error={offError}
	onConfirm={turnOff}
>
	<div class="grid gap-4.5">
		<FormField label="Password" forId="off-password">
			<Input
				id="off-password"
				type="password"
				autocomplete="current-password"
				bind:value={offPassword}
			/>
		</FormField>
		<FormField label="Code from your phone" forId="off-code">
			<Input
				id="off-code"
				inputmode="numeric"
				autocomplete="one-time-code"
				maxlength={6}
				bind:value={offCode}
			/>
		</FormField>
	</div>
</ConfirmDialog>
