<script lang="ts">
	import { onMount } from 'svelte'
	import {
		getNotificationSettings,
		saveNotificationSettings,
		testNotification
	} from '#lib/api.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		NotificationSettingsResponse,
		SMTPSettingsInput,
		UpdateNotificationSettingsRequest
	} from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import SelectMenu from '#lib/components/molecules/SelectMenu.svelte'

	type Channel = 'email' | 'webhook'
	const EVENTS = [
		['app_crash', 'An app stopped working', 'It crashed 3 times in 10 minutes'],
		[
			'deploy_failed',
			'A new version did not go online',
			'With the last lines of the log'
		],
		['backup_failed', 'A backup failed', 'For all databases'],
		[
			'cert_renewal_failing',
			'A secure connection cannot be renewed',
			'14 days before it ends'
		],
		['disk_high', 'The server is almost full', 'More than 85% in use'],
		['new_device_login', 'Someone signs in on a new device', 'To this panel'],
		['deploy_succeeded', 'A new version went online', 'Can be many messages']
	] as const
	const FORMATS = [
		['auto', 'Find out by itself'],
		['slack', 'Slack'],
		['discord', 'Discord'],
		['telegram', 'Telegram'],
		['ntfy', 'ntfy'],
		['generic', 'Another app (JSON)']
	] as const
	type Format = (typeof FORMATS)[number][0]

	let settings = $state<NotificationSettingsResponse | null>(null)
	let failed = $state<string | null>(null)
	let testing = $state<Channel | null>(null)
	let saving = $state(false)
	const reason = (err: unknown) =>
		err instanceof Error ? err.message : 'The panel gave no answer. Try again.'

	async function load() {
		failed = null
		try {
			settings = await getNotificationSettings()
		} catch (err) {
			failed = reason(err)
		}
	}
	onMount(() => void load())

	let hasEmail = $derived(Boolean(settings?.smtp.host && settings.smtp.to))

	// The API saves everything at once, so a change goes out with the rest as it is.
	async function save(change: Partial<UpdateNotificationSettingsRequest>) {
		const { has_password: _, ...smtp } = settings!.smtp
		const res = await saveNotificationSettings({
			smtp,
			events: settings!.events,
			...change
		})
		if (!res.ok) throw new Error(res.error)
		settings = res.data
	}

	async function turn(
		event: string,
		title: string,
		channel: Channel,
		on: boolean
	) {
		saving = true
		try {
			await save({
				events: {
					[event]: { ...settings!.events[event], [channel]: on }
				}
			})
			pushToast(
				`${title}: ${on ? 'on' : 'off'} ${channel === 'email' ? 'by email' : 'in chat'}`,
				'ok'
			)
		} catch (err) {
			pushToast(`Not saved: ${reason(err)}`, 'err')
		} finally {
			saving = false
		}
	}

	async function test(channel: Channel) {
		testing = channel
		try {
			const res = await testNotification(channel)
			if (!res.ok) throw new Error(res.error)
			pushToast(
				channel === 'email'
					? `Sent to ${settings!.smtp.to}. Look in your mailbox`
					: 'Sent. Look in your chat app',
				'ok'
			)
		} catch (err) {
			pushToast(`Not sent: ${reason(err)}`, 'err')
		} finally {
			testing = null
		}
	}

	let open = $state<Channel | null>(null)
	let error = $state<string | null>(null)
	let mail = $state({
		to: '',
		host: '',
		port: '587',
		username: '',
		password: '',
		from: ''
	})
	let serverOpen = $state(false)
	let url = $state('')
	let format = $state<Format>('auto')

	function change(channel: Channel) {
		error = null
		const { smtp } = settings!
		mail = {
			to: smtp.to,
			host: smtp.host,
			port: String(smtp.port || 587),
			username: smtp.username,
			password: '',
			from: smtp.from
		}
		serverOpen = !smtp.host
		url = ''
		format = (settings!.webhook_format || 'auto') as Format
		open = channel
	}

	async function submit(
		request: Partial<UpdateNotificationSettingsRequest>,
		said: string
	) {
		saving = true
		error = null
		try {
			await save(request)
			open = null
			pushToast(said, 'ok')
		} catch (err) {
			error = reason(err)
			if (open === 'email') serverOpen = true
		} finally {
			saving = false
		}
	}

	function saveMail(e: SubmitEvent) {
		e.preventDefault()
		if (!mail.to.trim() || !mail.host.trim()) {
			serverOpen = true
			error = 'Fill in who gets the mail and the mail server.'
			return
		}
		const smtp: SMTPSettingsInput = {
			host: mail.host.trim(),
			port: Number(mail.port) || 0,
			username: mail.username.trim(),
			from: mail.from.trim() || mail.to.trim(),
			to: mail.to.trim()
		}
		if (mail.password) smtp.password = mail.password
		else if (!smtp.username && settings!.smtp.has_password)
			smtp.clear_password = true
		void submit({ smtp }, 'Alerts go to your mail')
	}
	const stopMail = () =>
		submit(
			{
				smtp: {
					host: '',
					port: 587,
					username: '',
					clear_password: true,
					from: '',
					to: ''
				}
			},
			'No more alerts by email'
		)

	function saveChat(e: SubmitEvent) {
		e.preventDefault()
		if (!url.trim() && !settings!.has_webhook) {
			error = 'Paste the webhook address.'
			return
		}
		void submit(
			{ webhook_url: url.trim() || undefined, webhook_format: format },
			'Alerts go to your chat app'
		)
	}
