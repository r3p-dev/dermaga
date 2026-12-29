<script lang="ts">
	import { getRouting, updateHeaders, updateMiddleware } from '#lib/api.js'
	import { appWorkspace } from '#lib/app.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		HeaderRow,
		RoutingResponse,
		UpdateMiddlewareRequest
	} from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import { Textarea } from '#lib/components/ui/textarea/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'

	const workspace = appWorkspace()
	let app = $derived(workspace.app)

	let routing = $state<RoutingResponse | null>(null)
	let loadError = $state('')
	let busy = $state(false)
	let error = $state<string | null>(null)
	let fields = $state<Record<string, string>>({})
	let which = $state<
		'rule' | 'rate' | 'size' | 'password' | 'open' | 'addresses' | 'all' | null
	>(null)

	async function load() {
		loadError = ''
		try {
			routing = await getRouting(app.id)
		} catch (err) {
			loadError =
				err instanceof Error ? err.message : 'These settings did not load.'
		}
	}
	$effect(() => {
		load()
	})

	function show(dialog: typeof which) {
		error = null
		fields = {}
		which = dialog
	}

	// Every change sends the whole set; an empty password means the server keeps the old one.
	async function save(change: Partial<UpdateMiddlewareRequest>) {
		if (!routing) return false
		busy = true
		error = null
		fields = {}
		const res = await updateMiddleware(app.id, {
			compress: routing.compress,
			rate_limit: routing.rate_limit,
			rate_average: routing.rate_average,
			rate_burst: routing.rate_burst,
			basic_auth: (routing.basic_auth ?? []).map((u) => ({
				username: u.username,
				password: ''
			})),
			ip_allowlist: routing.ip_allowlist ?? [],
			max_body_mb: routing.max_body_mb,
			...change
		})
		busy = false
		if (!res.ok) {
			fields = res.fields ?? {}
			error = Object.values(fields)[0] ?? res.error ?? 'Nothing was saved.'
			if (!which) pushToast(`Not saved: ${error}`, 'err')
			return false
		}
		routing = res.data
		which = null
		return true
	}

	let limited = $derived(
		routing?.rate_limit === 'custom' ||
			(routing?.rate_limit === 'default' && !routing.default_rate_limit_off)
	)
	let limit = $derived(
		routing?.rate_limit === 'custom'
			? [routing.rate_average, routing.rate_burst]
			: [routing?.default_rate_average ?? 0, routing?.default_rate_burst ?? 0]
	)

	let average = $state('')
	let burst = $state('')
	function openRate() {
		average = String(limit[0] || 20)
		burst = String(limit[1] || 40)
		show('rate')
	}
	const whole = (text: string) =>
		/^[1-9]\d*$/.test(text.trim()) ? Number(text) : null

	function saveRate(e: SubmitEvent) {
		e.preventDefault()
		const [a, b] = [whole(average), whole(burst)]
		if (!a || !b) {
			error = 'Write two numbers, such as 20 and 40.'
			return
		}
		save({ rate_limit: 'custom', rate_average: a, rate_burst: b })
	}

	let largest = $state('')
	function openSize() {
		largest = `${routing!.max_body_mb || Math.min(30, routing!.max_body_limit_mb)} MB`
		show('size')
	}
	function saveSize(e: SubmitEvent) {
		e.preventDefault()
		const n = whole(largest.replace(/\s*mb$/i, ''))
		if (!n || n > routing!.max_body_limit_mb) {
			error = `Write a size from 1 MB to ${routing!.max_body_limit_mb} MB.`
			return
		}
		save({ max_body_mb: n })
	}

	interface Person {
		username: string
		password: string
		known: boolean
		made: boolean
	}
	let people = $state<Person[]>([])
	const nobody = (): Person => ({
		username: '',
		password: '',
		known: false,
		made: false
	})
	function openPassword() {
		people = (routing!.basic_auth ?? []).map((u) => ({
			username: u.username,
			password: '',
			known: true,
			made: false
		}))
		if (!people.length) people = [nobody()]
		show('password')
	}
	function makePassword(p: Person) {
		const chars =
			'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%^&*'
		p.password = Array.from(
			crypto.getRandomValues(new Uint8Array(20)),
			(b) => chars[b % chars.length]
		).join('')
		p.made = true
	}
	// The server counts the rows it got, so empty rows are taken out of the form too.
	function savePassword(e: SubmitEvent) {
		e.preventDefault()
		people = people.filter((p) => p.username.trim() || p.password)
		if (!people.length) {
			people = [nobody()]
			error = 'Write a name and a password first.'
			return
		}
		save({
			basic_auth: people.map((p) => ({
				username: p.username.trim(),
				password: p.password
			}))
		})
	}

	let allowed = $state('')
	function openAddresses() {
		allowed = (routing!.ip_allowlist ?? []).join('\n')
		show('addresses')
	}
	function saveAddresses(e: SubmitEvent) {
		e.preventDefault()
		const list = allowed
			.split(/[\s,]+/)
			.map((s) => s.trim())
			.filter(Boolean)
		if (!list.length) {
			error = 'Write at least one address.'
			return
		}
		save({ ip_allowlist: list })
	}

	const RULES: Record<string, string> = {
		'strict-transport-security': 'Always use the secure connection',
		'x-content-type-options': 'Do not guess file types',
		'referrer-policy': 'Do not tell other websites the full page address',
		'content-security-policy': 'Load images only from known places',
		'x-frame-options': 'Do not show it inside other websites',
		'permissions-policy': 'Limit the camera, microphone and other parts',
		server: 'Do not say what the server runs on',
		'x-powered-by': 'Do not say what the app is made with',
		'x-robots-tag': 'Tell search engines what to do',
		'cross-origin-opener-policy': 'Keep it apart from other windows',
		'cross-origin-resource-policy': 'Other websites may not use its files'
	}
	const ruleWords = ({ name, value }: HeaderRow) =>
		same(name, 'content-security-policy') && !value.includes('img-src')
			? 'Load files only from known places'
			: (RULES[name.toLowerCase()] ?? 'Your own rule')
	let rules = $derived(
		(routing?.own_headers ? routing.headers : routing?.default_headers) ?? []
	)
	const LIMIT = 10
	let offset = $state(0)
	let shown = $derived(rules.slice(offset, offset + LIMIT))

	let ruleName = $state('')
	let ruleValue = $state('')

	async function saveRules(own: boolean, headers: HeaderRow[], said: string) {
		busy = true
		error = null
		const res = await updateHeaders(app.id, { own_headers: own, headers })
		busy = false
		if (!res.ok) {
			error =
				Object.values(res.fields ?? {})[0] ?? res.error ?? 'Nothing was saved.'
			if (!which) pushToast(`Not saved: ${error}`, 'err')
			return
		}
		routing = res.data
		which = null
		offset = 0
		pushToast(said, 'ok')
	}
	const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()

	function addRule(e: SubmitEvent) {
		e.preventDefault()
		const name = ruleName.trim()
		if (!name) {
			error = 'Write the name of the rule first.'
			return
		}
		const rule = { name, value: ruleValue.trim() }
		const at = rules.findIndex((r) => same(r.name, name))
		saveRules(
			true,
			at < 0 ? [...rules, rule] : rules.map((r, i) => (i === at ? rule : r)),
			at < 0 ? 'Rule added' : 'Rule changed'
		)
	}
	function openRule(rule?: HeaderRow) {
		ruleName = rule?.name ?? ''
		ruleValue = rule?.value ?? ''
		show('rule')
	}
