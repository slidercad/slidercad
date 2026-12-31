<script lang="ts">
	import { reuseRows, timingRows, totalMs, formatMs, type BuildTimings } from '../lib/buildTimings';

	/** Where the time of the last build went, and what of the build before it was used again. */
	interface Props {
		timings: BuildTimings;
	}

	let { timings }: Props = $props();

	let stages = $derived([...timingRows(timings), { label: 'Total', value: formatMs(totalMs(timings)) }]);
	let reuse = $derived(reuseRows(timings));
</script>

<div class="flex flex-wrap gap-x-8 gap-y-2">
	{#each [stages, reuse] as rows, index (index)}
		{#if rows.length > 0}
			<dl class="grid grid-cols-[auto_auto] content-start gap-x-4 gap-y-0.5">
				{#each rows as { label, value } (label)}
					<dt class="opacity-75">{label}</dt>
					<dd class="text-right font-mono tabular-nums">{value}</dd>
				{/each}
			</dl>
		{/if}
	{/each}
</div>
