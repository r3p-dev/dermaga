<script lang="ts">
	import { page } from '$app/state'
	import { setContext } from 'svelte'
	import { RotateCw } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import ServiceIcon from '#lib/components/atoms/ServiceIcon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import TabNav, { type TabItem } from '#lib/components/molecules/TabNav.svelte'
	import { MOCK_DATABASES, type DatabaseServiceDetail } from '#lib/mocks/databases.js'

	let { children } = $props()

	let dbId = $derived(page.params.id ?? 'db')
	let pathname = $derived(page.url.pathname)

	let db = $derived<DatabaseServiceDetail>(
		MOCK_DATABASES.find((d) => d.id === dbId) ?? {
			...MOCK_DATABASES[0],
			id: dbId,
			name: dbId
		}
	)

	setContext('databaseWorkspace', {
		get db() {
			return db
		}
	})

	let tabs = $derived<TabItem[]>([
		{ label: 'Overview', href: `/databases/${dbId}` },
		{ label: 'Logs', href: `/databases/${dbId}/logs` },
		{ label: 'Variables', href: `/databases/${dbId}/variables` },
		{ label: 'Advanced', href: `/databases/${dbId}/advanced` }
	])

	let activeTab = $derived.by(() => {
		const sub = pathname.split('/').filter(Boolean)[2]
		if (sub) return `/databases/${dbId}/${sub}`
		return `/databases/${dbId}`
	})
</script>

<svelte:head>
	<title>{db.name} &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<div class="space-y-4">
		<div class="flex flex-wrap items-center justify-between gap-4">
			<div class="flex items-center gap-3">
				<ServiceIcon kind="database" />
				<div>
					<div class="flex items-center gap-2.5">
						<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
							{db.name}
						</h1>
						<StatusBadge
							label={db.status === 'running' ? 'Running' : db.status}
						/>
					</div>
					<p class="mt-0.5 font-mono text-xs text-muted-foreground">
						{db.engine} · {db.host}:{db.port} (private network)
					</p>
				</div>
			</div>

			<Button variant="outline" size="sm" class="h-[34px] gap-1.5 text-[13px]">
				<RotateCw class="size-3.5" />
				<span>Restart</span>
			</Button>
		</div>

		<TabNav items={tabs} activeValue={activeTab} ariaLabel="Database sections" />
	</div>

	{@render children()}
</div>
