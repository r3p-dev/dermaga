<script lang="ts">
	// One real input over six drawn boxes, so paste, password managers and "code from Messages" work.
	let {
		value = $bindable(''),
		id,
		invalid = false,
		describedby,
		ref = $bindable(null)
	}: {
		value: string
		id: string
		invalid?: boolean
		describedby?: string
		ref?: HTMLInputElement | null
	} = $props()

	let focused = $state(false)

	function clean(e: Event & { currentTarget: HTMLInputElement }) {
		// An authenticator may show and copy the code as "123 456".
		value = e.currentTarget.value.replace(/\D/g, '').slice(0, 6)
		e.currentTarget.value = value
	}
</script>

<div class="relative w-full max-w-99.5">
	<div aria-hidden="true" class="grid grid-cols-6 gap-2 sm:gap-2.5">
		{#each { length: 6 } as _, i (i)}
			<span
				class={[
					'grid h-14 place-items-center rounded-[12px] border bg-background text-[26px] font-semibold sm:h-16',
					invalid ? 'border-err' : 'border-input',
					focused &&
						i === Math.min(value.length, 5) &&
						'outline-3 outline-offset-2 outline-ring'
				]}
			>
				{value[i] ?? ''}
			</span>
		{/each}
	</div>
	<input
		bind:this={ref}
		{id}
		name="totp"
		type="text"
		inputmode="numeric"
		autocomplete="one-time-code"
		aria-label="6-digit code"
		aria-invalid={invalid ? 'true' : undefined}
		aria-describedby={describedby}
		required
		{value}
		oninput={clean}
		onfocus={() => (focused = true)}
		onblur={() => (focused = false)}
		class="absolute inset-0 size-full cursor-text bg-transparent text-base text-transparent caret-transparent outline-none selection:bg-transparent"
	/>
</div>
