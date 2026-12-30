<script lang="ts">
	import { tick } from 'svelte'
	import { login } from '#lib/api.js'
	import { shell } from '#lib/shell.svelte.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CodeInput from '#lib/components/molecules/CodeInput.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import SignInFrame from '#lib/components/molecules/SignInFrame.svelte'

	const COMMAND = 'dermaga admin set-password'

	let password = $state('')
	let code = $state('')
	let askCode = $state(false)
	let loading = $state(false)
	let error = $state<string | null>(null)
	let forgotOpen = $state(false)
	let passwordInput = $state<HTMLInputElement | null>(null)
	let codeInput = $state<HTMLInputElement | null>(null)

	$effect(() => {
		if (shell.session?.authenticated) window.location.href = '/'
	})

	// The API says "Invalid password" or "Invalid code": here both read the same, so nobody learns
	// which of the two was right.
	function plain(message: string | undefined): string {
		const wait = message?.match(/(\d+) seconds?/)?.[1]
		if (message && /invalid|incorrect|wrong/i.test(message)) {
			const again = wait
				? `Wait ${wait} ${wait === '1' ? 'second' : 'seconds'}, then try again.`
				: 'Try again.'
			return `That did not work. ${again}`
		}
		return message || 'The panel gave no answer. Try again.'
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault()
		if (loading) return
		if (askCode ? code.length !== 6 : !password) {
			error = askCode ? 'Type all 6 digits.' : 'Enter your password.'
			;(askCode ? codeInput : passwordInput)?.focus()
			return
		}
		loading = true
		error = null
		try {
			const res = await login({
				password,
				...(askCode ? { totp_code: code } : {})
			})
			if (res.success) {
				window.location.href = '/'
				return
			}
			if (res.totp_required && !askCode) {
				askCode = true
			} else {
				error = plain(res.error)
				code = ''
			}
		} catch {
			error =
				'No connection to the server. Your websites may still work. Try again.'
		} finally {
			loading = false
		}
		await tick()
		;(askCode ? codeInput : passwordInput)?.focus()
	}

	async function copyCommand() {
		try {
			await navigator.clipboard.writeText(COMMAND)
			forgotOpen = false
			pushToast('Command copied', 'ok')
		} catch {
			pushToast('Not copied. Select the command and copy it yourself.', 'warn')
		}
	}
</script>

<svelte:head>
	<title>Sign in &bull; dermaga</title>
</svelte:head>

<SignInFrame
	title={askCode ? 'Enter your code' : 'Welcome back'}
	text={askCode
		? 'Open the authenticator app on your phone and type the 6 digits.'
		: 'Sign in to look after your websites.'}
>
	<form onsubmit={submit} novalidate class="mt-7">
		<!-- For password managers: which account this password belongs to. -->
		<input
			type="text"
			name="username"
			value="admin"
			autocomplete="username"
			readonly
			tabindex="-1"
			aria-hidden="true"
			class="sr-only"
		/>
		{#if askCode}
			<CodeInput
				id="totp-code"
				bind:value={code}
				bind:ref={codeInput}
				invalid={error !== null}
				describedby={error ? 'sign-in-error' : undefined}
			/>
		{:else}
			<FormField label="Password" forId="admin-password">
				<Input
					id="admin-password"
					name="password"
					type="password"
					autocomplete="current-password"
					bind:value={password}
					bind:ref={passwordInput}
					aria-invalid={error ? 'true' : undefined}
					aria-describedby={error ? 'sign-in-error' : undefined}
					required
				/>
			</FormField>
		{/if}
		{#if error}
			<p id="sign-in-error" role="alert" class="mt-2.5 text-err">{error}</p>
		{/if}
		<Button type="submit" size="lg" class="mt-5.5 w-full" disabled={loading}>
			{loading ? 'Checking…' : askCode ? 'Continue' : 'Sign in'}
		</Button>
	</form>
	{#if askCode}
		<Button
			variant="link"
			class="mt-4.5 -ml-2"
			onclick={() => {
				askCode = false
				code = ''
				error = null
			}}
		>
			Back to password
		</Button>
	{:else}
		<Button
			variant="link"
			class="mt-4.5 -ml-2"
			onclick={() => (forgotOpen = true)}
		>
			I forgot my password
		</Button>
	{/if}
</SignInFrame>

<Dialog.Root bind:open={forgotOpen}>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>Set a new password</Dialog.Title>
			<Dialog.Description>
				Only someone with access to the server can do this. Connect to it over
				SSH and run:
			</Dialog.Description>
		</Dialog.Header>
		<code class="rounded-[12px] bg-secondary px-4 py-3.5 text-xs break-all">
			{COMMAND}
		</code>
		<Dialog.Footer>
			<Button variant="secondary" onclick={() => (forgotOpen = false)}>
				Cancel
			</Button>
			<Button onclick={copyCommand}>Copy command</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
