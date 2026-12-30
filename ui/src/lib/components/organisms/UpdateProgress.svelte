<script lang="ts">
	import { isDeploymentInProgress } from '#lib/status.js'
	import { stepViews, changeName } from '#lib/versions.js'
	import type { AppDetailResponse } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import StepBar from '#lib/components/molecules/StepBar.svelte'
	import StopUpdateDialog from '#lib/components/organisms/StopUpdateDialog.svelte'

	// The tinted block on Overview while a new version is on its way.
	let { app, onStopped }: { app: AppDetailResponse; onStopped: () => void } =
		$props()

	let stopOpen = $state(false)

	let version = $derived(
		app.deployments.find((d) => isDeploymentInProgress(d.status))
	)
	let online = $derived(Boolean(app.active_release_id))
	let image = $derived(app.source_type === 'image')
	let preparing = $derived(
		version?.steps?.some((s) => s.key === 'prepare' && s.state === 'running')
	)
	// Four steps fit here: the command before going live counts as the test, tidying up is not news.
	let steps = $derived(
		stepViews(
			(version?.steps ?? []).filter(
				(s) => s.key !== 'prepare' && s.key !== 'tidy'
			),
			{ fromImage: image, away: app.volume_count > 0 }
		).map((s) => {
			if (s.key === 'code')
				return { ...s, note: image ? 'The image' : 'From GitHub' }
			if (s.key !== 'test') return s
			if (preparing)
				return { ...s, state: 'running', note: 'Running your command first' }
			return s.state === 'running' ? { ...s, note: 'Opening the app' } : s
		})
	)
	const DOING: Record<string, string> = {
		code: 'getting the code',
		build: 'building the app',
		test: 'opening the app to test it',
		live: 'going live'
	}
	let now = $derived(steps.findIndex((s) => s.state === 'running'))
	let waiting = $derived(version?.status === 'queued')
</script>

{#if version}
	<section
		class="mt-4.5 rounded-xl bg-accent-soft px-4.5 py-4 sm:mt-6.5 sm:rounded-[20px] sm:px-7 sm:py-5.5"
	>
		<div class="sm:flex sm:flex-wrap sm:items-center sm:gap-3">
			<div class="min-w-0 flex-1 basis-60">
				<h2 class="text-[17px] font-bold sm:text-[20px]">
					{waiting
						? 'A new version is waiting'
						: online
							? 'A new version is on its way'
							: 'It is getting ready'}
				</h2>
				<p class="wrap-anywhere text-fg2 max-sm:hidden">
					“{changeName(version)}”.
					{#if waiting}
						dermaga builds one app at a time, this one is next in line.
					{:else if !online}
						It goes online when it passes the test.
					{:else if app.volume_count > 0}
						Visitors see the current version until this one is ready, then the
						app is away for a few seconds.
					{:else}
						Visitors see the current version until this one is ready.
					{/if}
				</p>
				<p class="text-sm text-fg2 sm:hidden">
					{#if now >= 0}
						Step {now + 1} of {steps.length}: {preparing
							? 'running your command first'
							: DOING[steps[now].key]}.
					{:else}
						“{changeName(version)}”
					{/if}
				</p>
			</div>
			<Button
				variant="link"
				class="max-sm:hidden"
				href={`/deployments/${version.id}`}
			>
				Watch live
			</Button>
			<Button
				variant="plain"
				class="max-sm:hidden"
				onclick={() => (stopOpen = true)}
			>
				Stop
			</Button>
		</div>
		<StepBar {steps} class="mt-4.5 max-sm:hidden" />
		<div aria-hidden="true" class="mt-3 mb-1.5 flex gap-1.5 sm:hidden">
			{#each steps as s (s.key)}
				<span
					class={[
						'h-1.5 flex-1 rounded-full',
						s.state === 'done'
							? 'bg-ok'
							: s.state === 'running'
								? 'animate-pulse bg-primary'
								: 'bg-muted-bg'
					]}
				></span>
			{/each}
		</div>
		<Button
			variant="link"
			size="sm"
			class="-my-0.75 -ml-2 sm:hidden"
			href={`/deployments/${version.id}`}
		>
			Watch live
		</Button>
	</section>
	<StopUpdateDialog bind:open={stopOpen} id={version.id} {online} {onStopped} />
{/if}
