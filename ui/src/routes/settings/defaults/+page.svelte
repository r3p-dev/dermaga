<script lang="ts">
	import { onMount } from 'svelte'
	import { getDefaults, updateDefaults } from '#lib/api.js'
	import { coreLimit, coreWords, sizeLimit, sizeWords } from '#lib/app.js'
	import { BROWSER_RULES } from '#lib/rules.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { DefaultsResponse, HeaderRow } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'
	import SettingSection from '#lib/components/molecules/SettingSection.svelte'

	let loaded = $state<DefaultsResponse | null>(null)
	let failed = $state<string | null>(null)
	let memory = $state('')
	let cores = $state('')
	let processes = $state('')
	let limited = $state(true)
	let average = $state('')
	let burst = $state('')
	let on = $state<Record<string, boolean>>({})
	let others = $state<HeaderRow[]>([])
	let otherOpen = $state(false)
	let errors = $state<Record<string, string>>({})
	let saving = $state(false)

	const ruleOf = (name: string) =>
		BROWSER_RULES.find((r) => r.header.toLowerCase() === name.toLowerCase())

	function show(res: DefaultsResponse) {
		loaded = res
		const d = res.defaults
		memory = sizeWords(d.memory_limit)
		cores = coreWords(d.cpu_limit)
		processes = String(d.pids_limit)
		limited = !d.rate_limit_off
		average = String(d.rate_limit_average)
		burst = String(d.rate_limit_burst)
		on = Object.fromEntries(
			BROWSER_RULES.map((r) => [
				r.header,
				d.headers.some((h) => ruleOf(h.name) === r && h.value !== '')
			])
		)
		others = d.headers.filter((h) => !ruleOf(h.name)).map((h) => ({ ...h }))
	}

	async function load() {
		failed = null
		try {
			show(await getDefaults())
		} catch (err) {
			failed = err instanceof Error ? err.message : 'The settings did not load.'
		}
	}
	onMount(() => void load())

	// The address rules live in one shared file, so apps without their own follow it.
	const reach = (n: number) =>
		n === 0
			? ''
			: ` ${n === 1 ? '1 app follows' : `${n} apps follow`} a change here at once.`

	async function save(e: SubmitEvent) {
		e.preventDefault()
		if (!loaded) return
		errors = {}
		const mem = sizeLimit(memory)
		const cpu = coreLimit(cores)
		if (!mem) errors.memory_limit = 'Use a size like 512 MB or 1 GB.'
		if (!cpu) errors.cpu_limit = 'Use a number like 1 core or 0.5 cores.'
		if (!mem || !cpu) return
		const before = loaded.defaults.headers
		// A rule keeps the value it had; turned on again it gets the usual one.
		const rules = BROWSER_RULES.filter((r) => on[r.header]).map((r) => ({
			name: r.header,
			value:
				before.find((h) => ruleOf(h.name) === r && h.value !== '')?.value ??
				r.value
		}))
		const own = others.filter((h) => h.name.trim())
		saving = true
		try {
			const res = await updateDefaults({
				memory_limit: mem,
				cpu_limit: cpu,
				pids_limit: Number(processes),
				rate_limit_off: !limited,
				rate_limit_average: Number(average),
				rate_limit_burst: Number(burst),
				headers: [...rules, ...own]
			})
			if (res.ok) {
				show(res.data)
				pushToast('Saved', 'ok')
				return
			}
			errors = Object.keys(res.fields ?? {}).length
				? { ...res.fields }
				: { all: res.error }
			const header = Object.keys(errors).find((k) => k.startsWith('headers'))
			if (header) {
				errors.headers = errors[header]
				otherOpen = true
			}
		} catch (err) {
			errors = { all: err instanceof Error ? err.message : 'It was not saved.' }
		} finally {
			saving = false
		}
	}
</script>

