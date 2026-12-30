<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { onMount } from 'svelte'
	import { getGitHubStatus, getPanelSettings } from '#lib/api.js'
	import { shell } from '#lib/shell.svelte.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'

	// null: not known yet, or the server could not tell. A step is then shown without a mark.
	let panelDomain = $state<string | null>(null)
	let panelReady = $state<boolean | null>(null)
	let github = $state<boolean | null>(null)
	let loading = $state(true)

	onMount(async () => {
		await Promise.all([
			getPanelSettings()
				.then((p) => {
					panelDomain = p.panel_domain
					panelReady =
						p.panel_domain !== '' && p.certificate?.status === 'active'
				})
				.catch(() => {}),
			getGitHubStatus()
				.then((g) => (github = g.connected))
				.catch(() => {})
		])
		loading = false
	})

	const LEFT: Record<number, string> = {
		1: 'One step left, about two minutes.',
		2: 'Two steps left, about five minutes.',
		3: 'Three steps left, about ten minutes.'
	}

	let steps = $derived([
		{
			done: panelReady,
			title: panelReady ? 'Your panel is ready' : 'Give your panel an address',
			text: panelReady
				? `${panelDomain} opens with a secure connection.`
				: panelDomain
					? `${panelDomain} has no secure connection yet.`
					: 'With its own address, the panel opens with a secure connection.',
			action: 'Set up address',
			href: '/settings'
		},
		{
			done: github,
			title: github ? 'GitHub is connected' : 'Connect GitHub',
			text: github
				? 'dermaga can read the code you choose.'
				: 'So dermaga can read the code you choose.',
			action: 'Connect GitHub',
			href: '/settings/github'
		},
		{
			done: false,
			title: 'Put an app online',
			text: 'From your code, a ready-made app or a database.',
			action: 'Add app',
			href: '/apps/new'
		}
	])
	let left = $derived(steps.filter((s) => !s.done).length)
	let next = $derived(steps.findIndex((s) => !s.done))
</script>

<div
	class="grid items-center gap-14 lg:-mt-3 lg:-mb-8 lg:min-h-[calc(100dvh-100px)] xl:grid-cols-[minmax(0,1fr)_380px]"
>
	<div>
		<h1
			class="text-2xl font-bold tracking-[-0.02em] sm:text-4xl sm:tracking-tight"
		>
			Let’s put your first app online
		</h1>
		<p class="mt-2 text-fg2 sm:text-lg">
			Your server is ready.
			{#if !loading}
				{LEFT[left]}
			{/if}
		</p>

		{#if loading}
			<div role="status" class="mt-6 space-y-3">
				<span class="sr-only">Loading…</span>
				{#each steps as _, i (i)}<Skeleton class="h-22 rounded-xl" />{/each}
			</div>
		{:else}
			<ol class="mt-6.5">
				{#each steps as step, i (i)}
					<li
						class="flex flex-wrap items-center gap-x-5 gap-y-3 border-b border-border py-5.5"
					>
						<span
							class={[
								'grid size-11 shrink-0 place-items-center rounded-full text-lg font-bold',
								step.done
									? 'bg-ok-bg text-ok'
									: i === next
										? 'bg-primary text-primary-foreground'
										: 'bg-muted-bg text-fg2'
							]}
						>
							{#if step.done}
								<Icon name="check" stroke={2.6} class="size-5.5" />
								<span class="sr-only">Done</span>
							{:else}
								{i + 1}
							{/if}
						</span>
						<div class="min-w-0 flex-1 basis-52">
							<b class="block text-[19px] font-bold">{step.title}</b>
							<span class="wrap-anywhere text-fg2">{step.text}</span>
						</div>
						{#if !step.done}
							<Button
								href={step.href}
								variant={i === next ? 'default' : 'secondary'}
							>
								{#if step.href === '/settings/github'}<Icon
										name="github"
									/>{/if}
								{step.action}
							</Button>
						{/if}
					</li>
				{/each}
			</ol>
		{/if}

		{#if !shell.session?.totp_enabled}
			<div
				class="mt-7 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-[16px] bg-secondary px-5 py-4"
			>
				<Icon name="phone" class="size-6 shrink-0 text-accent-text" />
				<p class="min-w-0 flex-1 basis-52 text-fg2">
					<b class="font-semibold text-foreground">Tip:</b>
					ask for a code from your phone when you sign in. It keeps strangers out.
				</p>
				<Button
					variant="link"
					href="/two-factor"
					aria-label="Set up two-step sign-in"
				>
					Set up
				</Button>
			</div>
		{/if}
	</div>
	<img
		src="/harbour.svg"
		alt=""
		loading="lazy"
		class="hidden h-160 w-full rounded-[28px] object-cover xl:block"
	/>
</div>
