<script lang="ts">
	import { untrack } from 'svelte'
	import { createJob, updateJob } from '#lib/api.js'
	import {
		DAYS,
		nextTime,
		readSchedule,
		writeSchedule,
		type Plan
	} from '#lib/schedule.js'
	import { serverClock } from '#lib/time.js'
	import type { JobInfo } from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import Segmented from '#lib/components/molecules/Segmented.svelte'
	import SelectMenu from '#lib/components/molecules/SelectMenu.svelte'

	let {
		open = $bindable(false),
		appId,
		zone,
		task,
		onSaved
	}: {
		open: boolean
		appId: string
		zone: string
		task: JobInfo | null
		onSaved: (saved: JobInfo) => void
	} = $props()

	let name = $state('')
	let command = $state('')
	let plan = $state<Plan>(readSchedule('*-*-* 02:00:00'))
	let minutes = $state('10 minutes')
	let more = $state(false)
	let busy = $state(false)
	let error = $state<string | null>(null)

	function reset() {
		name = task?.name ?? ''
		command = task?.command ?? ''
		const read = readSchedule(task?.schedule ?? '*-*-* 02:00:00')
		plan = read
		const s = task?.time_limit_sec ?? 600
		minutes =
			s % 60 === 0
				? `${s / 60} ${s === 60 ? 'minute' : 'minutes'}`
				: `${s} seconds`
		more = read.every === 'own'
		error = null
	}
	// Only when it opens: the page behind it refreshes, and that must not clear what was typed.
	$effect(() => {
		if (open) untrack(reset)
	})

	let next = $derived(nextTime(plan, new Date(serverClock(Date.now(), zone))))
	let city = $derived(zone.split('/').at(-1)!.replaceAll('_', ' '))

	// "10 minutes", "90 s", "1 hour" or a number of minutes, in seconds.
	function seconds(text: string): number | null {
		const m = /^(\d+)\s*(s|sec|second|m|min|minute|h|hour)?s?$/i.exec(
			text.trim()
		)
		if (!m) return null
		const unit = (m[2] ?? 'm')[0].toLowerCase()
		return Number(m[1]) * { s: 1, m: 60, h: 3600 }[unit]!
	}

	async function save(e: SubmitEvent) {
		e.preventDefault()
		const limit = seconds(minutes)
		if (!name.trim()) error = 'Give the task a name first.'
		else if (!command.trim()) error = 'Write the command first.'
		else if (['day', 'week'].includes(plan.every) && !next)
			error = 'Write the time as 02:00.'
		else if (plan.every === 'own' && !plan.own.trim())
			error = 'Write your own times, or choose one of the buttons.'
		else if (!limit) error = 'Write how long it may take, such as 10 minutes.'
		else error = null
		if (error) return
		busy = true
		const body = {
			name: name.trim(),
			command: command.trim(),
			schedule: writeSchedule(plan),
			time_limit_sec: limit!
		}
		try {
			const saved = await (task
				? updateJob(task.id, body)
				: createJob(appId, body))
			open = false
			onSaved(saved)
		} catch (err) {
			error = err instanceof Error ? err.message : 'Nothing was saved.'
		} finally {
			busy = false
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-155">
		<Dialog.Header>
			<Dialog.Title>
				{task ? `Change “${task.name}”` : 'Add a task'}
			</Dialog.Title>
			<Dialog.Description>
				dermaga runs a command in your app at the time you pick.
			</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={save} class="grid gap-4.5">
			<FormField label="Name" forId="task-name">
				<Input id="task-name" bind:value={name} autocomplete="off" />
			</FormField>
			<FormField label="Command" forId="task-command">
				<Input
					id="task-command"
					bind:value={command}
					class="font-mono text-xs"
					autocomplete="off"
					autocapitalize="off"
					spellcheck={false}
				/>
			</FormField>
			<div>
				<p class="mb-2 font-semibold">When?</p>
				<Segmented
					bind:value={() => plan.every, (v) => (plan = { ...plan, every: v })}
					label="When?"
					items={[
						['quarter', 'Every 15 min'],
						['hour', 'Hourly'],
						['day', 'Daily'],
						['week', 'Weekly'],
						['manual', 'Only by hand']
					]}
				/>
			</div>
			{#if plan.every === 'day' || plan.every === 'week'}
				<div class="flex gap-4.5">
					{#if plan.every === 'week'}
						<FormField label="Day" forId="task-day" class="min-w-0 flex-1">
							<SelectMenu
								id="task-day"
								label="Day"
								bind:value={() => plan.day, (v) => (plan = { ...plan, day: v })}
								items={DAYS}
							/>
						</FormField>
					{/if}
					<FormField
						label="Time"
						forId="task-time"
						hint={`The server's time, ${city}.${next ? ` Next: ${next}.` : ''}`}
						class="min-w-0 flex-1"
					>
						<Input
							id="task-time"
							bind:value={plan.time}
							placeholder="02:00"
							autocomplete="off"
						/>
					</FormField>
				</div>
			{/if}
			<MoreOptions bind:open={more} class="mt-1.5">
				<FormField
					label="Stop it after"
					forId="task-limit"
					hint="For tasks that hang."
				>
					<Input id="task-limit" bind:value={minutes} autocomplete="off" />
				</FormField>
				<FormField
					label="Your own times (optional)"
					forId="task-own"
					hint="A systemd calendar line, such as *-*-01 06:00:00 for the first day of each month."
				>
					<Input
						id="task-own"
						bind:value={
							() => plan.own,
							(own) =>
								(plan = {
									...plan,
									own,
									every: own.trim()
										? 'own'
										: plan.every === 'own'
											? 'manual'
											: plan.every
								})
						}
						class="font-mono text-xs"
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
					/>
				</FormField>
				<p class="text-sm text-muted-foreground">
					A task that is stopped gets 10 seconds to finish. A program that it
					started with setsid keeps running. Times that pass while the server is
					off are not caught up.
				</p>
			</MoreOptions>
			{#if error}
				<p
					role="alert"
					class="rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
				>
					{error}
				</p>
			{/if}
			<Dialog.Footer>
				<Button variant="secondary" onclick={() => (open = false)}>
					Cancel
				</Button>
				<Button type="submit" disabled={busy}>
					{busy ? 'Saving…' : task ? 'Save' : 'Add task'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