</script>

{#snippet card(
	channel: Channel,
	title: string,
	text: string,
	connected: boolean
)}
	<section class="rounded-xl bg-secondary px-6.5 py-5.5 max-sm:px-5">
		<div class="flex flex-wrap items-center gap-3">
			<Icon
				name={channel === 'email' ? 'mail' : 'bell'}
				class="size-6.5 text-accent-text"
			/>
			<div class="min-w-0 flex-1 basis-32">
				<b class="block font-semibold">{title}</b>
				<span class="block text-sm wrap-anywhere text-muted-foreground">
					{text}
				</span>
			</div>
			{#if connected}
				<Button
					variant="link"
					size="sm"
					aria-label={`Test ${title.toLowerCase()}`}
					disabled={testing !== null}
					onclick={() => test(channel)}
				>
					{testing === channel ? 'Sending…' : 'Test'}
				</Button>
			{/if}
			<Button
				variant="plain"
				size="sm"
				aria-label={`${connected ? 'Change' : 'Set up'} ${title.toLowerCase()}`}
				onclick={() => change(channel)}
			>
				{connected ? 'Change' : 'Set up'}
			</Button>
		</div>
	</section>
{/snippet}

{#if failed}
	<div class="mt-6.5"><Failure text={failed} onRetry={load} /></div>
{:else if !settings}
	<div role="status" class="mt-6.5">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else}
	<SectionHead title="Where should we tell you?" class="mt-6.5" />
	<div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
		{@render card(
			'email',
			'Email',
			hasEmail ? settings.smtp.to : 'Not set up yet',
			hasEmail
		)}
		{@render card(
			'webhook',
			'Chat app',
			settings.has_webhook ? 'Connected' : 'Not set up yet',
			settings.has_webhook
		)}
	</div>

	<SectionHead title="About what?" class="mt-7.5" />
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head class="sm:w-[73.4%]">Tell me when</Table.Head>
				<Table.Head class="sm:w-[15.1%]">Email</Table.Head>
				<Table.Head>Chat</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each EVENTS as [event, title, text] (event)}
				<Table.Row>
					<Table.Cell>
						<b class="font-semibold text-foreground">{title}</b>
						<div class="text-muted-foreground">
							<span class="text-sm">{text}</span>
						</div>
					</Table.Cell>
					{#each ['email', 'webhook'] as const as channel (channel)}
						<Table.Cell>
							<Switch
								aria-label={`${title} ${channel === 'email' ? 'by email' : 'in chat'}`}
								disabled={saving}
								bind:checked={
									() => settings!.events[event]?.[channel] ?? false,
									(on) => void turn(event, title, channel, on)
								}
							/>
						</Table.Cell>
					{/each}
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
{/if}

{#snippet footer(connected: boolean, stop: () => void)}
	{#if error}
		<p role="alert" class="rounded-lg bg-err-bg px-4 py-3 text-err">{error}</p>
	{/if}
	<Dialog.Footer>
		{#if connected}
			<Button
				variant="destructive"
				class="sm:mr-auto"
				disabled={saving}
				onclick={stop}
			>
				Disconnect
			</Button>
		{/if}
		<Button variant="secondary" onclick={() => (open = null)}>Cancel</Button>
		<Button type="submit" disabled={saving}>
			{saving ? 'Saving…' : 'Save'}
		</Button>
	</Dialog.Footer>
{/snippet}

<Dialog.Root
	bind:open={() => open === 'email', (o) => (open = o ? 'email' : null)}
>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>Alerts by email</Dialog.Title>
			<Dialog.Description class="sr-only">
				Who gets the mail, and which mail server sends it.
			</Dialog.Description>
		</Dialog.Header>
		<form novalidate class="contents" onsubmit={saveMail}>
			<FormField label="Send to" forId="mail-to">
				<Input
					id="mail-to"
					type="email"
					bind:value={mail.to}
					placeholder="you@example.com"
				/>
			</FormField>
			<details bind:open={serverOpen} class="border-t border-border pt-4">
				<summary
					class="cursor-pointer rounded-sm font-semibold text-accent-text max-sm:min-h-11"
				>
					Mail server
				</summary>
				<div class="mt-4.5 grid gap-4.5">
					<FormField label="Server" forId="mail-host">
						<Input
							id="mail-host"
							bind:value={mail.host}
							placeholder="smtp.example.com"
							autocapitalize="off"
							spellcheck={false}
						/>
					</FormField>
					<FormField label="Port" forId="mail-port">
						<Input id="mail-port" inputmode="numeric" bind:value={mail.port} />
					</FormField>
					<FormField label="User name" forId="mail-user">
						<Input
							id="mail-user"
							bind:value={mail.username}
							autocomplete="off"
							autocapitalize="off"
							spellcheck={false}
						/>
					</FormField>
					<FormField
						label="Password"
						forId="mail-password"
						hint={settings?.smtp.has_password
							? 'Saved. Leave this empty to keep it.'
							: undefined}
					>
						<Input
							id="mail-password"
							type="password"
							autocomplete="new-password"
							bind:value={mail.password}
						/>
					</FormField>
					<FormField
						label="Sent from"
						forId="mail-from"
						hint="Empty means the same address."
					>
						<Input id="mail-from" type="email" bind:value={mail.from} />
					</FormField>
				</div>
			</details>
			{@render footer(hasEmail, stopMail)}
		</form>
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root
	bind:open={() => open === 'webhook', (o) => (open = o ? 'webhook' : null)}
>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>Alerts in a chat app</Dialog.Title>
			<Dialog.Description>
				Works with Slack, Discord, Telegram and ntfy. Paste the webhook address
				from that app.
			</Dialog.Description>
		</Dialog.Header>
		<form novalidate class="contents" onsubmit={saveChat}>
			<FormField
				label="Webhook address"
				forId="chat-url"
				hint={settings?.has_webhook
					? `Saved for ${settings.webhook_host}. Leave this empty to keep it.`
					: undefined}
			>
				<Input
					id="chat-url"
					type="password"
					autocomplete="off"
					bind:value={url}
				/>
			</FormField>
			<MoreOptions class="mt-0">
				<FormField label="Which app" forId="chat-format">
					<SelectMenu
						id="chat-format"
						label="Which app"
						items={FORMATS}
						bind:value={format}
					/>
				</FormField>
			</MoreOptions>
			{@render footer(settings?.has_webhook ?? false, () =>
				submit({ clear_webhook: true }, 'No more alerts in your chat app')
			)}
		</form>
	</Dialog.Content>
</Dialog.Root>
