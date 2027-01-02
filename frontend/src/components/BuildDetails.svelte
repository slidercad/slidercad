<script lang="ts">
	import { reuseRows, timingRows, totalMs, formatMs, type BuildTimings } from '../lib/buildTimings';

	/** Where the time of the last build went, and what of the build before it was used again. */
	interface Props {
		timings: BuildTimings;
	}

	let { timings }: Props = $props();

	let allRows = $derived([
		...timingRows(timings),
		{ label: 'Total', value: formatMs(totalMs(timings)) },
		...reuseRows(timings),
	]);
	let split = $derived(Math.ceil(allRows.length / 2));
	let columns = $derived([allRows.slice(0, split), allRows.slice(split)].filter((col) => col.length > 0));
</script>

<div class="flex flex-wrap gap-x-12 gap-y-2">
	{#each columns as rows, index (index)}
		<dl class="grid grid-cols-[auto_auto] content-start gap-x-6 gap-y-1">
			{#each rows as { label, value } (label)}
				<dt class={label === 'Total' ? 'font-semibold opacity-90' : 'opacity-65'}>{label}</dt>
				<dd class="text-right font-mono tabular-nums {label === 'Total' ? 'font-semibold' : ''}">{value}</dd>
			{/each}
		</dl>
	{/each}
</div>
