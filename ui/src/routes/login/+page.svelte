<script lang="ts">
	import { login, getSession } from '#lib/api.js'
	import { onMount } from 'svelte'
	import { KeyRound, Lock, ShieldCheck } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import Kbd from '#lib/components/atoms/Kbd.svelte'

	let password = $state('')
	let totpCode = $state('')
	let totpRequired = $state(false)
	let loading = $state(false)
	let error = $state<string | null>(null)
	let hostLabel = $state('this server')

	onMount(async () => {
		hostLabel = window.location.host || 'this server'
		try {
			const s = await getSession()
			if (s.authenticated) {
				window.location.href = '/'
			}
		} catch (err) {
			console.error(err)
		}
	})

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault()
		if (!password) return

		loading = true
		error = null

		try {
			const res = await login({
				password,
				...(totpRequired ? { totp_code: totpCode.trim() } : {})
			})
			if (res.success) {
				window.location.href = '/'
			} else {
				if (res.totp_required) {
					totpRequired = true
				}
				error = res.error || 'Authentication failed'
			}
		} catch (err) {
			error = err instanceof Error ? err.message : 'Network error'
		} finally {
			loading = false
		}
	}
</script>

<svelte:head>
	<title>Sign in &bull; dermaga</title>
</svelte:head>

<div class="flex flex-1 flex-col items-center justify-center px-4 py-12">
	<div class="w-full max-w-[400px]">
		<div
			class="rounded-2xl border border-border bg-card p-7 shadow-(--shadow-panel)"
		>
			<div class="mb-6 flex items-center gap-3.5">
				<img
					src="/logo.svg"
					alt="dermaga"
					class="h-9 w-10 shrink-0 object-contain"
				/>
				<div class="min-w-0">
					<h1 class="text-xl font-semibold tracking-tight text-foreground">
						{totpRequired ? 'Two-factor code' : 'Sign in'}
					</h1>
					<p class="truncate text-[13px] text-muted-foreground">
						{totpRequired
							? 'Enter the 6-digit code from your authenticator app'
							: `to the dermaga panel on ${hostLabel}`}
					</p>
				</div>
			</div>

			{#if error}
				<div
					role="alert"
					class="mb-4 rounded-lg border border-err/25 bg-err-bg px-3 py-2.5 text-xs font-medium text-err"
				>
					{error}
				</div>
			{/if}

			<form onsubmit={handleSubmit} class="space-y-4">
				{#if !totpRequired}
					<FormField label="Password" forId="admin-password" required>
						<div class="relative">
							<Lock
								class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
							/>
							<Input
								id="admin-password"
								type="password"
								bind:value={password}
								placeholder="••••••••••••"
								required
								class="h-9 pl-9 text-[13px]"
							/>
						</div>
					</FormField>
				{:else}
					<FormField label="Authenticator code" forId="totp-code" required>
						<div class="relative">
							<ShieldCheck
								class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
							/>
							<Input
								id="totp-code"
								type="text"
								inputmode="numeric"
								autocomplete="one-time-code"
								pattern="[0-9]*"
								maxlength={6}
								bind:value={totpCode}
								placeholder="123456"
								required
								class="h-9 pl-9 font-mono text-sm tracking-[0.2em]"
							/>
						</div>
					</FormField>
				{/if}

				<Button
					type="submit"
					disabled={loading ||
						!password ||
						(totpRequired && totpCode.trim().length !== 6)}
					class="h-9 w-full justify-center gap-2 text-[13px]"
				>
					{#if loading}
						<span>Verifying…</span>
					{:else if totpRequired}
						<span>Verify &amp; sign in</span>
					{:else}
						<span>Continue</span>
						<Kbd
							class="border-primary-foreground/25 bg-transparent text-primary-foreground"
						>
							↵
						</Kbd>
					{/if}
				</Button>

				{#if totpRequired}
					<Button
						type="button"
						variant="ghost"
						onclick={() => {
							totpRequired = false
							totpCode = ''
							error = null
						}}
						class="w-full text-xs text-muted-foreground"
					>
						<KeyRound class="size-3.5" />
						<span>Back to password</span>
					</Button>
				{/if}
			</form>

			<p
				class="mt-5 border-t border-border pt-4 text-xs leading-relaxed text-muted-foreground"
			>
				Forgot it? On the server run
				<code
					class="rounded bg-muted px-1.5 py-0.5 font-mono text-[11.5px] text-foreground"
				>
					dermaga admin set-password
				</code>.
			</p>
		</div>

		<div class="mt-4 text-center font-mono text-[11.5px] text-muted-foreground">
			dermaga · {hostLabel}
		</div>
	</div>
</div>
