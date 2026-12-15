<script lang="ts">
	import {
		changePassword,
		disableSettingsTOTP,
		enableSettingsTOTP,
		getSession,
		initSettingsTOTP
	} from '#lib/api.js'
	import type { SessionInfo, SetupTOTPInitResponse } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '../../molecules/FormField.svelte'
	import StatusBadge from '../../atoms/StatusBadge.svelte'
	import CopyValue from '../../atoms/CopyValue.svelte'

	let session = $state<SessionInfo | null>(null)
	let currentPassword = $state('')
	let newPassword = $state('')
	let pwSaving = $state(false)
	let pwError = $state<string | null>(null)
	let pwSuccess = $state<string | null>(null)

	let totpInit = $state<SetupTOTPInitResponse | null>(null)
	let totpPassword = $state('')
	let totpCode = $state('')
	let disablePassword = $state('')
	let disableCode = $state('')
	let totpLoading = $state(false)
	let totpError = $state<string | null>(null)
	let totpSuccess = $state<string | null>(null)

	onMount(async () => {
		try {
			session = await getSession()
		} catch {
			session = null
		}
	})

	async function handlePassword(e: SubmitEvent) {
		e.preventDefault()
		pwSaving = true
		pwError = null
		pwSuccess = null
		try {
			const res = await changePassword({
				current_password: currentPassword,
				new_password: newPassword
			})
			if (!res.success) {
				pwError = res.error || 'Failed to update password'
			} else {
				pwSuccess = 'Password updated.'
				currentPassword = ''
				newPassword = ''
			}
		} catch (err) {
			pwError = err instanceof Error ? err.message : 'Network error'
		} finally {
			pwSaving = false
		}
	}

	async function handleStartTOTP(e: SubmitEvent) {
		e.preventDefault()
		totpLoading = true
		totpError = null
		try {
			totpInit = await initSettingsTOTP({ current_password: totpPassword })
		} catch (err) {
			totpError =
				err instanceof Error ? err.message : 'Failed to start 2FA setup'
		} finally {
			totpLoading = false
		}
	}

	async function handleEnableTOTP(e: SubmitEvent) {
		e.preventDefault()
		totpLoading = true
		totpError = null
		try {
			const res = await enableSettingsTOTP({ code: totpCode.trim() })
			if (!res.success) {
				totpError = res.error || 'Invalid code'
			} else {
				totpInit = null
				totpPassword = ''
				totpCode = ''
				totpSuccess = 'Two-factor authentication enabled.'
				session = await getSession()
			}
		} catch (err) {
			totpError = err instanceof Error ? err.message : 'Failed to enable 2FA'
		} finally {
			totpLoading = false
		}
	}

	async function handleDisableTOTP(e: SubmitEvent) {
		e.preventDefault()
		totpLoading = true
		totpError = null
		try {
			const res = await disableSettingsTOTP({
				current_password: disablePassword,
				totp_code: disableCode.trim()
			})
			if (!res.success) {
				totpError = res.error || 'Failed to disable 2FA'
			} else {
				disablePassword = ''
				disableCode = ''
				totpSuccess = 'Two-factor authentication disabled.'
				session = await getSession()
			}
		} catch (err) {
			totpError = err instanceof Error ? err.message : 'Failed to disable 2FA'
		} finally {
			totpLoading = false
		}
	}
</script>

