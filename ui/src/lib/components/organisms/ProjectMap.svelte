<script lang="ts">
	import { Globe } from '@lucide/svelte'
	import type { AppSummary } from '#lib/types/api.js'

	// Draws only links the API knows: an address that leads to an app, an app linked to a database.
	let {
		apps,
		links
	}: {
		apps: AppSummary[]
		links: Record<string, string[]>
	} = $props()

	let rows = $derived(
		apps
			.map((app) => ({
				app,
				address: app.internal_only ? '' : app.primary_domain,
				databases: links[app.id] ?? []
			}))
			.filter((r) => r.address || r.databases.length > 0)
	)
</script>

{#snippet line()}
	<span aria-hidden="true" class="mx-auto my-1.5 block h-5.5 w-0.75 bg-primary"
	></span>
{/snippet}

{#if rows.length > 0}
	<section
		aria-label="How it fits together"
		class="self-start rounded-[20px] bg-secondary p-6"
	>
		<h2 class="mb-4 text-lg font-bold">How it fits together</h2>
		<ul class="mx-auto max-w-80 space-y-7 text-center">
			{#each rows as { app, address, databases } (app.id)}
				<li>
					{#if address}
						<span class="inline-flex items-center gap-2 font-semibold text-fg2">
							<Globe class="size-4.5" />
							Visitors
						</span>
						{@render line()}
					{/if}
					<div
						class="rounded-lg bg-primary p-3.5 font-bold wrap-anywhere text-primary-foreground"
					>
						{app.name}
						{#if address}
							<span class="block text-sm font-normal">{address}</span>
						{/if}
					</div>
					{#if databases.length > 0}
						<div
							class="grid gap-x-3.5 {databases.length > 1 ? 'grid-cols-2' : ''}"
						>
							{#each databases as name (name)}
								<div>
									{@render line()}
									<div
										class="rounded-lg bg-background p-3 font-bold wrap-anywhere"
									>
										{name}
										<span
											class="block text-sm font-normal text-muted-foreground"
										>
											Stores data
										</span>
									</div>
								</div>
							{/each}
						</div>
					{/if}
				</li>
			{/each}
		</ul>
	</section>
{/if}
