<script lang="ts">
	import { page } from '$app/state'
	import ServiceWizard from '#lib/components/organisms/ServiceWizard.svelte'

	let initialKind = $derived.by<'github' | 'docker' | 'database'>(() => {
		const k = page.url.searchParams.get('kind')
		if (k === 'docker' || k === 'database') return k
		return 'github'
	})
</script>

<svelte:head>
	<title>New service &bull; dermaga</title>
</svelte:head>

<ServiceWizard projectId="default" {initialKind} />
