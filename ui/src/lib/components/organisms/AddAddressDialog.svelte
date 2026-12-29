<script lang="ts">
	import { untrack } from 'svelte'
	import { checkDomainDNS } from '#lib/api.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { DomainInput, DomainsResponse } from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import Segmented from '#lib/components/molecules/Segmented.svelte'

	export interface Saved {
		error: string | null
		fields?: Record<string, string>
	}

	let {
		open = $bindable(false),
		data,
		onSave
	}: {
		open: boolean
		data: DomainsResponse
		onSave: (domains: DomainInput[]) => Promise<Saved>
	} = $props()

	let address = $state('')
	let what = $state<'alias' | 'redirect'>('alias')
	let main = $state(false)
	let www = $state(false)
	let prefix = $state('/')
	let strip = $state(false)
	let hint = $state<string | null>(null)
	let busy = $state(false)
	let error = $state<string | undefined>()
	let prefixError = $state<string | undefined>()
	let otherError = $state<string | null>(null)

	function reset() {
		address = ''
		what = 'alias'
		main = www = false
		prefix = '/'
		strip = false
		hint = null
		error = prefixError = undefined
		otherError = null
	}
	// Only when it opens: the page behind it refreshes, and that must not clear what was typed.
	$effect(() => {
		if (open) untrack(reset)
	})

	let host = $derived(address.trim().replace(/\.$/, '').toLowerCase())
	let first = $derived(data.domains.length === 0)
	let panel = $derived(
		data.panel_domain.trim().replace(/\.$/, '').toLowerCase()
	)

	// The address is looked up while typing; saving checks it again.
	let timer: ReturnType<typeof setTimeout> | undefined
	function look() {
		clearTimeout(timer)
		hint = null
		error = undefined
		const asked = host
		if (!asked.includes('.')) return
		timer = setTimeout(async () => {
			const res = await checkDomainDNS({ domain: asked }).catch(() => null)
			if (!res || asked !== host) return
			hint = res.matches
				? 'It points to your server.'
				: (res.error ?? 'It does not point here yet. You can still add it.')
		}, 600)
	}

	async function copy() {
		try {
			await navigator.clipboard.writeText(data.server_ip)
			pushToast('Address of the server copied', 'ok')
		} catch {
			pushToast('Not copied: the browser refused', 'err')
		}
	}

	async function add(e: SubmitEvent) {
		e.preventDefault()
		error = prefixError = undefined
		otherError = null
		const names = [host, ...(www ? [`www.${host}`] : [])]
		if (!host) error = 'Type an address first, such as www.example.com.'
		else if (panel && names.includes(panel))
			error = `${panel} opens this panel, so an app cannot use it.`
		if (error) {
			document.getElementById('address-name')?.focus()
			return
		}
		const primary = first || (main && what === 'alias')
		busy = true
		const res = await onSave([
			...data.domains.map((d) => ({
				domain: d.domain,
				role: primary && d.role === 'primary' ? 'alias' : d.role,
				path_prefix: d.path_prefix,
				strip_prefix: d.strip_prefix
			})),
			{
				domain: host,
				role: primary ? 'primary' : what,
				...(prefix.trim() !== '/' && {
					path_prefix: prefix.trim(),
					strip_prefix: strip
				})
			},
			...(www ? [{ domain: `www.${host}`, role: 'redirect' }] : [])
		])
		busy = false
		if (!res.error) {
			open = false
			return
		}
		const fields = Object.entries(res.fields ?? {})
		const about = (prefix: boolean) =>
			fields.find(([key]) => key.startsWith('path_prefix') === prefix)?.[1]
		prefixError = about(true)
		const own = about(false)
		if (own) error = own
		else if (!prefixError) otherError = res.error
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>Add an address</Dialog.Title>
			<Dialog.Description class="sr-only">
				A domain or subdomain that you own.
			</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={add} class="grid gap-4.5">
			<ol class="-mt-0.5 list-decimal pl-5 text-fg2">
				<li class="py-1">Open the website where you bought your domain.</li>
				<li class="py-1">
					Add an <b class="font-semibold text-foreground">A record</b> that
					points to
					<b class="font-semibold text-foreground">{data.server_ip}</b>.
					<Button variant="link" size="sm" onclick={copy}>Copy</Button>
				</li>
				<li class="py-1">Type the address here. dermaga does the rest.</li>
			</ol>
			<div class="relative">
				<FormField label="Address" forId="address-name" {error}>
					<Input
						id="address-name"
						bind:value={address}
						oninput={look}
						aria-invalid={error ? 'true' : undefined}
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
					/>
				</FormField>
				<p
					role="status"
					class="absolute top-0 right-0 max-w-3/4 truncate text-sm text-muted-foreground max-sm:static max-sm:mt-2 max-sm:max-w-none max-sm:whitespace-normal"
				>
					{hint ?? ''}
				</p>
			</div>
			{#if !first}
				<div>
					<p class="mb-2 font-semibold">What should it do?</p>
					<Segmented
						bind:value={what}
						label="What should it do?"
						items={[
							['alias', 'Open the app'],
							['redirect', 'Send visitors to the main address']
						]}
					/>
				</div>
			{/if}
			<MoreOptions class="mt-1.5" open={Boolean(prefixError)}>
				{#if host && !host.startsWith('www.')}
					<CheckLine
						bind:checked={www}
						id="address-www"
						title={`Also add www.${host}`}
						text={`It sends visitors to ${first ? host : 'the main address'}.`}
					/>
				{/if}
				{#if !first && what === 'alias'}
					<CheckLine
						bind:checked={main}
						id="address-main"
						title="Make it the main address"
						text="The main address now stays and opens the app too."
					/>
				{/if}
				{#if first || what === 'alias'}
					<FormField
						label="Only for pages under"
						forId="address-prefix"
						hint="For example /api. Leave / for the whole website."
						error={prefixError}
					>
						<Input
							id="address-prefix"
							bind:value={prefix}
							aria-invalid={prefixError ? 'true' : undefined}
							class="font-mono text-xs"
							autocomplete="off"
							autocapitalize="off"
							spellcheck={false}
						/>
					</FormField>
					{#if prefix.trim() !== '/' && prefix.trim() !== ''}
						<CheckLine
							bind:checked={strip}
							id="address-strip"
							title={`Hide ${prefix.trim()} from the app`}
							text={`A visitor of ${prefix.trim()}/cart then opens /cart in the app.`}
						/>
					{/if}
				{/if}
			</MoreOptions>
			{#if otherError}
				<p
					role="alert"
					class="rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
				>
					{otherError}
				</p>
			{/if}
			<Dialog.Footer>
				<Button variant="secondary" onclick={() => (open = false)}>
					Cancel
				</Button>
				<Button type="submit" disabled={busy}>
					{busy ? 'Adding…' : 'Add address'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
