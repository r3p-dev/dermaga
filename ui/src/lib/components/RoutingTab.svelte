<script lang="ts">
	// Headers & Middleware tab (owner-approved mockup A, Save per section). Each Save applies the
	// route through Traefik before it is stored (APP-10); a refusal keeps the previous settings and
	// shows Traefik's reason.
	import {
		getRouting,
		updateHeaders,
		updateMiddleware,
		type SaveResult
	} from '#lib/api.js'
	import HeaderListEditor from '#lib/components/HeaderListEditor.svelte'
	import type { HeaderRow, RoutingResponse } from '#lib/types/api.js'
	import { onMount } from 'svelte'

	let { appId }: { appId: string } = $props()

	let data = $state<RoutingResponse | null>(null)
	let loadErr = $state<string | null>(null)
	let busy = $state<string | null>(null)

	// Security headers
	let ownHeaders = $state(false)
	let rows = $state<HeaderRow[]>([])
	let headersErr = $state<string | null>(null)
	let headersMsg = $state<string | null>(null)
	let headerFields = $state<Record<string, string>>({})

	// Middleware
	type User = {
		username: string
		password: string
		existing: boolean
		shown: boolean
	}
	let compress = $state(true)
	let rateMode = $state('default')
	let rateAverage = $state(100)
	let rateBurst = $state(200)
	let users = $state<User[]>([])
	let allowlist = $state('')
	let maxBody = $state<number | null>(null)
	let mwErr = $state<string | null>(null)
	let mwMsg = $state<string | null>(null)
	let mwFields = $state<Record<string, string>>({})

	onMount(async () => {
		try {
			apply(await getRouting(appId))
		} catch (err) {
			loadErr =
				err instanceof Error
					? err.message
					: 'Failed to load headers and middleware'
		}
	})

	function apply(res: RoutingResponse) {
		data = res
		ownHeaders = res.own_headers
		rows = res.own_headers ? res.headers.map((h) => ({ ...h })) : copyDefaults()
		compress = res.compress
		rateMode = res.rate_limit
		rateAverage =
			res.rate_limit === 'custom' ? res.rate_average : res.default_rate_average
		rateBurst =
			res.rate_limit === 'custom' ? res.rate_burst : res.default_rate_burst
		users = res.basic_auth.map((u) => ({
			username: u.username,
			password: '',
			existing: true,
			shown: false
		}))
		allowlist = res.ip_allowlist.join('\n')
		maxBody = res.max_body_mb > 0 ? res.max_body_mb : null
	}

	function copyDefaults(): HeaderRow[] {
		return (data?.default_headers ?? []).map((h) => ({ ...h }))
	}

	// What every response carries with the current form (APP-3 preview).
	let effective = $derived(
		ownHeaders
			? rows.filter((r) => r.name.trim())
			: (data?.default_headers ?? [])
	)

	async function run(
		what: string,
		call: () => Promise<SaveResult<RoutingResponse>>,
		setErr: (e: string | null) => void,
		setMsg: (m: string | null) => void,
		setFields: (f: Record<string, string>) => void
	): Promise<boolean> {
		busy = what
		setErr(null)
		setMsg(null)
		setFields({})
		const res = await call()
		busy = null
		if (res.ok) {
			apply(res.data)
			setMsg(
				data?.live
					? 'Saved and live.'
					: 'Saved. It applies at the first deploy.'
			)
			return true
		}
		if (res.fields) setFields(res.fields)
		setErr(res.fields ? 'Check the highlighted fields.' : res.error)
		return false
	}

	function saveHeaders(e: SubmitEvent) {
		e.preventDefault()
		run(
			'Saving headers',
			() =>
				updateHeaders(appId, {
					own_headers: ownHeaders,
					headers: ownHeaders ? rows : []
				}),
			(v) => (headersErr = v),
			(v) => (headersMsg = v),
			(v) => (headerFields = v)
		)
	}

	function saveMiddleware(e: SubmitEvent) {
		e.preventDefault()
		run(
			'Saving middleware',
			() =>
				updateMiddleware(appId, {
					compress,
					rate_limit: rateMode,
					rate_average: Number(rateAverage),
					rate_burst: Number(rateBurst),
					basic_auth: users.map((u) => ({
						username: u.username.trim(),
						password: u.password
					})),
					ip_allowlist: allowlist.split('\n'),
					max_body_mb: maxBody ?? 0
				}),
			(v) => (mwErr = v),
			(v) => (mwMsg = v),
			(v) => (mwFields = v)
		)
	}

	// 20 characters from a 64-symbol alphabet: 120 bits, well above the 12-character minimum.
	function generate(u: User) {
		const alphabet =
			'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789-_.~!*+='
		const bytes = crypto.getRandomValues(new Uint8Array(20))
		u.password = Array.from(bytes, (b) => alphabet[b % alphabet.length]).join(
			''
		)
		u.shown = true
	}

	const input =
		'rounded-md border bg-white px-3 py-2 dark:bg-stone-950 border-stone-300 dark:border-stone-700'
	const button =
		'w-fit shrink-0 rounded-md border border-stone-300 px-3 py-1.5 font-medium transition-colors hover:bg-stone-100 focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50 dark:border-stone-700 dark:hover:bg-stone-800'
	const primary =
		'w-fit shrink-0 rounded-lg bg-brand-primary px-4 py-2 font-medium text-brand-btn-text shadow-sm transition-colors hover:bg-brand-hover focus:ring-2 focus:ring-brand-ring focus:outline-none disabled:opacity-50'
