<script lang="ts">
	import { onOpen } from '../lib/onOpen.svelte';
	import { comparePresetDiff } from '../lib/paramDiff';
	import { BASE_DEFAULT_LABEL, BASE_PRESET_KEY } from '../lib/presetSelection';
	import { studio } from '../lib/studioState.svelte';
	import DialogShell from './DialogShell.svelte';
	import ParamDiffTable from './ParamDiffTable.svelte';

	/** What the current values change in the selected preset, or in Base, before they are saved. */
	let againstBase = $state(false);

	const base = $derived(studio.presets.find((preset) => preset.key === BASE_PRESET_KEY) ?? null);
	// Null also when its file lost it while there were unsaved changes, which keep its name.
	const selected = $derived(studio.selectedPreset);
	const preset = $derived(againstBase ? base : (selected ?? base));
	// A spec has no Base, listed or not, so without the selected preset there is nothing to compare with.
	const isUnavailable = $derived(studio.activeModelIsSpec && !selected);
	const hasChoice = $derived(selected !== null && selected !== base && !studio.activeModelIsSpec);
	const choices = $derived([
		{ label: selected?.label, isBase: false },
		{ label: base?.label || BASE_DEFAULT_LABEL, isBase: true },
	]);

	let isOpen = $derived(studio.comparePresetModalOpen && studio.activeModelReady);
	const rows = $derived(
		isOpen && !isUnavailable
			? comparePresetDiff(
					preset,
					studio.params,
					studio.selectedComponentPresets,
					studio.defaults,
					studio.fields,
					studio.components,
					studio.paramLinks,
					studio.variables.byName,
				)
			: [],
	);

	onOpen(
		() => isOpen,
		() => (againstBase = false),
	);
</script>

<DialogShell
	open={isOpen}
	title="Compare"
	subtitle={studio.activeModel?.name ?? ''}
	width="w-[32rem]"
	draggable
	onclose={() => (studio.comparePresetModalOpen = false)}
>
	<div class="space-y-3">
		{#if isUnavailable}
			<p class="hint">No preset available to compare with</p>
		{:else}
			<div class="flex min-w-0 flex-wrap items-center gap-2 text-xs">
				<span>Current values against</span>
				{#if hasChoice}
					<div class="join min-w-0" role="group" aria-label="Compare with">
						{#each choices as { label, isBase } (isBase)}
							<button
								type="button"
								class="btn join-item min-w-0 px-2 btn-xs {againstBase === isBase
									? 'btn-primary'
									: 'border-(--field-border-color) btn-ghost'}"
								aria-pressed={againstBase === isBase}
								title={label}
								onclick={() => (againstBase = isBase)}
							>
								<span class="max-w-40 truncate">{label}</span>
							</button>
						{/each}
					</div>
				{:else}
					<span class="font-semibold">{preset?.label || BASE_DEFAULT_LABEL}</span>
				{/if}
			</div>
			{#if rows.length > 0}
				<ParamDiffTable {rows} />
			{:else}
				<p class="hint">No differences</p>
			{/if}
		{/if}
	</div>
</DialogShell>