<div class="max-w-2xl space-y-6">
	<!-- Password -->
	<form
		onsubmit={handlePassword}
		class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
	>
		<div>
			<h2 class="text-sm font-semibold text-foreground">Panel password</h2>
			<p class="mt-0.5 text-xs text-muted-foreground">
				The panel password is separate from the server's Linux password;
				changing one never changes the other.
			</p>
		</div>

		{#if pwError}
			<div
				class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
			>
				{pwError}
			</div>
		{/if}
		{#if pwSuccess}
			<div
				class="rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok"
			>
				{pwSuccess}
			</div>
		{/if}

		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<FormField label="Current password" forId="sec-cur-pw" required>
				<Input
					id="sec-cur-pw"
					type="password"
					bind:value={currentPassword}
					required
				/>
			</FormField>
			<FormField label="New password" forId="sec-new-pw" required>
				<Input
					id="sec-new-pw"
					type="password"
					bind:value={newPassword}
					required
				/>
			</FormField>
		</div>

		<div class="flex justify-end pt-2">
			<Button
				type="submit"
				size="sm"
				disabled={pwSaving || !currentPassword || !newPassword}
			>
				{pwSaving ? 'Updating…' : 'Update password'}
			</Button>
		</div>
	</form>

	<!-- Two-factor -->
	<section
		class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
	>
		<div class="flex items-center justify-between gap-3">
			<div>
				<h2 class="text-sm font-semibold text-foreground">
					Two-factor sign-in
				</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					Require a 6-digit TOTP code from an authenticator app on sign-in.
				</p>
			</div>
			{#if session}
				<StatusBadge
					label={session.totp_enabled ? 'Enabled' : 'Disabled'}
					tone={session.totp_enabled ? 'ok' : 'warn'}
				/>
			{/if}
		</div>

		{#if totpError}
			<div
				class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
			>
				{totpError}
			</div>
		{/if}
		{#if totpSuccess}
			<div
				class="rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok"
			>
				{totpSuccess}
			</div>
		{/if}

		{#if session?.totp_enabled}
			<form
				onsubmit={handleDisableTOTP}
				class="space-y-3 border-t border-border pt-4"
			>
				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<FormField label="Current password" forId="totp-dis-pw" required>
						<Input
							id="totp-dis-pw"
							type="password"
							bind:value={disablePassword}
							required
						/>
					</FormField>
					<FormField label="Authenticator code" forId="totp-dis-code" required>
						<Input
							id="totp-dis-code"
							bind:value={disableCode}
							maxlength={6}
							placeholder="123456"
							class="font-mono"
							required
						/>
					</FormField>
				</div>
				<div class="flex justify-end">
					<Button
						variant="destructive"
						size="sm"
						type="submit"
						disabled={totpLoading}
					>
						Disable 2FA
					</Button>
				</div>
			</form>
		{:else if totpInit}
			<form
				onsubmit={handleEnableTOTP}
				class="space-y-4 border-t border-border pt-4"
			>
				<div class="flex flex-col gap-4 sm:flex-row sm:items-center">
					{#if totpInit.qr_svg}
						<img
							src={`data:image/svg+xml;utf8,${encodeURIComponent(totpInit.qr_svg)}`}
							alt="TOTP QR code"
							class="size-32 rounded-lg border border-border bg-white p-1.5"
						/>
					{/if}
					<div class="min-w-0 flex-1 space-y-2">
						<p class="text-xs text-fg2">
							Scan this QR code in your authenticator app or enter the secret
							manually:
						</p>
						<CopyValue value={totpInit.secret} />
					</div>
				</div>
				<div class="flex items-end gap-3">
					<FormField
						label="6-digit code"
						forId="totp-verify-code"
						class="flex-1"
						required
					>
						<Input
							id="totp-verify-code"
							bind:value={totpCode}
							maxlength={6}
							placeholder="123456"
							class="font-mono"
							required
						/>
					</FormField>
					<Button
						type="submit"
						size="sm"
						disabled={totpLoading || totpCode.trim().length !== 6}
					>
						Verify &amp; enable
					</Button>
				</div>
			</form>
		{:else}
			<form
				onsubmit={handleStartTOTP}
				class="flex items-end gap-3 border-t border-border pt-4"
			>
				<FormField
					label="Confirm password to set up 2FA"
					forId="totp-init-pw"
					class="flex-1"
					required
				>
					<Input
						id="totp-init-pw"
						type="password"
						bind:value={totpPassword}
						required
					/>
				</FormField>
				<Button type="submit" size="sm" disabled={totpLoading || !totpPassword}>
					Set up 2FA
				</Button>
			</form>
		{/if}
	</section>
</div>
