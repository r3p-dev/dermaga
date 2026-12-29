<script lang="ts">
	import { onMount } from 'svelte'
	import { getAutomaticChecks, saveAutomaticChecks } from '#lib/api.js'
	import type { IconName } from '#lib/icons.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { AutomaticChecks } from '#lib/types/api.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'

	// A line without a key is work that the panel cannot turn off: systemd and Debian do it.
	const LINES: {
		key?: keyof AutomaticChecks
		icon: IconName
		title: string
		text: string
		when: string
	}[] = [
		{
			key: 'disk',
			icon: 'server',
			title: 'Watch the free space',
			text: 'Warns when 85% is full, and then removes old app versions.',
			when: 'Every minute'
		},
		{
			icon: 'back',
			title: 'Start crashed apps again',
			text: 'As often as needed. Tells you after 3 times in 10 minutes.',
			when: 'Always on'
		},
		{
			key: 'certificates',
			icon: 'lock',
			title: 'Watch secure connections',
			text: 'Warns 14 days ahead when one cannot be renewed.',
			when: 'Every minute'
		},
		{
			key: 'restart',
			icon: 'clock',
			title: 'Tell you when a restart is needed',
			text: 'Some system updates need one. The server then restarts by itself at 04:00.',
			when: 'Every minute'
		},
		{
			icon: 'download',
			title: 'Install security updates',
			text: 'For the system of the server.',
			when: 'Always on, every day'
		}
	]

	let checks = $state<AutomaticChecks | null>(null)
	let error = $state<string | null>(null)
	let saving = $state(false)

	async function load() {
		error = null
		try {
			checks = await getAutomaticChecks()
		} catch (err) {
			error = err instanceof Error ? err.message : 'The checks did not load.'
		}
	}
	onMount(() => void load())

	async function turn(key: keyof AutomaticChecks, title: string, on: boolean) {
		if (!checks) return
		checks[key] = on
		saving = true
		try {
			const res = await saveAutomaticChecks({ [key]: on })
			if (!res.ok) throw new Error(res.error)
			checks = res.data
			pushToast(`${title} is ${on ? 'on' : 'off'}`, 'ok')
		} catch (err) {
			checks[key] = !on
			pushToast(
				`Not saved: ${err instanceof Error ? err.message : 'no answer'}`,
				'err'
			)
		} finally {
			saving = false
		}
	}
</script>

{#if error}
	<div class="mt-6.5"><Failure text={error} onRetry={load} /></div>
{:else if !checks}
	<div role="status" class="mt-6.5">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else}
	<p class="mt-6.5 mb-1.5 text-fg2">
		dermaga does this day and night. Problems show on Home and under the bell.
	</p>
	<ul>
		{#each LINES as { key, icon, title, text, when } (title)}
			<SettingRow {title} {text} {icon}>
				<div class="flex items-center gap-4">
					<span class="text-sm text-muted-foreground">{when}</span>
					{#if key}
						<Switch
							aria-label={title}
							disabled={saving}
							bind:checked={
								() => checks![key], (on) => void turn(key, title, on)
							}
						/>
					{:else}
						<!-- keeps the texts of all lines in one column -->
						<span class="w-12 max-sm:hidden"></span>
					{/if}
				</div>
			</SettingRow>
		{/each}
	</ul>
{/if}
