<script lang="ts">
	import type { ParamDiffRow } from '../lib/paramDiff';

	/**
	 * Compact before → after parameter table shared by Update Source File, Update Preset,
	 * and Revert Preset. Shows the Line column only when any row carries one.
	 */
	interface Props {
		rows: readonly ParamDiffRow[];
	}

	let { rows }: Props = $props();

	let showLine = $derived(rows.some((row) => row.line !== undefined));
</script>

<div class="max-h-60 overflow-y-auto rounded-box border border-base-300">
	<table class="table w-full table-xs">
		<thead>
			<tr class="bg-base-200/70">
				<th>Parameter</th>
				{#if showLine}
					<th>Line</th>
				{/if}
				<th>Change</th>
			</tr>
		</thead>
		<tbody class="font-mono text-2xs">
			{#each rows as row (row.path)}
				<tr>
					<td class="break-all">{row.path}</td>
					{#if showLine}
						<td class="opacity-60">{row.line}</td>
					{/if}
					<td>
						<span class="opacity-60">{row.before}</span>
						<span class="mx-1 opacity-50">→</span>
						<span class="font-semibold text-primary-text">{row.after}</span>
					</td>
				</tr>
			{/each}
		</tbody>
	</table>
</div>
