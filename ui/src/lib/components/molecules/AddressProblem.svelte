<script lang="ts">
	import { dayAndTime } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { DomainView } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'

	let {
		address,
		ip,
		checking,
		onCheck
	}: {
		address: DomainView
		ip: string
		checking: boolean
		onCheck: () => void
	} = $props()

	let cert = $derived(address.certificate)
	let waiting = $derived(!address.dns_verified || cert.status === 'waiting_dns')

	// The part of the address that a domain provider asks for: "api.www" of api.www.example.com.
	// shortcut: knows the usual two-part endings (co.id, com.au), not the full public suffix list. Take
	// the list when an owner has another one.
	let record = $derived.by(() => {
		const parts = address.domain.split('.')
		const [second = '', last = ''] = parts.slice(-2)
		const ending =
			last.length === 2 &&
			[
				'co',
				'com',
				'net',
				'org',
				'ac',
				'or',
				'go',
				'web',
				'my',
				'biz',
				'sch',
				'gov',
				'edu'
			].includes(second)
				? 2
				: 1
		return parts.slice(0, -(ending + 1)).join('.') || '@'
	})

	async function copy() {
		try {
			await navigator.clipboard.writeText(`${record} A ${ip}`)
			pushToast('Record copied', 'ok')
		} catch {
			pushToast('Not copied: the browser refused', 'err')
		}
	}
</script>

<section
	class={[
		'mt-7 rounded-[20px] px-5 py-6 sm:px-7',
		waiting ? 'bg-warn-bg' : 'bg-err-bg'
	]}
>
	<h2 class="text-[19px]/normal font-bold wrap-anywhere">
		{waiting
			? `${address.domain} does not point here yet`
			: `${address.domain} has no secure connection yet`}
	</h2>
	{#if waiting}
		<p class="mt-1 mb-4 text-fg2">
			Add this record at the website where you bought the domain. It can take up
			to an hour. dermaga checks every 30 seconds while this page is open.
		</p>
	{:else}
		<p class="mt-1 text-fg2">{cert.reason} {cert.fix}</p>
		{#if cert.next_retry_at}
			<p class="mt-1 text-fg2">
				Visitors cannot open it until this works. dermaga tries again by itself:
				{dayAndTime(cert.next_retry_at)}.
			</p>
		{/if}
		{#if cert.detail}
			<p class="mt-2 font-mono text-xs wrap-anywhere">{cert.detail}</p>
		{/if}
	{/if}
	{#if address.dns?.warning}
		<p class="mb-4 text-fg2">{address.dns.warning}</p>
	{/if}
	<div class="flex flex-wrap items-center gap-x-9 gap-y-3">
		{#if waiting}
			{#each [['Type', 'A'], ['Name', record]] as [label, value] (label)}
				<p>
					<span class="block text-sm/6 text-muted-foreground">{label}</span>
					<b class="font-semibold wrap-anywhere">{value}</b>
				</p>
			{/each}
			<p class="flex-1">
				<span class="block text-sm/6 text-muted-foreground">Value</span>
				<b class="font-semibold wrap-anywhere">{ip}</b>
			</p>
			<Button variant="plain" size="sm" onclick={copy}>
				<Icon name="copy" />
				Copy record
			</Button>
		{/if}
		<Button
			size="sm"
			class={waiting ? '' : 'mt-4'}
			disabled={checking}
			onclick={onCheck}
		>
			{checking ? 'Checking…' : 'Check now'}
		</Button>
	</div>
</section>