{#if failed}
	<div class="mt-6.5"><Failure text={failed} onRetry={load} /></div>
{:else if !loaded}
	<div role="status" class="mt-6.5">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else}
	<p class="mt-6.5 text-fg2">
		Every new app starts with these. You can change them for one app under
		Advanced.
	</p>
	<form novalidate onsubmit={save}>
		<SettingSection title="How much an app may use">
			<div class="grid grid-cols-1 gap-5 sm:grid-cols-3">
				<FormField label="Memory" forId="def-mem" error={errors.memory_limit}>
					<Input
						id="def-mem"
						bind:value={memory}
						aria-invalid={errors.memory_limit ? 'true' : undefined}
					/>
				</FormField>
				<FormField label="Processor" forId="def-cpu" error={errors.cpu_limit}>
					<Input
						id="def-cpu"
						bind:value={cores}
						aria-invalid={errors.cpu_limit ? 'true' : undefined}
					/>
				</FormField>
				<FormField label="Processes" forId="def-pids" error={errors.pids_limit}>
					<Input
						id="def-pids"
						inputmode="numeric"
						bind:value={processes}
						aria-invalid={errors.pids_limit ? 'true' : undefined}
					/>
				</FormField>
			</div>
		</SettingSection>

		<SettingSection
			title="Slow down greedy visitors"
			text={`Counted for each visitor address.${reach(loaded.apps_using_rate_limit)}`}
		>
			<div class="grid grid-cols-1 gap-5 sm:grid-cols-3">
				<FormField label="Pages per second" forId="def-avg">
					<Input
						id="def-avg"
						disabled={!limited}
						inputmode="numeric"
						bind:value={average}
						aria-invalid={errors.rate_limit ? 'true' : undefined}
					/>
				</FormField>
				<FormField label="Short peak" forId="def-burst">
					<Input
						id="def-burst"
						disabled={!limited}
						inputmode="numeric"
						bind:value={burst}
						aria-invalid={errors.rate_limit ? 'true' : undefined}
					/>
				</FormField>
				<label class="flex items-center gap-3 sm:h-12 sm:self-end">
					<Switch bind:checked={limited} />
					Slow them down
				</label>
			</div>
			{#if errors.rate_limit}
				<p role="alert" class="text-sm text-err">{errors.rate_limit}</p>
			{/if}
		</SettingSection>

		<SettingSection
			title="Browser rules"
			text={`They protect visitors and fit almost every website.${reach(loaded.apps_using_headers)}`}
		>
			<ul>
				{#each BROWSER_RULES as rule (rule.header)}
					<SettingRow
						title={rule.title}
						text={rule.header}
						icon="check"
						tone={on[rule.header] ? 'ok' : 'muted'}
						mono
					>
						<Switch aria-label={rule.title} bind:checked={on[rule.header]} />
					</SettingRow>
				{/each}
			</ul>
			<MoreOptions class="mt-0" bind:open={otherOpen}>
				<div>
					<b class="font-semibold">Other headers</b>
					<p class="text-sm text-muted-foreground">
						An empty value takes the header away.
					</p>
				</div>
				{#each others as row, i (i)}
					<div class="flex items-center gap-2">
						<Input
							bind:value={row.name}
							aria-label={`Name of header ${i + 1}`}
							placeholder="Header-Name"
							class="font-mono text-xs"
						/>
						<Input
							bind:value={row.value}
							aria-label={`Value of header ${i + 1}`}
							placeholder="Value"
							class="font-mono text-xs"
						/>
						<Button
							variant="ghost"
							size="icon"
							aria-label={`Remove header ${i + 1}`}
							onclick={() => others.splice(i, 1)}
						>
							<Icon name="trash" />
						</Button>
					</div>
				{/each}
				{#if errors.headers}
					<p role="alert" class="text-sm text-err">{errors.headers}</p>
				{/if}
				<Button
					variant="secondary"
					size="sm"
					class="justify-self-start"
					onclick={() => others.push({ name: '', value: '' })}
				>
					<Icon name="plus" />
					Add a header
				</Button>
			</MoreOptions>
		</SettingSection>

		{#if errors.all}
			<p role="alert" class="mt-5 rounded-lg bg-err-bg px-4 py-3 text-err">
				{errors.all}
			</p>
		{/if}
		<Button type="submit" class="mt-6.5" disabled={saving}>
			{saving ? 'Saving…' : 'Save'}
		</Button>
	</form>
{/if}
