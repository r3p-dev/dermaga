<script lang="ts">
	import { onMount } from 'svelte'
	import {
		checkPanelDomainDNS,
		getAccessSettings,
		getPanelSettings,
		savePanelDomain
	} from '#lib/api.js'
	import { chooseLook, look } from '#lib/look.svelte.js'
	import { dayOnly } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		AccessSettingsResponse,
		PanelSettingsResponse
	} from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import CommandLine from '#lib/components/molecules/CommandLine.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import Segmented from '#lib/components/molecules/Segmented.svelte'
	import SettingSection from '#lib/components/molecules/SettingSection.svelte'

	let panel = $state<PanelSettingsResponse | null>(null)
	let access = $state<AccessSettingsResponse | null>(null)
	let failed = $state<string | null>(null)
	let address = $state('')
	let error = $state<string | undefined>()
	let answer = $state<{ ok: boolean; text: string } | null>(null)
	let busy = $state<'' | 'check' | 'save'>('')
	let confirmOpen = $state(false)

	async function load() {
		failed = null
		try {
			;[panel, access] = await Promise.all([
				getPanelSettings(),
				getAccessSettings()
			])
			address = panel.panel_domain || panel.suggested || ''
		} catch (err) {
			failed = err instanceof Error ? err.message : 'The settings did not load.'
		}
	}
	onMount(() => void load())

	let typed = $derived(address.trim().toLowerCase())
	let certificate = $derived(panel?.certificate)

	async function check() {
		busy = 'check'
		error = undefined
		answer = null
		try {
			const res = await checkPanelDomainDNS({ domain: typed })
			if (res.error) error = res.error
			else
				answer = {
					ok: res.a_matches && !res.warning,
					text:
						res.warning ||
						(res.a_matches
							? `${typed} points to this server.`
							: `${typed} does not point here. Point it to ${res.server_ip} where you bought the name.`)
				}
		} catch (err) {
			error = err instanceof Error ? err.message : 'It could not be checked.'
		} finally {
			busy = ''
		}
	}

	function submit(e: SubmitEvent) {
		e.preventDefault()
		error = undefined
		if (!typed) error = 'Type the address, like panel.example.com.'
		else if (panel?.panel_domain && panel.panel_domain !== typed)
			confirmOpen = true
		else void save()
	}

	async function save() {
		busy = 'save'
		answer = null
		try {
			const res = await savePanelDomain({ domain: typed })
			if (res.error) error = res.error
			else {
				panel = res
				pushToast(`The panel opens at https://${res.panel_domain}`, 'ok')
			}
		} catch (err) {
			error = err instanceof Error ? err.message : 'It was not saved.'
		} finally {
			busy = ''
			confirmOpen = false
		}
	}
</script>

