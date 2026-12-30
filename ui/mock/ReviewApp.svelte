<script lang="ts">
	import '../src/app.css'
	import { Button } from '../src/lib/components/ui/button/index.js'
	import StatusBadge from '../src/lib/components/atoms/StatusBadge.svelte'
	import DateCell from '../src/lib/components/atoms/DateCell.svelte'
	import TabNav from '../src/lib/components/molecules/TabNav.svelte'
	import TablePagination from '../src/lib/components/molecules/TablePagination.svelte'
	import ConfirmDialog from '../src/lib/components/molecules/ConfirmDialog.svelte'
	import ToastContainer from '../src/lib/components/molecules/ToastContainer.svelte'
	import { pushToast } from '../src/lib/toast.svelte.js'
	import {
		DEPLOYMENT_STATUSES,
		getDeploymentStatus
	} from '../src/lib/status.js'

	// DERMAGA_MOCK_REVIEW_MARKER
	const STATES: { title: string; links: [string, string, string][] }[] = [
		{
			title: 'Home',
			links: [
				['No app yet', 'no-apps', '/'],
				['All online', 'all-online', '/'],
				['One stopped', 'normal', '/'],
				['One updating', 'updating', '/'],
				['Update failed', 'failed-deploy', '/'],
				['Not online yet', 'not-deployed', '/'],
				['Only private apps', 'private-only', '/'],
				['Loading', 'slow', '/'],
				['No connection', 'api-error', '/']
			]
		},
		{
			title: 'Projects',
			links: [
				['List', 'normal', '/projects'],
				['Many pages', 'long-list', '/projects'],
				['Parts', 'normal', '/projects/prj_shop'],
				['Empty project', 'normal', '/projects/prj_default'],
				['Shared variables', 'normal', '/projects/prj_shop/variables'],
				['Settings', 'normal', '/projects/prj_shop/settings'],
				['No connection', 'api-error', '/projects']
			]
		},
		{
			title: 'Bell',
			links: [
				['Unread, solved, without a link', 'normal', '/'],
				['Nothing unread', 'all-online', '/'],
				['Empty', 'no-apps', '/'],
				['Loading', 'slow', '/'],
				['No connection', 'api-error', '/']
			]
		},
		{
			title: 'Add app',
			links: [
				['Start', 'normal', '/apps/new'],
				['No GitHub yet', 'no-apps', '/apps/new?what=github'],
				['Ready-made app', 'normal', '/apps/new?what=image'],
				['Database', 'normal', '/apps/new?what=database']
			]
		},
		{
			title: 'App',
			links: [
				['Overview', 'canvas', '/apps/app_web'],
				['Private', 'canvas', '/apps/app_search'],
				['Not online yet', 'canvas-new', '/apps/app_web'],
				['Address needs work', 'canvas-domains', '/apps/app_web/domains'],
				['Settings', 'canvas', '/apps/app_web/advanced'],
				['Protection', 'canvas', '/apps/app_web/advanced/protection'],
				['Updating', 'canvas', '/deployments/dep_web_48'],
				['Failed', 'canvas', '/deployments/dep_web_46']
			]
		},
		{
			title: 'Sign-in',
			links: [
				['Password (type "wrong" to fail)', 'empty', '/login'],
				['Password, then code (000000 fails)', 'signed-out', '/login'],
				['Set up the code', 'no-apps', '/two-factor']
			]
		}
	]
	let isDark = $state(false)
	let activeTab = $state('overview')
	let offset = $state(0)
	let confirmOpen = $state(false)

	function toggleTheme() {
		isDark = !isDark
		document.documentElement.classList.toggle('dark', isDark)
	}
</script>

<div class="min-h-screen bg-background px-4 py-8 text-foreground md:px-8">
	<div class="mx-auto max-w-5xl space-y-8">
		<header
			class="flex flex-wrap items-center justify-between gap-4 border-b border-border pb-4"
		>
			<div>
				<h1 class="text-xl font-semibold tracking-tight">Component review</h1>
				<p class="mt-0.5 text-sm text-muted-foreground">
					Mock-only review page rendering real shared components from <code>
						ui/src/
					</code>.
				</p>
			</div>
			<div class="flex items-center gap-2">
				<Button variant="outline" size="sm" onclick={toggleTheme}>
					{isDark ? 'Light mode' : 'Dark mode'}
				</Button>
				<Button
					size="sm"
					onclick={() => pushToast('Saved changes successfully.', 'ok')}
				>
					Show toast
				</Button>
			</div>
		</header>

		<section class="space-y-3">
			<h2 class="text-sm font-semibold">Page states</h2>
			{#each STATES as group (group.title)}
				<div class="flex flex-wrap items-baseline gap-x-4">
					<h3 class="w-20 text-sm text-muted-foreground">{group.title}</h3>
					{#each group.links as [label, scenario, path] (label)}
						<Button variant="link" href={`${path}?__scenario=${scenario}`}>
							{label}
						</Button>
					{/each}
				</div>
			{/each}
		</section>

		<section class="space-y-3">
			<h2 class="text-sm font-semibold">Buttons &amp; menus</h2>
			<div class="flex flex-wrap items-center gap-2">
				<Button>Primary</Button>
				<Button variant="outline">Outline</Button>
				<Button variant="secondary">Secondary</Button>
				<Button variant="ghost">Ghost</Button>
				<Button variant="destructive" onclick={() => (confirmOpen = true)}>
					Delete
				</Button>
			</div>
		</section>

		<section class="space-y-3">
			<h2 class="text-sm font-semibold">
				Deployment statuses (migration 0005)
			</h2>
			<div class="flex flex-wrap gap-2">
				{#each DEPLOYMENT_STATUSES as st (st)}
					{@const meta = getDeploymentStatus(st)}
					<StatusBadge label={meta.label} tone={meta.tone} pulse={meta.pulse} />
				{/each}
			</div>
		</section>

		<section class="space-y-3">
			<h2 class="text-sm font-semibold">Tabs</h2>
			<TabNav
				items={[
					{ value: 'overview', label: 'Overview' },
					{ value: 'variables', label: 'Variables' },
					{ value: 'backups', label: 'Backups' }
				]}
				activeValue={activeTab}
				onSelect={(v) => (activeTab = v)}
			/>
		</section>

		<section class="space-y-3">
			<h2 class="text-sm font-semibold">Pagination</h2>
			<div>
				<TablePagination
					total={65}
					limit={25}
					{offset}
					onPageChange={(next) => (offset = next)}
				/>
			</div>
		</section>

		<section class="space-y-3">
			<h2 class="text-sm font-semibold">
				Date cell (hover for relative time &amp; zone)
			</h2>
			<div class="rounded-xl border border-border bg-card px-4 py-3">
				<DateCell value="2026-12-23T09:02:00.000Z" />
			</div>
		</section>
	</div>
</div>

<ConfirmDialog
	bind:open={confirmOpen}
	title="Delete service?"
	description="This removes the container and its route."
	confirmLabel="Delete"
	confirmText="web"
	destructive={true}
	onConfirm={() => {
		confirmOpen = false
		pushToast('Service deleted (mock).', 'ok')
	}}
/>

<ToastContainer />
