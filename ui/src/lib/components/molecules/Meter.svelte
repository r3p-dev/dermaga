<script lang="ts">
	let {
		label,
		value,
		percent
	}: { label: string; value: string; percent: number | null } = $props()
</script>

<div>
	<div class="flex justify-between gap-3">
		<span class="text-fg2">{label}</span>
		<b class="font-semibold tabular-nums">{value}</b>
	</div>
	<div class="mt-2 h-2 overflow-hidden rounded-full bg-muted-bg">
		<!-- The width is data, so it cannot be a class. -->
		<div
			class="h-2 rounded-full bg-primary"
			style:width={`${percent ?? 0}%`}
		></div>
	</div>
</div>
