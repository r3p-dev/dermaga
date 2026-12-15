<script lang="ts">
	import { page } from '$app/state'
	import ServiceWizard from '#lib/components/organisms/ServiceWizard.svelte'

	let projectId = $derived(page.params.id ?? 'default')
	let initialKind = $derived.by<'github' | 'docker' | 'database'>(() => {
		const k = page.url.searchParams.get('kind')
		if (k === 'docker' || k === 'database') return k
		return 'github'
	})
</script>

<svelte:head>
	<title>Add service &bull; {projectId} &bull; dermaga</title>
</svelte:head>

<ServiceWizard {projectId} {initialKind} />
