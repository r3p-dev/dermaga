<script lang="ts">
	import { enableSettingsTOTP, initSettingsTOTP } from '#lib/api.js'
	import { shell } from '#lib/shell.svelte.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { SetupTOTPInitResponse } from '#lib/types/api.js'
	import { goto } from '$app/navigation'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CodeInput from '#lib/components/molecules/CodeInput.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import SignInFrame from '#lib/components/molecules/SignInFrame.svelte'

	let password = $state('')
	let setup = $state<SetupTOTPInitResponse | null>(null)
	let code = $state('')
	let working = $state(false)
	let error = $state<string | null>(null)

	const reason = (err: unknown) =>
		err instanceof Error ? err.message : 'The panel gave no answer. Try again.'

	// The server asks for the password again before it hands out a new key.
	async function begin(e: SubmitEvent) {
		e.preventDefault()
		working = true
		error = null
		try {
			setup = await initSettingsTOTP({ current_password: password })
			password = ''
		} catch (err) {
			error = reason(err)
		} finally {
			working = false
		}
	}

	async function turnOn(e: SubmitEvent) {
		e.preventDefault()
		working = true
		error = null
		try {
			const res = await enableSettingsTOTP({ code })
			if (!res.success) throw new Error(res.error)
			if (shell.session) shell.session.totp_enabled = true
			await goto('/')
			pushToast('Two-step sign-in is on', 'ok')
		} catch (err) {
			error = reason(err)
			code = ''
		} finally {
			working = false
		}
	}

	async function copyKey() {
		try {
			await navigator.clipboard.writeText(setup!.secret)
			pushToast('Key copied', 'ok')
		} catch {
			pushToast('Not copied. The browser refused.', 'warn')
		}
	}
</script>

<svelte:head>
	<title>Protect your panel &bull; dermaga</title>
</svelte:head>

{#snippet problem()}
	{#if error}
		<p id="two-factor-error" role="alert" class="mt-2.5 text-err">{error}</p>
	{/if}
{/snippet}

<SignInFrame
	title="Protect your panel"
	text="Besides your password, dermaga asks for a code from your phone. You can also do this later in Settings."
>
	{#if shell.session?.totp_enabled}
		<p class="mt-6 rounded-xl bg-ok-bg px-5 py-4 text-ok">
			This is already on. Signing in asks for a code from your phone.
		</p>
		<Button href="/" class="mt-6">Go to Home</Button>
	{:else if !setup}
		<form onsubmit={begin} class="mt-6">
			<FormField
				label="First, your password"
				forId="current-password"
				hint="So nobody else can do this on a screen you left open."
			>
				<Input
					id="current-password"
					type="password"
					autocomplete="current-password"
					bind:value={password}
					aria-invalid={error ? 'true' : undefined}
					aria-describedby={error ? 'two-factor-error' : undefined}
					required
				/>
			</FormField>
			{@render problem()}
			<div class="mt-5.5 flex flex-wrap gap-3">
				<Button type="submit" disabled={working || !password}>
					{working ? 'Checking…' : 'Continue'}
				</Button>
				<Button variant="secondary" href="/">Skip for now</Button>
			</div>
		</form>
	{:else}
		<form onsubmit={turnOn} class="mt-6">
			<div class="flex flex-wrap items-center gap-5">
				<!-- A QR code is read by a camera: always dark on white, also in dark mode. -->
				<div
					role="img"
					aria-label="QR code for the authenticator app"
					class="size-43 shrink-0 overflow-hidden rounded-[12px] bg-white [&_svg]:size-full"
				>
					{@html setup.qr_svg}
				</div>
				<div class="min-w-0 flex-1 basis-48">
					<b class="font-semibold">Scan this with an authenticator app</b>
					<p class="text-sm text-muted-foreground">
						For example Google Authenticator or 1Password.
					</p>
					<Button variant="link" size="sm" class="-ml-2" onclick={copyKey}>
						Copy the key instead
					</Button>
				</div>
			</div>
			<label for="totp-code" class="mt-5 mb-2.5 block font-semibold">
				Then type the 6 digits it shows
			</label>
			<CodeInput
				id="totp-code"
				bind:value={code}
				invalid={error !== null}
				describedby={error ? 'two-factor-error' : undefined}
			/>
			{@render problem()}
			<div class="mt-5.5 flex flex-wrap gap-3">
				<Button type="submit" disabled={working || code.length !== 6}>
					{working ? 'Checking…' : 'Turn on'}
				</Button>
				<Button variant="secondary" href="/">Skip for now</Button>
			</div>
		</form>
	{/if}
</SignInFrame>
