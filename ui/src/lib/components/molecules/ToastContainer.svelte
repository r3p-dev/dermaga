<script lang="ts">
	import { CheckCircle2, AlertCircle, Info, X } from '@lucide/svelte'
	import { dismissToast, toastState } from '#lib/toast.svelte.js'
</script>

{#if toastState.items.length > 0}
	<div
		aria-live="polite"
		aria-atomic="false"
		class="pointer-events-none fixed right-4 bottom-4 z-50 flex w-full max-w-sm flex-col gap-2"
	>
		{#each toastState.items as item (item.id)}
			<div
				role="status"
				class="pointer-events-auto flex items-start gap-2.5 rounded-xl border border-border bg-card px-3.5 py-2.5 text-[13px] text-foreground shadow-(--shadow-pop)"
			>
				<span
					class="mt-0.5 shrink-0 {item.tone === 'ok'
						? 'text-ok'
						: item.tone === 'err'
							? 'text-err'
							: item.tone === 'warn'
								? 'text-warn'
								: 'text-accent-text'}"
				>
					{#if item.tone === 'ok'}
						<CheckCircle2 class="size-4" />
					{:else if item.tone === 'err' || item.tone === 'warn'}
						<AlertCircle class="size-4" />
					{:else}
						<Info class="size-4" />
					{/if}
				</span>
				<span class="min-w-0 flex-1">{item.message}</span>
				<button
					type="button"
					onclick={() => dismissToast(item.id)}
					aria-label="Dismiss notification"
					class="shrink-0 rounded-md p-0.5 text-muted-foreground transition-colors hover:bg-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
				>
					<X class="size-3.5" />
				</button>
			</div>
		{/each}
	</div>
{/if}
