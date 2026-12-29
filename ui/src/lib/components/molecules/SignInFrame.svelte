<script lang="ts">
	import type { Snippet } from 'svelte'

	let {
		title,
		text,
		children
	}: {
		title: string
		text: string
		children: Snippet
	} = $props()
</script>

<div class="flex flex-1">
	<div class="flex min-w-0 flex-1 flex-col px-5 py-6 sm:px-14 sm:py-8">
		<div class="flex items-center gap-3">
			<img src="/logo.svg" alt="dermaga" class="h-8 w-9 object-contain" />
			<b class="text-xl font-bold" aria-hidden="true">dermaga</b>
		</div>
		<div class="grid flex-1 place-items-center py-10">
			<div class="w-full max-w-105">
				<h1
					class="text-2xl font-bold tracking-[-0.02em] sm:text-4xl sm:tracking-tight"
				>
					{title}
				</h1>
				<p class="mt-2 text-fg2 sm:text-lg">{text}</p>
				{@render children()}
			</div>
		</div>
		<span class="text-sm wrap-anywhere text-muted-foreground">
			{window.location.host}
		</span>
	</div>
	<!-- Lazy: a hidden picture is never downloaded on a phone. -->
	<div class="hidden w-155 shrink-0 lg:block">
		<img
			src="/harbour.svg"
			alt=""
			loading="lazy"
			class="sticky top-0 h-dvh w-full object-cover"
		/>
	</div>
</div>