</script>

{#snippet failure()}
	{#if error}
		<p
			role="alert"
			class="rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
		>
			{error}
		</p>
	{/if}
{/snippet}

{#snippet footer(label: string)}
	<Dialog.Footer>
		<Button variant="secondary" onclick={() => (which = null)}>Cancel</Button>
		<Button type="submit" disabled={busy}>{busy ? 'Saving…' : label}</Button>
	</Dialog.Footer>
{/snippet}

{#if loadError}
	<div class="mt-5.5"><Failure text={loadError} onRetry={load} /></div>
{:else if !routing}
	<div role="status" class="mt-5.5">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-80 rounded-xl" />
	</div>
{:else}
	{#if app.internal_only}
		<Notice
			class="mt-5.5"
			icon="lock"
			title="This app has no visitors."
			text="It is private. These settings start to work when everyone can open it."
		/>
	{/if}
	<ul class="mt-3">
		<SettingRow
			icon="activity"
			tone={routing.compress ? 'ok' : 'muted'}
			title="Make pages load faster"
			text="Sends pages in a smaller size."
		>
			<Switch
				bind:checked={() => routing!.compress, (v) => save({ compress: v })}
				disabled={busy}
				aria-label="Make pages load faster"
			/>
		</SettingRow>
		<SettingRow
			icon="lock"
			tone={limited ? 'ok' : 'muted'}
			title="Slow down visitors who ask too much"
			text={limited
				? `More than ${limit[0]} pages per second from one address, with a short peak of ${limit[1]}.`
				: 'One address may ask for as many pages as it wants.'}
		>
			{#if limited}
				<Button
					variant="link"
					size="sm"
					aria-label="Change how much visitors may ask"
					onclick={openRate}
				>
					Change
				</Button>
			{/if}
			<Switch
				bind:checked={
					() => limited,
					(v) =>
						!v
							? save({ rate_limit: 'off' })
							: routing!.default_rate_limit_off
								? openRate()
								: save({ rate_limit: 'default' })
				}
				disabled={busy}
				aria-label="Slow down visitors who ask too much"
			/>
		</SettingRow>
		<SettingRow
			icon="file"
			tone={routing.max_body_mb ? 'ok' : 'muted'}
			title="Refuse very large uploads"
			text={routing.max_body_mb
				? `Files above ${routing.max_body_mb} MB are refused.`
				: 'Your app decides how large a file may be.'}
		>
			{#if routing.max_body_mb}
				<Button
					variant="link"
					size="sm"
					aria-label="Change the largest file"
					onclick={openSize}
				>
					Change
				</Button>
			{/if}
			<Switch
				bind:checked={
					() => routing!.max_body_mb > 0,
					(v) => (v ? openSize() : save({ max_body_mb: 0 }))
				}
				disabled={busy}
				aria-label="Refuse very large uploads"
			/>
		</SettingRow>
		<SettingRow
			icon="key"
			tone={routing.basic_auth?.length ? 'ok' : 'muted'}
			title="Ask for a password first"
			text={routing.basic_auth?.length
				? `Only ${routing.basic_auth.map((u) => u.username).join(', ')} can open it.`
				: 'Handy while your website is not ready for everyone.'}
		>
			{#if routing.basic_auth?.length}
				<Button
					variant="link"
					size="sm"
					aria-label="Change who knows the password"
					onclick={openPassword}
				>
					Change
				</Button>
			{/if}
			<Switch
				bind:checked={
					() => Boolean(routing!.basic_auth?.length),
					(v) => (v ? openPassword() : show('open'))
				}
				disabled={busy}
				aria-label="Ask for a password first"
			/>
		</SettingRow>
		<SettingRow
			icon="globe"
			tone={routing.ip_allowlist?.length ? 'ok' : 'muted'}
			title="Allow only some addresses"
			text={routing.ip_allowlist?.length
				? `Only ${routing.ip_allowlist.join(', ')}. Everyone else sees an error.`
				: 'Everyone else sees an error.'}
		>
			{#if routing.ip_allowlist?.length}
				<Button
					variant="link"
					size="sm"
					aria-label="Change the allowed addresses"
					onclick={openAddresses}
				>
					Change
				</Button>
			{/if}
			<Switch
				bind:checked={
					() => Boolean(routing!.ip_allowlist?.length),
					(v) => (v ? openAddresses() : show('all'))
				}
				disabled={busy}
				aria-label="Allow only some addresses"
			/>
		</SettingRow>
	</ul>

	<SectionHead
		title="Browser rules"
		text="They tell browsers what your website may do. The defaults are fine for most apps."
	>
		<Button variant="secondary" size="sm" onclick={() => openRule()}>
			<Icon name="plus" />
			Add rule
		</Button>
	</SectionHead>
	{#if rules.length === 0}
		<EmptyState
			title="No rules"
			description="Pages go out with only the rules that your app sends."
		/>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Rule</Table.Head>
					<Table.Head class="max-sm:hidden">Technical value</Table.Head>
					<Table.Head class="pr-0">
						<span class="sr-only">Actions</span>
					</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each shown as rule (rule.name)}
					{@const words = ruleWords(rule)}
					<Table.Row>
						<Table.Cell>
							<button
								type="button"
								class="block rounded-sm text-left font-semibold hover:underline max-sm:min-h-11"
								title="Change it"
								onclick={() => openRule(rule)}
							>
								{words}
							</button>
							<span class="block text-sm wrap-anywhere text-muted-foreground">
								{rule.name}
							</span>
							<span class="block font-mono text-xs wrap-anywhere sm:hidden">
								{rule.value || 'Taken out of every page'}
							</span>
						</Table.Cell>
						<Table.Cell class="font-mono text-xs wrap-anywhere max-sm:hidden">
							{rule.value || 'Taken out of every page'}
						</Table.Cell>
						<Table.Cell class="pr-0 text-right">
							<Button
								variant="ghost"
								size="icon"
								aria-label={`Remove ${rule.name}`}
								disabled={busy}
								onclick={() =>
									saveRules(
										true,
										rules.filter((r) => r !== rule),
										'Rule removed'
									)}
							>
								<Icon name="trash" class="size-5" />
							</Button>
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		<TablePagination
			total={rules.length}
			limit={LIMIT}
			{offset}
			noun={['rule', 'rules']}
			onPageChange={(o) => (offset = o)}
		/>
	{/if}
	{#if routing.own_headers || rules.length > 0 || routing.rate_limit === 'custom'}
		<MoreOptions class="mt-7.5">
			<div class="flex flex-wrap gap-2.5">
				{#if routing.rate_limit === 'custom' && !routing.default_rate_limit_off}
					<Button
						variant="secondary"
						disabled={busy}
						onclick={async () => {
							if (await save({ rate_limit: 'default' }))
								pushToast('The limit of the server is used again', 'ok')
						}}
					>
						Slow down visitors as the server does ({routing.default_rate_average}
						pages per second)
					</Button>
				{/if}
				{#if routing.own_headers}
					<Button
						variant="secondary"
						disabled={busy}
						onclick={() =>
							saveRules(
								false,
								routing!.headers ?? [],
								'The rules of the server are used again'
							)}
					>
						Use the rules of the server
					</Button>
				{/if}
				{#if rules.length > 0}
					<Button
						variant="secondary"
						disabled={busy}
						onclick={() => saveRules(true, [], 'All rules are off')}
					>
						Turn all rules off
					</Button>
				{/if}
			</div>
		</MoreOptions>
	{/if}

	<Dialog.Root bind:open={() => which === 'rule', (v) => !v && (which = null)}>
		<Dialog.Content>
			<Dialog.Header>
				<Dialog.Title>Add a browser rule</Dialog.Title>
				<Dialog.Description>
					Sent with every page as a response header.
				</Dialog.Description>
			</Dialog.Header>
			<form onsubmit={addRule} class="grid gap-4.5">
				<FormField label="Name" forId="rule-name">
					<Input
						id="rule-name"
						bind:value={ruleName}
						class="font-mono text-xs"
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
					/>
				</FormField>
				<FormField
					label="Value"
					forId="rule-value"
					hint={ruleName.trim() && !ruleValue.trim()
						? 'Without a value, dermaga takes this rule out of every page.'
						: undefined}
				>
					<Input
						id="rule-value"
						bind:value={ruleValue}
						class="font-mono text-xs"
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
					/>
				</FormField>
				{@render failure()}
				{@render footer(
					rules.some((r) => same(r.name, ruleName.trim()))
						? 'Change rule'
						: 'Add rule'
				)}
			</form>
		</Dialog.Content>
	</Dialog.Root>

	<Dialog.Root bind:open={() => which === 'rate', (v) => !v && (which = null)}>
		<Dialog.Content>
			<Dialog.Header>
				<Dialog.Title>Slow down visitors</Dialog.Title>
				<Dialog.Description>
					Counted for each visitor address.
				</Dialog.Description>
			</Dialog.Header>
			<form onsubmit={saveRate} class="grid gap-4.5">
				<FormField label="Pages per second" forId="rate-average">
					<Input id="rate-average" bind:value={average} inputmode="numeric" />
				</FormField>
				<FormField label="Short peak" forId="rate-burst">
					<Input id="rate-burst" bind:value={burst} inputmode="numeric" />
				</FormField>
				{@render failure()}
				{@render footer('Save')}
			</form>
		</Dialog.Content>
	</Dialog.Root>

	<Dialog.Root bind:open={() => which === 'size', (v) => !v && (which = null)}>
		<Dialog.Content>
			<Dialog.Header>
				<Dialog.Title>Refuse large uploads</Dialog.Title>
				<Dialog.Description>
					Visitors see an error when a file is larger.
				</Dialog.Description>
			</Dialog.Header>
			<form onsubmit={saveSize} class="grid gap-4.5">
				<FormField label="Largest file" forId="size-largest">
					<Input id="size-largest" bind:value={largest} autocomplete="off" />
				</FormField>
				{@render failure()}
				{@render footer('Save')}
			</form>
		</Dialog.Content>
	</Dialog.Root>

	<Dialog.Root
		bind:open={() => which === 'password', (v) => !v && (which = null)}
	>
		<Dialog.Content class="sm:max-w-155">
			<Dialog.Header>
				<Dialog.Title>Ask for a password first</Dialog.Title>
				<Dialog.Description>
					The browser asks for a name and a password before it shows a page.
				</Dialog.Description>
			</Dialog.Header>
			<form onsubmit={savePassword} class="grid gap-4.5">
				{#each people as person, i (i)}
					{@const wrong = fields[`basic_auth.${i}.password`]}
					<fieldset class="grid gap-3 border-b border-border pb-4.5">
						<legend class="sr-only">Person {i + 1}</legend>
						<div class="grid items-start gap-3 sm:grid-cols-2">
							<FormField label="Name" forId={`person-${i}`}>
								<Input
									id={`person-${i}`}
									bind:value={person.username}
									readonly={person.known}
									autocomplete="off"
									autocapitalize="off"
									spellcheck={false}
								/>
							</FormField>
							<FormField label="Password" forId={`person-${i}-password`}>
								<Input
									id={`person-${i}-password`}
									type={person.made ? 'text' : 'password'}
									bind:value={person.password}
									aria-invalid={wrong ? 'true' : undefined}
									placeholder={person.known
										? 'Empty keeps the old one'
										: '12 to 72 characters'}
									class={person.made ? 'font-mono text-xs' : ''}
									autocomplete="new-password"
								/>
							</FormField>
						</div>
						{#if person.made}
							<p class="text-sm text-warn">
								Copy this password now. dermaga cannot show it again.
							</p>
						{/if}
						<div class="flex flex-wrap gap-2.5">
							<Button
								variant="secondary"
								size="sm"
								onclick={() => makePassword(person)}
							>
								Make a password
							</Button>
							{#if people.length > 1}
								<Button
									variant="link"
									size="sm"
									class="text-err"
									aria-label={`Remove ${person.username || `person ${i + 1}`}`}
									onclick={() => (people = people.filter((_, n) => n !== i))}
								>
									Remove
								</Button>
							{/if}
						</div>
					</fieldset>
				{/each}
				<Button
					variant="link"
					size="sm"
					class="justify-self-start"
					onclick={() => (people = [...people, nobody()])}
				>
					<Icon name="plus" />
					Add a person
				</Button>
				{@render failure()}
				{@render footer('Save')}
			</form>
		</Dialog.Content>
	</Dialog.Root>

	<Dialog.Root
		bind:open={() => which === 'addresses', (v) => !v && (which = null)}
	>
		<Dialog.Content>
			<Dialog.Header>
				<Dialog.Title>Allow only some addresses</Dialog.Title>
				<Dialog.Description>
					Visitors from other internet addresses see an error.
				</Dialog.Description>
			</Dialog.Header>
			<form onsubmit={saveAddresses} class="grid gap-4.5">
				<FormField
					label="Internet addresses"
					forId="allowed-addresses"
					hint="One on each line, such as 203.0.113.7 or 10.0.0.0/8."
				>
					<Textarea
						id="allowed-addresses"
						bind:value={allowed}
						rows={4}
						class="font-mono text-xs"
						spellcheck={false}
					/>
				</FormField>
				{@render failure()}
				{@render footer('Save')}
			</form>
		</Dialog.Content>
	</Dialog.Root>

	<ConfirmDialog
		bind:open={() => which === 'open', (v) => !v && (which = null)}
		title="Stop asking for a password?"
		description="Everyone can open the website again. The names and passwords are deleted."
		confirmLabel="Stop asking"
		loading={busy}
		{error}
		onConfirm={async () => {
			await save({ basic_auth: [] })
		}}
	/>
	<ConfirmDialog
		bind:open={() => which === 'all', (v) => !v && (which = null)}
		title="Let every address in?"
		description="Everyone can open the website again. The list of addresses is deleted."
		confirmLabel="Let everyone in"
		loading={busy}
		{error}
		onConfirm={async () => {
			await save({ ip_allowlist: [] })
		}}
	/>
{/if}
