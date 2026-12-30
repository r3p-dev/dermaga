<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import type { StepView } from '#lib/versions.js'

	let { steps, class: className = '' }: { steps: StepView[]; class?: string } =
		$props()

	const DOT: Record<string, string> = {
		done: 'bg-ok',
		running: 'bg-primary',
		stopped: 'bg-err'
	}
	const SAY: Record<string, string> = {
		done: 'Done:',
		running: 'Now:',
		stopped: 'Failed:'
	}
</script>

<ol class={['flex max-sm:flex-col', className]}>
	{#each steps as step, i (step.key)}
		{@const reached = Boolean(DOT[step.state])}
		<li
			class="min-w-0 max-sm:flex max-sm:items-center max-sm:gap-3 max-sm:py-1.75 sm:flex-1"
			aria-current={step.state === 'running' ? 'step' : undefined}
		>
			<div class="flex shrink-0 items-center gap-2.5">
				<span
					class={[
						'grid size-7 shrink-0 place-items-center rounded-full text-background sm:size-8.5',
						DOT[step.state] ?? 'bg-muted-bg'
					]}
				>
					{#if step.state === 'done'}
						<Icon name="check" stroke={2.8} class="size-4 sm:size-4.5" />
					{:else if step.state === 'stopped'}
						<Icon name="close" stroke={2.8} class="size-4 sm:size-4.5" />
					{:else if step.state === 'running'}
						<span
							class="size-2.5 animate-pulse rounded-full bg-primary-foreground sm:size-3"
						></span>
					{/if}
				</span>
				{#if i < steps.length - 1}
					<span
						class={[
							'mr-2.5 h-1 flex-1 rounded-full max-sm:hidden',
							step.state === 'done' ? 'bg-ok' : 'bg-muted-bg'
						]}
					></span>
				{/if}
			</div>
			<b
				class={[
					'block font-semibold max-sm:flex-1 sm:mt-2.5',
					!reached && 'sm:text-muted-foreground'
				]}
			>
				{#if SAY[step.state]}<span class="sr-only">{SAY[step.state]}</span>{/if}
				{step.label}
			</b>
			<span class="block text-sm/6 text-muted-foreground sm:pr-2">
				{step.note}
			</span>
		</li>
	{/each}
</ol>
