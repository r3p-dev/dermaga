<script lang="ts" module>
	import { type VariantProps, tv } from 'tailwind-variants'
	import { cn, type WithElementRef } from '#lib/utils.js'
	import type {
		HTMLAnchorAttributes,
		HTMLButtonAttributes
	} from 'svelte/elements'

	export const buttonVariants = tv({
		base: "rounded-md text-sm font-semibold [&_svg:not([class*='size-'])]:size-4.5 group/button inline-flex shrink-0 items-center justify-center whitespace-nowrap transition-colors select-none disabled:pointer-events-none disabled:opacity-50 [&_svg]:pointer-events-none [&_svg]:shrink-0",
		variants: {
			variant: {
				default: 'bg-primary text-primary-foreground hover:bg-primary-hover',
				outline:
					'bg-secondary text-secondary-foreground hover:bg-muted-bg aria-expanded:bg-muted-bg',
				secondary:
					'bg-secondary text-secondary-foreground hover:bg-muted-bg aria-expanded:bg-muted-bg',
				plain: 'bg-background text-foreground hover:bg-muted-bg',
				ghost: 'text-fg2 hover:bg-muted-bg aria-expanded:bg-muted-bg',
				destructive: 'bg-err-bg text-err hover:bg-err hover:text-background',
				link: 'text-accent-text hover:underline'
			},
			// 38 px is for inside tables; a finger still gets 44 px on a phone.
			size: {
				default: 'h-11 gap-2 px-4.5',
				xs: 'h-9.5 gap-1.5 px-3 max-sm:h-11',
				sm: 'h-9.5 gap-2 px-3.5 max-sm:h-11',
				lg: 'h-12.5 gap-2 px-6',
				icon: 'size-10 rounded-[10px] max-sm:size-11',
				'icon-xs': 'size-9.5 rounded-[10px] max-sm:size-11',
				'icon-sm': 'size-10 rounded-[10px] max-sm:size-11',
				'icon-lg': 'size-12'
			}
		},
		compoundVariants: [
			{ variant: 'link', size: ['default', 'xs', 'sm', 'lg'], class: 'px-2' }
		],
		defaultVariants: {
			variant: 'default',
			size: 'default'
		}
	})

	export type ButtonVariant = VariantProps<typeof buttonVariants>['variant']
	export type ButtonSize = VariantProps<typeof buttonVariants>['size']

	export type ButtonProps = WithElementRef<HTMLButtonAttributes> &
		WithElementRef<HTMLAnchorAttributes> & {
			variant?: ButtonVariant
			size?: ButtonSize
		}
</script>

<script lang="ts">
	let {
		class: className,
		variant = 'default',
		size = 'default',
		ref = $bindable(null),
		href = undefined,
		type = 'button',
		disabled,
		children,
		...restProps
	}: ButtonProps = $props()
</script>

{#if href}
	<a
		bind:this={ref}
		data-slot="button"
		class={cn(buttonVariants({ variant, size }), className)}
		href={disabled ? undefined : href}
		aria-disabled={disabled}
		role={disabled ? 'link' : undefined}
		tabindex={disabled ? -1 : undefined}
		{...restProps}
	>
		{@render children?.()}
	</a>
{:else}
	<button
		bind:this={ref}
		data-slot="button"
		class={cn(buttonVariants({ variant, size }), className)}
		{type}
		{disabled}
		{...restProps}
	>
		{@render children?.()}
	</button>
{/if}