</script>

{#snippet status(err: string | null, msg: string | null)}
	{#if err}
		<p
			role="alert"
			class="rounded-md border border-red-200 bg-red-50 p-3 text-red-800 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300"
		>
			{err}
		</p>
	{:else if msg && !busy}
		<p role="status" class="text-emerald-800 dark:text-emerald-300">{msg}</p>
	{/if}
{/snippet}

{#snippet fieldError(id: string, err: string | undefined)}
	{#if err}
		<p {id} class="text-red-700 dark:text-red-400">{err}</p>
	{/if}
{/snippet}

<div class="space-y-4 text-xs">
	{#if busy}
		<p role="status" class="text-stone-600 dark:text-stone-400">
			{busy}... checking that Traefik serves the new route.
		</p>
	{/if}

	{#if loadErr}
		<p role="alert" class="text-red-700 dark:text-red-400">{loadErr}</p>
	{:else if !data}
		<p class="text-stone-600 dark:text-stone-400">
			Loading headers and middleware...
		</p>
	{:else}
		{#if !data.live}
			<p class="text-stone-600 dark:text-stone-400">
				Nothing is served yet. These settings go live with the first successful
				deploy.
			</p>
		{/if}

		<form
			onsubmit={saveHeaders}
			class="space-y-4 rounded-xl border border-stone-200 bg-white p-5 dark:border-stone-800 dark:bg-stone-900"
		>
			<div class="flex items-center justify-between gap-3">
				<h2 class="text-sm font-semibold">Security headers</h2>
				<button type="submit" disabled={busy !== null} class={primary}>
					Save headers
				</button>
			</div>
			<fieldset class="flex flex-col gap-2 sm:flex-row sm:gap-6">
				<legend class="sr-only">Header source</legend>
				<label class="flex items-center gap-2">
					<input
						type="radio"
						bind:group={ownHeaders}
						value={false}
						class="size-4"
					/>
					Use server defaults
				</label>
				<label class="flex items-center gap-2">
					<input
						type="radio"
						bind:group={ownHeaders}
						value={true}
						onchange={() => {
							if (rows.length === 0 && !data?.own_headers) rows = copyDefaults()
						}}
						class="size-4"
					/>
					Custom for this app
				</label>
			</fieldset>

			{#if ownHeaders}
				<HeaderListEditor
					bind:rows
					errors={headerFields}
					idPrefix="app-header"
					disabled={busy !== null}
				/>
				<div class="flex flex-wrap gap-2">
					<button
						type="button"
						onclick={() => (rows = [])}
						disabled={busy !== null}
						class={button}
					>
						Turn all off
					</button>
					<button
						type="button"
						onclick={() => (rows = copyDefaults())}
						disabled={busy !== null}
						class={button}
					>
						Reset to server defaults
					</button>
				</div>
			{:else}
				<p class="text-stone-600 dark:text-stone-400">
					This app follows the server defaults; a change in Settings → Defaults
					reaches it at once.
				</p>
			{/if}

			<details
				class="rounded-md border border-stone-200 p-3 dark:border-stone-800"
			>
				<summary class="cursor-pointer font-medium">
					Preview: headers every response carries
				</summary>
				{#if effective.length === 0}
					<p class="mt-2 text-stone-600 dark:text-stone-400">
						None besides what the app sends.
					</p>
				{:else}
					<dl
						class="mt-2 grid grid-cols-1 gap-x-4 gap-y-1 font-mono sm:grid-cols-[max-content_1fr]"
					>
						{#each effective as h, i (i)}
							<dt class="font-semibold break-all">{h.name}</dt>
							<dd class="break-all text-stone-700 dark:text-stone-300">
								{h.value === '' ? 'removed from responses' : h.value}
							</dd>
						{/each}
					</dl>
				{/if}
			</details>
			{@render status(headersErr, headersMsg)}
		</form>

		<form
			onsubmit={saveMiddleware}
			class="space-y-5 rounded-xl border border-stone-200 bg-white p-5 dark:border-stone-800 dark:bg-stone-900"
		>
			<div class="flex items-center justify-between gap-3">
				<h2 class="text-sm font-semibold">Middleware</h2>
				<button type="submit" disabled={busy !== null} class={primary}>
					Save middleware
				</button>
			</div>

			<label class="flex items-center gap-2">
				<input type="checkbox" bind:checked={compress} class="size-4" />
				<span>
					<span class="font-medium">Compression</span>: compress responses
					larger than 1 KB
				</span>
			</label>

			<fieldset class="space-y-2">
				<legend class="mb-1 font-medium">Rate limit (per visitor IP)</legend>
				<label class="flex items-center gap-2">
					<input
						type="radio"
						bind:group={rateMode}
						value="default"
						class="size-4"
					/>
					Server default ({data.default_rate_limit_off
						? 'off'
						: `${data.default_rate_average}/s, burst ${data.default_rate_burst}`})
				</label>
				<div class="flex flex-wrap items-center gap-2">
					<label class="flex items-center gap-2">
						<input
							type="radio"
							bind:group={rateMode}
							value="custom"
							class="size-4"
						/>
						Custom
					</label>
					<label class="sr-only" for="rate-average">Requests per second</label>
					<input
						id="rate-average"
						type="number"
						min="1"
						bind:value={rateAverage}
						disabled={rateMode !== 'custom'}
						aria-invalid={mwFields.rate_limit ? 'true' : undefined}
						aria-describedby={mwFields.rate_limit ? 'rate-err' : undefined}
						class="w-24 {input} disabled:opacity-50"
					/>
					<span>per second, burst</span>
					<label class="sr-only" for="rate-burst">Burst</label>
					<input
						id="rate-burst"
						type="number"
						min="1"
						bind:value={rateBurst}
						disabled={rateMode !== 'custom'}
						class="w-24 {input} disabled:opacity-50"
					/>
				</div>
				<label class="flex items-center gap-2">
					<input
						type="radio"
						bind:group={rateMode}
						value="off"
						class="size-4"
					/>
					Off
				</label>
				{@render fieldError('rate-err', mwFields.rate_limit)}
			</fieldset>

			<fieldset class="space-y-2">
				<legend class="mb-1 font-medium">Basic auth</legend>
				{#if users.length === 0}
					<p class="text-stone-600 dark:text-stone-400">
						Off: anyone can open the app. Add a user to ask for a username and
						password.
					</p>
				{/if}
				{#each users as u, i (i)}
					{@const uErr = mwFields[`basic_auth.${i}.username`]}
					{@const pErr = mwFields[`basic_auth.${i}.password`]}
					<div class="space-y-1">
						<div class="flex flex-col gap-2 sm:flex-row sm:items-center">
							<label class="sr-only" for="user-{i}">Username {i + 1}</label>
							<input
								id="user-{i}"
								type="text"
								bind:value={u.username}
								readonly={u.existing}
								placeholder="username"
								autocomplete="off"
								spellcheck="false"
								aria-invalid={uErr ? 'true' : undefined}
								aria-describedby={uErr ? `user-err-${i}` : undefined}
								class="w-full sm:w-48 {input} font-mono read-only:bg-stone-50 dark:read-only:bg-stone-900"
							/>
							<label class="sr-only" for="pass-{i}">
								Password for user {i + 1}
							</label>
							<input
								id="pass-{i}"
								type={u.shown ? 'text' : 'password'}
								bind:value={u.password}
								placeholder={u.existing
									? 'unchanged'
									: 'at least 12 characters'}
								autocomplete="new-password"
								spellcheck="false"
								aria-invalid={pErr ? 'true' : undefined}
								aria-describedby={pErr ? `pass-err-${i}` : undefined}
								class="w-full min-w-0 {input} font-mono"
							/>
							<button
								type="button"
								onclick={() => generate(u)}
								disabled={busy !== null}
								class={button}
							>
								Generate
							</button>
							<button
								type="button"
								onclick={() => (users = users.filter((_, j) => j !== i))}
								disabled={busy !== null}
								aria-label="Remove user {u.username || i + 1}"
								class={button}
							>
								Remove
							</button>
						</div>
						{#if u.shown && u.password}
							<p class="text-amber-800 dark:text-amber-300">
								Copy this password now: dermaga keeps only its hash.
							</p>
						{/if}
						{@render fieldError(`user-err-${i}`, uErr)}
						{@render fieldError(`pass-err-${i}`, pErr)}
					</div>
				{/each}
				{@render fieldError('users-err', mwFields.basic_auth)}
				<button
					type="button"
					onclick={() =>
						(users = [
							...users,
							{ username: '', password: '', existing: false, shown: false }
						])}
					disabled={busy !== null}
					class={button}
				>
					+ Add user
				</button>
				<p class="text-stone-600 dark:text-stone-400">
					Passwords need at least 12 characters. The server stores only a bcrypt
					hash; leave an existing user's password empty to keep it.
				</p>
			</fieldset>

			<div class="space-y-1">
				<label for="allowlist" class="block font-medium">IP allowlist</label>
				<textarea
					id="allowlist"
					bind:value={allowlist}
					rows="3"
					placeholder="one IP or range per line, like 203.0.113.0/24; empty = everyone"
					spellcheck="false"
					class="w-full {input} font-mono"></textarea>
				{#each Object.entries(mwFields).filter( ([k]) => k.startsWith('ip_allowlist') ) as [k, msg] (k)}
					<p class="text-red-700 dark:text-red-400">{msg}</p>
				{/each}
				<p class="text-stone-600 dark:text-stone-400">
					Visitors from other addresses get 403 Forbidden.
				</p>
			</div>

			<div class="space-y-1">
				<label for="max-body" class="block font-medium">Max request body</label>
				<div class="flex items-center gap-2">
					<input
						id="max-body"
						type="number"
						min="1"
						max={data.max_body_limit_mb}
						bind:value={maxBody}
						placeholder="no limit"
						aria-invalid={mwFields.max_body_mb ? 'true' : undefined}
						aria-describedby="max-body-hint"
						class="w-28 {input}"
					/>
					<span>MB</span>
				</div>
				{@render fieldError('max-body-err', mwFields.max_body_mb)}
				<p id="max-body-hint" class="text-stone-600 dark:text-stone-400">
					Larger uploads get 413. At most {data.max_body_limit_mb} MB: Traefik holds
					bodies over 1 MB in its memory-backed temporary storage, which shares its
					256 MB memory limit.
				</p>
			</div>
			{@render status(mwErr, mwMsg)}
		</form>
	{/if}
</div>
