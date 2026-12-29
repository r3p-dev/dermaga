<script lang="ts">
	import { CircleCheck, CircleAlert, Info, X } from '@lucide/svelte'
	import { dismissToast, toastState } from '#lib/toast.svelte.js'
</script>

<!-- Always in the page: a live region that appears together with its text is not read out. -->
<div
	aria-live="polite"
	aria-atomic="false"
	class="pointer-events-none fixed right-4 bottom-[calc(92px+env(safe-area-inset-bottom))] left-4 z-60 flex flex-col items-end gap-2 sm:right-7 sm:bottom-7 sm:left-auto"
>
	{#each toastState.items as item (item.id)}
		<div
			role="status"
			class="pointer-events-auto flex max-w-105 items-start gap-3 rounded-[12px] bg-foreground py-3.5 pr-3 pl-5 font-medium text-background"
		>
			<span class="mt-0.5 shrink-0" aria-hidden="true">
				{#if item.tone === 'ok'}
					<CircleCheck class="size-5" />
				{:else if item.tone === 'info'}
					<Info class="size-5" />
				{:else}
					<CircleAlert class="size-5" />
				{/if}
			</span>
			<span class="min-w-0 flex-1 wrap-anywhere">{item.message}</span>
			<button
				type="button"
				onclick={() => dismissToast(item.id)}
				aria-label="Dismiss notification"
				class="-my-2.5 inline-flex size-11 shrink-0 items-center justify-center rounded-sm"
			>
				<X class="size-4.5" />
			</button>
		</div>
	{/each}
</div>