{#if failed}
	<div class="mt-6.5"><Failure text={failed} onRetry={load} /></div>
{:else if !panel}
	<div role="status" class="mt-6.5">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else}
	<SettingSection
		title="Address of this panel"
		text="You open dermaga here, and GitHub sends news about your code to it."
	>
		<form novalidate onsubmit={submit}>
			<div class="flex flex-wrap items-end gap-3">
				<FormField
					label="Address"
					forId="panel-domain"
					class="min-w-0 flex-1 basis-60"
				>
					<Input
						id="panel-domain"
						bind:value={address}
						placeholder="panel.example.com"
						inputmode="url"
						autocapitalize="off"
						autocomplete="off"
						spellcheck={false}
						aria-invalid={error ? 'true' : undefined}
						aria-describedby={error ? 'panel-domain-error' : undefined}
					/>
				</FormField>
				<Button
					variant="secondary"
					class="h-12"
					disabled={busy !== '' || !typed}
					onclick={check}
				>
					{busy === 'check' ? 'Checking…' : 'Check'}
				</Button>
				<Button type="submit" class="h-12" disabled={busy !== ''}>
					{busy === 'save' ? 'Saving…' : 'Save'}
				</Button>
			</div>
			{#if error}
				<p
					id="panel-domain-error"
					role="alert"
					class="mt-3 wrap-anywhere text-err"
				>
					{error}
				</p>
			{:else if answer}
				<p role="status" class="mt-3 flex gap-2.5 wrap-anywhere text-fg2">
					<Icon
						name={answer.ok ? 'check' : 'alert'}
						class={`mt-0.5 size-5 shrink-0 ${answer.ok ? 'text-ok' : 'text-warn'}`}
					/>
					{answer.text}
				</p>
			{:else if certificate?.expires_at && certificate.status === 'active'}
				<p class="mt-3 flex min-h-6.75 gap-2.5 text-fg2">
					<Icon name="lock" stroke={2} class="size-5 shrink-0 text-ok" />
					Secure until {dayOnly(certificate.expires_at)}. It renews by itself.
				</p>
			{:else if panel.panel_domain}
				<p class="mt-3 flex gap-2.5 wrap-anywhere text-fg2">
					<Icon name="clock" class="mt-0.5 size-5 shrink-0 text-warn" />
					{certificate?.reason || 'The secure connection is not ready yet.'}
					{certificate?.fix}
				</p>
			{:else if panel.suggested}
				<p class="mt-3 text-fg2">
					GitHub already uses this address, so nothing changes there.
				</p>
			{/if}
		</form>
	</SettingSection>

	<SettingSection title="Look">
		<Segmented
			label="Look"
			class="justify-self-start"
			items={[
				['light', 'Light'],
				['dark', 'Dark'],
				['system', 'Same as my computer']
			]}
			bind:value={() => look.choice, chooseLook}
		/>
	</SettingSection>

	<SettingSection
		title="If the address stops working"
		text="You can still open the panel through a safe tunnel."
	>
		{#if access?.direct_ssh}
			<ol class="list-decimal pl-5 text-fg2">
				<li>Open a terminal on your computer.</li>
				<li class="py-2">
					Paste this command and press Enter.
					<CommandLine command={access.direct_ssh} class="mt-2" />
				</li>
				<li>
					Open <span class="font-mono text-xs">{access.panel_url}</span> in your browser.
				</li>
			</ol>
		{:else}
			<p class="text-fg2">
				The address of this server is not known. Run
				<span class="font-mono text-xs">dermaga panel</span> on the server.
			</p>
		{/if}
		<MoreOptions class="mt-0">
			{#if access?.laptop_command}
				<div>
					<b class="font-semibold">Save the way in on your computer</b>
					<p class="text-sm text-muted-foreground">
						Run this once. After that, typing ssh dermaga is enough.
					</p>
					<CommandLine command={access.laptop_command} class="mt-2" />
				</div>
			{/if}
			{#if access?.address}
				<div>
					<b class="font-semibold">On a phone</b>
					<p class="text-sm wrap-anywhere text-muted-foreground">
						{access.mobile_hint}
					</p>
				</div>
			{/if}
			{#if panel.webhook_url}
				<div>
					<b class="font-semibold">Where GitHub sends its news</b>
					<CommandLine
						command={panel.webhook_url}
						what="address"
						class="mt-2"
					/>
				</div>
			{/if}
			<div>
				<b class="font-semibold">Apps that already run on this server</b>
				<p class="text-sm text-muted-foreground">
					This looks at them and takes them over, on the server itself.
				</p>
				<CommandLine command="dermaga migrate" class="mt-2" />
			</div>
		</MoreOptions>
	</SettingSection>

	<ConfirmDialog
		bind:open={confirmOpen}
		title="Change the address of this panel?"
		description="The panel moves to the new address, and the old one stops working. The news from GitHub moves along, so new code still goes online by itself."
		confirmLabel="Change address"
		loading={busy === 'save'}
		onConfirm={save}
	/>
{/if}
