<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { whatItDoes } from '#lib/home.js'
	import type {
		AppSummary,
		DatabaseSummary,
		ServiceLinkInfo
	} from '#lib/types/api.js'

	// Draws only links the API knows: an address that leads to an app, and what an app's variables use.
	let {
		apps,
		databases,
		links
	}: {
		apps: AppSummary[]
		databases: DatabaseSummary[]
		links: ServiceLinkInfo[]
	} = $props()

	let rows = $derived(
		apps
			.map((app) => ({
				app,
				address: app.internal_only ? '' : app.primary_domain,
				uses: links
					.filter((l) => l.from_app_id === app.id)
					.sort((a, b) => a.to_kind.localeCompare(b.to_kind))
					.flatMap((l) => {
						if (l.to_kind === 'database') {
							const db = databases.find((d) => d.id === l.to_id)
							return db
								? [{ id: db.id, name: db.name, text: 'Stores data' }]
								: []
						}
						const to = apps.find((a) => a.id === l.to_id)
						return to
							? [{ id: to.id, name: to.name, text: whatItDoes(to) }]
							: []
					})
			}))
			.filter((r) => r.address || r.uses.length > 0)
	)
</script>

{#snippet line()}
	<span aria-hidden="true" class="mx-auto my-1.5 block h-5.5 w-0.75 bg-primary"
	></span>
{/snippet}

{#if rows.length > 0}
	<section
		aria-label="How it fits together"
		class="self-start rounded-xl bg-secondary px-6.5 py-5.5 lg:rounded-[20px] lg:p-6"
	>
		<h2 class="mb-3.5 text-[20px] font-bold lg:mb-4 lg:text-lg">
			How it fits together
		</h2>
		<ul class="mx-auto max-w-80 space-y-7 text-center">
			{#each rows as { app, address, uses } (app.id)}
				<li>
					{#if address}
						<span class="inline-flex items-center gap-2 font-semibold text-fg2">
							<Icon name="globe" class="size-4.5" />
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
					{#if uses.length > 0}
						<div class="grid gap-x-3.5 {uses.length > 1 ? 'grid-cols-2' : ''}">
							{#each uses as part (part.id)}
								<div>
									{@render line()}
									<div
										class="rounded-lg bg-background p-3 font-bold wrap-anywhere"
									>
										{part.name}
										<span
											class="block text-sm font-normal text-muted-foreground"
										>
											{part.text}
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
